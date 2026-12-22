# iOS 构建修复报告：产物可直接被 App 使用

日期：2026-12-22
范围：`aim-core-sdk` 的 iOS 构建链路、SwiftPM 分发形态、文档
结论状态：`SOURCE_COMPLETE` + `CI_PENDING`（本地无 Xcode/Go，真实构建必须在 macOS Runner 执行）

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

| 项 | 状态 | 说明 |
| --- | --- | --- |
| Python 校验脚本 | 已实测 | 对已知坏产物（macOS dylib）输出 `platforms={'macOS': 1}`、退出码 3；对合成 ar 归档解析正常；`--json` 输出干净 |
| workflow YAML | 已校验 | PyYAML 解析通过，8 个 job |
| 脚本内嵌 Python | 已实测 | modulemap 去 `link`、build-info 生成均在本地跑通 |
| bash 脚本 | 未执行 | 本机 Windows 无 bash（WSL 不可用），仅人工核对 |
| Go iOS 编译 | 未执行 | 本机无 Go/Xcode |
| XCFramework / dist 包 | 未产出 | 需 macOS Runner |
| SwiftPM 编译 dist 包 | 未执行 | CI 里作为 `continue-on-error` 自检步骤 |

因此：**不能声称产物已验证可用**，只能声称构建方式与校验门禁已就位。

## 5. 待执行（需授权）

1. 提交并 push 到 `liaozhimingandy/aim-sdk-core`，触发 `ios-xcframework` job；
2. 看 job 日志里的 `verify-apple-staticlib.py` 输出（应为 `platforms={'iOS': N}` / `{'iOS Simulator': N}`）；
3. 下载 `aim-sdk-ios-xcframework` artifact，把 `dist/aim-sdk-ios-<ver>/` 放进 App 仓库，替换当前
   `chat-ios/sdk/` 的手工 vendored 包，确认 App 构建不再编译 Go SDK。

未做（也未经授权）：push、打 tag、建 Release、发布 SwiftPM 仓库。
