# AIM RTC MediaSession

本文描述 RTC 媒体会话（MediaSession）的真实实现：谁创建、绑定什么、如何在重连与并发下不被污染、如何释放。
代码位置：`rtc/manager.go`（1:1）、`rtc/group_manager.go`（群）、`client/rtc.go` + `client/rtc_group.go`（装配层）、`rtc/engine.go`（平台边界）。

## 1. MediaSession 是什么

MediaSession = 一次通话在本地的一条媒体生命周期，由以下要素唯一确定：

```
(CallID, RoomName, Identity/DeviceID, MediaEngine, ctx, 事件处理器集合)
```

本仓库没有单独的 `MediaSession` 结构体，它是"每个通话对象 + 其媒体状态 + 其 Token watcher + 其引擎槽位"的组合：

| 层 | 1:1 | 群 |
| --- | --- | --- |
| 会话载体 | `rtc.Call`（`Manager.active`） | `rtc.groupCallLocal`（`GroupManager.locals[callID]`） |
| 会话标识 | `CallID` + `Join.Identity` | `CallID` + `SelfIdentity` |
| Token | `Call.Join *JoinToken` | `groupCallLocal` 持有的 `*JoinToken` |
| 媒体状态 | `Call.MediaState` | `groupCallLocal.mediaState` |
| Token watcher | `Manager.tokenCancel`（单活跃通话） | 每个 `groupCallLocal` 独立 watcher |
| 释放入口 | `Manager.disconnectMedia` / `Reset` | `GroupManager.disconnectMedia` / `Reset` |

关键点：群通话是**每个 callID 一个本地会话**，不是全局一个；`GroupManager` 按 `callID` 索引 `locals`，
`localOf(callID)` 找不到就不处理该 callID 的引擎事件。

## 2. 会话建立流程

```
业务操作（StartCall/AcceptCall/StartGroup*/AcceptGroup/JoinGroup）
   |
   ├─ 业务校验（状态、权限、人数、1:1 与群互斥）
   ├─ Signaling.GetToken(callID, deviceID) ──> AIM Server 签发 JoinToken
   |      JoinToken{CallID, RoomName, Identity, URL, Token, ExpiresAt}
   ├─ engine.Connect(ctx, join)  ──> 平台 MediaEngine 连 LiveKit Room
   ├─ watchTokenExpiry(join)     ──> ExpiresAt-提前量 时发 token.expiring
   └─ 记录 MediaState=connected（此时业务状态才允许进入 connected/joined）
```

`JoinToken` 全部来自服务端：Room 名、Identity、URL、Token 由服务端生成，SDK 不拼装、不提升权限、不持有 API Secret。

## 3. 回调绑定与隔离

### 3.1 引擎槽位复用

平台通常只提供一个 `MediaEngine`（浏览器/App 只有一个 WebRTC 栈），而 1:1 与群需要各自的处理器。
`client/rtc_group.go` 的 `engineRouter` 解决这个问题：

```go
type engineRouter struct {
    engine rtc.MediaEngine
    mu     sync.RWMutex
    handlers []func(rtc.EngineEvent)   // 累积的处理器（1:1、群）
    dispatch func(rtc.EngineEvent)     // 固定写入引擎槽位的分发器
}
```

- `SetEventHandler(h)` 只把 `h` 追加到 `handlers`，再把引擎槽位重新指向 `dispatch`；
- `dispatch(e)` 复制切片后逐个调用，单个处理器 panic 不影响其他；
- 引擎为 nil 时 `newEngineRouter` 返回真正的 nil 接口（不是 typed-nil），避免"看起来有引擎"导致空指针；
- 每个处理器（`Manager.HandleEngineEvent` / `GroupManager.HandleEngineEvent`）自己按 callID 过滤事件，因此不会串台。

### 3.2 事件与 Session 的绑定

- 1:1：`Manager.onEngineEvent` 只处理 `m.active`，且要求事件的 `RoomName`（若提供）与当前 call 一致；
- 群：`GroupManager.onEngineEvent` 通过 `activeMediaCall()` 找到"当前处于媒体活跃状态"的 callID，找不到就丢弃；
- 过期 Session 的异步回调：因为按 callID 索引且 `localOf` 命中才更新，旧 call 的回调不会写到新 call；
- Client 层事件桥接闭包持有的是本 Client 的 manager 实例，多 Client 不会互相收到事件。

### 3.3 业务通知分流

群通话事件走 IM WebSocket 的 `BusinessNotification(key="rtc.group_call")`。`groupBusinessBridge` 的规则：

1. 先交给 `GroupManager.HandleBusinessNotification(detail)`；
2. 返回 `true` 表示"这个通知属于群通话且已消费"；
3. 返回 `false` 则原样转给宿主 `OnCustomBusinessListener`，保证用户自定义业务消息不被吞。

`stopRTC` 时先摘掉桥接器（`detachBusinessRouter`）再退订事件，避免关闭后还有通知写进已释放的管理器。

## 4. Token Watcher

- 触发条件：`JoinToken.ExpiresAt > 0`；
- 提前量：`Manager.tokenLead`（默认分钟级，可在构造时注入）；
- 到点只发 `token.expiring` 事件，**不**自行重建 TokenProvider、不自行续签；
- 续签由平台/服务端流程决定（重新 `GetToken` 或重连），SDK 不假设；
- 生命周期：`Reset` 关闭 `tokenCancel` channel，watcher goroutine 退出；群通话每个 call 一个 watcher，`disconnectMedia` 时取消。

## 5. 连接状态与业务状态的解耦

| 场景 | MediaState | 业务状态 | 说明 |
| --- | --- | --- | --- |
| Room 连接成功 | connected | 仍 `connecting`，直到事件驱动推进 | 连上 Room ≠ 通话建立 |
| 发布音频失败 | failed（该轨道） | 保持 `connecting` | `AcceptCall` 把错误返回给调用方，不伪造 connected |
| ICE 断开 | reconnecting | `connected` → `reconnecting` | 通话没结束 |
| LiveKit 重连成功 | connected | `reconnecting` → `connected` | 发 `call.reconnected` |
| AIM WebSocket 断开 | 不变 | 不变 | RTC 与 IM 通道独立 |
| 服务端通话 ended | disconnected（释放后） | ended | 终态由服务端决定 |
| Client Logout/Close | disconnected | ended（本地清理） | 释放全部归属资源 |

## 6. 重连

- 1:1：媒体 `reconnecting` 由引擎自动完成（平台 SDK 行为），SDK 只做状态映射；若引擎彻底 `failed`，业务进入 `failed` 并释放；
- 群：`GroupManager` 不主动重建 Room；如果服务端仍是 `active` 而本机媒体已断，重连走引擎自身重连；`GroupManager.Reset` 只在 Logout/Close 时强制断开；
- 重连**不允许**新建重复 Session：同一 callID 复用 `groupCallLocal`，引擎重连由 `engine.Connect` 的幂等实现负责；
- 不通过 sleep 等待重连结果，全部由事件 + ctx 超时驱动。

## 7. 释放

| 触发 | 动作 |
| --- | --- |
| 通话结束（本地或服务端终态） | `disconnectMedia`：取消 watcher → `engine.Disconnect(ctx)`（带超时）→ `MediaState=disconnected` → 清 participants |
| 群成员 `Leave` / 被 `Remove` | 同上，仅针对该 callID |
| `GroupManager.Reset`（Logout/Close） | 遍历所有 Connected/Connecting/Reconnecting 的本地 call 逐个断开，失败发 `group.media.disconnected`，清 `mediaState` |
| `Manager.Reset` | 关闭 token watcher，清 `active` |
| `Client.Close` | 先 `stopRTC`，再取消 Client ctx，等待 Worker 退出，最后关 Storage |

释放原则：先停止新事件进入（退订/摘桥接），再断媒体，再清本地态。顺序颠倒会出现"释放过程中又收到 connected 事件把状态改回去"。

## 8. 多 Client 隔离

- 每个 Client 有自己的 `rtcState`（`manager`、`group`、`engine`/`router`、`business`）、自己的 Client ctx、自己的 Bus 订阅；
- 媒体 Session 归属该 Client：`Client.Close` 只释放自己的会话；
- 两个 Client 即使同账号（不同 DeviceID），Room Identity 不同，Session 不共享；
- 事件隔离：桥接闭包捕获的是本 Client 实例，A 的事件不会进 B 的订阅者。

## 9. 验证证据

| 验证 | 结果 |
| --- | --- |
| `rtc/p7c_state_test.go`（Accept 媒体失败保持 connecting、Reject 回滚、Reconcile 推进、终态幂等） | PASS |
| `client/rtc_group_test.go`（engineRouter 双管理器分发、桥接转发未消费消息、nil 管理器安全、未初始化门面报错） | PASS |
| `go test -race ./...`（glibc 容器） | PASS（client/rtc/storage/transport 全绿） |
| 真实 LiveKit 群通话 3 人 / 9 人（`test/cmd/groupcallprobe`） | 全部 `ok=true`、`mediaConnectedAtJoin=true`、`subscribedAudioTracks=N-1` |
| E2E（`e2e/p7c` 14 步、`e2e/p7br` 22 步） | `fail=0` |

无头 Go 环境没有真实设备采集，媒体层用 pion 实现的平台替身验证 Room/轨道/订阅；
浏览器/手机的真实采集与渲染必须由平台适配层在真机验证，这一点不可用交叉编译替代。
