# AIM SDK 事件监听公开参考（26.12.1-beta）

本文档面向 Go、Android（及后续 iOS / Web）客户端开发者，说明 AIM SDK Core 26.12.1-beta 的事件监听体系：每个 Listener 的用途、事件触发时机、数据结构、注册与注销方式、回调线程、错误处理、重复与丢失语义，以及 Android 使用示例。

- SDK 版本：`26.12.1-beta`（运行时 `GetSdkVersion()` 返回 `v26.12.1-beta`）
- 协议版本：`aim.v1`
- 统一事件名清单：`bindings/unified/protocol.go` 的 `EventNames()`，当前共 **100** 个公开事件，全部唯一。
- 事件来源：Go Core 业务实现 → `event.Bus` → Go Listener 适配层（`client/*_listener.go`、`client/business_bridges.go`）→ Unified Binding → JNI / Native Bridge → Android AAR → Kotlin `AimSdkEventAdapter` → `SharedFlow` / Listener。

## 1. 事件信封

所有通过 `event.Bus`、Unified Binding 与 Android `AIMEvent` 传递的事件共享同一信封。字段不适用时为空，不强行填充。

| 字段 | 说明 |
|---|---|
| `type` | 稳定事件名，例如 `im.message.new` |
| `eventId` | 事件唯一 ID，格式 `evt-<unixnano>-<seq>`，由总线自动生成 |
| `timestamp` / `at` | 事件产生时间（Unix 时间戳，秒或毫秒由各层沿用原字段；Unified/Android 使用 `at`） |
| `accountId` | 事件所属账号上下文（来自当前登录用户；登出事件保留旧账号 ID） |
| `conversationId` | 适用时从 payload 提取 |
| `clientMsgID` / `clientMsgId` | 适用时从 payload 提取 |
| `serverMsgID` / `serverMsgId` | 适用时从 payload 提取 |
| `correlationId` | 请求/操作关联 ID（适用时） |
| `payload` | 原始业务负载：JSON 对象保持对象、数组保持数组、字符串保持字符串、`null` 保持 `null` |
| `payloadJson` | Android 层对 payload 的原始 JSON 形态保留；对象/数组为 JSON 文本，字符串原样保留 |
| `error` | 仅失败/异常事件存在：`{code, message, source}` |

**Payload 保真规则**

- JSON 对象不会被二次编码成 JSON 字符串；JSON 数组保持数组结构；字符串不会被误转为对象；`null` 有明确空值语义。
- 中文、emoji、特殊字符使用 UTF-8 透传，不丢失。
- 某个可选信封字段提取失败不会导致整个事件丢失；解析失败的字段留空，事件照常投递。
- 兼容旧字段：`type` / `key` / `at` / `payload` 保持可用。

**错误来源 `error.source`**

`network`、`connection`、`auth`、`server`、`param`、`local_db`、`file_transfer`、`rtc`、`internal`。请求级错误仍通过各请求回调返回；异步业务错误通过事件通知，不重复通知同一个错误，也不把业务错误全部转成连接断开。

## 2. 事件命名与模块划分

事件名使用 `<域>.<模块>.<动作>` 小写点分格式，稳定且避免通用冲突。

| 前缀 | 模块 | 事件数 |
|---|---|---:|
| `sdk.*` | 生命周期 | 7 |
| `im.conn.*` | 连接与网络 | 10 |
| `im.message.*` / `im.message_received` / `im.offline_message` / `im.online_only_message` / `im.read_receipt` / `im.message_revoked` / `im.message_deleted` / `im.business.message_received` | 消息与业务通知 | 13 |
| `im.conversation.*` | 会话 | 8 |
| `im.friend.*` | 好友与关系 | 9 |
| `im.group.*` | 群组 | 11 |
| `im.user.*` | 用户资料 | 5 |
| `rtc.call.*` | 单呼 RTC | 11 |
| `rtc.group.*` | 群通话与群媒体 | 22 |
| `rtc.media.*` / `rtc.token.*` | 单呼媒体与 Token | 4 |

## 3. Go 层 Listener

通过 `client` / `IM` 上的 `Set*Listener` 注册。未实现的监听器方法可嵌入对应空实现或按接口实现。

| Listener | 用途 | 关键方法（对应事件） |
|---|---|---|
| `OnConnListener` | 连接生命周期 | `OnConnecting`(im.conn.connecting)、`OnConnectSuccess`(im.conn.connected)、`OnConnectFailed`(im.conn.failed)、`OnKickedOffline`(im.conn.kicked_offline)、`OnUserTokenExpired`(im.conn.token_expired)、`OnUserTokenInvalid`(im.conn.token_invalid) |
| `OnConnExtendedListener`（可选扩展） | 长连接断开通知，不破坏旧实现者 | `OnDisconnected(errCode, errMsg)` → `im.conn.disconnected`；内部由类型断言探测，同时驱动 `im.conn.reconnecting` / `im.conn.reconnect_success` / `im.conn.reconnect_failed` |
| `OnConversationListener` | 会话同步与变更 | `OnSyncServerStart/Finish/Progress/Failed`、`OnNewConversation`、`OnConversationChanged`、`OnTotalUnreadMessageCountChanged`、`OnConversationUserInputStatusChanged`（8 个 `im.conversation.*` 事件） |
| `OnAdvancedMsgListener` | 单条消息与回执 | `OnRecvNewMessage`(im.message_received)、`OnRecvOfflineNewMessage`(im.offline_message)、`OnRecvOnlineOnlyMessage`(im.online_only_message)、`OnRecvC2CReadReceipt`(im.read_receipt)、`OnNewRecvMessageRevoked`(im.message_revoked)、`OnMsgDeleted`(im.message_deleted) |
| `OnBatchMsgListener` | 批量消息 | `OnRecvNewMessages`(im.message.new)、`OnRecvOfflineNewMessages`(im.message.offline) |
| `OnFriendshipListener` | 好友申请、关系、黑名单 | 9 个 `im.friend.*` 事件 |
| `OnGroupListener` | 群组、成员、申请、解散 | 11 个 `im.group.*` 事件 |
| `OnUserListener` | 自身资料、在线状态、指令 | 5 个 `im.user.*` 事件 |
| `OnCustomBusinessListener` | 自定义业务通知 | `OnRecvCustomBusinessMessage` → `im.business.message_received` |
| `OnMessageKvInfoListener` | 消息扩展字段变化（仅注册入口） | `OnMessageKvInfoChanged`；当前 Core 无可靠触发源，不会伪造派发（见审计报告 `CORE_MISSING`） |
| `OnSignalingListener` | 信令邀请/房间参与者（仅保留接口） | 当前 Core 无可靠触发源，不会伪造派发 |

**发送状态区分**

- `im.message.send_start`：调用发送后立即触发。
- `im.message.send_progress`：上传/发送进度（可合并/可丢弃）。
- `im.message.send_success`：消息已被服务端接收并返回（不是“对方已送达/已读”）。
- `im.message.send_failed`：发送失败，带 `error`。
- `im.read_receipt`：对方已读（目前仅 C2C 回执）。
- 送达（delivered）目前没有独立事件；群已读回执、消息编辑、取消发送等无 Core 触发源，不在公开事件清单中。

**生命周期事件**：`sdk.initialized`、`sdk.init_failed`、`sdk.login`、`sdk.login_failed`、`sdk.logout`、`sdk.closed`、`sdk.rtc_ready`。

**连接重连事件**：`im.conn.connecting` → `im.conn.connected`；断开时 `im.conn.disconnected`；自动重连依次 `im.conn.reconnecting`（可多次）、最终 `im.conn.reconnect_success` 或 `im.conn.reconnect_failed`。若首次连接失败则为 `im.conn.failed`。

**RTC 事件**：单呼 `rtc.call.started/incoming/accepted/connected/reconnecting/reconnected/ended/failed/participant_joined/participant_left/track_subscribed`；群呼 `rtc.group.call.started/incoming/invited/accepted/rejected/joined/left/ended/participant_joined/participant_left/participant_removed/full/state_changed/participant_track_subscribed/peer_joined/peer_left`；媒体 `rtc.media.connected/disconnected/failed`、`rtc.token.expiring`、`rtc.group.media.connected/disconnected/reconnecting/reconnected/failed`、`rtc.group.token.expiring`。
AIM 通话业务事件与 LiveKit 媒体事件保持区分：`rtc.call.*` / `rtc.group.call.*` 是业务语义，`rtc.media.*` / `rtc.group.media.*` 是媒体连接语义，不暴露 LiveKit 内部对象。

## 4. 注册与注销

### Go

```go
client.SetConnListener(connListener)                 // 连接
client.SetAdvancedMsgListener(msgListener)           // 单条消息
client.SetBatchMessageListener(batchListener)        // 批量/离线消息
client.SetConversationListener(convListener)
client.SetFriendshipListener(friendListener)
client.SetGroupListener(groupListener)
client.SetUserListener(userListener)
client.SetBusinessListener(businessListener)         // 自定义业务消息
client.SetMessageKvInfoListener(kvListener)         // 预留，无触发源
```

- 同一个 Listener 重复注册按最新一次设置生效（setter 覆盖）；不会重复派发。
- 底层 `event.Bus` 支持多个订阅者：`Subscribe(prefix, handler)` 返回 `off()` 用于精确注销；注销只移除该订阅者，不影响其他订阅者。
- Listener 应幂等处理；注销后不再收到该订阅者之后的新事件。
- 账号隔离：每个事件带 `accountId`；登出事件保留旧账号 ID；客户端上层应按 `accountId` 过滤，快速切换账号时旧账号事件不会在新账号登录后混入（适配器在生命周期切换时清理会话状态）。

### Android（SDK Core AAR）

```kotlin
val core = AIMCore.open(config)
val job = GlobalScope.launch {
    core.events().collect { evt ->
        when {
            evt.type == "im.message.send_success" -> { /* 更新本地消息为发送成功 */ }
            evt.type == "im.message.send_failed" -> { /* evt.error?.message */ }
        }
    }
}
// 注销：取消收集协程即可；关闭句柄后不会继续派发
job.cancel()
core.close()
```

- `AIMCore.events()` 为每个 handle 提供 `Flow<AIMEvent>`；取消收集即退订。
- 同一 handle 支持多个收集者（`SharedFlow` 广播）；不同 handle 事件相互隔离。
- `AimNative` 的 JNI 回调线程只负责入队，不阻塞 SDK 内部线程；单 handle 事件队列上限 4096，队列满时优先淘汰可丢弃类型（进度、输入态、媒体状态/Track 订阅、Token 即将过期、重连中的瞬时状态），消息/好友/群组/账号等关键事件不会被优先丢弃；出现订阅者时按到达顺序 `emit`，`SharedFlow` 使用 `BufferOverflow.SUSPEND`，不会静默丢弃关键事件。
- 打开后、开始收集前到达的事件保留在队列中，直到第一个订阅者出现。

### Android App 适配层

App 模块通过 `AimSdkManager` / `AimSdkEventAdapter` 暴露 Listener 与 `SharedFlow`：

- 连接：`AimConnectionListener`（`onConnecting`、`onConnected`、`onReconnecting`、`onReconnectSuccess`、`onReconnectFailed`、`onDisconnected`、`onConnectFailed`、`onTokenExpired`、`onKickedOffline`、`onError`）
- 生命周期：`AimLifecycleListener`（`onInitialized`、`onInitFailed`、`onLogin`、`onLoginFailed`、`onLogout`、`onClosed`、`onRtcReady`）
- 消息：`AimMessageListener`（`onRecvNewMessage`、`onRecvOfflineMessage`、`onRecvMessageReadReceipt`、`onRecvMessageRevoked`、`onRecvMessageDeleted`、`onRecvOnlineOnlyMessage`、`onMessageSendStart`、`onMessageSendProgress`、`onMessageSendSuccess`、`onMessageSendFailed`）
- 业务：`AimBusinessListener`（`onCustomBusinessMessage(raw)`）
- 会话：`AimConversationListener`；好友：`AimFriendshipListener`；群组：`AimGroupListener`；用户：`AimUserListener`；RTC：`AimRtcListener`（单呼、群呼、媒体、Token 全量回调）
- 发送回调：`AimSendCallback`（`onStart`、`onProgress`、`onSuccess`、`onError`）

```kotlin
val manager = AimSdkManager(context)
val connection = object : AimConnectionListener {
    override fun onConnected() { /* 主线程更新 UI */ }
    override fun onReconnectFailed(error: AimSdkError?) { /* 提示重连失败 */ }
}
manager.addConnectionListener(connection)
manager.addMessageListener(object : AimMessageListener {
    override fun onMessageSendStart(clientMsgID: String, recvID: String, groupID: String) {}
    override fun onMessageSendSuccess(clientMsgID: String, message: ChatMessage?) {}
    override fun onMessageSendFailed(clientMsgID: String, error: AimSdkError) {}
})
// 注销
manager.removeConnectionListener(connection)
```

具体 `add*Listener` / `remove*Listener` 方法见 `AimSdkManager.kt`。`AimSdkManager.signals` 为只读 `SharedFlow<AimSdkEvent>`，供 Compose/ViewModel 收流；Listener 回调与 `signals` 语义一致。

## 5. 回调线程

| 层 | 线程模型 |
|---|---|
| Go Core / `event.Bus` | 不依赖 Android 主线程；业务回调在 SDK 内部/IO/网络 goroutine 中执行；`Bus` 按订阅者独立分发并捕获 panic，一个 Listener panic 不影响其他 Listener 与 SDK 核心 |
| Unified Binding / JNI | 由 Native 线程回调，JNI 入口仅解析并入队，不做阻塞业务逻辑；参数解码失败立即返回错误，不会让 Kotlin suspend 永久挂起 |
| Android SDK Core | 事件入队后由 `Dispatchers.Default` 的 pump 顺序派发到 `Flow`；不保证主线程 |
| Android App 适配器 | 将 Listener 回调切换到主线程（`Dispatchers.Main`）后派发；`SharedFlow` 收集线程由调用方决定 |

## 6. 重复、顺序与丢失

- **重复**：多订阅者各自收到一次；同一订阅者不会因重复注册被重复回调。连接重连状态在 App 适配器层做去重（如 `reconnectAnnounced` 避免同一轮重连重复提示）。RTC 状态类事件可能因服务端/媒体状态同步出现内容相同的连续事件，业务侧应按事件类型与关键字段幂等处理。
- **顺序**：同一 handle 的队列按入队顺序派发；不同订阅者互不阻塞（但 `MutableSharedFlow` 对慢收集者会挂起背压，避免丢关键事件）。
- **丢失**：可合并的进度/输入态/媒体瞬时状态在队列溢出时可被淘汰（计入 `AimRuntime.droppedDroppable(handle)`）；关键业务事件（消息、会话、好友、群组、用户、账号、通话结束/失败等）优先保留，溢出才会丢弃并计入 `droppedCritical(handle)`（正常负载应为 0）。同步类事件（会话同步）可通过重新拉取恢复。
- **账号隔离**：事件信封带 `accountId`；登出保留旧账号上下文；快速切换账号时旧账号事件不会串到新账号监听器（适配器在 `sdk.login` / `sdk.logout` 切换 active account）。

## 7. 错误处理

- 请求级错误：通过各 API 的 error/回调返回（Go `error`、Android `AIMException` / `AimSdkError`）。
- 异步错误：通过事件 `error` 字段通知：
  - `sdk.init_failed` / `sdk.login_failed`（`error.source = auth/initialization`）
  - `im.conn.failed` / `im.conn.reconnect_failed` / `im.conn.disconnected`（`network/connection`）
  - `im.message.send_failed`（发送错误，`error.code/message`）
  - `im.conversation.sync_failed`（同步失败）
  - `rtc.call.failed` / `rtc.media.failed` / `rtc.group.media.failed`（`rtc`）
- 不把业务错误全部转换成 `im.conn.disconnected`；同一错误不会在事件和连接断开中重复通知。
- Listener 内部异常会被隔离并记录（`Bus.Stats().Panics`），不影响其他 Listener 与 SDK 主流程。

## 8. 事件触发时机速查（按模块）

### 生命周期

| 事件 | 触发时机 |
|---|---|
| `sdk.initialized` | 客户端初始化/启动完成（payload 含 `platformID`） |
| `sdk.init_failed` | 初始化/启动失败，带 `error` |
| `sdk.login` | 登录成功 |
| `sdk.login_failed` | 登录参数或运行失败，带 `error` |
| `sdk.logout` | 登出完成（保留旧 `accountId`） |
| `sdk.closed` | SDK 关闭释放 |
| `sdk.rtc_ready` | RTC 子系统就绪 |

### 连接

| 事件 | 触发时机 |
|---|---|
| `im.conn.connecting` | 开始建立长连接 |
| `im.conn.connected` | 长连接建立成功 |
| `im.conn.failed` | 首次连接失败 |
| `im.conn.disconnected` | 已建立连接后长连接断开（含服务端关闭/读错误） |
| `im.conn.reconnecting` | 自动重连开始/每次重试 |
| `im.conn.reconnect_success` | 自动重连成功 |
| `im.conn.reconnect_failed` | 自动重连耗尽/失败 |
| `im.conn.kicked_offline` | 其他设备登录被踢下线 |
| `im.conn.token_expired` | Token 过期 |
| `im.conn.token_invalid` | Token 非法 |

### 消息

| 事件 | 触发时机 |
|---|---|
| `im.message_received` | 收到单条新消息（在线） |
| `im.message.new` | 批量收到新消息（在线） |
| `im.offline_message` | 收到单条离线消息 |
| `im.message.offline` | 批量收到离线消息 |
| `im.online_only_message` | 收到在线专属消息 |
| `im.read_receipt` | 收到 C2C 已读回执 |
| `im.message_revoked` | 消息被撤回 |
| `im.message_deleted` | 消息被删除 |
| `im.message.send_start` | 本地发起发送 |
| `im.message.send_progress` | 发送/上传进度 |
| `im.message.send_success` | 服务端接收成功（非送达/已读） |
| `im.message.send_failed` | 发送失败 |
| `im.business.message_received` | 收到自定义业务通知（payload 经原始形态保留） |

### 会话

`im.conversation.sync_start`（开始同步）、`sync_progress`（同步进度）、`sync_finish`（同步完成）、`sync_failed`（同步失败）、`new`（新会话）、`changed`（会话变更）、`unread_changed`（总未读数变化）、`typing_changed`（对方输入状态变化）。

### 好友

`im.friend.application_added`（收到好友申请）、`application_deleted`（申请记录删除）、`application_accepted`（申请被接受）、`application_rejected`（申请被拒绝）、`added`（好友添加成功）、`deleted`（好友删除）、`info_changed`（好友资料/备注变化）、`black_added`（加入黑名单/被加入）、`black_deleted`（移出黑名单）。

### 群组

`im.group.joined_added`（加入群/被邀请入群）、`joined_deleted`（退出或被踢群）、`member_added`（群成员加入）、`member_deleted`（群成员退出/被踢）、`application_added`（收到入群申请）、`application_deleted`（入群申请删除）、`info_changed`（群资料/名称/公告/头像变化）、`dismissed`（群解散）、`member_info_changed`（群成员资料/角色/禁言变化）、`application_accepted`（入群申请被接受）、`application_rejected`（入群申请被拒绝）。

### 用户

`im.user.self_updated`（自身资料变化）、`im.user.status_changed`（用户在线状态变化）、`im.user.command_add/delete/update`（用户指令变更）。

### RTC

- 单呼：`rtc.call.started`（发起通话）、`incoming`（收到来电）、`accepted`（对方接听/已接受）、`connected`（媒体连接成功）、`reconnecting`（通话重连中）、`reconnected`（重连成功）、`ended`（通话结束，含被拒绝/取消/超时等结束态，需结合 payload `state`）、`failed`（呼叫/连接失败，含忙线/异常）、`participant_joined/left`（参与者加入/离开）、`track_subscribed`（订阅远端媒体轨道）。
- 群呼：`rtc.group.call.started/incoming/invited/accepted/rejected/joined/left/ended/participant_joined/participant_left/participant_removed/full/state_changed/participant_track_subscribed/peer_joined/peer_left`。
- 媒体：`rtc.media.connected/disconnected/failed`、`rtc.token.expiring`、`rtc.group.media.connected/disconnected/reconnecting/reconnected/failed`、`rtc.group.token.expiring`。

## 9. Android 完整注册示例

```kotlin
class ChatEvents(private val manager: AimSdkManager) {
    private val lifecycle = object : AimLifecycleListener {
        override fun onLogin(userID: String) { /* 切换账号上下文 */ }
        override fun onLoginFailed(error: AimSdkError, userID: String) { /* 提示 */ }
        override fun onLogout() { /* 清理会话状态 */ }
    }
    private val connection = object : AimConnectionListener {
        override fun onConnected() {}
        override fun onReconnecting() {}
        override fun onReconnectFailed(error: AimSdkError?) {}
        override fun onDisconnected(error: AimSdkError?) {}
        override fun onKickedOffline() {}
        override fun onTokenExpired(error: AimSdkError?) {}
    }
    private val message = object : AimMessageListener {
        override fun onRecvNewMessage(message: ChatMessage) {}
        override fun onRecvMessageReadReceipt(receipt: AimMessageReadReceipt) {}
        override fun onMessageSendStart(clientMsgID: String, recvID: String, groupID: String) {}
        override fun onMessageSendSuccess(clientMsgID: String, message: ChatMessage?) {}
        override fun onMessageSendFailed(clientMsgID: String, error: AimSdkError) {}
    }
    private val business = object : AimBusinessListener {
        override fun onCustomBusinessMessage(raw: String) {}
    }

    fun start() {
        manager.addLifecycleListener(lifecycle)
        manager.addConnectionListener(connection)
        manager.addMessageListener(message)
        manager.addBusinessListener(business)
    }

    fun stop() {
        manager.removeLifecycleListener(lifecycle)
        manager.removeConnectionListener(connection)
        manager.removeMessageListener(message)
        manager.removeBusinessListener(business)
    }
}
```

## 10. 尚未支持的监听能力（不伪造事件）

以下能力在 26.12.1-beta 中**不会**产生事件，客户端不得依赖：

- 消息：取消发送、消息编辑、独立“服务端已接收/对方已送达”事件、群已读回执、消息扩展字段（KV）变化、消息扩展变更/新增/删除。
- 好友/群：好友申请删除、群申请删除（Core 无 internal 调用触发）。
- 会话：会话置顶/免打扰/草稿/删除/清空/隐藏等独立事件（目前通过 `im.conversation.changed` 等整体变更体现或无 Core 触发源）。
- RTC：独立的 `rtc.call.rejected` / `cancelled` / `timeout` 事件（通过 `rtc.call.ended` 的 payload 状态表达），`busy` 等通过 `rtc.call.failed` 表达。
- 信令 `OnSignalingListener`、搜索/设置/设备管理/推送/本地缓存/数据库等模块目前没有独立事件源。
- 这些项的详细状态与原因见 `docs/reports/AIM_SDK_26.12.1_BETA_EVENT_LISTENER_AUDIT.md`。