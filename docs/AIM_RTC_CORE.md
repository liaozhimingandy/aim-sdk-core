# aim-rtc-core：AIM Go SDK 通话模块

本模块位于 `aim-core-sdk` 仓库内（`aim/aim-sdk-core/rtc`），是 IM SDK 的独立子模块，不新建仓库、不做 Rust 重写。

## 职责边界

| 层 | 负责 | 不负责 |
| --- | --- | --- |
| AIM Server（`internal/rtc`） | 通话状态权威、参与者校验、LiveKit Token 签发、超时清扫 | 媒体传输 |
| Go Core（本包） | 通话状态机、通话管理、事件分发、媒体引擎抽象 | 真实 WebRTC 实现 |
| 平台 Adapter（Web/iOS/Android/Desktop） | 采集、渲染、设备切换，内部使用 livekit-client / LiveKit Swift / LiveKit Android | 业务状态判定 |

原则：**服务端是唯一权威，客户端状态永远以 `GetCallState` 对齐**；LiveKit API Secret 只存在于服务端，客户端只拿服务端签发的短期 Token。

## 目录

```
rtc/
├── doc.go      包说明与边界
├── state.go    State / CallType / 合法迁移表 / Participant / Call / Snapshot
├── client.go   HTTP Signaling（HTTPClient + 8 个接口 + 错误码映射）
├── events.go   事件类型与 Emitter
├── engine.go   MediaEngine 接口、EngineEvent、设备/画质/连接状态
├── manager.go  Manager：StartCall/AcceptCall/RejectCall/CancelCall/EndCall + 状态同步
├── media.go    麦克风/摄像头/扬声器/切换摄像头/画质/设备列表/媒体连接状态
├── manager_test.go / client_test.go
```

## 状态机

```
Idle ──StartCall──> Initiating ──> Ringing ──Accept──> Accepting ──> Connecting ──> Connected
                                                                     │            │
                                                                     ├─> Reconnecting ─> Connected
                                                                     └─> Failed / Ended
Rejected / Cancelled / Ended / Failed ──Reset──> Idle
```

- 合法迁移由 `CanTransition` 表判定，非法迁移返回 `ErrIllegalTransition`。
- 并发结束（多设备同时挂断）在服务端由「带状态条件的 UPDATE」保证只有一个请求推进状态，SDK 侧用本地锁 + 服务端结果兜底。
- 业务状态（AIM）与媒体状态（LiveKit）分开暴露：`GetCallState` 返回业务态，`GetMediaConnectionState` 返回媒体态，UI 必须分开展示。

## 公共 API

| API | 说明 |
| --- | --- |
| `NewManager(signaling, engine, deviceID)` | 注入 Signaling 与平台 MediaEngine |
| `StartCall(ctx, calleeID, callType)` | 发起通话，拿到 Token 后连接媒体 |
| `AcceptCall(ctx, callID)` | 接听（本地无记录时按服务端快照补建） |
| `RejectCall / CancelCall / EndCall` | 拒绝 / 主叫取消 / 挂断 |
| `GetActiveCall / GetCallState / IncomingCalls` | 通话查询 |
| `GetParticipants` | 参与者列表 |
| `SetMicrophoneEnabled / SetCameraEnabled / SetSpeakerEnabled` | 媒体开关 |
| `SwitchCamera / SetAudioOutputDevice / SetVideoQuality` | 设备与画质 |
| `GetMediaDevices / GetMediaConnectionState` | 设备枚举 / 媒体连接状态 |
| `Events()` | 事件订阅（On / OnAny） |

## 事件

`call.started / call.incoming / call.accepted / call.connected / call.reconnecting / call.reconnected / call.ended / call.failed / participant_joined / participant_left / track_subscribed / media.connected / media.disconnected`

## MediaEngine 接口

Go Core 只定义接口，不实现 WebRTC：`Connect / Disconnect / ConnectionState / PublishAudio / PublishVideo / SubscribeTrack / UnsubscribeTrack / SetMicrophoneEnabled / SetCameraEnabled / SetSpeakerEnabled / SwitchCamera / SetAudioOutputDevice / SetVideoQuality / Devices / SetEventHandler`。

各平台实现：

| 平台 | 实现方式 |
| --- | --- |
| Web | `livekit-client`（`Room.connect(url, token)`、`setMicrophoneEnabled`、`setCameraEnabled`、`publishTrack`） |
| iOS | LiveKit Swift SDK（+ 后续 CallKit） |
| Android | LiveKit Android SDK（音频焦点 / 前台服务） |
| Windows / macOS | 按现有客户端栈选择 LiveKit 官方 SDK 或自建 Adapter |

Go 不能直接调用 Swift/Kotlin/JS 的 LiveKit SDK，因此 Adapter 必须在平台侧实现，通过 FFI/WASM 与 Go Core 通信。

## 错误码（服务端 → SDK）

| 服务端 | 含义 | SDK |
| --- | --- | --- |
| 1601 | 通话不存在 | `ErrCallNotFound` |
| 1602 | 状态冲突（重复接听/已结束） | `ErrIllegalTransition` |
| 1603 | 无权限（非参与者/设备不符） | `ErrNoPermission` |
| 1604 | 双方已有进行中的通话 | `ErrCallBusy` |
| 1605 | 通话已结束 | `ErrCallTerminated` |
| 1606 | RTC 未启用 | `ErrEngineNotReady` |
| 1607 | 参数缺失 | 原样返回 |

## 测试

```
docker run --rm -v <repo>:/src -w /src golang:1.27-alpine sh -c "go test ./rtc/ -count=1"
```

覆盖：发起→振铃→媒体连接、重复接听被拒、并发挂断只有一个成功、状态迁移表、媒体开关转发、HTTP 错误码映射与 token 头。
