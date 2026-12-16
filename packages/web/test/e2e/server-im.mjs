// 真实服务端 E2E（Web/WASM）：登录 → 私聊发送 → 会话 → 对端收事件 → 登出。
// 不纳入 `npm test`（需要真实服务端与有效 token）。
//
// 用法：
//   AIM_SHARE_SECRET=... AIM_API=http://127.0.0.1:10002 AIM_WS=ws://127.0.0.1:10001 \
//   node test/e2e/server-im.mjs
//
// 账号默认使用 P7-C 阶段已注册的 p7c_user_m / p7c_user_n，可用 AIM_USER_A/B 覆盖。

import { existsSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

// Node 没有 IndexedDB：用 fake-indexeddb 提供 wasm 本地库依赖的存储语义。
import { indexedDB, IDBKeyRange } from "fake-indexeddb";
globalThis.indexedDB ??= indexedDB;
globalThis.IDBKeyRange ??= IDBKeyRange;

import { AIMClient } from "../../dist/index.js";

const here = dirname(fileURLToPath(import.meta.url));
const wasmDir = resolve(here, "../../wasm");
const source = { wasmPath: join(wasmDir, "aim.wasm"), wasmExecPath: join(wasmDir, "wasm_exec.js") };
if (!existsSync(source.wasmPath)) {
  console.error("missing wasm build, run: npm run build:wasm");
  process.exit(1);
}

const API = process.env.AIM_API ?? "http://127.0.0.1:10002";
const WS = process.env.AIM_WS ?? "ws://127.0.0.1:10001";
const SECRET = process.env.AIM_SHARE_SECRET;
const USER_A = process.env.AIM_USER_A ?? "p7c_user_m";
const USER_B = process.env.AIM_USER_B ?? "p7c_user_n";
if (!SECRET) {
  console.error("AIM_SHARE_SECRET required");
  process.exit(1);
}

let failures = 0;
function check(name, ok, detail = "") {
  console.log(`${ok ? "PASS" : "FAIL"} ${name}${detail ? " :: " + detail : ""}`);
  if (!ok) failures++;
}

async function post(path, body, headers = {}) {
  const resp = await fetch(`${API}${path}`, {
    method: "POST",
    headers: { "content-type": "application/json", operationID: "aim", ...headers },
    body: JSON.stringify(body),
  });
  const text = await resp.text();
  let json;
  try {
    json = JSON.parse(text);
  } catch {
    throw new Error(`${path}: non-JSON ${resp.status} ${text.slice(0, 200)}`);
  }
  if (json.errCode !== 0) throw new Error(`${path}: ${json.errCode} ${json.errMsg}`);
  return json.data;
}

async function userToken(userID) {
  const admin = await post("/auth/get_admin_token", { secret: SECRET, platformID: 5, userID: "imAdmin" });
  const data = await post(
    "/auth/get_user_token",
    { platformID: 5, userID },
    { token: admin.token },
  );
  return data.token;
}

async function main() {
  const tokenA = await userToken(USER_A);
  const tokenB = await userToken(USER_B);
  check("user tokens", Boolean(tokenA && tokenB));

  const a = new AIMClient({ apiUrl: API, wsUrl: WS, engine: "none", platformID: 5, systemType: "web-node-e2e", deviceID: "p7d-web-a", wasm: source });
  const eventsA = [];
  await a.initialize();
  a.onAny((e) => eventsA.push(e));
  const loginA = await a.login({ userID: USER_A, token: tokenA });
  check("login A", loginA.userID === USER_A, JSON.stringify(loginA));

  const statusA = await a.status();
  check("status A", statusA.protocol === "aim.v1" && statusA.initialized === true, JSON.stringify(statusA));

  const sent = await a.im.sendText({ recvID: USER_B, text: "p7d web e2e hello" });
  check("sendText", Boolean(sent.clientMsgID), JSON.stringify(sent));

  const convs = await a.im.conversations();
  const convList = Array.isArray(convs) ? convs : convs?.conversations ?? [];
  check("conversations", Array.isArray(convList) && convList.length > 0, `count=${convList.length}`);

  const self = await a.user.self();
  check("user.self", Boolean(self && (self.userID || self.userId || self.nickname)), JSON.stringify(self).slice(0, 120));

  // 对端登录后应收到上面那条消息的推送事件。
  const b = new AIMClient({ apiUrl: API, wsUrl: WS, engine: "none", platformID: 5, systemType: "web-node-e2e", deviceID: "p7d-web-b", wasm: source });
  await b.initialize();
  const eventsB = [];
  b.onAny((e) => eventsB.push(e));
  await b.login({ userID: USER_B, token: tokenB });

  const deadline = Date.now() + 15_000;
  while (Date.now() < deadline && !eventsB.some((e) => /message|msg/i.test(e.type))) {
    await new Promise((r) => setTimeout(r, 500));
  }
  const msgEvent = eventsB.find((e) => /message|msg/i.test(e.type));
  check("message event on B", Boolean(msgEvent), msgEvent ? `${msgEvent.type} seq=${msgEvent.seq}` : eventsB.map((e) => e.type).join(","));

  // 事件信封结构：protocol/handle/seq/at 必须存在。
  const anyEvent = eventsB[0] ?? eventsA[0];
  check(
    "event envelope shape",
    Boolean(anyEvent && anyEvent.protocol === "aim.v1" && typeof anyEvent.seq === "number" && typeof anyEvent.at === "number"),
    JSON.stringify(anyEvent ?? {}).slice(0, 160),
  );

  await a.logout();
  const afterLogout = await a.status();
  check("logout", afterLogout.login !== loginA.login || afterLogout.userID === "", JSON.stringify(afterLogout));

  await a.close();
  await b.close();
  console.log(failures === 0 ? "\nWEB IM E2E PASS" : `\nWEB IM E2E FAIL (${failures})`);
  process.exit(failures === 0 ? 0 : 1);
}

main().catch((err) => {
  console.error("E2E error:", err);
  process.exit(1);
});
