# AIM SDK P7-E 最终验收报告

**状态：`AIM_P7E_PARTIAL_WAITING_FOR_ACCEPTANCE`**

日期：2026-12-16
分支：`quality/code-audit`
基线：`6fc68efc`（P7-D 验收报告）
本阶段提交：`2e3af5bf` → `0dfcd5ab` → `39783523` → `6958e369` → `7c568891` → `7e0578d4`

## 0. 为什么是 PARTIAL 而不是 COMPLETE

P7-E 的 COMPLETE 条件中有 4 条客观未达成：

| 条件 | 实际结果 | 原因 |
|------|----------|------|
| iOS `swift build/test` 通过 | **未执行** | Windows 环境无 swift/xcodebuild/xcrun，非代码问题 |
| Android AAR 构建与测试通过 | **未执行** | 无 Gradle、无 kotlinc、SDK 无 NDK |
| Flutter 分析与构建通过 | **未执行** | 无 dart/flutter SDK |
| 真实 iOS/Android 设备验证 | **不可得** | 无设备，`adb devices` 为空 |
| 许可证冲突获得合法决策 | **未决** | 需用户与法律顾问决策，本阶段只完成技术审计 |
| 各平台真机 RTC | **仅 Web（虚拟设备）** | 无真实麦克风/摄像头硬件 |

已完成且可复核：Web 双浏览器真实音视频 E2E、Go Core 门禁、协议一致性、RN 类型检查、许可证技术审计、CI 与发布能力、能力矩阵重写、文档更新。

## 1. 实际完成的工作

### 1.1 Web 双浏览器真实 RTC E2E（本阶段核心）

- 新建 `packages/web/scripts/rtc-e2e.mjs`：本地静态服务 + **两个独立 page**（两个独立 WASM 实例）+ Edge headless 虚拟媒体设备，接入真实 AIM Server 与真实 LiveKit。
- 分层断言，明确区分 7 个层级：Token → Signaling → ICE → Track Published → Track Subscribed → Media Flow → Playback，不以 `connected` 代替媒体验证。
- 语音轮与视频轮均 `WEB RTC E2E PASS`，**38 项检查 0 失败**。

### 1.2 修复的真实缺陷

| 编号 | 缺陷 | 修复 | 回归 |
|------|------|------|------|
| F1 | callee 收不到 `rtc.call.ended`：`watchIncoming` 对 `StateConnected` 通话不 `Reconcile` | `client/rtc.go` 改为对任意非终态本地通话 `Reconcile` | `TestReconcileEndsConnectedCall` PASS |
| F2 | Web `stats()` 依赖不存在的 `MediaStreamTrack.getStats()` | 改从 `RTCPeerConnection.getStats()` 采集 inbound/outbound-rtp 与 candidate-pair | Web RTC E2E |
| F3 | LiveKit 2.x 单 PC 下统计落在 publisher/subscriber，取不到 | 合并扫描两路 transport | Web RTC E2E RTP 非零 |
| F4 | `TrackSubscribed` 回调实参为 undefined，远端媒体不挂载 | 遍历 remoteParticipants 挂载，新增 `attachVideo` | 播放/渲染 PASS |
| F5 | RN 包 `tsc --noEmit` 失败（类型导出、`switchCamera`、事件签名、`moduleResolution`） | 4 处修复 + 依赖调整 | `TSC=0` |
| F6 | 多 Client 隔离无测试 | 新增 `TestMultiClientIsolation` | PASS |

### 1.3 协议一致性

`bindings/unified/protocol.go` 为唯一真源 → `spec/aim-protocol.json`。`node tools/consistency/check.mjs` 输出 `CONSISTENCY OK`，六端均 `methods=41/41 codes=22/22 events=31/31`。未删除协议方法，未改 Golden 文件。

### 1.4 CI 与发布准备

`.github/workflows/p7d-sdk.yml` 重写为 `p7e-sdk`：`core` / `web` / `consistency` / `ios` / `android` / `flutter` / `react-native` 七个 job，显式 PASS/SKIPPED/BLOCKED 语义，禁止 `continue-on-error`。**该工作流尚未在 GitHub 真实运行**，只能算“配置完成”，不能算“CI 稳定”。

### 1.5 文档与矩阵

- `docs/platform/AIM_PLATFORM_SUPPORT_MATRIX.md` 重写为 SOURCE_COMPLETE / BUILD_PASS / UNIT_TEST_PASS / E2E_PASS / DEVICE_PASS / BLOCKED / NOT_SUPPORTED 口径。
- `docs/platform/AIM_SDK_RELEASE_GUIDE.md` 更新版本映射、构建矩阵真实状态、发布闸门。
- 5 份平台文档追加 P7-E 验证状态。

## 2. 修改文件

| 文件 | 类型 |
|------|------|
| `client/rtc.go`、`rtc/manager_test.go`、`bindings/unified/protocol_test.go` | 修复 + 测试 |
| `packages/web/src/client.ts`、`src/livekit-media.ts`、`scripts/rtc-e2e.mjs`、`scripts/browser-e2e.mjs`、`package.json`、`package-lock.json` | Web SDK + E2E |
| `packages/react-native/src/{index,client,media}.ts`、`tsconfig.json`、`package.json`、`package-lock.json` | RN 编译修复 |
| `.github/workflows/p7d-sdk.yml` | CI 重写 |
| `docs/platform/AIM_PLATFORM_SUPPORT_MATRIX.md`、`AIM_SDK_RELEASE_GUIDE.md`、`AIM_{WEB,IOS,ANDROID,FLUTTER,REACT_NATIVE}_SDK.md` | 文档 |
| `reports/AIM_LICENSE_AUDIT.md`、`AIM_LICENSE_DECISION_REQUIRED.md`、`AIM_P7E_CROSS_PLATFORM_TEST_REPORT.md`、`AIM_P7E_WEB_RTC_E2E_REPORT.md`、`AIM_P7E_WEB_RTC_EVIDENCE.json`、3 个 `AIM_P7E_WEB_RTC_*.log` | 报告与证据 |

未改动：P7-B/P7-C/P7-D 已验证核心逻辑（除 F1 单点修复）、根 `LICENSE`、`NOTICE`、任何第三方 `LICENSE`。

## 3. Git 提交

| 提交 | 内容 |
|------|------|
| `2e3af5bf` | fix(core): reconcile connected call when server-side call ends |
| `0dfcd5ab` | feat(web): 双浏览器 LiveKit E2E 与媒体诊断 |
| `39783523` | fix(react-native): 使 RN 包通过类型检查 |
| `6958e369` | docs(ci): 矩阵、发布指南、许可证审计与 E2E 证据 |
| `7c568891` | docs(platform): 各平台 P7-E 验证状态 |
| `7e0578d4` | docs(p7e): 最终验收报告 |

工作区：**保留用户原有 16 项未提交内容**（4 个 docs 删除、`go.mod`/`go.sum`、`artifacts/`、3 个 `UNIFIED_SDK_*.md`、`examples/unified/`、2 个 `unified-*.log`、`scripts/e2e-unified-rtc.sh`、`sdk.tar.gz`、`third_party/aim-protocol/brandtest/`），未执行 `reset --hard` / `clean -fd` / `git add .`。

## 4. 构建与测试结果

| 平台 | 构建 | 单元测试 | IM E2E | RTC E2E | 真机 | 结论 |
|------|------|----------|--------|---------|------|------|
| Go Core | `BUILD_PASS`（build+vet=0） | `UNIT_TEST_PASS`（5 包全 ok） | 经 Web 链路 `E2E_PASS` | 经 Web 链路 `E2E_PASS` | 不适用 | 通过 |
| Web | `BUILD_PASS`（tsc 0） | `UNIT_TEST_PASS`（7/0） | `E2E_PASS` | `E2E_PASS`（38/38） | `BLOCKED` | 通过（虚拟设备） |
| iOS | `BLOCKED` | `BLOCKED` | `BLOCKED` | `BLOCKED` | `BLOCKED` | 仅源码 |
| Android | `BLOCKED` | `BLOCKED` | `BLOCKED` | `BLOCKED` | `BLOCKED` | 仅源码 |
| Flutter | `BLOCKED` | `BLOCKED` | `BLOCKED` | `BLOCKED` | `BLOCKED` | 仅源码 |
| React Native | `BUILD_PASS`（仅 TS） | `BLOCKED`（无测试用例） | `BLOCKED` | `BLOCKED` | `BLOCKED` | 类型层通过 |

`go test -race`：本机 CGO 不可用 → `BLOCKED`，由 CI `core` job 覆盖。

## 5. Web RTC 媒体证据摘要

| 项 | 值 |
|----|----|
| ICE | `candidate-pair state=succeeded`（双端均出现 nominated 对） |
| A 音频 outbound-rtp | 4 packets / 395 bytes |
| B 音频 inbound-rtp | 14 packets / 27,308 bytes（持续增长） |
| B 视频 inbound-rtp | packets ≥1 / bytes ≥462 / frames ≥1 |
| B 音频播放 | `currentTime=3.48s`，`paused=false`，`readyState=4` |
| B 视频渲染 | `videoWidth=320`，`videoHeight=180`，`playedSeconds>0` |
| 挂断后 | A/B 通话终态，B 收到 `rtc.call.ended`，B 媒体释放 |
| 通话记录 | 生成并同步入会话（msgs=29） |
| 二次通话 | 成功建立并正常挂断 |
| Close | 成功且幂等，媒体资源归零 |

完整数据：`reports/AIM_P7E_WEB_RTC_EVIDENCE.json`（含 `checks`、`diagA/diagB`、`videoEvidence`、`eventsA/eventsB`）；日志：`reports/AIM_P7E_WEB_RTC_{BROWSER,LIVEKIT,API}.log`。

## 6. 许可证审计结果

- 根 `LICENSE` = AGPL-3.0；`NOTICE` 声明源码部分派生自 OpenIM SDK Core `v3.8.3-patch.15`。
- `packages/web`、`packages/react-native`、`bindings/nodejs` 三个包声明 `Apache-2.0`，但实际分发/链接 AGPL 的 Go Core（web 包内含 38.4 MB `wasm/aim.wasm`）。
- npm 包**不含** LICENSE/NOTICE；仓库无第三方 NOTICE 汇总。
- 已识别风险 L1–L7（见审计报告），其中 L1/L2/L3/L6 为高。
- 未修改任何许可证字段、未删除版权声明、未重新授权第三方代码、未发布正式包。
- 待决策项 D1–D4 见 `reports/AIM_LICENSE_DECISION_REQUIRED.md`。

## 7. 尚未解决的问题

1. **许可证冲突未决**（阻塞正式发布）。
2. **iOS / Android / Flutter 未能构建**（环境缺失，非代码失败）。
3. **RN 原生模块未构建**（同因）。
4. **无真实设备验证**（`DEVICE_PASS` 全为 `BLOCKED`）。
5. **Web 使用虚拟媒体设备**，真实硬件采集未验证。
6. **稳定性长跑缺失**：重复 init/login/logout/close 循环 + Goroutine/PC/Room 计数未系统执行。
7. **E2E 脚本可重复性**：异常崩溃不自动结束服务端通话，残留 `connected` 会导致下次 `RTCCallBusy`，需 `/rtc/get_call_state` + `/rtc/end_call` 手工清理（脚本内兜底未实现）。
8. **CI 未在 GitHub 真实运行**；`flutter test` 在无测试目录时会失败；`android` job 依赖 `sdkmanager` 安装 NDK。
9. 群语音/群视频在 Web 层未做 E2E（仅 P7-C 服务端 9 人上限验证）。

## 8. 环境限制（事实）

| 项 | 事实 |
|----|------|
| OS | Windows 11 |
| Go | 1.27.5（`D:\temp\im\tools\go`） |
| Node | v22 |
| swift/xcodebuild/xcrun | 不存在 |
| dart/flutter | 不存在 |
| gradle/kotlinc | 不存在 |
| Android SDK | 存在，但**无 NDK**，无 `gradlew` wrapper |
| adb devices | 空 |
| CGO | 不可用（`go test -race` 无法本机执行） |
| 服务端 | `prod-aim-server-api-01`（10001/10002）、`prod-aim-server-livekit-01`（7880）在线；AIM Server 使用远程 PostgreSQL，本地库为空 |

## 9. 发布阻断项

1. 许可证 D1–D4 未决策 → 禁止发布正式包。
2. iOS/Android/Flutter/RN 原生产物未构建 → 不得进入发布清单。
3. npm 包缺 LICENSE/NOTICE。
4. 无 `DEVICE_PASS` 记录。
5. 发布审批流程未实际执行过一次。

## 10. 下一步建议

1. **法律侧**：先关闭 D1（包许可证与 WASM 分发方式），再定 D2（商业授权模式）。
2. **环境侧**：接入 macOS Runner（iOS/Flutter iOS）与 Linux+NDK Runner（Android/RN）真实跑一次 CI，把 `BLOCKED` 转为 `BUILD_PASS`。
3. **设备侧**：至少一台 iPhone + 一台 Android 真机，完成 `DEVICE_PASS`。
4. **工程侧**：补 100 次 init/login/logout/close 循环的资源计数测试；给 `rtc-e2e.mjs` 加 HTTP 兜底清理；在 CI 上跑 `-race`。
5. **发布侧**：补齐 LICENSE/NOTICE 随包材料后再走私有 registry 灰度。

## 11. 复核方式

```powershell
Set-Location D:\temp\im\workspace\aim-core-sdk
git log -6 --oneline
git status --short          # 应仍为 16 项用户未提交内容

$env:CGO_ENABLED='0'; $env:GOFLAGS='-mod=readonly'
go build ./... ; go vet ./... ; go test ./bindings/... ./client/... ./rtc/... ./event/... ./platform/...

$env:GO='D:\temp\im\tools\go\bin\go.exe'; node tools/consistency/check.mjs

cd packages/web
npx tsc -p tsconfig.json ; node --test test/*.test.mjs
$env:AIM_SHARE_SECRET=(docker exec prod-aim-server-api-01 printenv SHARE_SECRET).Trim()
node scripts/browser-e2e.mjs ; node scripts/rtc-e2e.mjs ; node scripts/rtc-e2e.mjs --video
```
