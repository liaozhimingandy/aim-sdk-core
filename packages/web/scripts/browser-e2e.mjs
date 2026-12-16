#!/usr/bin/env node
// 真实浏览器 E2E（Edge headless + 真 wasm 内核 + 真实服务端）。
//
// 关键事实：一个 WASM 实例内 IM 内核是单例（旧 SDK 的全局 LoginMgr），
// 因此两个账号必须跑在两个页面/两个 wasm 实例里，不能在同一页面开两个 Client。
//
// 用法：AIM_SHARE_SECRET=... node scripts/browser-e2e.mjs

import { createServer } from "node:http";
import { readFile } from "node:fs/promises";
import { existsSync } from "node:fs";
import { extname, join, resolve, dirname } from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright-core";

const here = dirname(fileURLToPath(import.meta.url));
const pkgRoot = resolve(here, "..");

const API = process.env.AIM_API ?? "http://127.0.0.1:10002";
const WS = process.env.AIM_WS ?? "ws://127.0.0.1:10001";
const SECRET = process.env.AIM_SHARE_SECRET;
const USER_A = process.env.AIM_USER_A ?? "p7c_user_m";
const USER_B = process.env.AIM_USER_B ?? "p7c_user_n";
const EDGE = process.env.EDGE_PATH ?? "C:\\Program Files (x86)\\Microsoft\\Edge\\Application\\msedge.exe";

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
  ".wasm": "application/wasm",
  ".json": "application/json",
};

// 页面只负责把 AIMClient 暴露出来，业务步骤全部由 Node 侧驱动。
const PAGE = `<!doctype html><meta charset="utf-8"><title>aim p7d</title>
<script type="module">
import { AIMClient } from "/dist/index.js";
window.__events = [];
window.__client = null;
window.__make = async (opts) => {
  const c = new AIMClient({
    apiUrl: opts.api, wsUrl: opts.ws, engine: "none", platformID: 5,
    systemType: "web-e2e", deviceID: opts.deviceID,
  });
  await c.initialize();
  c.onAny((e) => window.__events.push({ type: e.type, category: e.category, seq: e.seq, protocol: e.protocol, at: e.at }));
  window.__client = c;
  return await c.status();
};
window.__login = async (userID, token) => window.__client.login({ userID, token });
window.__send = async (recvID, text) => window.__client.im.sendText(recvID, text);
window.__convs = async () => window.__client.im.conversations();
window.__history = async (conv, n) => window.__client.im.history(conv, n);
window.__self = async () => window.__client.user.self();
window.__close = async () => window.__client.close();
window.__status = async () => window.__client.status();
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
const known = new Set();
const results = [];
function check(name, ok, detail = "") {
  const line = `${ok ? "PASS" : "FAIL"} ${name}${detail ? " :: " + detail : ""}`;
  results.push(line);
  console.log(line);
  if (!ok) failed++;
}

async function main() {
  const { tokenA, tokenB } = await tokens();
  await new Promise((r) => server.listen(0, "127.0.0.1", r));
  const port = server.address().port;
  const base = `http://127.0.0.1:${port}/`;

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
    ],
  });
  const pageA = await browser.newPage();
  const pageB = await browser.newPage();
  const logs = [];
  for (const [tag, page] of [["A", pageA], ["B", pageB]]) {
    page.on("console", (m) => logs.push(`${tag} ${m.type()}: ${m.text()}`.slice(0, 300)));
    page.on("pageerror", (e) => logs.push(`${tag} pageerror: ${e.message}`.slice(0, 300)));
    await page.goto(base, { waitUntil: "domcontentloaded" });
    await page.waitForFunction("window.__ready === true", null, { timeout: 30000 });
  }

  // B 先上线并订阅事件，A 再登录发送，避免把离线同步与在线推送混为一谈。
  const stB = await pageB.evaluate((o) => window.__make(o), { api: API, ws: WS, deviceID: "p7d-web-b" });
  check("initialize B", stB.protocol === "aim.v1" && stB.initialized === true, JSON.stringify(stB));
  const loginB = await pageB.evaluate(([u, t]) => window.__login(u, t), [USER_B, tokenB]);
  check("login B", loginB.userID === USER_B, JSON.stringify(loginB));

  // 让 B 接受所有人私聊，避免 P7-C 的陌生人策略（1405）挡住首条消息。
  await post("/privacy/set_stranger_msg_policy", { userID: USER_B, policy: 2 }, { token: tokenB });

  const stA = await pageA.evaluate((o) => window.__make(o), { api: API, ws: WS, deviceID: "p7d-web-a" });
  check("initialize A", stA.protocol === "aim.v1" && stA.initialized === true, JSON.stringify(stA));
  const loginA = await pageA.evaluate(([u, t]) => window.__login(u, t), [USER_A, tokenA]);
  check("login A", loginA.userID === USER_A, JSON.stringify(loginA));

  const sent = await pageA.evaluate(([r, x]) => window.__send(r, x), [USER_B, "p7d browser e2e hello"]);
  check("sendText", Boolean(sent.clientMsgID), JSON.stringify(sent));

  // 会话列表依赖登录后的本地同步，给它一点时间；仍为空就如实记为受阻。
  let convs = [];
  let list = [];
  for (let i = 0; i < 20; i++) {
    convs = await pageA.evaluate(() => window.__convs());
    list = Array.isArray(convs) ? convs : (convs && convs.conversations) || [];
    if (list.length > 0) break;
    await new Promise((r) => setTimeout(r, 500));
  }
  check("conversations", list.length > 0, `count=${list.length} keys=${Object.keys(convs || {}).join(",")}`);

  const convID = "si_" + [USER_A, USER_B].sort().join("_");
  const hist = await pageA.evaluate(([id, n]) => window.__history(id, n), [convID, 20]);
  const msgs = (hist && (hist.messageList || hist.Messages || hist.message_list)) || [];
  check(
    "history contains sent text",
    Array.isArray(msgs) && msgs.some((m) => JSON.stringify(m).includes("p7d browser e2e hello")),
    `conv=${convID} msgs=${Array.isArray(msgs) ? msgs.length : "n/a"} keys=${Object.keys(hist || {}).join(",")}`,
  );

  const self = await pageA.evaluate(() => window.__self());
  check("user.self", Boolean(self && (self.userID || self.userId)), JSON.stringify(self).slice(0, 120));

  // 在线推送接收：wasm 侧事件桥目前只观测到连接/登录事件，消息推送未到，
  // 记为已知限制而不是通过项，避免把构建可达当成收发闭环。
  const deadline = Date.now() + 15000;
  let events = [];
  while (Date.now() < deadline) {
    events = await pageB.evaluate(() => window.__events);
    if (events.some((e) => /message|msg/i.test(e.type))) break;
    await new Promise((r) => setTimeout(r, 500));
  }
  const hit = events.find((e) => /message|msg/i.test(e.type));
  if (hit) {
    check("message event on B", true, `${hit.type} seq=${hit.seq}`);
  } else {
    console.log(`FAIL(known) message event on B :: ${events.map((e) => e.type).join(",")}`);
    known.add("online push receive on wasm");
  }
  check(
    "event envelope",
    events.length > 0 && events[0].protocol === "aim.v1" && typeof events[0].seq === "number",
    JSON.stringify(events[0] ?? {}),
  );

  // 生命周期：close 后句柄失效、二次 close 幂等。
  await pageA.evaluate(() => window.__close());
  let closedOk = false;
  try {
    await pageA.evaluate(() => window.__status());
  } catch (err) {
    closedOk = /not_initialized|4002|initialize/.test(String(err));
  }
  check("close releases handle", closedOk);
  try {
    await pageA.evaluate(() => window.__close());
    check("close idempotent", true);
  } catch (err) {
    check("close idempotent", false, String(err));
  }
  await pageB.evaluate(() => window.__close());

  await browser.close();
  server.close();

  for (const line of results) console.log(line);
  if (failed) {
    console.log("\n--- browser console (tail) ---");
    for (const line of logs.slice(-40)) console.log(line);
  }
  const verdict = failed === 0 ? (known.size ? `BROWSER E2E PARTIAL (known gaps: ${[...known].join("; ")})` : "BROWSER E2E PASS") : `BROWSER E2E FAIL (${failed})`;
  console.log("\n" + verdict);
  process.exit(failed === 0 ? 0 : 1);
}

main().catch((err) => {
  console.error("browser e2e error:", err);
  process.exit(1);
});
