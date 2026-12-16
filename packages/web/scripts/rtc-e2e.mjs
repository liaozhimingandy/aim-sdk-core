#!/usr/bin/env node
// Web RTC 真实媒体 E2E（Edge headless + 真 wasm + 真 AIM Server + 真 LiveKit）。
//
// 分层验证，不以 "connected" 代替通话成功：
//   1. token（AIM Server 授权）
//   2. signaling connected（LiveKit 信令）
//   3. ICE connected（candidate-pair nominated）
//   4. track published / subscribed（LiveKit publication 状态）
//   5. media flow（RTP packets/bytes 增长）
//   6. playback（挂载音频元素 currentTime 前进）
//
// 用法：AIM_SHARE_SECRET=... node scripts/rtc-e2e.mjs [--video]

import { createServer } from "node:http";
import { readFile, writeFile, mkdir } from "node:fs/promises";
import { existsSync } from "node:fs";
import { extname, join, resolve, dirname } from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright-core";

const here = dirname(fileURLToPath(import.meta.url));
const pkgRoot = resolve(here, "..");
const repoRoot = resolve(pkgRoot, "../..");

const API = process.env.AIM_API ?? "http://127.0.0.1:10002";
const WS = process.env.AIM_WS ?? "ws://127.0.0.1:10001";
const SECRET = process.env.AIM_SHARE_SECRET;
const USER_A = process.env.AIM_USER_A ?? "p7c_user_m";
const USER_B = process.env.AIM_USER_B ?? "p7c_user_n";
const EDGE = process.env.EDGE_PATH ?? "C:\\Program Files (x86)\\Microsoft\\Edge\\Application\\msedge.exe";
const WITH_VIDEO = process.argv.includes("--video");
const EVIDENCE_DIR = join(repoRoot, "reports");

if (!SECRET) {
  console.error("AIM_SHARE_SECRET required");
  process.exit(1);
}
if (!existsSync(join(pkgRoot, "wasm/aim.wasm"))) {
  console.error("missing wasm build: npm run build:wasm");
  process.exit(1);
}

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".wasm": "application/wasm",
  ".json": "application/json",
};

const PAGE = `<!doctype html><meta charset="utf-8"><title>aim rtc e2e</title>
<script type="module">
import { AIMClient } from "/dist/index.js";
import * as LiveKit from "/node_modules/livekit-client/dist/livekit-client.esm.mjs";
window.__events = [];
window.__client = null;
window.__errors = [];
window.__make = async (opts) => {
  const c = new AIMClient({
    apiUrl: opts.api, wsUrl: opts.ws, platformID: 5,
    systemType: "web-rtc-e2e", deviceID: opts.deviceID,
    attachAudio: true, attachVideo: true, livekit: LiveKit,
  });
  c.onAny((e) => window.__events.push({ type: e.type, category: e.category, seq: e.seq, at: e.at }));
  await c.initialize();
  window.__client = c;
  return await c.status();
};
window.__login = async (userID, token) => window.__client.login({ userID, token });
window.__eventsSince = (n) => window.__events.slice(n);
window.__startCall = (calleeID, callType) => window.__client.rtc.startCall(calleeID, callType);
window.__accept = (callID) => window.__client.rtc.acceptCall(callID);
window.__end = (callID) => window.__client.rtc.endCall(callID, "e2e-hangup");
window.__state = (callID) => window.__client.rtc.getState(callID);
window.__incoming = () => window.__client.rtc.incomingCalls();
window.__active = () => window.__client.rtc.activeCall();
window.__reject = (id) => window.__client.rtc.rejectCall(id, "e2e-cleanup");
window.__diag = () => window.__client.mediaDiagnostics();
window.__mic = (on) => window.__client.rtc.media.microphone(on);
window.__cam = (on) => window.__client.rtc.media.camera(on);
window.__mediaState = () => window.__client.rtc.media.state();
window.__close = () => window.__client.close();
window.__ready = true;
</script>`;

const server = createServer(async (req, res) => {
  const urlPath = decodeURIComponent(req.url.split("?")[0]);
  if (urlPath === "/" || urlPath === "/index.html") {
    res.writeHead(200, { "content-type": MIME[".html"] });
    res.end(PAGE);
    return;
  }
  const filePath = join(pkgRoot, urlPath);
  if (!filePath.startsWith(pkgRoot)) {
    res.writeHead(403).end();
    return;
  }
  try {
    const buf = await readFile(filePath);
    res.writeHead(200, { "content-type": MIME[extname(filePath)] ?? "application/octet-stream" });
    res.end(buf);
  } catch {
    res.writeHead(404).end();
  }
});

async function post(path, body, headers = {}) {
  const resp = await fetch(`${API}${path}`, {
    method: "POST",
    headers: { "content-type": "application/json", operationID: "aim", ...headers },
    body: JSON.stringify(body),
  });
  const json = await resp.json();
  if (json.errCode !== 0) throw new Error(`${path}: ${json.errCode} ${json.errMsg}`);
  return json.data;
}

async function tokens() {
  const admin = await post("/auth/get_admin_token", { secret: SECRET, platformID: 5, userID: "imAdmin" });
  const get = async (userID) => (await post("/auth/get_user_token", { platformID: 5, userID }, { token: admin.token })).token;
  return { tokenA: await get(USER_A), tokenB: await get(USER_B) };
}

let failed = 0;
let videoEvidence = null;
const results = [];
const known = new Set();
function check(name, ok, detail = "") {
  const line = `${ok ? "PASS" : "FAIL"} ${name}${detail ? " :: " + detail : ""}`;
  results.push(line);
  console.log(line);
  if (!ok) failed++;
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function waitEvent(page, match, timeoutMs = 20000, since = 0) {
  const deadline = Date.now() + timeoutMs;
  let last = [];
  while (Date.now() < deadline) {
    last = await page.evaluate((n) => window.__eventsSince(n), since);
    const hit = last.find((e) => match.test(e.type));
    if (hit) return hit;
    await sleep(300);
  }
  return null;
}

async function waitDiag(page, predicate, timeoutMs = 30000) {
  const deadline = Date.now() + timeoutMs;
  let diag = {};
  while (Date.now() < deadline) {
    diag = await page.evaluate(() => window.__diag());
    if (process.env.AIM_E2E_DEBUG) {
      const s = rtpOf(diag, "outbound", "audio");
      const r = rtpOf(diag, "inbound", "audio");
      console.log(`  diag state=${diag.state} out=${s.packets} in=${r.packets} types=${JSON.stringify(diag.transport?.publisherTypes)}`);
    }
    if (predicate(diag)) return diag;
    await sleep(500);
  }
  return diag;
}

function rtpOf(diag, direction, kind) {
  // LiveKit 可能使用单 PeerConnection，统计需同时扫描 publisher/subscriber。
  const rows = [...(diag?.transport?.publisher ?? []), ...(diag?.transport?.subscriber ?? [])].filter(
    (r) => r.type === direction + "-rtp" && r.kind === kind,
  );
  return rows.reduce(
    (acc, r) => ({ packets: acc.packets + (r.packets ?? 0), bytes: acc.bytes + (r.bytes ?? 0), frames: acc.frames + (r.frames ?? 0) }),
    { packets: 0, bytes: 0, frames: 0 },
  );
}

function iceNominated(diag) {
  for (const dir of ["publisher", "subscriber"]) {
    const rows = diag?.transport?.[dir] ?? [];
    if (rows.some((r) => r.type === "candidate-pair" && r.state === "succeeded")) return true;
  }
  return false;
}

function hasSubscribedAudio(diag) {
  return (diag?.participants ?? []).some(
    (p) => !p.local && (p.tracks ?? []).some((t) => t.source === "microphone" && t.subscribed && !t.muted),
  );
}

function hasLocalMic(diag) {
  return (diag?.participants ?? []).some(
    (p) => p.local && (p.tracks ?? []).some((t) => t.source === "microphone"),
  );
}

function hasSubscribedVideo(diag) {
  return (diag?.participants ?? []).some(
    (p) => !p.local && (p.tracks ?? []).some((t) => t.source === "camera" && t.subscribed && !t.muted),
  );
}

async function dockerLogs(container, tail, file) {
  try {
    const { execFileSync } = await import("node:child_process");
    const out = execFileSync("docker", ["logs", "--tail", String(tail), container], { encoding: "utf8", timeout: 30000 });
    await writeFile(join(EVIDENCE_DIR, file), out, "utf8");
    return out;
  } catch (err) {
    return `log capture failed: ${err.message}`;
  }
}

async function main() {
  await mkdir(EVIDENCE_DIR, { recursive: true });
  const { tokenA, tokenB } = await tokens();
  check("rtc token for A/B", Boolean(tokenA && tokenB), `A=${tokenA.slice(0, 8)}… B=${tokenB.slice(0, 8)}…`);

  await new Promise((r) => server.listen(0, "127.0.0.1", r));
  const base = `http://127.0.0.1:${server.address().port}/`;

  const browser = await chromium.launch({
    channel: "msedge",
    headless: true,
    executablePath: EDGE,
    args: [
      "--no-sandbox",
      "--disable-dev-shm-usage",
      "--autoplay-policy=no-user-gesture-required",
      "--use-fake-ui-for-media-stream",
      "--use-fake-device-for-media-stream",
      "--enable-features=WebRTC-ForceSimulatedOverridableMimeTypes",
    ],
  });
  const pageA = await browser.newPage();
  const pageB = await browser.newPage();
  const logs = [];
  for (const [tag, page] of [["A", pageA], ["B", pageB]]) {
    page.on("console", (m) => logs.push(`${tag} ${m.type()}: ${m.text()}`.slice(0, 400)));
    page.on("pageerror", (e) => logs.push(`${tag} pageerror: ${e.message}`.slice(0, 400)));
    await page.goto(base, { waitUntil: "domcontentloaded" });
    await page.waitForFunction("window.__ready === true", null, { timeout: 30000 });
  }

  const stA = await pageA.evaluate((o) => window.__make(o), { api: API, ws: WS, deviceID: "p7e-rtc-a" });
  const stB = await pageB.evaluate((o) => window.__make(o), { api: API, ws: WS, deviceID: "p7e-rtc-b" });
  check("initialize A", stA.protocol === "aim.v1" && stA.initialized === true);
  check("initialize B", stB.protocol === "aim.v1" && stB.initialized === true);

  const loginB = await pageB.evaluate(([u, t]) => window.__login(u, t), [USER_B, tokenB]);
  check("login B", loginB.userID === USER_B, JSON.stringify(loginB));
  await post("/privacy/set_stranger_msg_policy", { userID: USER_B, policy: 2 }, { token: tokenB });
  const loginA = await pageA.evaluate(([u, t]) => window.__login(u, t), [USER_A, tokenA]);
  check("login A", loginA.userID === USER_A, JSON.stringify(loginA));
  // 清理上一轮残留的呼叫，保证测试可重复。
  const cleanup = async (page) => {
    for (let i = 0; i < 3; i++) {
      const active = await page.evaluate(() => window.__client.rtc.activeCall());
      if (!active || !active.callID) break;
      await page.evaluate((id) => window.__client.rtc.endCall(id, "e2e-cleanup"), active.callID).catch(() => undefined);
      await sleep(800);
    }
    const incoming = await page.evaluate(() => window.__client.rtc.incomingCalls());
    for (const c of Array.isArray(incoming) ? incoming : []) {
      if (c?.callID) await page.evaluate((id) => window.__reject(id), c.callID).catch(() => undefined);
    }
  };
  await cleanup(pageA);
  await cleanup(pageB);
  const evA0 = (await pageA.evaluate(() => window.__events.length)) ?? 0;
  const evB0 = (await pageB.evaluate(() => window.__events.length)) ?? 0;

  // ---- 第一次通话（语音）----
  const start = await pageA.evaluate(([callee, type]) => window.__startCall(callee, type), [USER_B, 1]);
  check("A start voice call", Boolean(start && start.callID), JSON.stringify(start).slice(0, 160));
  const callID = start?.callID;

  const incoming = await waitEvent(pageB, /call\.incoming/, 20000, evB0);
  check("B receives incoming event", Boolean(incoming), incoming ? `${incoming.type} seq=${incoming.seq}` : "no event");
  if (!incoming) {
    const list = await pageB.evaluate(() => window.__incoming());
    check("B incomingCalls fallback", Array.isArray(list) && list.length > 0, `count=${Array.isArray(list) ? list.length : "n/a"}`);
  }

  const accepted = await pageB.evaluate((id) => window.__accept(id), callID);
  check("B accept", Boolean(accepted && accepted.callID) && accepted.state >= 3, JSON.stringify(accepted).slice(0, 160));

  const mediaA = await waitEvent(pageA, /rtc\.media\.(connected|connecting)/, 20000, evA0);
  check("A media event", Boolean(mediaA), mediaA ? mediaA.type : "none");
  const mediaB = await waitEvent(pageB, /rtc\.media\.(connected|connecting)/, 20000, evB0);
  check("B media event", Boolean(mediaB), mediaB ? mediaB.type : "none");

  // 打开麦克风：Core 不自动采集，需显式下发 rtc.media.microphone。
  const micA = await pageA.evaluate(() => window.__mic(true));
  const micB = await pageB.evaluate(() => window.__mic(true));
  check("A microphone command", Boolean(micA && micA.ok !== false), JSON.stringify(micA).slice(0, 120));
  check("B microphone command", Boolean(micB && micB.ok !== false), JSON.stringify(micB).slice(0, 120));

  const diagA = await waitDiag(
    pageA,
    (d) => d.state === "connected" && hasLocalMic(d) && rtpOf(d, "outbound", "audio").packets > 0,
  );
  const diagB = await waitDiag(
    pageB,
    (d) => d.state === "connected" && hasSubscribedAudio(d) && rtpOf(d, "inbound", "audio").packets > 0,
  );

  check("A LiveKit signaling connected", diagA.state === "connected", `state=${diagA.state}`);
  check("A local microphone published", hasLocalMic(diagA), JSON.stringify(diagA.participants?.map((p) => [p.identity, p.local, p.tracks?.map((t) => t.source + ":" + t.muted)])));
  check("A ICE connected", iceNominated(diagA), JSON.stringify(diagA.transport?.publisher?.filter((r) => r.type === "candidate-pair")));
  check("A publishes audio", rtpOf(diagA, "outbound", "audio").packets > 0, JSON.stringify(rtpOf(diagA, "outbound", "audio")));
  check("B signaling connected", diagB.state === "connected", `state=${diagB.state}`);
  check("B ICE connected", iceNominated(diagB), JSON.stringify(diagB.transport?.subscriber?.filter((r) => r.type === "candidate-pair")));
  check("B subscribed A audio track", hasSubscribedAudio(diagB), JSON.stringify(diagB.participants?.map((p) => [p.identity, p.local, p.tracks?.map((t) => t.source + ":" + t.subscribed)])));
  check("B receives audio RTP", rtpOf(diagB, "inbound", "audio").packets > 0, JSON.stringify(rtpOf(diagB, "inbound", "audio")));

  // 播放：让媒体继续 3 秒，再看挂载元素 currentTime 是否前进。
  await sleep(3000);
  const diagB2 = await pageB.evaluate(() => window.__diag());
  check("B playback progresses", (diagB2.audio?.playedSeconds ?? 0) > 0.5, JSON.stringify(diagB2.audio));
  const rtp2 = rtpOf(diagB2, "inbound", "audio");
  check("B RTP bytes grow", rtp2.bytes > rtpOf(diagB, "inbound", "audio").bytes, `${rtpOf(diagB, "inbound", "audio").bytes} -> ${rtp2.bytes}`);

  // B 也发布麦克风，A 订阅
  await pageB.evaluate(() => window.__mic(true));
  const diagA2 = await waitDiag(pageA, (d) => hasSubscribedAudio(d) && rtpOf(d, "inbound", "audio").packets > 0, 20000);
  check("A subscribed B audio track", hasSubscribedAudio(diagA2), JSON.stringify(diagA2.participants?.map((p) => [p.identity, p.local])));
  check("A receives audio RTP", rtpOf(diagA2, "inbound", "audio").packets > 0, JSON.stringify(rtpOf(diagA2, "inbound", "audio")));

  // ---- 挂断 ----
  const ended = await pageA.evaluate((id) => window.__end(id), callID);
  check("A endCall terminal", Boolean(ended) && (ended.terminal === true || ended.state === 4), JSON.stringify(ended).slice(0, 200));
  const endEventB = await waitEvent(pageB, /call\.ended/, 15000, evB0);
  check("B receives call.ended", Boolean(endEventB), endEventB ? endEventB.type : "none");
  const stateB = await pageB.evaluate((id) => window.__state(id), callID);
  check("B call state terminal", stateB?.terminal === true || stateB?.state === 4, JSON.stringify(stateB).slice(0, 160));

  // 媒体释放：room 断开、参与者清空
  await sleep(2000);
  const diagAfter = await pageB.evaluate(() => window.__diag());
  check("B media released after hangup", diagAfter.room === "absent" || diagAfter.state !== "connected", `room=${diagAfter.room} state=${diagAfter.state}`);

  // ---- 通话记录进入 IM ----
  const convID = "si_" + [USER_A, USER_B].sort().join("_");
  let history = null;
  for (let i = 0; i < 12; i++) {
    history = await pageB.evaluate((id) => window.__client.im.history(id, 30), convID);
    const msgs = history?.messageList ?? [];
    if (msgs.some((m) => JSON.stringify(m).match(/call|rtc|通话/i))) break;
    await sleep(500);
  }
  const msgs = history?.messageList ?? [];
  check("call record appears in conversation", msgs.some((m) => JSON.stringify(m).match(/call|rtc|通话/i)), `msgs=${msgs.length}`);

  // ---- 第二次通话（视频）----
  const evA3 = await pageA.evaluate(() => window.__events.length);
  const start2 = await pageA.evaluate(([callee, type]) => window.__startCall(callee, type), [USER_B, WITH_VIDEO ? 2 : 1]);
  check("second call starts", Boolean(start2?.callID), JSON.stringify(start2).slice(0, 120));
  const callID2 = start2?.callID;
  const inc2 = await waitEvent(pageB, /call\.incoming/, 20000, evB0);
  check("second incoming", Boolean(inc2), inc2 ? inc2.type : "none");
  if (inc2) {
    await pageB.evaluate((id) => window.__accept(id), callID2);
    if (WITH_VIDEO) {
      await pageA.evaluate(() => window.__cam(true));
      const diagV = await waitDiag(pageB, (d) => hasSubscribedVideo(d), 30000);
      check("B subscribed A video track", hasSubscribedVideo(diagV), JSON.stringify(diagV.participants?.map((p) => [p.identity, p.local, p.tracks?.map((t) => t.source + ":" + t.subscribed)])));
      const vid = rtpOf(diagV, "inbound", "video");
      check("B receives video RTP", vid.packets > 0 && vid.frames > 0, JSON.stringify(vid));
      const diagRender = await waitDiag(
        pageB,
        (d) => (d.video?.elements ?? 0) > 0 && (d.video?.detail?.[0]?.videoWidth ?? 0) > 0 && (d.video?.playedSeconds ?? 0) > 0,
        15000,
      );
      check(
        "B renders remote video",
        (diagRender.video?.elements ?? 0) > 0 && (diagRender.video?.detail?.[0]?.videoWidth ?? 0) > 0 && (diagRender.video?.playedSeconds ?? 0) > 0,
        JSON.stringify(diagRender.video),
      );
      await pageA.evaluate(() => window.__cam(false));
      await sleep(1500);
      const diagV2 = await pageB.evaluate(() => window.__diag());
      const afterOff = hasSubscribedVideo(diagV2);
      check("camera off unpublishes video", !afterOff, `subscribedVideo=${afterOff}`);
      await pageA.evaluate(() => window.__cam(true));
      const diagV3 = await waitDiag(pageB, (d) => hasSubscribedVideo(d), 20000);
      check("camera reopen republishes video", hasSubscribedVideo(diagV3), JSON.stringify(diagV3.participants?.map((p) => [p.identity, p.local, p.tracks?.map((t) => t.source + ":" + t.subscribed)])));
      videoEvidence = { subscribe: diagV, render: diagRender, afterOff: diagV2, reopened: diagV3 };
    }
    await pageA.evaluate((id) => window.__end(id), callID2);
  }

  // ---- 关闭与资源释放 ----
  await pageA.evaluate(() => window.__close());
  await pageB.evaluate(() => window.__close());
  try {
    await pageB.evaluate(() => window.__close());
    check("close idempotent", true);
  } catch (err) {
    check("close idempotent", false, String(err).slice(0, 120));
  }
  const diagClosed = await pageA.evaluate(() => window.__diag()).catch(() => ({ room: "closed" }));
  check("media gone after close", diagClosed.room === "absent" || diagClosed.room === "closed" || diagClosed.room === "unsupported", JSON.stringify(diagClosed).slice(0, 120));

  // ---- 证据 ----
  const evidence = {
    generatedAt: new Date().toISOString(),
    video: WITH_VIDEO,
    callID,
    callID2,
    results,
    checks: results.map((r) => ({ line: r.split(" :: ")[0], ok: r.startsWith("PASS"), detail: r.split(" :: ")[1] ?? "" })),
    diagA,
    diagB,
    diagAafterMic: diagA2,
    diagBAfterHangup: diagAfter,
    videoEvidence,
    eventsA: (await pageA.evaluate(() => window.__events)).map((e) => e.type),
    eventsB: (await pageB.evaluate(() => window.__events)).map((e) => e.type),
  };
  await writeFile(join(EVIDENCE_DIR, "AIM_P7E_WEB_RTC_EVIDENCE.json"), JSON.stringify(evidence, null, 2), "utf8");
  await writeFile(join(EVIDENCE_DIR, "AIM_P7E_WEB_RTC_BROWSER.log"), logs.join("\n"), "utf8");
  await dockerLogs("prod-aim-server-livekit-01", 200, "AIM_P7E_WEB_RTC_LIVEKIT.log");
  await dockerLogs("prod-aim-server-api-01", 200, "AIM_P7E_WEB_RTC_API.log");

  await browser.close();
  server.close();

  for (const line of results) console.log(line);
  if (failed) {
    console.log("\n--- browser console (tail) ---");
    for (const line of logs.slice(-50)) console.log(line);
  }
  console.log("\n" + (failed === 0 ? "WEB RTC E2E PASS" : `WEB RTC E2E FAIL (${failed})`));
  process.exit(failed === 0 ? 0 : 1);
}

main().catch((err) => {
  console.error("rtc e2e error:", err);
  process.exit(1);
});
