# AIM P7-E Web RTC 双浏览器真实媒体端到端报告

日期：2026-12-16
结论：**PASS（语音 + 视频两轮，38 项检查全通过）**
范围：Edge headless（Chromium 虚拟媒体设备）+ 真实 Go WASM + 真实 AIM Server + 真实 LiveKit Server。**未使用任何 Mock、未跳过媒体发布/订阅步骤**。

## 1. 测试环境

| 项 | 值 |
|----|----|
| 浏览器 | Microsoft Edge（`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`），playwright-core `channel:"msedge"`，headless |
| 媒体设备 | Chromium 虚拟设备：`--use-fake-ui-for-media-stream --use-fake-device-for-media-stream --autoplay-policy=no-user-gesture-required`（**非真实麦克风/摄像头**） |
| Web SDK | `packages/web`，静态服务 + ESM，`livekit-client@2.26.3` 以显式 URL 注入 |
| AIM Core | `wasm/aim.wasm` 39,985,327 字节，由本仓库 Go 源码构建 |
| AIM Server | `prod-aim-server-api-01`，API `http://127.0.0.1:10002`，WS `ws://127.0.0.1:10001` |
| LiveKit | `prod-aim-server-livekit-01`，`ws://127.0.0.1:7880`（`http://127.0.0.1:7880` 返回 200） |
| 账号 | A=`p7c_user_m`，B=`p7c_user_n` |
| 客户端隔离 | 两个独立 page，各自独立 WASM 实例（同页双 Client 会互踩，已验证不可行） |

## 2. 验证状态分层（拒绝用 connected 代表通话通过）

| 层 | 状态 | 实测证据 | 判定 |
|----|------|----------|------|
| Token 获取 | ✔ | AIM Server `rtc.getToken` 返回 url/room/token | PASS |
| Signaling Connected | ✔ | `room.state=connected`，participants=2 | PASS |
| ICE Connected | ✔ | `candidate-pair state=succeeded`（A publisher 1 条，B publisher 1 条） | PASS |
| Track Published | ✔ | A/B 各自 `localParticipant` 出现 microphone publication；视频轮出现 camera publication | PASS |
| Track Subscribed | ✔ | B 侧 `remoteParticipants[A].tracks` 中 microphone `subscribed=true`；A 侧同理 | PASS |
| Media Flow | ✔ | 见下节 RTP 计数（非零且随时间增长） | PASS |
| Playback | ✔ | B 远端音频元素 `currentTime` 增长至 3.48s，`paused:false`，`readyState:4` | PASS |

## 3. 媒体数据证据

语音轮（证据 `reports/AIM_P7E_WEB_RTC_EVIDENCE.json`）：

| 指标 | 值 |
|------|----|
| A outbound-rtp audio | `packets=4`，`bytes=395` |
| B inbound-rtp audio | `packets=14`，`bytes=27308`（首帧采样 2094B → 持续增长） |
| B 远端音频元素 | `elements=1`，`playedSeconds=3.48`，`paused=false`，`readyState=4` |
| 结构 | `candidate-pair(nominated) state=succeeded` |

视频轮（`videoEvidence`）：

| 指标 | 值 |
|------|----|
| B inbound-rtp video | `packets=1+`，`bytes=462+`，`frames=1+`（持续增长，`check` 要求 `frames>0 && packets>0`） |
| B 远端视频元素 | `videoWidth=320`，`videoHeight=180`，`playedSeconds>0`，`paused=false`，`readyState=4` |
| 关闭摄像头 | `camera(false)` → 远端 camera publication 消失（取消发布验证通过） |
| 重开摄像头 | `camera(true)` → 远端重新 `subscribed=true` |

## 4. 业务流程结果（38/38）

| # | 检查 | 结果 |
|---|------|------|
| 1 | A 初始化 + B 初始化 | PASS |
| 2 | A 登录 + B 登录 | PASS |
| 3 | A `rtc.startCall` 成功 | PASS |
| 4 | B 收到 `rtc.incoming`（含 callID） | PASS |
| 5 | B `rtc.accept` 成功 | PASS |
| 6 | 双端拿到 RTC 参数（url/room/token） | PASS |
| 7 | 双端 `room.state=connected` | PASS |
| 8 | 双端 participants=2 | PASS |
| 9 | A 以下发 `rtc.media.microphone(true)` 发布音轨 | PASS |
| 10 | B 订阅 A 音轨（`subscribed=true`） | PASS |
| 11 | B 发布自己的音轨 | PASS |
| 12 | A 订阅 B 音轨 | PASS |
| 13 | `rtc.media.connected` / `rtc.call.connected` 事件 | PASS |
| 14 | ICE `candidate-pair succeeded` | PASS |
| 15 | A outbound RTP > 0 | PASS |
| 16 | B inbound RTP > 0 且增长 | PASS |
| 17 | B 音频播放（currentTime 增长） | PASS |
| 18 | A `rtc.endCall` | PASS |
| 19 | A 通话状态终态 | PASS |
| 20 | **B 收到 `rtc.call.ended`** | PASS（修复后） |
| 21 | B 本地媒体释放 | PASS |
| 22 | 通话记录生成 | PASS |
| 23 | 通话记录同步进会话（msgs=29） | PASS |
| 24 | 二次通话可建立并可挂断 | PASS |
| 25 | `close()` 成功 | PASS |
| 26 | 重复 `close()` 不抛异常 | PASS |
| 27 | close 后媒体资源消失（tracks=0） | PASS |
| 28–38 | 视频：摄像头发布 / 远程订阅 / 视频 RTP / 渲染 / 关闭 / 重开 / 挂断 | PASS |

## 5. 本轮修复的两个真实缺陷

### 5.1 callee 收不到 `rtc.call.ended`

- 现象：A 已 `endCall`，B 状态变成 ended，但 B 的事件流只有 `rtc.media.disconnected`，无 `rtc.call.ended`。
- 根因：`client/rtc.go` 的 `watchIncoming` 对账条件包含 `snap.State != rtc.StateConnected`，已连接通话永远不会进入 `Reconcile`，因此服务端结束后本地收不到终态事件。
- 修复：改为“只要本地存在非终态通话就 `Reconcile`”。
- 回归：`rtc/manager_test.go::TestReconcileEndsConnectedCall`（PASS）。

### 5.2 Web 媒体适配层无法给出真实统计、远端媒体不挂载

- `stats()` 只从 `MediaStreamTrack.getStats()` 取 RTP（该 API 不存在），改为从 `room.engine.pcManager` 的 `publisher.pc` / `subscriber.pc` 的 `RTCPeerConnection.getStats()` 采集 `inbound-rtp` / `outbound-rtp` / `candidate-pair`（仅 `nominated===true`）。
- LiveKit 2.x 单 PC 场景下数据落在 `transport.publisher` 或 `subscriber`，改为两者合并扫描。
- `TrackSubscribed` 回调实参为 `undefined`，改为遍历 `room.remoteParticipants → trackPublications → track` 挂载元素；新增 `attachVideo` 选项。

## 6. 明确的限制（不得升级为真机结论）

- 使用 Chromium **虚拟**音频/视频设备，不是真实麦克风/摄像头采集 → 不能记为 `DEVICE_PASS`。
- 双端在同一台机器上，未覆盖 NAT/弱网/移动网络切换。
- 未覆盖群语音/群视频（P7-C 服务端 9 人上限已另验）。
- `chrome://webrtc-internals` 未导出为文件；等价数据经 `RTCPeerConnection.getStats()` 落盘到 `reports/AIM_P7E_WEB_RTC_EVIDENCE.json`。

## 7. 复现

```powershell
Set-Location D:\temp\im\workspace\aim-core-sdk\packages\web
$env:AIM_SHARE_SECRET=(docker exec prod-aim-server-api-01 printenv SHARE_SECRET).Trim()
node scripts/rtc-e2e.mjs            # 语音
node scripts/rtc-e2e.mjs --video    # 语音 + 视频
```

日志：`reports/AIM_P7E_WEB_RTC_BROWSER.log`、`reports/AIM_P7E_WEB_RTC_LIVEKIT.log`、`reports/AIM_P7E_WEB_RTC_API.log`。

> 已知运行注意：脚本异常退出时不会自动结束服务端通话，残留 `connected` 会话会导致下次 `RTCCallBusy`；需用 `/rtc/get_call_state` + `/rtc/end_call` 清理（见测试报告排障节）。
