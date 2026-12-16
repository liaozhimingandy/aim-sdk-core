# AIM SDK for iOS / macOS（Swift）

Go Core 以 C ABI 动态库形式进入 iOS，Swift 层提供 `AIMClient` 统一门面；媒体由官方 **LiveKit Swift SDK** 负责，Go Core 不采集/渲染音视频。

## 目录

```
platforms/ios/
├── Package.swift                     # SwiftPM：CAIM(systemLibrary) + AIMSDK + 测试
├── Sources/CAIM/                     # C ABI 头与 modulemap（链接 libaim_sdk）
├── Sources/AIMSDK/
│   ├── AIMProtocol.swift             # 方法表、错误码、事件信封
│   ├── AIMCore.swift                 # C ABI 桥：open/call/close/事件/媒体命令
│   ├── AIMClient.swift               # 统一门面：auth/im/rtc/group/user/media
│   ├── AIMModels.swift               # CallDTO/GroupCallDTO/Message 等
│   ├── AIMMediaEngine.swift          # LiveKit 适配 + AVAudioSession
│   └── AIMLifecycle.swift            # 前后台 + 通话结束音频会话清理
└── Tests/AIMSDKTests/                # 协议一致性单测（方法表/错误码）
```

## 集成方式

1. 构建 Go Core 动态库（需要 macOS + Go + Xcode Command Line Tools）：

```bash
cd aim-core-sdk
CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 \
  go build -tags aim_sdk -buildmode=c-shared -o build/ios/libaim_sdk.a ./capi
```

2. 在 App 工程中加入 Swift Package（本地路径或私有仓库）：

```swift
.package(path: "../aim-core-sdk/platforms/ios")
```

3. 链接 LiveKit：

```swift
.package(url: "https://github.com/livekit/client-sdk-swift.git", from: "2.0.0")
```

## 最小用法

```swift
import AIMSDK

let client = try await AIMClient(config: AIMConfig(
    apiURL: "https://api.example.com",
    wsURL: "wss://ws.example.com",
    platformID: 5,
    systemType: "iOS",
    dataDir: FileManager.default.urls(for: .documentDirectory, in: .userDomainMask)[0].path
))

let media = AIMMediaEngine()
client.setMediaEngine(media)
client.installLifecycle()

try await client.login(userID: "u1", token: token)

// IM
let msg = try await client.im.sendText(recvID: "u2", text: "hello")
let convs = try await client.im.conversations()

// 1:1 视频通话（LiveKit 负责媒体）
let call = try await client.rtc.startCall(calleeID: "u2", callType: 2)

// 群通话
let group = try await client.group.start(groupID: "g1", invite: ["u2", "u3"], callType: 2)

// 事件
let sub = client.on("rtc.") { event in
    print(event.type, event.key)
}
sub.cancel()
```

## 权限（Info.plist）

```xml
<key>NSCameraUsageDescription</key><string>视频通话需要摄像头</string>
<key>NSMicrophoneUsageDescription</key><string>语音通话需要麦克风</string>
<key>UIBackgroundModes</key><array><string>audio</string><string>voip</string></array>
```

## 生命周期

- `installLifecycle()` 监听前后台：进入后台自动关摄像头，回前台恢复；通话结束事件停用 `AVAudioSession`。
- `client.close()` 会先调 `client.close` 方法释放 Core，再停用音频会话并清理媒体。
- CallKit 尚未接入（见 STATUS.md）。

## 测试

- 协议一致性单测在 `Tests/AIMSDKTests`（方法表 41 项、错误码、错误解析）。
- 真机/模拟器验证需要 macOS + Xcode；当前仓库在 Windows 上无法执行（见 STATUS.md）。
