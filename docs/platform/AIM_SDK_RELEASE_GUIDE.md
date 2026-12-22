# AIM SDK 发布指南（P7-E）

状态：**发布能力已建立，正式发布未执行**。许可证决策未完成前禁止发布正式包（见 `reports/AIM_LICENSE_DECISION_REQUIRED.md`）。

## 1. 统一版本映射

| 平台 | 包 | 版本 | 产物 | 对应 Core |
|------|----|------|------|-----------|
| Core (Go) | `aim/aim-sdk-core` | git tag `v26.12.1-beta` | Go module | 自身 |
| Web | `@aim-im/sdk-web` | `26.12.1-beta` | `.tgz`（`dist/` + `wasm/`） | `aim-core v26.12.1-beta` |
| iOS | `AIMSDK` Swift Package | `26.12.1-beta` | 源码包 + `AIMCore.xcframework` | 同上 |
| Android | `im.aim:aim-sdk` | `26.12.1-beta` | `.aar` | 同上 |
| Flutter | `aim_sdk_flutter` | `26.12.1-beta` | pub 包 | 同上 |
| RN | `@aim-im/sdk-react-native` | `26.12.1-beta` | npm 包（`dist/` + `android/` + `ios/`） | 同上 |

规则：
- 协议版本 `aim.v1` 只在破坏性变更时升级；41 方法 / 22 错误码 / 31 事件为当前基线。
- 每个平台包必须能追溯到唯一 Core 版本：包内 `aimBuild.coreVersion` 字段 + 发布清单。
- `spec/aim-protocol.json` 随 Core 冻结；任何协议变更必须同时更新 spec 与各平台常量并跑门禁。

## 2. 构建矩阵（含真实状态）

| 产物 | 命令 | 前置 | P7-E 状态 |
|------|------|------|-----------|
| Go Core | `go build ./...` | Go 1.27 | `BUILD_PASS` |
| WASM | `node packages/web/scripts/build-wasm.mjs` | Go + Node 22 | `BUILD_PASS`（39,985,327 B） |
| Web 包 | `npx tsc -p tsconfig.json && npm pack` | Node | `BUILD_PASS` |
| C ABI (Linux) | `CGO_ENABLED=1 go build -buildmode=c-shared -o libaim.so ./capi` | gcc/clang | 容器内已验证（P7-B） |
| C ABI (Android) | `GOOS=android GOARCH=arm64 CC=<ndk>/aarch64-linux-android24-clang go build -buildmode=c-shared -o libaim.so ./capi` | NDK r26+ | `BLOCKED`（无 NDK） |
| C ABI (iOS) | `bash scripts/build-ios-staticlib.sh`（内部固定 `-target …-ios16.0` + `-buildmode=c-archive`） | Xcode | `CI`（`ios-xcframework` job） |
| iOS 产物 | `bash scripts/build-ios-xcframework.sh` → `AIMCore.xcframework` + `dist/aim-sdk-ios-<ver>.zip` | macOS + Xcode | `CI`（`ios-xcframework` job，含切片校验） |
| iOS 单测 | `swift test --package-path platforms/ios`（需宿主 dylib） | macOS + Xcode | `CI`（`macos-test` job） |
| Android 包 | `gradle :aim-sdk:assembleRelease` | Gradle + NDK | `BLOCKED` |
| Flutter 包 | `flutter pub get && flutter build apk` | Flutter SDK | `BLOCKED` |
| RN 类型 | `npx tsc -p packages/react-native/tsconfig.json --noEmit` | Node | `BUILD_PASS`（类型层） |
| RN 原生 | `gradle assembleRelease`（`packages/react-native/android`） | Gradle + NDK | `BLOCKED` |

已知环境限制：Windows 本机 CGO 不可用；musl 镜像下 `c-shared` 段错误（发布产物必须基于 glibc）；本机无 Xcode / Gradle / NDK / Dart / Flutter。

## 3. 构建与门禁顺序

```
1. go build ./... && go vet ./... && go test ./...
2. go run ./tools/genprotocol -check        # spec 漂移
3. node tools/consistency/check.mjs         # 41/22/31 跨平台一致
4. WASM → tsc → npm pack
5. 冒烟：scripts/browser-e2e.mjs（IM）、scripts/rtc-e2e.mjs（RTC 语音/视频）
6. 各平台原生构建（需对应 Runner）
7. 生成 SHA256SUMS + 许可证包
```

门禁结果必须三态可见：`PASS` / `SKIPPED` / `BLOCKED`。**缺工具链的 Job 只能标 `BLOCKED`，不得标 `PASS`，也不得用 `continue-on-error` 掩盖。**

## 4. 可复现性

- 构建脚本全部入库：`packages/web/scripts/build-wasm.mjs`、`packages/web/scripts/rtc-e2e.mjs`、`tools/genprotocol`、`tools/consistency`、`.github/workflows/platform-matrix.yml`（内容为 `AIM SDK Platform Matrix`）。
- WASM 使用 `-trimpath -ldflags "-s -w"`；同 Go 版本 + 同源码应产出同体积。
- 每个产物附 `SHA256SUMS`；npm 保留 `package-lock.json` 以支持 `npm ci`。
- 构建产物不入库（`.gitignore` 覆盖 wasm、dist、build、aar、tgz）。
- CI 使用 `proxy.golang.org`；本机内网需 `GOPROXY=https://goproxy.cn,direct`。

## 5. 发布流程（人工批准）

1. **许可证闸门**：`reports/AIM_LICENSE_DECISION_REQUIRED.md` 中 D1–D4 全部关闭。
2. 冻结 Core，打 tag `v26.12.1-beta`。
3. CI 全平台 Job 结果汇总，任一 `BLOCKED` 的平台不得进入正式发布清单。
4. 产物附 `LICENSE`、`NOTICE`、`THIRD_PARTY_NOTICES.md`、`SHA256SUMS`。
5. 先发私有 registry（npm 私服 / Maven 私服 / Swift 私有仓库 / pub 私有源）灰度。
6. 真机回归（`DEVICE_PASS`）通过后才考虑公共仓库。
7. 发布需人工批准并留痕；测试包使用 `-snapshot.N` 后缀，与正式包严格区分。

P7-E **没有向任何公共仓库发布正式版本**。

## 6. 安装方式

```bash
# Web
npm install @aim-im/sdk-web livekit-client

# RN
npm install @aim-im/sdk-react-native @livekit/react-native livekit-client

# Android (Gradle)
implementation("im.aim:aim-sdk:26.12.1-beta")

# iOS (SwiftPM，内置发布包)
#   1) 取 dist/aim-sdk-ios-<version>/ 放进 App 仓库（如 sdk/aim-sdk-ios）
.package(path: "sdk/aim-sdk-ios")
#   2) 或者用 zip 作为 binaryTarget(url:checksum:)，见 docs/platform/AIM_IOS_SDK.md

# Flutter
dependencies:
  aim_sdk_flutter: ^26.12.1-beta
```

## 7. 许可证与分发义务

| 对象 | 许可证 | 分发义务 |
|------|--------|----------|
| 仓库根 `LICENSE` / Go Core / WASM / C ABI | **AGPL-3.0** | 提供对应源码与许可证副本；网络服务场景评估 §13 |
| `packages/web` / `packages/react-native` / `bindings/nodejs`（当前声明） | Apache-2.0 | **与包内 AGPL 代码冲突，未决** |
| `third_party/aim-protocol`、`aim-tools` | Apache-2.0 | 保留 LICENSE/NOTICE |
| Go 依赖 | MIT / BSD / ISC / Apache-2.0 / MPL-2.0 | 附 NOTICE；MPL 文件修改需公开 |
| LiveKit 各端 SDK | Apache-2.0 | 保留版权声明 |
| npm 包当前内容 | — | **缺 LICENSE/NOTICE，发布前必须补齐** |

## 8. 回滚

- 各平台包独立回滚（撤销或发补丁版）；
- Core 回滚以 tag 为准，禁止改写历史；
- 协议回滚必须同步 `spec/aim-protocol.json` 与各平台常量，否则一致性门禁失败；
- 回滚不得删除历史版权声明或更改许可证。

