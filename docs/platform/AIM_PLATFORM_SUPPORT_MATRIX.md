# AIM 跨平台能力矩阵（P7-E）

版本：`aim.v1` / SDK `26.12.1-beta`
更新时间：2026-12-16
状态口径：严格区分「源码完成」「工具链构建」「单元测试」「端到端」「真实设备」。低等级不得自动升级为高等级。

## 状态定义

| 状态 | 含义 |
|------|------|
| `SOURCE_COMPLETE` | 源码完成，未在本阶段获得可复核的构建结果 |
| `BUILD_PASS` | 在具备对应工具链的环境执行构建命令并通过（附命令） |
| `UNIT_TEST_PASS` | 单元测试真实执行并通过 |
| `E2E_PASS` | 端到端链路（真实服务端/真实协议栈）执行并通过 |
| `DEVICE_PASS` | 真实设备（真实麦克风/摄像头/手机）验证通过 |
| `BLOCKED` | 工具链、硬件或授权缺失，无法执行；保留可复现命令 |
| `NOT_SUPPORTED` | 明确不支持 |

## 主矩阵

| 平台 | 源码 | 构建 | 单测 | IM E2E | RTC E2E | 真机 |
|------|------|------|------|--------|---------|------|
| Go Core | `SOURCE_COMPLETE` | `BUILD_PASS` | `UNIT_TEST_PASS` | `E2E_PASS`（经 Web wasm 链路） | `E2E_PASS`（经 Web LiveKit 链路） | 不适用 |
| Web | `SOURCE_COMPLETE` | `BUILD_PASS` | `UNIT_TEST_PASS` | `E2E_PASS` | `E2E_PASS`（虚拟音视频设备） | `BLOCKED`（无真实麦克风/摄像头） |
| iOS | `SOURCE_COMPLETE` | `BLOCKED`（无 macOS/Xcode/swift） | `BLOCKED` | `BLOCKED` | `BLOCKED` | `BLOCKED` |
| Android | `SOURCE_COMPLETE` | `BLOCKED`（无 Gradle/NDK） | `BLOCKED` | `BLOCKED` | `BLOCKED` | `BLOCKED`（`adb devices` 为空） |
| Flutter | `SOURCE_COMPLETE` | `BLOCKED`（无 Dart/Flutter SDK） | `BLOCKED` | `BLOCKED` | `BLOCKED` | `BLOCKED` |
| React Native | `SOURCE_COMPLETE` | `BUILD_PASS`（仅 TS 类型检查；原生 AAR/iOS 为 `BLOCKED`） | `BLOCKED`（无测试用例） | `BLOCKED` | `BLOCKED` | `BLOCKED` |

> Web 的 `E2E_PASS` 使用 Edge headless + Chromium 虚拟媒体设备（`--use-fake-device-for-media-stream`）。RTP/ICE/播放证据为真实链路数据，但**不是**真实硬件采集，因此真机列保持 `BLOCKED`。

## 分项能力

| 能力 | Web | iOS | Android | Flutter | React Native |
|------|-----|-----|---------|---------|--------------|
| 登录 | `E2E_PASS` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` |
| Token 刷新 | `UNIT_TEST_PASS` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` |
| IM 收发 | `E2E_PASS` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` |
| 消息历史 | `E2E_PASS` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` |
| 会话 | `E2E_PASS` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` |
| 群组 | `UNIT_TEST_PASS` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` |
| 离线消息 | `UNIT_TEST_PASS` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` |
| 一对一语音 | `E2E_PASS`（双向发布/订阅/RTP/播放） | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` |
| 一对一视频 | `E2E_PASS`（订阅/RTP/渲染/关闭/重开） | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` |
| 群语音 | `SOURCE_COMPLETE`（服务端 9 人上限已在 P7-C 验证） | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` |
| 群视频 | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` |
| 事件订阅 | `E2E_PASS` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE`（`tsc` 通过） |
| 断线恢复 | `SOURCE_COMPLETE`（未做断网 E2E） | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` |
| 生命周期清理 | `E2E_PASS`（close 幂等、媒体释放） | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` | `SOURCE_COMPLETE` |
## 证据与命令

### Go Core

```powershell
$env:CGO_ENABLED='0'; $env:GOFLAGS='-mod=readonly'
go build ./...        # BUILD=0
go vet ./...          # VET=0
go test ./bindings/... ./client/... ./rtc/... ./event/... ./platform/...
# ok bindings/unified 0.272s / client 0.624s / rtc 2.481s / event / platform
```

`go test -race` 需要 CGO，本机 CGO 不可用（`cc1.exe: 64-bit mode not compiled in`），因此本机 `BLOCKED`；CI `core` job 在 `CGO_ENABLED=1` 的 ubuntu Runner 上执行。

### Web

```powershell
cd packages/web
npx tsc -p tsconfig.json          # TSC=0
node --test test/*.test.mjs       # pass 7 / fail 0
node scripts/check-protocol.mjs   # protocol OK: 41 methods identical
npm pack --dry-run                # 33 files, 38.4MB wasm
node scripts/browser-e2e.mjs      # BROWSER E2E PASS
node scripts/rtc-e2e.mjs --video  # WEB RTC E2E PASS（34 项检查）
```

媒体证据：`reports/AIM_P7E_WEB_RTC_EVIDENCE.json`、`reports/AIM_P7E_WEB_RTC_LIVEKIT.log`、`reports/AIM_P7E_WEB_RTC_API.log`、`reports/AIM_P7E_WEB_RTC_BROWSER.log`。

### iOS（BLOCKED）

`swift` / `xcodebuild` / `xcrun` 均不存在，Windows 无法构建 Swift Package 或 XCFramework。可复现命令：

```bash
swift build --package-path platforms/ios
swift test  --package-path platforms/ios
```

### Android（BLOCKED）

`gradle`、`kotlinc` 不存在；Android SDK 有 platforms/build-tools，但**无 NDK**，`adb devices` 为空。可复现命令：

```bash
cd platforms/android
gradle :aim-sdk:assembleRelease
gradle :aim-sdk:test
```

### Flutter（BLOCKED）

`dart` / `flutter` 不存在。可复现命令：

```bash
cd platforms/flutter/aim_sdk_flutter
flutter pub get && dart analyze && flutter test
```

### React Native

```powershell
cd packages/react-native
npm install
npx tsc -p tsconfig.json --noEmit   # TSC=0（本阶段修复了 4 个协议类型导出与 2 个事件参数类型错误）
```

原生模块（Kotlin/Swift）构建仍为 `BLOCKED`：无 Gradle/NDK/Xcode。

## 一致性

```powershell
$env:GO='<go bin>'; node tools/consistency/check.mjs
# protocol: aim.v1
# web/react-native/ios/android/flutter: methods=41/41 codes=22/22 events=31/31
# CONSISTENCY OK
```

## 结论

- **可发布候选**：Go Core、Web。
- **不可发布**：iOS / Android / Flutter / RN 原生产物 —— 仅源码，未构建、未单测、未真机。
- **不改变的事实**：P7-D 的“源码完成”不因本阶段文档更新而升级为构建通过。

