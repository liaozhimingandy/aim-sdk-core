# AIM React Native SDK（TypeScript）

版本：`26.12.1-beta` / 协议 `aim.v1`
结构：JS/TS API → `NativeModules.AimSdk`（Kotlin / Swift 原生模块）→ Go Core C ABI；媒体由 `@livekit/react-native`（`livekit-client` Room）承担。

> 交付边界：本机无 Gradle/Xcode，TS 包**未执行 `tsc`**、原生模块未编译、未在模拟器或真机运行。

## 1. 安装

```bash
npm install @aim-im/sdk-react-native @livekit/react-native livekit-client
npm install react-native   # peer
```

iOS 额外：

```bash
cd ios && pod install
```

原生依赖（自动链接不覆盖的部分）：

- Android：宿主 `settings.gradle.kts` 引入 `:aim-sdk`（`platforms/android/aim-sdk`），或在 `packages/react-native/android/libs/` 放入 `aim-sdk-release.aar`；`libaim.so` 按 ABI 放进 `jniLibs`。
- iOS：宿主需同时链接 `AIMSDK`（Swift Package）与 Go 静态库 `libaim.a`；`AimSdk.podspec` 只编译桥接文件。

## 2. 初始化

```ts
import { AIMClient } from "@aim-im/sdk-react-native";
import { registerGlobals } from "@livekit/react-native";

registerGlobals();   // App 启动时调用一次，注册 WebRTC 全局对象

const client = await AIMClient.create({
  apiUrl: "https://im.example.com",
  wsUrl: "wss://im.example.com/ws",
  systemType: "ReactNative",
  engine: "remote",
});
```

## 3. 登录 / Token

```ts
const identity = await client.login("u1", "user-token");
await client.setToken("new-token", Date.now() + 3600_000);
await client.logout();
const status = await client.status();
```

## 4. IM

```ts
const msg = await client.im.sendText("u2", "hello");     // { clientMsgID, serverMsgID, seq, text }
const history = await client.im.history("si_u1_u2", 20);
const convs = await client.im.conversations();
const groups = await client.im.groups();
const me = await client.user.self();
```

## 5. RTC 一对一

```ts
const call = await client.rtc.startCall("u2", 2);
await client.rtc.acceptCall(call.callID);
await client.rtc.endCall(call.callID, "hangup");

await client.media.microphone(true);
await client.media.camera(true);
await client.media.switchCamera();
```

媒体适配：

```ts
import { AIMLiveKitMedia } from "@aim-im/sdk-react-native";

const media = new AIMLiveKitMedia(client);
media.start();          // 接管 Core 下发的 connect/publish/set*Enabled/subscribeTrack
// ...
media.stop();           // 与 client.close() 一起清理
```

`AIMLiveKitMedia` 只用 `livekit-client` 的 `Room`，避免与 `@livekit/react-native` 重复初始化原生 WebRTC。

## 6. 群通话

```ts
const gcall = await client.group.start("g1", ["u2", "u3"], 2);
await client.group.join(gcall.callID);
await client.group.invite(gcall.callID, ["u4"]);
await client.group.leave(gcall.callID);
await client.group.end(gcall.callID);    // 群主
```

## 7. 事件

```ts
const off = client.on("im.message.new", (event) => {
  console.log(event.type, event.seq, event.payload);
});
off();

const offAll = client.onAny((event) => console.log(event.type));
```

原生层事件：`AIMEvent`（事件封装 JSON 字符串）、`AIMEngineCommand`（媒体命令）。两者都在 JS 侧按 `handle` 过滤，避免多 Client 串台。

## 8. 错误

```ts
import { AIMError } from "@aim-im/sdk-react-native";
try { await client.im.sendText("u2", "hi"); }
catch (err) {
  if (err instanceof AIMError) console.log(err.code, err.kind, err.message, err.retryable);
}
```

原生 Promise 拒绝时带 `code/kind/message/retryable`；JS 统一转成 `AIMError`。

## 9. 权限

- Android：`AndroidManifest.xml` 声明 `RECORD_AUDIO`、`CAMERA`、`INTERNET`、`MODIFY_AUDIO_SETTINGS`，运行时用 `PermissionsAndroid` 请求。
- iOS：`Info.plist` 的 `NSMicrophoneUsageDescription`、`NSCameraUsageDescription`。

## 10. 生命周期

```ts
import { AppState } from "react-native";

const sub = AppState.addEventListener("change", (state) => {
  if (state === "background") { void client.media.camera(false); }
  if (state === "active") { /* 按原状态恢复 */ }
});
```

- 组件卸载：`media.stop()` + `await client.close()`；`close` 幂等。
- 应用退出：`client.close()` 释放 Core 句柄、断开 LiveKit、停止原生回调。
- JS 与原生事件顺序：原生层在同一个 `call` 的 Promise resolve 前不保证事件先后，业务侧应以事件 `seq` 为准排序。

## 11. 构建

```bash
cd packages/react-native
npm run typecheck
npm run build          # tsc → dist
```

原生：`cd android && ./gradlew :aim-sdk:assembleRelease`（需 Gradle/NDK）；iOS 在 Xcode 中编译宿主工程。

## 12. 发布

- npm 包：`@aim-im/sdk-react-native`，`dist/` + `android/` + `ios/` + podspec。
- 版本与 Core 对齐：`26.12.1-beta` ↔ `aim.v1`。
- 未发布到公共仓库。

## 13. 已知风险（未验证项）

1. `AimSdk.swift` 引用 `AIMSDK` 与 `CAIM`，podspec 未声明这两个依赖，需宿主工程提供；`engineEvent` 直接调用 `aim_unified_engine_event` 依赖 C 头文件可见性。
2. `AimSdkModule.kt` 依赖 `im.aim.sdk` 的 `AimNative`（已改为 public），但未编译核对方法签名。
3. `AIMLiveKitMedia` 使用 `livekit-client` 的 `Room`，在 RN 环境需要 `registerGlobals` 先行；未在设备上验证轨道订阅。

## P7-E 验证状态（2026-12-16）

- 类型检查：`npx tsc -p tsconfig.json --noEmit` 通过（TSC=0）。本阶段修复了协议类型导出、`switchCamera` 调用、事件回调签名与 `moduleResolution` 四处编译缺陷。
- 原生构建：`BLOCKED`（无 Gradle/NDK/Xcode）；`npm test` 无测试用例，未伪造。
- 真机：`BLOCKED`。
- 详见 `reports/AIM_P7E_CROSS_PLATFORM_TEST_REPORT.md`。

