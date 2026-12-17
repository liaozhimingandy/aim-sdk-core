# AIM iOS SDK（Swift）

版本：`26.12.1-beta` / 协议 `aim.v1`
结构：Go Core → C ABI（`aim_unified_*`）→ Swift 门面 `AIMSDK`；媒体由 LiveKit Swift SDK 承担。

> 交付边界：本机为 Windows，**没有 Xcode/swift 工具链**，以下代码未经 `swift build` 编译、未经真机验证。文中命令需在 macOS 上执行。

## 1. 安装

Swift Package（本地/私有仓库均可）：

```swift
// Package.swift
dependencies: [
  .package(path: "../aim-core-sdk/platforms/ios"),
  .package(url: "https://github.com/livekit/client-sdk-swift.git", from: "2.0.0"),
]
```

需要随包分发三样东西：

1. `libaim.dylib` / 静态库（由 Go 在 macOS 上 `-buildmode=c-shared` 或 `c-archive` 产出）；
2. 头文件 `aim_unified.h`（仓库内 `platforms/ios/Sources/CAIM/include/` 已附副本）；
3. `module.modulemap`（已附，模块名 `CAIM`）。

`Package.swift` 里 `CAIM` 是 `systemLibrary`，链接参数由宿主 App 的 `OTHER_LDFLAGS` 或 xcframework 提供。

## 2. 初始化

```swift
import AIMSDK

let config = AIMConfig(
    apiURL: "https://im.example.com",
    wsURL: "wss://im.example.com/ws",
    systemType: "iOS",
    logToStdout: false,
    engine: "remote"          // "none" = 纯 IM
)
let client = try await AIMClient(config: config)
```

`AIMClient.init` 会打开 Core 句柄并订阅事件；句柄在 `client.core.handle`。

## 3. 登录 / Token

```swift
let login = try await client.login(userID: "u1", token: "user-token")
try await client.auth.setToken("new-token", expiresAt: 0)
try await client.logout()
let status = try await client.status()
```

Token 必须由服务端签发；App 内不得内置 LiveKit Secret。

## 4. IM

```swift
let msg = try await client.im.sendText(recvID: "u2", text: "hello")
let page = try await client.im.history(conversationID: "si_u1_u2", count: 20)
let convs = try await client.im.conversations()
let groups = try await client.im.groups()
let selfInfo = try await client.user.self()
```

返回类型：`AIMMessage`、`AIMMessagePage`（`messageList/isEnd`）、`[AIMConversation]`、`AIMIdentity`。

## 5. RTC 一对一

```swift
let call = try await client.rtc.startCall(calleeID: "u2", callType: 2)
try await client.rtc.acceptCall(call.callID)
try await client.rtc.endCall(call.callID, reason: "hangup")

try await client.media.microphone(enabled: true)
try await client.media.camera(enabled: true)
try await client.media.speaker(enabled: true)
try await client.media.switchCamera()
try await client.media.videoQuality("high")
let devices = try await client.media.devices()
```

媒体连接由 `AIMMediaEngine`（内部用 LiveKit Swift）执行；Core 通过引擎回调下发 `connect/disconnect/publish*/set*Enabled/...`，Swift 执行后 `aim_unified_engine_reply` 回灌结果。

## 6. 群通话

```swift
let gcall = try await client.group.start(groupID: "g1", invite: ["u2", "u3"], callType: 2)
try await client.group.join(gcall.callID)
try await client.group.invite(gcall.callID, users: ["u4"])
try await client.group.leave(gcall.callID)
try await client.group.end(gcall.callID)
```

## 7. 事件

```swift
for await event in client.events() {          // AsyncStream<AIMEvent>
    print(event.type, event.seq)
}

let sub = client.on("im.message.new") { event in
    print(event.payload ?? [:])
}
sub.cancel()                                  // 明确取消
```

`AIMEvent`：`protocolVersion/handle/seq/category/type/key/at/payload`。

## 8. 错误

`AIMError` 带 `code/kind/message/retryable`，与 Go 同源：

```swift
do { try await client.im.sendText(recvID: "u2", text: "hi") }
catch let error as AIMError { print(error.code, error.kind) }
```

## 9. 权限

`Info.plist` 必填：

```xml
<key>NSMicrophoneUsageDescription</key><string>AIM 通话需要麦克风</string>
<key>NSCameraUsageDescription</key><string>AIM 视频通话需要摄像头</string>
```

音视频通话还需要在 `AVAudioSession` 中声明 `playAndRecord`；`AIMLifecycle` 负责前后台与音频会话：

```swift
client.installLifecycle()   // 注册通知：进入后台关摄像头，回前台恢复
```

## 10. 生命周期

- 进入后台：关闭本地摄像头采集，保持音频会话可用（VoIP 场景）。
- 通话结束/挂断：`AIMLifecycle` 调用 `AVAudioSession.setActive(false)`，避免残留占用。
- `client.close()` 幂等；关闭时退订事件、断开 LiveKit、释放句柄。
- CallKit：**未接入**。方案：`CXProvider` 上报来电 → 用户接听后调用 `rtc.acceptCall`；挂断走 `CXEndCallAction` → `rtc.endCall`。需在真机与 PushKit 环境下单独验证，P7-D 未落地。

## 11. 构建

```bash
# 在 macOS 上
cd platforms/ios
swift build                     # 需要先把 libaim 放到链接路径
swift test                      # AIMProtocolTests：41 方法/错误码
```

XCFramework：

```bash
xcodebuild -create-xcframework \
  -library build/libaim.a -headers Sources/CAIM/include \
  -output AIMCore.xcframework
```

## 12. 发布

- 分发形式：Swift Package（源码）+ `AIMCore.xcframework`（二进制）。
- 版本必须与 Core 对齐：`26.12.1-beta` ↔ `aim.v1`。
- 未发布到公共仓库；`Package.swift` 未打 tag。

## 13. 已知风险（未验证项）

1. LiveKit Swift 2.x 的 `RoomDelegate` 方法签名未在本机核对；`room.name` 已在 2.x 移除，代码按 2.x 编写但未编译。
2. C 回调跨线程：`CallBox` 使用 `CheckedContinuation`，需保证每个回调只 resume 一次；未经运行验证。
3. 静态库符号导出与 `-all_load` 配置未实测。

## P7-E 验证状态（2026-12-16）

- 本阶段未构建：当前环境为 Windows，无 `swift` / `xcodebuild` / `xcrun`，`swift build` 与 `swift test` 均未执行，未产出 XCFramework。
- 状态：构建 `BLOCKED`、单测 `BLOCKED`、真机 `BLOCKED`；源码为 `SOURCE_COMPLETE`。
- 可复现命令（macOS）：

```bash
swift build --package-path platforms/ios
swift test  --package-path platforms/ios
```

- 详见 `reports/AIM_P7E_CROSS_PLATFORM_TEST_REPORT.md`。

