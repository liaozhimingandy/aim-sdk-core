# AIM iOS SDK（`@@VERSION@@`）

Go Core → C ABI（`aim_unified_*`）→ Swift 门面 `AIMSDK`；音视频由 LiveKit Swift SDK 承担。

- 版本：`@@VERSION@@`（源码基于 `@@COMMIT_SHORT@@`）
- Core 二进制：`AIMCore.xcframework`（**静态库**，含 `ios-arm64` 与 `ios-arm64_x86_64-simulator` 切片）
- 最低系统：iOS @@IOS_MIN@@
- 依赖：LiveKit Swift `2.9.0`（SwiftPM 会自动拉取）

## 1. 加入工程

### A. 本地 / 内置引用（推荐，链路最短）

把本目录整体拷进 App 仓库（例如 `sdk/aim-sdk-ios`），然后在 `project.yml` / Xcode 里加本地包：

```
packages:
  AIMSDK:
    path: sdk/aim-sdk-ios
```

### B. 远程二进制引用

`aim-sdk-ios-@@VERSION@@.zip` 可作为 SwiftPM `binaryTarget` 的来源。在一个壳包里这样写：

```swift
.binaryTarget(
    name: "AIMCore",
    url: "https://<你的分发地址>/aim-sdk-ios-@@VERSION@@.zip",
    checksum: "<zip 的 sha256>"
)
```

`checksum` 必须与 zip 的 SHA256 一致（本包内 `SHA256SUMS` 给出的是文件级校验和，
zip 级校验和见同目录的 `.zip.sha256`）。

## 2. 校验产物（可选，但建议加进 CI）

```bash
python3 verify-artifact.py AIMCore.xcframework --min-ios @@IOS_MIN@@
```

它会直接读 Mach-O 头，确认切片是 **iOS / iOS Simulator**、架构齐全、最低版本达标。
如果输出 `platforms={'macOS': ...}`，说明拿到的是 macOS 库（宿主上直接 `go build` 的典型事故），
在 Xcode 里的表现是 `building for iOS, but linking in dylib built for macOS`。

## 3. 最小可用代码

```swift
import AIMSDK

let config = AIMConfig(
    apiURL: "https://im.example.com",
    wsURL: "wss://im.example.com/ws",
    systemType: "iOS",
    deviceID: myStableDeviceID,
    logToStdout: false,
    engine: "remote"        // 纯 IM 传 "none"
)
let client = try await AIMClient(config: config)

let engine = AIMMediaEngine()               // RTC 才需要
client.setMediaEngine(engine)

let session = try await client.login(userID: "u1", token: "server-issued-token")

for await event in client.events() {
    // event.type / event.payload
}

let message = try await client.im.sendText(recvID: "u2", text: "hello")
```

完整 API、事件、错误码、权限与生命周期见仓库 `docs/platform/AIM_IOS_SDK.md`。

## 4. 目录内容

| 路径 | 说明 |
| --- | --- |
| `Package.swift` | SwiftPM 清单（`binaryTarget` 引用 `AIMCore.xcframework`） |
| `AIMCore.xcframework/` | Go Core 静态库（device + simulator），含 `aim_unified.h` |
| `Sources/CAIM/` | C 头模块（`module.modulemap` + `aim_unified.h`） |
| `Sources/AIMSDK/` | Swift 门面源码（随包编译，不重新编译 Go Core） |
| `build-info.json` | 版本、commit、Go 版本、切片、最低系统 |
| `SHA256SUMS` | 包内文件校验和 |
| `verify-artifact.py` | 产物平台/架构校验脚本 |
