# iOS 构建修复报告：产物可直接被 App 使用

日期：2026-12-22
范围：`aim-core-sdk` 的 iOS 构建链路、SwiftPM 分发形态、文档
结论状态：`CI_PASS` — 真实构建已跑通（run 50977181025，commit `fe2edc4`）

## 1. 问题（根因）

原 `build.yml` 的 `ios` job 在 `macos-latest` 上执行：

```bash
MACOSX_DEPLOYMENT_TARGET=11.0 CGO_LDFLAGS="-mmacosx-version-min=11.0" \
  bash scripts/build-capi.sh build/ios     # -buildmode=c-shared，按宿主命名 libaim_sdk.dylib
```

`build-capi.sh` 用 `-buildmode=c-shared` 且没有 `-target`，clang 按宿主 macOS 链接，于是产出的是
**macOS 平台动态库**（实测 `LC_BUILD_VERSION.platform=1`、`minos=11.0`），随后被命名为
`aim-sdk-ios-dylib` 上传。

后果：

1. iOS App 链接时报 `building for iOS, but linking in dylib built for macOS`；
2. 这个 job 能通过 `swift test`，因为测试跑在 macOS 上 —— 缺陷被测试绿灯掩盖；
3. 每个接入方只能自己在 App 构建时重编 SDK，且不知道正确的 `-target` 写法，反复踩坑。

## 2. 改动

| 文件 | 改动 |
| --- | --- |
| `scripts/build-ios-staticlib.sh` | 新增：按切片显式 `-target …-ios16.0[-simulator]` + `-isysroot` + `-buildmode=c-archive`，产出 device(arm64) 与 simulator(arm64+x86_64) 静态库，并立即校验 |
| `scripts/build-ios-xcframework.sh` | 新增：`xcodebuild -create-xcframework` → 组装 SwiftPM 发布包（Package.swift + Sources + AIMCore.xcframework）→ build-info.json + SHA256SUMS → zip + zip sha256 |
| `scripts/ci/verify-apple-staticlib.py` | 新增：纯 Python 解析 fat/ar/Mach-O，判定平台(1/2/7)/架构/`minos`；既查 xcframework 也查裸 dylib；不合规退出码非 0 |
| `platforms/ios/Distribution/Package.swift` | 新增：发布包清单，用 `binaryTarget(AIMCore.xcframework)` 取代 `unsafeFlags(["-L", <绝对路径>, "-laim_sdk"])` |
| `platforms/ios/Distribution/README.md` | 新增：随包说明（集成、校验、最小示例、目录说明） |
| `platforms/ios/Sources/AIMSDK/AIMMediaEngine.swift` | 补 `public override init()`：跨模块无法构造引擎，RTC 实际接不通 |
| `platforms/ios/Package.swift` | 头注释明确"这是 macOS 开发/测试清单，不是 App 依赖"（链接方式保持原样，避免破坏 `swift test`） |
| `.github/workflows/build.yml` | 原 `ios` job 拆为 `macos-test`（宿主 dylib，仅供单测，artifact 改名 `aim-sdk-macos-dylib`）+ 新增 `ios-xcframework`（构建 + 切片校验 + dist 编译自检 + 上传 zip/xcframework） |
| `Makefile` | `make ios` 改为调用新的 xcframework 构建；旧 gomobile 流程保留为 `make ios-gomobile` |
| `.gitattributes` / `.gitignore` | 约束 `*.sh`/`*.py` 为 LF（避免 Windows checkout 后 CI 报 bad interpreter）；忽略 `dist/` |
| `docs/platform/AIM_IOS_SDK.md` | 重写"获取产物 / 集成 / 构建 / 版本升级 / 常见问题" |
| `docs/BUILD.md`、`docs/BINDINGS.md`、`docs/platform/AIM_SDK_RELEASE_GUIDE.md` | 同步新的构建命令与产物形态 |

## 3. 关键参数（正确写法）

```bash
# device
CGO_ENABLED=1 GOOS=ios GOARCH=arm64 CC="$(xcrun --sdk iphoneos -f clang)" \
CGO_CFLAGS="-target arm64-apple-ios16.0 -isysroot $(xcrun --sdk iphoneos --show-sdk-path)" \
CGO_LDFLAGS="-target arm64-apple-ios16.0 -isysroot $(xcrun --sdk iphoneos --show-sdk-path)" \
go build -tags aim_sdk -trimpath -buildmode=c-archive -o libaim_sdk.a ./capi

# simulator（arm64 与 x86_64 各编一次，再 lipo -create 合并）
-target arm64-apple-ios16.0-simulator   /   -target x86_64-apple-ios16.0-simulator
```

## 4. 验证状态（如实）

CI run `50977181025`（commit `fe2edc4`，`macos-latest`，8m33s）全部步骤成功：

| 步骤 | 结果 | 说明 |
| --- | --- | --- |
| build iOS xcframework + dist package | success | device/simulator 切片编译 + xcframework + dist 包 + zip |
| verify artifact platform / arch / minos | success | 校验脚本通过：切片是 iOS/iOS Simulator，架构齐全，minos ≥ 16 |
| compile-check the dist package for iOS simulator | success | **dist 包用 `xcodebuild -scheme AIMSDK` 真实编译通过**（binaryTarget + 门面 + LiveKit 全部链路打通） |
| build C ABI (host macOS) / swift test | success | 宿主 dylib 与 Swift 门面单测仍可跑 |
| upload iOS SDK artifact | success | `aim-sdk-ios-xcframework`（88 MB，含 dist zip + 校验和 + xcframework zip） |

artifact：`aim-sdk-ios-xcframework`（保留 30 天）与 `aim-sdk-macos-dylib`（14 天，仅测试用）。

过程中的两次失败与修正（记录以免重犯）：

1. `verify-apple-staticlib.py` 只按 `!<arch>` 头部名字解析成员，遇到 BSD ar 的 `#1/<len>`
   长文件名格式会把成员当"非 Mach-O"，导致 `macho_members=0` → 退出码 2。
   已改为同时支持 BSD/GNU 长名编码，并对成员数据做 magic 兜底扫描。
2. macOS runner 排队不稳：两个 macOS job 并行时排队 15 分钟会被取消。
   已把 `macos-test` 与 `ios-xcframework` 合并成单个 `ios` job，只占一个 macOS 并发名额。
3. Actions step 日志在未登录状态下不可见、大日志会被截断（`go build` 报错可达上千行）。
   现在 `go build` 输出写文件，失败只把末尾 60 行打到 stderr；CI 再把末尾 9 行转成
   `::error::` annotation（可用 API 读），完整末尾写入 job summary。

## 5. 下一步（App 侧）

1. 下载 artifact `aim-sdk-ios-xcframework`，解压后取 `aim-sdk-ios-<ver>/`；
2. 放进 App 仓库（例如把 `chat-ios/sdk/` 的手工 vendored 包换成这份正式发布包）；
3. 之后 App 构建只链接 `AIMCore.xcframework`，不再需要 Go / cgo，也不用重新编译 SDK。

未做（也未经授权）：打 tag、建 Release、发布 SwiftPM 仓库。
