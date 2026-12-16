# AIM 群通话（Group Call）

本文描述群语音/群视频通话在 SDK 侧的真实接口、事件、人数语义与服务端依赖。
代码：`rtc/group.go`、`rtc/group_http.go`、`rtc/group_manager.go`、`rtc/token_watch.go`、`rtc/events.go`；
Client 门面：`client/rtc_group.go`（`c.RTC().*`）。

## 1. 能力范围

- 群语音（`CallType=1`）与群视频（`CallType=2`）；
- 发起、邀请、接听、拒绝、加入、退出、结束、移除成员；
- 成员同步（服务端 `rtc_group_call_members` 为权威）、事件推送、Room/Participant 生命周期；
- 人数上限 9（含发起者），由 AIM Server 强制。

## 2. API

`Client` 门面（推荐使用）：

| 方法 | 说明 |
| --- | --- |
| `RTC().StartGroupAudioCall(ctx, groupID, inviteUserIDs...)` | 发起群语音，返回快照 |
| `RTC().StartGroupVideoCall(ctx, groupID, inviteUserIDs...)` | 发起群视频 |
| `RTC().InviteGroupParticipants(ctx, callID, userIDs...)` | 追加邀请，返回被邀成员 |
| `RTC().AcceptGroupCall(ctx, callID)` | 接听（被叫） |
| `RTC().RejectGroupCall(ctx, callID, reason)` | 拒绝 |
| `RTC().JoinGroupCall(ctx, callID)` | 直接加入 |
| `RTC().LeaveGroupCall(ctx, callID, reason)` | 退出（释放名额） |
| `RTC().EndGroupCall(ctx, callID, reason)` | 结束整场（发起者/管理员） |
| `RTC().RemoveGroupCallMember(ctx, callID, targetUserID, reason)` | 移除成员 |
| `RTC().GetGroupCallState(ctx, callID)` | 拉取服务端最新状态（会刷新本地快照） |
| `RTC().GroupCallParticipants(ctx, callID)` | 占名额成员列表 |
| `RTC().ActiveGroupCall()` / `GroupCallSnapshot(callID)` | 本地只读快照 |
| `RTC().IncomingGroupCalls(ctx)` | 服务端来电列表（轮询兜底） |
| `RTC().GroupMediaState()` | 当前群媒体连接状态 |
| `RTC().HandleGroupBusinessNotification(detail)` | 手动喂入业务通知（一般由 SDK 自动处理） |
| `RTC().GroupManager()` | 直达底层 `rtc.GroupManager`（高级用法/事件订阅） |

底层 `rtc.GroupManager` 暴露同名方法，另有 `Events()`、`SetUserID`、`SetEngine`、`Reset`、`LocalDeviceState`、
`SetMicrophoneEnabled`/`SetCameraEnabled`/`SetSpeakerEnabled`/`SetAudioOutputDevice`/`SwitchCamera`/`SetVideoQuality`/`MediaDevices`/`MediaState`。

互斥：存在活跃 1:1 通话时，`StartGroup*` 与 `JoinGroupCall` 返回 `rtc.ErrCallBusy`。

## 3. 快照模型

`GroupCallSnapshot` 把四类状态分开，互不覆盖：

```go
type GroupCallSnapshot struct {
    CallID, GroupID, RoomName string
    CallType                  CallType
    InitiatorID               string

    BusinessState        GroupCallState   // active(1)/ended(4)，服务端权威
    EndReason            string
    MaxParticipants      int
    OccupiedParticipants int
    CreatedAt/StartedAt/EndedAt time.Time

    SelfState    GroupMemberState          // invited..disconnected
    SelfDeviceID string
    SelfIdentity string
    Join         *JoinToken

    MediaState          MediaConnectionState
    LocalAudioEnabled   bool
    LocalVideoEnabled   bool
    LocalSpeakerEnabled bool

    Participants []GroupParticipant        // 只含占名额成员
}
```

`GroupParticipant` 只包含 `joined(4)` 与 `disconnected(9)` 两种状态（`OccupiesSlot()` 为真），
`IsLocal` 表示是不是本设备。

## 4. 事件

群事件有两层：

1. `rtc.GroupEmitter`（`Events().On(name, handler)` / `OnAny(handler)`），事件类型见下；
2. `event.Bus` 上的统一事件（`client.bridgeGroupEvents`），`Type` 为 `rtc.group.*`，`Key=CallID`，`Category=RTC`。

| 服务端通知（`rtc.group_call` 载荷中的 type） | SDK 事件类型 |
| --- | --- |
| `rtc.group.incoming` | `group.call.incoming` |
| `rtc.group.invited` | `group.call.invited` |
| `rtc.group.accepted` | `group.call.accepted` |
| `rtc.group.rejected` | `group.call.rejected` |
| `rtc.group.participant_joined` | `group.call.participant_joined` |
| `rtc.group.participant_left` | `group.call.participant_left` |
| `rtc.group.participant_removed` | `group.call.participant_removed` |
| `rtc.group.full` | `group.call.full` |
| `rtc.group.ended` | `group.call.ended` |
| `rtc.group.state_changed` | `group.call.state_changed` |

本地事件：`group.call.started`、`group.call.joined`、`group.call.left`、
`group.media.connected/disconnected/reconnecting/reconnected/failed`、
`group.token.expiring`、`group.call.participant_track_subscribed`、
`group.call.peer_joined`/`peer_left`。

事件去重：`GroupManager.markEventSeen(eventID)` 对服务端事件按 EventID 去重，重复推送不重复处理。

## 5. 业务流程

### 5.1 发起

```
StartGroupAudioCall(groupID, invite...)
  → 服务端创建 rtc_group_calls(active)，发起者 joined，被邀人 invited
  → 发起者拿 JoinToken（服务端签发）→ engine.Connect → 发布音频/视频
  → 本地 BusinessState=active, SelfState=joined, MediaState=connected
  → 其余成员收到 rtc.group.incoming
```

### 5.2 接听 / 加入

```
AcceptGroupCall(callID)
  → 服务端 invited/ringing → accepted，校验名额与设备
  → 签发 JoinToken（绑定 deviceID）→ engine.Connect → 发布
  → SelfState=joined，占名额
```

`JoinGroupCall` 是未受邀时的公开加入路径，服务端同样校验群成员身份与名额。

### 5.3 退出 / 结束 / 移除

- `LeaveGroupCall` → `left(5)`，名额释放，媒体断开；
- `EndGroupCall`（发起者/管理员）→ `ended(4)`，所有在线成员收到 `rtc.group.ended`，各自断媒体；
- `RemoveGroupCallMember` → `removed(8)`，被移除者断媒体并收到事件；
- 异常断线（App 被杀、网络中断）→ 服务端经 LiveKit webhook/对账把成员置为 `disconnected(9)`，仍占名额直到超时回收。

## 6. 9 人上限

规则（服务端强制，SDK 本地只是体验层提示）：

1. 发起者计入人数；
2. 已 `joined` 的成员计入；
3. 仅 `invited`/`ringing`/`accepted` 的邀请对象**不**计入；
4. 人数按 **userID 去重**，同一账号多设备不重复占名额；
5. 断线重连（`disconnected → joined`）不释放也不额外占用名额；
6. 并发接听由服务端原子操作仲裁，最后一个名额只有一个成功者。

SDK 行为：人数满时服务端返回 `1810`，SDK 映射为 `rtc.ErrGroupCallFull`，本地**不会**放行、也不会伪造加入成功。

> 注意：`rtc/group.go` 中 `ErrGroupCallFull` 的注释历史措辞写作"10 人上限"，实际以服务端返回的
> `maxParticipants` 为准（当前环境为 9）。此处保留原注释不改动，避免覆盖既有工作；语义以本文与实测为准。

## 7. Room 与 Participant 生命周期

- Room 名由服务端生成（`RoomName` 字段），SDK 不自造；
- Participant Identity 由服务端生成（含 DeviceID），同一 Room 内唯一，多设备不互相覆盖；
- 成员加入 → LiveKit participant joined → `GroupManager` 合并成员并推 `participant_joined`；
- 成员退出/被移除/超时 → participant left → 合并成员并推 `participant_left`；
- 整场结束 → 服务端关 Room（阶段 5 的 webhook/对账机制），SDK 收 `ended` 后断媒体；
- 本机媒体掉线只影响自己的 `MediaState`，不影响其他成员与业务状态。

## 8. 通话记录

群通话结束后，服务端在群会话生成**一条**正式通话记录消息：

- `contentType=123`（语音）/ `124`（视频），`sessionType=3`（群聊）；
- `clientMsgID = rtc_call_record_<callID>`，`msgFrom=200`（系统），走现有持久化 + Seq 体系；
- 数据库级幂等：同一 callID 只会有一条（`call_id` 唯一约束 + 幂等写入）；
- SDK 不在本地伪造该消息，只通过正常同步/历史/离线流程收到。

## 9. 服务端依赖与约束

| 依赖 | 说明 |
| --- | --- |
| `rtc_group_calls` / `rtc_group_call_members` | 业务与成员状态、`call_id` 幂等、名额原子更新 |
| Redis | 名额原子计数/并发仲裁；来电列表 |
| LiveKit | Room/Participant 事件经 webhook 回写服务端，用于断线对账与 Room 清理 |
| 错误码 1809–1813 | 不存在/人数满/已有活跃/非群成员/无权限 |
| `maxParticipants` | 当前环境 9 |

若要在别的部署里改人数上限，只改服务端配置；SDK 不做本地硬编码拦截。

## 10. 已知限制（如实记录）

- 真实 9 人媒体验证使用的是**独立客户端进程 + pion 媒体替身**（服务端与 LiveKit 均为真实环境），
  不是 9 台真实手机/浏览器；真机采集与渲染需要在平台侧复验；
- 群通话的视频质量/带宽自适应由平台 LiveKit SDK 负责，Go Core 只透传 `SetVideoQuality`；
- 弱网下 `disconnected(9)` 的名额回收依赖服务端超时策略，客户端只能保证自己不重复占位；
- 同一账号第二台设备加入会在 Room 内产生第二个 Identity，人数仍按 userID 计一人（已实测 `occupied=9 users=9`）。

## 11. 测试

| 用例 | 位置 | 结果 |
| --- | --- | --- |
| 群通话 14 步（发起/接听/9 占位/第 10 人拒绝/并发抢最后名额/同账号第二设备/结束/记录/IM 续发） | `e2e/p7c` | 14/14 PASS |
| 真实 LiveKit 3 人与 9 人媒体（发布+订阅） | `test/cmd/groupcallprobe` | 全部 `ok=true`、`subscribedAudioTracks=N-1` |
| 群管理器单测（成员合并、事件去重、Reset 释放） | `rtc/group_test.go`、`rtc/phase5_events_test.go` | PASS |
| 群门面/引擎路由单测 | `client/rtc_group_test.go` | PASS |

运行方法见 `reports/AIM_P7C_FINAL_ACCEPTANCE_REPORT.md` 的"复现步骤"。
