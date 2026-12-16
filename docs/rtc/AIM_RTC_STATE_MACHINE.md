# AIM RTC 状态机

本文描述 1:1 通话（`rtc.Manager`）与群通话（`rtc.GroupManager`）的状态模型、迁移表、失败处理和并发约束。
以 `rtc/state.go`、`rtc/manager.go`、`rtc/group_manager.go` 的真实实现为准。

## 1. 为什么要把状态拆成四层

一次通话同时存在四类状态，混在一起就会出现"LiveKit 连上了就当通话建立"这类错误结论：

| 层 | 载体 | 取值 | 权威方 |
| --- | --- | --- | --- |
| 业务状态（1:1） | `rtc.Call.state`（`rtc.State`） | idle/initiating/ringing/accepting/connecting/connected/reconnecting/ended/rejected/cancelled/failed | 服务端 `rtc_calls.state` + 本地信令结果 |
| 业务状态（群） | `rtc.GroupCallSnapshot.BusinessState`（`GroupCallState`） | active(1) / ended(4) | 服务端 `rtc_group_calls.state` |
| 个人参与状态（群） | `GroupCallSnapshot.SelfState`（`GroupMemberState`） | invited/ringing/accepted/joined/left/rejected/timeout/removed/disconnected | 服务端 `rtc_group_call_members.join_state` |
| 媒体连接状态 | `MediaState`（`MediaConnectionState`） | disconnected/connecting/connected/reconnecting/failed | 平台 `MediaEngine` |
| 本地设备状态 | `LocalAudioEnabled` 等（群：`LocalDeviceState`） | bool | 平台设备 |

规则：

- `MediaState == connected` 只代表"当前设备在房间里"，不代表业务通话成立；
- 业务状态进入 `ended` 后，媒体必须被释放，但释放失败不回滚业务终态（发 `media.disconnected` 事件记录）；
- IM WebSocket 断开不影响任何一层 RTC 状态；
- 群通话里 `GroupCallState=ended` 一定会让本机退出媒体；本机媒体掉线不会把 `GroupCallState` 改成 ended。

## 2. 1:1 业务状态与迁移表

```
idle ──StartCall──> initiating ──server ringing──> ringing ──Accept──> accepting ──> connecting ──media ok──> connected
  │                     │                            │                          │              │
  │                     └───Cancel/Reject/End───┐    └──Reject/Cancel/End───────┘              └──media fail──> failed
  │                                             v
  │                                        cancelled / rejected / ended
  └──来电推送（被叫）──> ringing

connected ──media lost──> reconnecting ──media back──> connected
    │                          │
    └──────End/Failed──────────┴──────> ended / failed
```

`rtc.CanTransition(from,to)` 的真实迁移表（`rtc/state.go`）：

| from | 允许 to |
| --- | --- |
| idle (0) | initiating, ringing, failed |
| initiating (1) | ringing, connecting, failed, cancelled, rejected, ended |
| ringing (2) | accepting, connecting, cancelled, rejected, failed, ended |
| accepting (3) | connecting, connected, failed, ended |
| connecting (4) | connected, reconnecting, failed, ended |
| connected (5) | reconnecting, ended, failed |
| reconnecting (6) | connected, failed, ended |
| ended (7) / rejected (8) / cancelled (9) / failed (10) | idle（重建下一通） |

服务端状态数值映射（`Manager.ApplyServerState`）：

| server `rtc_calls.state` | 本地 State | 附带动作 |
| --- | --- | --- |
| 1 initiating | initiating | — |
| 2 ringing | ringing | — |
| 3 connected | connected | 发 `call.connected` |
| 4 ended | ended | 断媒体 + `EndReason`/`EndTime` + `call.ended` |
| 5 rejected | rejected | 同上（终态） |
| 6 cancelled | cancelled | 同上（终态） |
| 7 failed | failed | 同上（终态） |

## 3. 1:1 关键操作语义（P7-C 修复后）

| 操作 | 前置 | 结果 | 失败处理 |
| --- | --- | --- | --- |
| `StartCall` | 无活跃通话 | 先 `initiating`，拿到服务端 callID 后进入 `ringing`，发 `call.started` | 本地回 `failed`，不发半成品事件 |
| `AcceptCall` | 处于 `ringing`/`accepting` | 先 `accepting`；拿到 JoinToken 后 `connecting`；媒体连接成功才 `connected` | **媒体失败保持 `connecting`**，发 `media.failed`(State=Connecting) + `media.disconnected`，并把错误返回给调用方 |
| `RejectCall` | `ringing`/`initiating` | 先发服务端 reject 信令，成功后置 `rejected` + `call.ended` | 信令失败：`rollback` 回原状态并发 `call.failed`，不把本地卡进终态 |
| `CancelCall` | `initiating`/`ringing`（主叫） | 同上，终态 `cancelled` | 同上 |
| `EndCall` | 任意活跃 | 先发 end 信令（本地已 `ended` 则直接幂等返回，不重复发信令），再置 `ended` | 信令失败：`rollback` + `call.failed` |
| `Reconcile` | 任意 | `GetCallState` + `ApplyServerState`，用于来电轮询兜底和主叫侧状态推进 | 网络错误只记录，不阻断 |
| `Reset` | Logout/Close | 断媒体、清 Token watcher、清活跃通话 | 释放失败记录日志，不 panic |

幂等性：

- `setStateLocked` 对"同态→同态"直接返回 nil，因此重复 `EndCall`/`RejectCall` 不会报 `ErrIllegalTransition`；
- `State.IsTerminalState()`（ended/rejected/cancelled/failed）用于判定"已经结束"，终态之间的调用一律幂等返回；
- `EndCall` 的并发竞争由状态锁仲裁，只会有一条 end 信令发出（见 `TestEndCallConcurrentIdempotent`：32 并发全部返回成功，实际信令 1 次）。

## 4. 媒体事件到业务状态的映射

`rtc/manager.go:onEngineEvent`：

| EngineEvent | 业务动作 |
| --- | --- |
| connected | media → connected；若业务在 `connecting` 则推进 `connected` 并发 `call.connected` |
| disconnected / failed | media → disconnected/failed；业务 `connected` → `reconnecting`；业务未建立则保持 `connecting` 并发 `media.failed` |
| reconnecting | media → reconnecting；业务 `connected` → `reconnecting` + `call.reconnecting` |
| reconnected | media → connected；业务 `reconnecting` → `connected` + `call.reconnected` |
| participant join/leave | `call.participant_joined` / `call.participant_left` |
| track subscribed | `call.track_subscribed` |
| token expiring | `token.expiring`（由 `watchTokenExpiry` 触发） |

注意：媒体 `disconnected` 在业务 `connected` 时**不会**把业务改成 ended。只有服务端状态为终态或用户显式挂断才会结束这场通话。

## 5. 群通话状态机

群通话没有"每成员状态机"，只有两条轴：

- 业务轴（服务端权威）：`active(1) → ended(4)`，一场群通话只能结束一次；
- 成员轴（个人）：`invited(1) → ringing(2) → accepted(3) → joined(4)`，或 `→ rejected(6)/timeout(7)/removed(8)`；`joined` 之后可 `→ left(5)`，异常断线则 `→ disconnected(9)`。

占名额规则（`GroupMemberState.OccupiesSlot()`）：只有 `joined(4)` 与 `disconnected(9)` 占名额；
`invited`/`ringing`/`accepted` 不占名额。这与服务端 `rtc_group_call_members` 的判定一致。

操作语义：

| 操作 | 服务端效果 | 本地媒体 |
| --- | --- | --- |
| `StartGroupAudioCall` / `StartGroupVideoCall` | 创建 `active` 通话，发起者直接 `joined`，被邀人 `invited` | 发起者连接 Room 并发布 |
| `InviteGroupParticipants` | 追加 `invited` 成员 | 不变 |
| `AcceptGroupCall` | 本人 `accepted` → 服务端分配 Token，随后 `joined` | 拉 Room 并发布 |
| `JoinGroupCall` | 直接加入（无需邀请的公开加入路径） | 同上 |
| `RejectGroupCall` | `rejected` | 不连媒体 |
| `LeaveGroupCall` | `left`，释放名额 | 断媒体 |
| `EndGroupCall` | `ended`（发起者/管理员） | 全员收到 `ended`，各自断媒体 |
| `RemoveGroupCallMember` | `removed`，释放名额 | 被移除者断媒体 |

终态一致性：

- 服务端 `ended` 到达时，`GroupManager` 立即把该 call 的本地媒体断开并清 `mediaState`，`OccupiedParticipants` 归零；
- `GroupManager.Reset()`（Logout/Close）会统计 `Connected/Connecting/Reconnecting` 的本地 call 并逐个 `engine.Disconnect(ctx)`（5s 超时），失败发 `group.media.disconnected`。

## 6. 并发与资源保护

- 每个 `rtc.Call` 与每个 `groupCallLocal` 都有自己的 `sync.RWMutex`；状态读写、成员合并、事件派发都在锁内或快照外完成；
- `rtc.GroupManager.markEventSeen(eventID)` 对服务端事件做去重，重复推送不会重复处理；
- `GroupManager` 只保留活跃/最近的 call 本地态，过期 call 的异步回调不会写回新 call（按 callID 索引，`localOf(callID)` 命中才更新）；
- 所有 Worker（来电轮询、Token watcher）都从传入 ctx 派生，`Reset`/`Close` 取消后立即退出；
- 不使用 sleep 掩盖并发：等待媒体就绪用事件 + ctx 超时，不用固定 sleep。

## 7. 已知边界

- 1:1 没有服务端主动推送的"状态变更"通道时，主叫侧靠 `Reconcile`（来电轮询周期内顺带 `GetCallState`）推进，最坏延迟等于轮询间隔（默认 3s）；
- 平台 `MediaEngine` 未实现时，`AcceptCall` 会以 `ErrEngineNotReady` 失败并保持 `connecting`（不会伪造 `connected`）；
- 弱网下媒体可能反复 `reconnecting → connected`，业务状态跟随变化但不结束通话；这部分在无头环境靠 `simulateDrop/simulateReconnect` 验证，真机弱网仍需平台侧验证。
