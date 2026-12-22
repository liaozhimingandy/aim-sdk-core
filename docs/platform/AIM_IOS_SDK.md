# AIM iOS SDK（Swift）

版本：`26.12.1-beta` / 协议 `aim.v1`
结构：Go Core → C ABI（`aim_unified_*`）→ Swift 门面 `AIMSDK`；媒体由 LiveKit Swift SDK 承担。

**产物形态**：`AIMCore.xcframework`（**静态库**，切片 `ios-arm64` + `ios-arm64_x86_64-simulator`），
由 `scripts/build-ios-xcframework.sh` 在 macOS 上一次构建好。App 侧只链接这份预编译产物，
**不会、也不需要**在 App 构建时重新编译 Go SDK（无需 Go / cgo 工具链）。

> 验证状态：已由 CI（GitHub Actions `macos-latest`）真实构建并校验通过 ——
> run `50977181025`（commit `fe2edc4`）：切片平台/架构/`minos` 校验通过，
> 并且 dist 发布包用 `xcodebuild -scheme AIMSDK -destination 'generic/platform=iOS Simulator'`
> 真实编译通过。产物见 artifact `aim-sdk-ios-xcframework`。

## 1. 获取产物

三选一：

| 方式 | 怎么拿 | 适用 |
| --- | --- | --- |
| CI artifact | Actions 里 `build.yml` 的 `ios-xcframework` job → `aim-sdk-ios-xcframework`（含 zip 与 sha256，保留 30 天） | 联调、内部试用 |
| 本地构建 | macOS 上 `make ios`（= `bash scripts/build-ios-xcframework.sh`） | 需要改 Go Core / 打正式包 |
| 正式分发 | 把 `dist/aim-sdk-ios-<version>.zip` 挂到 GitHub Release，App 侧用 `binaryTarget(url:checksum:)` 引用 | 长期版本固定 |

产物内含：

```
aim-sdk-ios-<version>/
├── Package.swift              # binaryTarget 引用 AIMCore.xcframework
├── AIMCore.xcframework/       # Go Core 静态库（device + simulator，含 aim_unified.h）
├── Sources/CAIM/              # C 头模块（module.modulemap + aim_unified.h）
├── Sources/AIMSDK/            # Swift 门面源码（随 App 编译，很薄）
├── build-info.json            # 版本 / commit / Go 版本 / 切片 / minos
├── SHA256SUMS                 # 文件级校验和
├── verify-artifact.py         # 校验切片平台与架构
└── README.md                  # 该版本的使用说明
```

### 集成方式 A：内置到 App 仓库（推荐）

把整个 `aim-sdk-ios-<version>/` 拷进 App 仓库（例如 `sdk/aim-sdk-ios/`），然后：

```swift
// App 工程的 Package.swift / Xcode「Add Local Package」
.package(path: "sdk/aim-sdk-ios")
```

```yaml
# 或用 XcodeGen（project.yml）
packages:
  AIMSDK:
    path: sdk/aim-sdk-ios
```

好处：不依赖网络、版本随 App 仓库一起评审；升级 SDK = 换一个目录（见第 12 节）。

### 集成方式 B：远程二进制

在一个壳包仓库里声明二进制目标，App 只依赖这个壳包：

```swift
// 壳包 Package.swift
let package = Package(
    name: "AIMSDKBinary",
    platforms: [.iOS(.v16)],
    products: [.library(name: "AIMCore", targets: ["AIMCore"])],
    targets: [
        .binaryTarget(
            name: "AIMCore",
            url: "https://github.com/<org>/<repo>/releases/download/<tag>/aim-sdk-ios-<version>.zip",
            checksum: "<zip 的 sha256>"
        ),
    ]
)
```

`checksum` 取 `aim-sdk-ios-<version>.zip.sha256` 的前半段。SwiftPM 会校验失败即拒绝解析，
这正好防止"发布包被替换"。

> 注意：SwiftPM 的 `url` 指到的是**包**（git 仓库），`binaryTarget(url:)` 才接受 zip。
> 直接拿 zip 当 `.package(url:)` 会报错。

## 2. 初始化

```swift
import AIMSDK

let config = AIMConfig(
    apiURL: "https://im.example.com",
    wsURL: "wss://im.example.com/ws",
    systemType: "iOS",
    deviceID: stableDeviceID,   // 首次安装生成，之后不变（Keychain 持久化）
    logToStdout: false,
    engine: "remote"            // "none" = 纯 IM，不建媒体连接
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

Token 必须由服务端签发，App 内不得内置 LiveKit Secret。Token 存 Keychain，不要进 `UserDefaults`。

## 4. IM

```swift
let msg = try await client.im.sendText(recvID: "u2", text: "hello")
let page = try await client.im.history(conversationID: "si_u1_u2", count: 20)
let convs = try await client.im.conversations()
let groups = try await client.im.groups()
let selfInfo = try await client.user.self()
```

返回类型：`AIMMessage`、`AIMMessagePage`（`messageList/isEnd`）、`[AIMConversation]`、`AIMIdentity`。

`sendText` 的返回可能只带消息 id（服务端 ack 形态），需要完整消息体时用本地草稿补全，或按 id 拉历史。

## 5. RTC 一对一

需要先把媒体引擎交给 SDK（否则 Core 下发的媒体命令无人执行）：

```swift
let engine = AIMMediaEngine()
client.setMediaEngine(engine)
```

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

媒体连接由 `AIMMediaEngine`（内部用 LiveKit Swift）执行；Core 通过引擎回调下发
`connect/disconnect/publish*/set*Enabled/...`，Swift 执行后 `aim_unified_engine_reply` 回灌结果。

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
- CallKit：**未接入**。方案：`CXProvider` 上报来电 → 用户接听后调用 `rtc.acceptCall`；
  挂断走 `CXEndCallAction` → `rtc.endCall`。需在真机与 PushKit 环境下单独验证。

## 11. 构建产物（SDK 维护者）

### 11.1 命令

```bash
# 需要 macOS + Xcode（含 iPhoneOS SDK）
make ios                              # 等价于下面这行
bash scripts/build-ios-xcframework.sh # 版本号缺省为 sha-<commit>
bash scripts/build-ios-xcframework.sh 26.12.1-beta
```

输出：`build/AIMCore.xcframework`、`dist/aim-sdk-ios-<version>/`、`dist/aim-sdk-ios-<version>.zip`。

分步：

| 脚本 | 作用 |
| --- | --- |
| `scripts/build-ios-staticlib.sh` | 用 `-buildmode=c-archive` 交叉编译 device(arm64) 与 simulator(arm64+x86_64) 静态库 |
| `scripts/build-ios-xcframework.sh` | 组装 XCFramework + SwiftPM 发布包 + zip + 校验和 |
| `scripts/ci/verify-apple-staticlib.py` | 读 Mach-O 头校验平台/架构/最低版本（CI 与本地都用它） |

### 11.2 为什么必须显式 `-target`（历史事故）

Go 用 cgo 交叉编译时，**只设 `-isysroot` / `-arch` 是不够的**：clang 仍可能按宿主 macOS 目标链接，
产出一个 `LC_BUILD_VERSION.platform=1`（macOS）的库。这种文件：

- 文件名 `libaim_sdk.dylib`、`build-info.json` 里写着 `"platform": "ios"`，肉眼完全看不出问题；
- 在 Xcode 里链接会报 `building for iOS, but linking in dylib built for macOS`；
- 在 macOS 上 `swift test` 却能跑通 —— 所以单靠测试无法暴露。

现在脚本按切片固定传：

```bash
CGO_ENABLED=1 GOOS=ios GOARCH=arm64 \
CGO_CFLAGS="-target arm64-apple-ios16.0 -isysroot $DEVICE_SDK" \
CGO_LDFLAGS="-target arm64-apple-ios16.0 -isysroot $DEVICE_SDK" \
go build -tags aim_sdk -trimpath -buildmode=c-archive -o libaim_sdk.a ./capi
```

模拟器切片用 `-target arm64-apple-ios16.0-simulator` / `x86_64-apple-ios16.0-simulator`，
两个架构各自编完再 `lipo -create` 合并。构建完立即跑
`verify-apple-staticlib.py`，平台不符直接失败，不产出"看起来能用"的包。

### 11.3 校验自己手里的产物

```bash
python3 scripts/ci/verify-apple-staticlib.py build/AIMCore.xcframework --min-ios 16.0
python3 scripts/ci/verify-apple-staticlib.py some/libaim_sdk.dylib --expect-platform ios
```

期望输出（device 切片）：

```
  slice=thin   macho_members=...  platforms={'iOS': N} archs={'arm64': N} minos={'16.0.0': N}
RESULT: ok
```

如果 `platforms={'macOS': ...}`，这个产物就不能给 iOS 用，必须重编。

### 11.4 CI

`.github/workflows/build.yml`：

| job | 产出 | 用途 |
| --- | --- | --- |
| `ios` | `aim-sdk-ios-xcframework`（zip + sha256 + xcframework）；同 job 内还产出 `aim-sdk-macos-dylib` 并跑 `swift test` | **iOS App 用它**；macOS dylib 只用于 Swift 门面单测，不能当 iOS 产物发布 |

两个产物合并到同一个 `ios` job 是刻意的：macOS 宿主 dylib 不能再被当成 iOS 产物发布（旧版 `ios` job 的缺陷），
而 macOS runner 并发名额紧张，拆成两个 job 会互相挤占、排队超时被取消（2026-12-22 实测）。

### 11.5 产物体积与 GitHub 上限

`libaim_sdk.a` 未剥离符号时，模拟器 fat 切片约 **101 MiB**，超过 GitHub 单文件 100 MiB 上限，
App 仓库无法把发布包入库（只能退回"每次构建重编 Go Core"）。

因此 `scripts/build-ios-staticlib.sh` 默认给 `go build` 加 `-ldflags=-s -w`（2026-12-22 起）：

- Go 的 pclntab 保留，panic 栈照常解析函数名/行号；
- 需要完整调试符号（例如 `dlv`/`lldb` 深入 Go 运行时）时用 `GO_LDFLAGS= ./scripts/build-ios-staticlib.sh`；
- 构建脚本会打印各切片与 zip 体积，CI 日志里可直接核对是否仍在限制内。

## 12. 版本与升级

- SDK 版本 = Go Core 版本（`AIM_VERSION` / tag）。Core 改了协议就必须重新出 iOS 产物。
- 版本号写在 `build-info.json` 与 `dist/aim-sdk-ios-<version>/README.md`；发布包与 commit 一一对应
  （`git_commit` 字段），可反查。
- 升级流程（内置方式）：
  1. 取新版本 zip → 解压到 `sdk/aim-sdk-ios-<newversion>/`；
  2. 改 App 工程的包路径（`path: sdk/aim-sdk-ios-<newversion>`）；
  3. 跑一次编译 + 单测，通过后删旧目录，提交。
- 升级流程（二进制方式）：替换 `binaryTarget` 的 `url` + `checksum` 两个字段即可，其余不动。
- 不要手工编辑 `AIMCore.xcframework` 里的内容，也不要把它从 `dist` 目录拎出来单独放进 Xcode 的
  "Embed Frameworks" —— 它是静态库，只需链接，不需要 embed（也不需要签名）。
- `platforms/ios/Package.swift` 是开发/测试清单（用 `unsafeFlags` 链 macOS dylib），
  **不要**把它当作 App 依赖。

## 13. 常见问题

| 现象 | 原因 | 处理 |
| --- | --- | --- |
| `building for iOS, but linking in dylib built for macOS` | 用了 macOS 宿主产物 | 换 `ios-xcframework` job 的产物，或本地 `make ios` |
| `Undefined symbols: _aim_unified_open` 等 | `AIMCore` 没被链接（漏了 binaryTarget） | 检查 `Package.swift` 的 `dependencies` 是否含 `AIMCore` |
| `no such module 'CAIM'` | `Sources/CAIM` 缺失或 `module.modulemap` 未被识别 | 用 dist 目录里的 `Sources/CAIM` 原样拷贝 |
| `AIMMediaEngine` 无法实例化 | 老版本 SDK 缺 `public override init()` | 升级到含该修复的版本 |
| 模拟器上跑不起来 | 缺 arm64-simulator / x86_64-simulator 切片 | 用 `verify-apple-staticlib.py` 检查切片 |
| `The package product 'AIMSDK' requires minimum platform version 16.0` | App deployment target 过低 | 把 App 的 iOS 最低版本提到 16.0 |

## 14. 已知风险（未验证项）

1. LiveKit Swift 2.x 的 `RoomDelegate` 方法签名未在本机核对；代码按 2.9.0 公开 API 编写。
2. C 回调跨线程：`CallBox` 使用 `CheckedContinuation`，需保证每个回调只 resume 一次。
3. 静态库 + `-all_load` 相关配置未在真机上验证；若出现符号被优化掉，检查 `OTHER_LDFLAGS`
   是否需要 `-force_load $(BUILT_PRODUCTS_DIR)/.../AIMCore.a`。
4. 未做 App Store 上传验证（需要签名与审核环境）。

## 15. P7-E 验证状态（2026-12-16，历史记录）

- 当时在 Windows 上，无 `swift` / `xcodebuild` / `xcrun`，`swift build` 与 `swift test` 未执行。
- 状态：构建 `BLOCKED`、单测 `BLOCKED`、真机 `BLOCKED`；源码为 `SOURCE_COMPLETE`。

> 2026-12-22 更新：构建方式已改为 iOS 原生 c-archive + XCFramework，并带切片校验；
> CI 在 `macos-latest` 上执行构建与 `swift test`。真实构建结果以 CI 运行记录为准。
