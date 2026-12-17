# AIM Web SDK（`@aim-im/sdk-web`）

版本：`26.12.1-beta` / 协议 `aim.v1`
技术栈：Go Core → WASM（`wasm/p7d`）+ TypeScript 封装 + `livekit-client` 媒体。

## 1. 安装

```bash
npm install @aim-im/sdk-web livekit-client
```

包内包含三份 wasm 运行所需产物（由 `scripts/build-wasm.mjs` 生成，构建时可选复制到你自己的静态资源目录）：

- `wasm/aim.wasm` — Go Core（`-trimpath -ldflags "-s -w"`，约 38.4 MB）
- `wasm/wasm_exec.js` — 必须与构建所用的 Go 版本一致（`go env GOROOT/lib/wasm/wasm_exec.js`）
- `wasm/aim-db-bridge.js` — sqlite 在浏览器侧的桥接，登录必需，缺失会导致登录返回 `10006`

推荐把这些文件放在同源静态路径（如 `/aim-sdk/`），并在初始化时显式传入。

## 2. 初始化

```ts
import { AIMClient, LiveKitMediaEngine } from "@aim-im/sdk-web";

const client = new AIMClient({
  apiUrl: "https://im.example.com",          // 业务 API
  wsUrl: "wss://im.example.com/ws",          // IM WebSocket（与 LiveKit 不同通道）
  platformID: 5,
  systemType: "web",
  deviceID: "",                               // 留空由 Core 生成并持久化
  operationID: "aim",
  wasm: {
    wasmURL: "/aim-sdk/aim.wasm",
    execURL: "/aim-sdk/wasm_exec.js",
    dbBridgeURL: "/aim-sdk/aim-db-bridge.js",
  },
  media: new LiveKitMediaEngine({}),          // 可选：不传则用内置默认实现
});

await client.initialize();                    // 加载 WASM + 打开 Client 句柄（幂等）
```

要点：

- `initialize()` 只做 WASM 加载与句柄创建，不登录；重复调用安全。
- 一个 WASM 实例内的 IM 内核是**全局单例**，同一页面不要创建两个 Client 去登录不同账号，多账号请用两个页面/两个 Worker。
- `engine: "none"` 可关闭 RTC 媒体适配（仅 IM 场景）。

## 3. 登录 / 登出 / Token

```ts
const res = await client.login({ userID: "u1", token: "user-token" });
// res = { userID, login, deviceID? }

await client.auth.setToken("new-token", Date.now() + 3600_000); // Token 刷新
await client.logout();
```

Token 必须由你的服务端签发（`/auth/get_user_token`），**浏览器里不允许出现任何 LiveKit API Secret 或租户管理密钥**。

## 4. IM

```ts
await client.im.sendText("u2", "hello");
const page = await client.im.history("si_u1_u2", 20);       // { messageList, isEnd }
const conversations = await client.im.conversations();      // 数组
const friends = await client.im.friends();
const groups = await client.im.groups();
```

`im.sendText` 返回 Core 解析后的消息对象（含 `clientMsgID`、`serverMsgID`、`seq`），不再二次 JSON 包裹。

## 5. RTC（一对一）

```ts
await client.rtc.startCall("u2", 2);          // callType: 1 音频 / 2 视频
await client.rtc.acceptCall(callID);
await client.rtc.endCall(callID, "hangup");
const active = await client.rtc.activeCall();  // 无通话返回 null
```

媒体控制：

```ts
await client.rtc.media.microphone(true);
await client.rtc.media.camera(true);
await client.rtc.media.speaker(true);
await client.rtc.media.switchCamera();
await client.rtc.media.videoQuality("high");
await client.rtc.media.devices();
await client.rtc.media.state();               // idle | connecting | connected | ...
```

## 6. 群通话

```ts
const call = await client.group.start(groupID, ["u2", "u3"], 2);
await client.group.join(call.callID);
await client.group.invite(call.callID, ["u4"]);
await client.group.leave(call.callID);
await client.group.end(call.callID);      // 仅群主
```

人数上限由服务端控制，第 10 人进入会拿到 `1810 group_call_full`。

## 7. 事件

```ts
const offNew = client.on("im.message.new", (env) => {
  console.log(env.type, env.seq, env.payload);
});
const offAny = client.onAny((env) => console.log("event", env.type));
offNew(); offAny();                            // 退订；close 后不再投递
```

事件封装：`{ protocol, handle, seq, category, type, key, at, payload }`。
常用类型：`im.message.new`、`im.message.offline`、`im.conn.*`、`rtc.call.*`、`rtc.group.call.*`、`rtc.media.*`、`rtc.token.expiring`、`sdk.*`。

## 8. 错误

```ts
import { AIMError, ErrorCode } from "@aim-im/sdk-web";
try { await client.im.sendText("u2", "hi"); }
catch (err) {
  if (err instanceof AIMError) console.log(err.code, err.kind, err.message, err.retryable);
}
```

错误码与 Go Core 同源（`spec/aim-protocol.json`）：`4001` 参数、`4002` 未初始化、`4003` 未登录、`4005` 未知方法、`4099` 内部、`1801~1813` RTC/群通话、`1820/1821` 媒体。

## 9. 权限与网络

- 浏览器需 HTTPS（`localhost` 除外）才能使用麦克风/摄像头；`getUserMedia` 权限由浏览器弹窗授予。
- 网络：需放通 API（HTTPS）、IM WS（WSS）、LiveKit 信令（WSS/7880）与 UDP（7881/7882）。
- 企业代理需允许 WebSocket Upgrade 与长连接；不要求开放 STUN/TURN 之外的入站端口。

## 10. 生命周期

```ts
const unbind = client.bindPageLifecycle();     // pagehide / beforeunload 自动 close
// 或自行控制：
window.addEventListener("pagehide", () => void client.close());
```

`close()` 幂等：退订事件、断开媒体、释放 WASM 句柄；重复调用不再报错。

## 11. Worker 适用性

WASM 在主线程回放事件、调用 LiveKit 需要 DOM/`RTCPeerConnection`，当前版本**不默认启用 Worker**。可行路径是把 Go Core 放进 Worker、由主线程转发事件与媒体命令；需要处理 `livekit-client` 在 Worker 内不可用的问题，因此只建议「Worker 跑 Core + 主线程跑媒体」的分裂方案，属于后续优化项，未在 P7-D 落地。

## 12. 构建与测试

```bash
cd packages/web
node scripts/build-wasm.mjs        # 需要 GO 指向 go 可执行文件
npx tsc -p tsconfig.json
node --test test/*.test.mjs
node scripts/check-protocol.mjs    # 41 methods identical
node scripts/browser-e2e.mjs       # 真实服务端 + Edge headless
```

## 13. 发布

```bash
npm pack                          # 生成 @aim-im/sdk-web-26.12.1-beta
```

发布前须知：包 `license` 字段目前为 `Apache-2.0`，但其内含的 Go Core 为 **AGPL-3.0**，二者不一致，见最终报告「许可证风险」，未擅自改动。

## P7-E 验证状态（2026-12-16）

- 构建：`npx tsc -p tsconfig.json` 通过；`node --test test/*.test.mjs` 7 pass / 0 fail。
- IM E2E：`node scripts/browser-e2e.mjs` → `BROWSER E2E PASS`。
- RTC E2E：`node scripts/rtc-e2e.mjs`（语音）与 `node scripts/rtc-e2e.mjs --video`（视频）均 `WEB RTC E2E PASS`，38 项检查，含 ICE candidate-pair succeeded、双向 Track 发布/订阅、RTP 计数、远端音频/视频播放。证据见 `reports/AIM_P7E_WEB_RTC_E2E_REPORT.md`。
- 限制：使用 Edge headless + Chromium 虚拟媒体设备，未做真实硬件采集（真机列仍为 BLOCKED）。
- 依赖：`livekit-client` 需由宿主提供（当前为 devDependency，发布清单需调整）。

