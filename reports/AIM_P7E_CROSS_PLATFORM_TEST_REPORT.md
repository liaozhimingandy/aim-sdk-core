# AIM P7-E 跨平台测试报告

日期：2026-12-16
结论：**PARTIAL** —— Go Core 与 Web 全绿；iOS / Android / Flutter / React Native 原生侧因本机缺工具链 **BLOCKED**；真机 **BLOCKED**。未伪造任何构建或测试结果。

## 1. 环境与工具链实测

| 工具 | 结果 | 证据 |
|------|------|------|
| Go | 1.27.5，`D:\temp\im\tools\go\bin\go.exe` | `go version` |
| Node / npm | v22 / 10.x | `node -v` |
| Java | 11（`javapath`） | `java -version` |
| Android SDK | `D:\Program Files\Android\SDK`，有 platforms/build-tools/AVD，**无 NDK** | `Get-ChildItem ...\ndk` 不存在 |
| adb | 存在但 `adb devices` 输出空 | 无真机 |
| Gradle | **MISSING** | `Get-Command gradle` 失败 |
| kotlinc | **MISSING** | 同上 |
| swift / xcodebuild / xcrun | **MISSING** | 同上（Windows 无 Xcode） |
| dart / flutter | **MISSING** | 同上 |
| Edge | `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe` | 存在 |

CGO 在本机不可用，`go test -race` 无法执行（需 CGO + gcc）。

## 2. Go Core

| 命令 | 结果 |
|------|------|
| `go build ./...` | BUILD=0 |
| `go vet ./...` | VET=0 |
| `go test ./bindings/... ./client/... ./rtc/... ./event/... ./platform/...` | 全 ok（unified 0.272s，client 0.624s，rtc 2.481s，event 0.191s，platform 1.763s） |
| `gofmt -l bindings\unified capi\unified.go wasm\p7d tools\genprotocol client\rtc.go client\rtc_group.go` | 无输出 |
| `go test -race ./...` | **BLOCKED**（CGO 不可用）→ CI `core` job 覆盖 |
| wasm 交叉构建（`scripts/build-wasm.mjs`） | 成功，`wasm/aim.wasm` 39,985,327 字节 |

新增回归测试：
- `rtc/manager_test.go::TestReconcileEndsConnectedCall` —— 已连接通话被服务端结束后必须产生 ended 事件（PASS）。
- `bindings/unified/protocol_test.go::TestMultiClientIsolation` —— 多句柄隔离，关闭一个不影响另一个（PASS）。

## 3. Web

| 命令 | 结果 |
|------|------|
| `npx tsc -p tsconfig.json` | TSC=0 |
| `node --test test/*.test.mjs` | pass 7 / fail 0 |
| `node scripts/check-protocol.mjs` | `protocol OK: 41 methods identical` |
| `node scripts/browser-e2e.mjs`（IM E2E） | `BROWSER E2E PASS`（initialize/login/sendText/conversations/history/user.self/`im.message.new`/close/重复 close） |
| `node scripts/rtc-e2e.mjs`（语音） | `WEB RTC E2E PASS` |
| `node scripts/rtc-e2e.mjs --video` | `WEB RTC E2E PASS`（38 检查） |
| `npm pack --dry-run` | 33 files / 7.6 MB / unpacked 38.6 MB，含 `wasm/aim.wasm` 38.4 MB |

Web RTC 细节见 `reports/AIM_P7E_WEB_RTC_E2E_REPORT.md`。

## 4. 协议一致性

```powershell
$env:GO='D:\temp\im\tools\go\bin\go.exe'
node tools/consistency/check.mjs
```

输出：

```
protocol: aim.v1
web          methods=41/41  codes=22/22  events=31/31
react-native methods=41/41  codes=22/22  events=31/31
ios          methods=41/41  codes=22/22  events=31/31
android      methods=41/41  codes=22/22  events=31/31
flutter      methods=41/41  codes=22/22  events=31/31
go-spec      methods=41/22
CONSISTENCY OK
```

`go run ./tools/genprotocol -check` 亦为无漂移。唯一真源 `bindings/unified/protocol.go` → `spec/aim-protocol.json`。未删除任何协议方法，未修改 Golden 文件。

## 5. iOS —— BLOCKED

- 现状：`platforms/ios` 源码完整（`Package.swift`、C 模块桥、`AIMClient`/`AIMCore`/`AIMMediaEngine`/`AIMLifecycle`、单测文件）。
- 阻断原因：Windows 无 swift/xcodebuild/xcrun，无法编译 Swift Package 或 XCFramework。
- 未执行：`swift build`、`swift test`、Xcode 构建、模拟器运行、真机运行。
- 未验证项（全部 SOURCE_COMPLETE）：Swift Package 配置、C ABI 动态库、AVAudioSession、CallKit、前后台、权限拒绝/恢复、LiveKit Swift 连接。
- 可复现命令（macOS）：

```bash
swift build --package-path platforms/ios
swift test  --package-path platforms/ios
```

## 6. Android —— BLOCKED

- 现状：`platforms/android` 有 `build.gradle.kts`、`settings.gradle.kts`、`aim-sdk/`，**无 gradlew / wrapper**。
- 阻断原因：无 Gradle、无 kotlinc、SDK 无 NDK；`adb devices` 为空。
- 未执行：`assembleRelease`、`test`、lint、AAR 打包、JNI/NDK 编译、Activity 生命周期与音频焦点验证。
- 可复现命令：

```bash
cd platforms/android
gradle :aim-sdk:assembleRelease
gradle :aim-sdk:test
gradle :aim-sdk:lint
```

## 7. Flutter —— BLOCKED

- 现状：`platforms/flutter/aim_sdk_flutter` 使用 `dart:ffi` + `NativeCallable.listener`，媒体走 `livekit_client`。
- 阻断原因：无 Dart/Flutter SDK。
- 未执行：`flutter pub get`、`dart analyze`、`flutter test`、`flutter build apk`。
- 已知源码层缺口：`speaker` 为占位、`devices` 返回空列表（Flutter 音频路由需宿主配合）。
- 可复现命令：

```bash
cd platforms/flutter/aim_sdk_flutter
flutter pub get && dart analyze && flutter test
```

## 8. React Native

| 命令 | 结果 |
|------|------|
| `npm install` | 成功（新增 `react-native@0.74.5`、`livekit-client@^2`，移除废弃 `@types/react-native`） |
| `npx tsc -p tsconfig.json --noEmit` | **TSC=0** |
| 原生 Gradle `assembleRelease` | **BLOCKED**（无 Gradle/NDK） |
| `npm test` | **BLOCKED**（无测试用例，未伪造） |

本阶段修复的真实编译缺陷（`npx tsc` 由失败转为 0）：
1. `src/index.ts` 从 `./protocol` 导入不存在的 `AIMEngineCommand/AIMIdentity/AIMMessage/AIMStatus` → 改从 `./client` 导出。
2. `src/media.ts` `localParticipant.switchCamera()` 在 livekit-client 类型上不存在 → 运行时探测 `room.switchCamera ?? localParticipant.switchCamera`。
3. `src/client.ts` `NativeEventEmitter.addListener` 回调签名与 RN 类型不兼容 → `(raw: unknown)` + `JSON.parse(String(raw))`。
4. `tsconfig.json` `moduleResolution` 由 `Node` 改为 `bundler`（RN 0.74 的 `types_generated` 要求）。

## 9. 生命周期与稳定性

| 项 | 状态 | 证据 |
|----|------|------|
| 重复 `close()` 幂等 | PASS | Web E2E |
| close 后媒体资源归零 | PASS | Web E2E（tracks=0） |
| 多 Client 隔离 | PASS | `TestMultiClientIsolation` |
| 已连接通话终态对账 | PASS | `TestReconcileEndsConnectedCall` |
| 二次通话 | PASS | Web E2E |
| 重复 init/login/logout/close 循环 + Goroutine/PC/Room 计数 | **未系统执行** | 仅单测覆盖部分路径；需在 CI 上补长跑 |
| iOS/Android/Flutter/RN 生命周期 | BLOCKED | 无法构建 |

## 10. 结论

- 可复核通过的：Go Core 构建/vet/单测、Web 构建/单测/IM E2E/RTC E2E（虚拟媒体）、协议一致性、两个新增回归测试。
- 阻断的：iOS/Android/Flutter 构建与单测、RN 原生构建与测试、真实设备验证、`-race`、长跑资源计数。
- 未降级任何标准：`SOURCE_COMPLETE` 未被写作 `BUILD_PASS`，虚拟设备未被写作 `DEVICE_PASS`，信令 connected 未被写作 RTC E2E。
