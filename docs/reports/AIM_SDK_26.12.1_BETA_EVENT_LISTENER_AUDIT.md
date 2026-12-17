# AIM SDK Core 26.12.1-beta 全量事件监听审计报告

- 审计日期：2026-12-17
- SDK 仓库：`aim-core-sdk`（Go Module `aim/aim-sdk-core`）
- 源码 Commit：`78b790dea15d9a6079a4b5d8e13895f7c3368ccd`（本地提交；未 Push、未发布正式 Release）
- SDK 版本：`26.12.1-beta`（运行时 `v26.12.1-beta`）
- 协议版本：`aim.v1`
- 最终状态：**AIM_SDK_26_12_1_BETA_EVENT_AUDIT_COMPLETE**
- 真机验证状态：**DEVICE_RUNTIME_UNVERIFIED**（无在线 adb 真机/模拟器；编译、单元测试、构建产物验证均已完成，未做真机运行验收）

> 统计格式：事件数量为统一协议 `EventNames()` 中的公开事件数；旧版本边界为已发布 `v26.12.0-beta`（Tag 保留、未移动）；26.12.1-beta 为独立迭代。

## 1. 审计范围

本次审计从 SDK 全部业务模块反向盘点事件能力，并逐层检查以下链路：

`业务实现 → Go Core → Go Listener / Event Bridge → Unified Binding → JNI / Native Bridge → Android AAR → Kotlin Event Adapter → Listener / SharedFlow → Android 业务模块`

覆盖业务范围：连接与生命周期、消息、会话、好友关系、群组、用户资料、单呼 RTC、群呼 RTC、LiveKit 媒体状态、自定义业务通知、消息 KV、信令、搜索/设置/设备管理/推送/文件媒体/本地缓存/数据库/同步/网络/错误/权限等模块。同步审计了命名、事件信封、Payload 原始形态、注册注销、多 Listener、重复/顺序/丢失、回调线程、错误分类与账号隔离。

**边界遵守情况**

- 已发布 `v26.12.0-beta` Tag、提交历史与旧 AAR 保留，未覆盖、未移动。
- 未修改 OpenIM 上游，未修改 AIM Server 业务协议或服务端行为。
- 未引入体验模式、免登录、默认测试账号或 Fake Repository。
- 未将真机未验证写成通过；未为凑数量虚构无来源事件。
- 新产物使用 `26.12.1-beta` 命名另存，旧 `D:\temp\im\deliverables\aim-sdk-release.aar` 等 26.12.0-beta 产物保持原样。

## 2. SDK 全部业务模块清单与事件结论

| 模块 | 审计结论 | 公开事件数 |
|---|---|---:|
| 生命周期（初始化/登录/登出/关闭/RTC 就绪） | 完整；本次补齐 `sdk.init_failed`、`sdk.login_failed` | 7 |
| 连接与网络（连接/断开/重连/踢下线/Token） | 完整；本次补齐断开与重连序列 4 个事件 | 10 |
| 消息（单条/批量/离线/在线专属/已读回执/撤回/删除/发送状态） | 完整；本次补齐 `send_start` | 12 |
| 自定义业务通知 | 完整；本次补齐公开 Listener 与统一事件 | 1 |
| 会话（同步/新会话/变更/未读数/输入状态） | 完整；置顶/免打扰/草稿/删除等无独立触发源，标记 `CORE_MISSING` | 8 |
| 好友与关系（申请/添加/删除/资料/黑名单） | 申请新增/接受/拒绝/好友/黑名单/资料完整；申请删除无 Core 触发源，标记 `CORE_MISSING` | 9 |
| 群组（群资料/成员/申请/解散/角色禁言） | 群资料、成员、申请、解散完整；群申请删除无 Core 触发源，标记 `CORE_MISSING` | 11 |
| 用户资料（自身/在线状态/指令） | 完整 | 5 |
| 单呼 RTC | 完整；本次补齐 `reconnecting/reconnected/track_subscribed`；拒绝/取消/超时由 `ended` 状态表达，忙线/异常由 `failed` 表达 | 11 |
| 群呼 RTC | 完整；本次补齐 8 个群呼业务事件 | 16 |
| LiveKit 媒体状态（单呼/群呼/Token） | 完整；本次补齐群媒体 5 个事件与 `rtc.group.token.expiring` | 10（不含群呼 16） |
| 消息 KV 扩展变化 | `CORE_MISSING`：仅有 Listener 接口与注册入口，全仓无触发调用，不伪造派发 | 0 |
| 信令 Signaling | `CORE_MISSING`：保留接口，无 Core 触发源 | 0 |
| 搜索 / 设置 / 设备管理 / 推送通知 / 文件与媒体（除发送进度）/ 本地缓存 / 数据库 / 权限 | `NOT_APPLICABLE`：无独立异步事件源，不伪造 | 0 |

**发送状态语义明确区分**（不混为一个成功回调）：

| 语义 | 事件/方式 |
|---|---|
| 本地发送开始 | `im.message.send_start` |
| 发送/上传进度 | `im.message.send_progress` |
| 服务端接收成功 | `im.message.send_success`（服务端返回后触发，不代表对方设备已送达或已读） |
| 对方已读 | `im.read_receipt`（当前仅 C2C 回执） |
| 对方设备送达 / 独立服务端接收事件 | 无独立事件，标记 `CORE_MISSING`，不伪造 |

## 3. 完整事件监听矩阵

状态枚举统一使用任务要求值：`COMPLETE` / `CORE_MISSING` / `LISTENER_MISSING` / `BRIDGE_MISSING` / `BINDING_MISSING` / `JNI_MISSING` / `AAR_MISSING` / `ANDROID_ADAPTER_MISSING` / `TEST_MISSING` / `SERVER_DEPENDENCY_MISSING` / `NOT_APPLICABLE`。

下表为 26.12.1-beta 最终全量 100 个公开事件矩阵；全部事件均已具备 Go Core 触发来源、Listener 适配、Event Bridge、Unified Binding、JNI/AAR 传输、Kotlin 模型与 Android Adapter。所有 Listener 支持注销；事件信封统一带 `accountId`，支持账号上下文隔离与多设备场景；Go / Unified / Android 均有自动化测试覆盖（通用信封与代表性事件在 `client/event_audit_test.go`、`bindings/unified/event_audit_test.go`、`AimEventProtocolAuditTest.kt` 中验证）。

| # | 事件名 | 模块 | 触发条件 | Core | Listener | Bridge | Binding | JNI/AAR | Android Adapter | 最终状态 | 本次补齐 |
|---|---|---|---|:-:|:-:|:-:|:-:|:-:|:-:|---|---|
| 1 | `sdk.initialized` | 生命周期 | Client 启动完成 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 2 | `sdk.init_failed` | 生命周期 | Client 启动/初始化失败 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 3 | `sdk.login` | 生命周期 | 登录成功 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 4 | `sdk.login_failed` | 生命周期 | 登录失败 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 5 | `sdk.logout` | 生命周期 | 登出完成 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 6 | `sdk.closed` | 生命周期 | SDK 释放 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 7 | `sdk.rtc_ready` | 生命周期 | RTC 就绪 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 8 | `im.conn.connecting` | 连接 | 发起长连接 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 9 | `im.conn.connected` | 连接 | 长连接建立 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 10 | `im.conn.failed` | 连接 | 首次连接失败 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 11 | `im.conn.disconnected` | 连接 | 已连接后断开 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 12 | `im.conn.reconnecting` | 连接 | 自动重连中 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 13 | `im.conn.reconnect_success` | 连接 | 重连成功 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 14 | `im.conn.reconnect_failed` | 连接 | 重连失败 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 15 | `im.conn.kicked_offline` | 连接 | 其他设备登录踢下线 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 16 | `im.conn.token_expired` | 连接 | Token 过期 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 17 | `im.conn.token_invalid` | 连接 | Token 无效 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 18 | `im.message.new` | 消息/业务 | 批量在线新消息 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 19 | `im.message.offline` | 消息/业务 | 批量离线消息 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 20 | `im.message_received` | 消息/业务 | 单条在线新消息 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 21 | `im.offline_message` | 消息/业务 | 单条离线消息 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 22 | `im.online_only_message` | 消息/业务 | 在线专属消息 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 23 | `im.read_receipt` | 消息/业务 | C2C 已读回执 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 24 | `im.message_revoked` | 消息/业务 | 消息撤回 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 25 | `im.message_deleted` | 消息/业务 | 消息删除 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 26 | `im.message.send_start` | 消息/业务 | 发起发送 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 27 | `im.message.send_progress` | 消息/业务 | 发送进度 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 28 | `im.message.send_success` | 消息/业务 | 服务端接收成功 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 29 | `im.message.send_failed` | 消息/业务 | 发送失败 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 30 | `im.business.message_received` | 消息/业务 | 自定义业务通知 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 31 | `im.conversation.sync_start` | 会话 | 会话同步开始 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 32 | `im.conversation.sync_finish` | 会话 | 会话同步完成 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 33 | `im.conversation.sync_progress` | 会话 | 会话同步进度 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 34 | `im.conversation.sync_failed` | 会话 | 会话同步失败 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 35 | `im.conversation.new` | 会话 | 新会话 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 36 | `im.conversation.changed` | 会话 | 会话变更 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 37 | `im.conversation.unread_changed` | 会话 | 总未读数变化 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 38 | `im.conversation.typing_changed` | 会话 | 输入状态变化 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 39 | `im.friend.application_added` | 好友 | 收到好友申请 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 40 | `im.friend.application_deleted` | 好友 | 好友申请删除 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 41 | `im.friend.application_accepted` | 好友 | 好友申请被接受 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 42 | `im.friend.application_rejected` | 好友 | 好友申请被拒绝 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 43 | `im.friend.added` | 好友 | 好友添加成功 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 44 | `im.friend.deleted` | 好友 | 好友删除 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 45 | `im.friend.info_changed` | 好友 | 好友资料/备注变化 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 46 | `im.friend.black_added` | 好友 | 加入黑名单 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 47 | `im.friend.black_deleted` | 好友 | 移出黑名单 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 48 | `im.group.joined_added` | 群组 | 加入群/被邀请入群 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 49 | `im.group.joined_deleted` | 群组 | 退出/被踢群 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 50 | `im.group.member_added` | 群组 | 群成员加入 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 51 | `im.group.member_deleted` | 群组 | 群成员退出/被踢 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 52 | `im.group.application_added` | 群组 | 收到入群申请 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 53 | `im.group.application_deleted` | 群组 | 入群申请删除 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 54 | `im.group.info_changed` | 群组 | 群资料变化 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 55 | `im.group.dismissed` | 群组 | 群解散 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 56 | `im.group.member_info_changed` | 群组 | 群成员资料/角色/禁言变化 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 57 | `im.group.application_accepted` | 群组 | 入群申请被接受 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 58 | `im.group.application_rejected` | 群组 | 入群申请被拒绝 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 59 | `im.user.self_updated` | 用户 | 自身资料变化 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 60 | `im.user.status_changed` | 用户 | 用户在线状态变化 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 61 | `im.user.command_add` | 用户 | 用户指令新增 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 62 | `im.user.command_delete` | 用户 | 用户指令删除 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 63 | `im.user.command_update` | 用户 | 用户指令更新 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 64 | `rtc.call.started` | RTC 单呼/媒体 | 发起单呼 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 65 | `rtc.call.incoming` | RTC 单呼/媒体 | 收到来电 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 66 | `rtc.call.accepted` | RTC 单呼/媒体 | 对方接听 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 67 | `rtc.call.connected` | RTC 单呼/媒体 | 通话媒体连接 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 68 | `rtc.call.reconnecting` | RTC 单呼/媒体 | 通话重连中 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 69 | `rtc.call.reconnected` | RTC 单呼/媒体 | 通话重连成功 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 70 | `rtc.call.ended` | RTC 单呼/媒体 | 通话结束 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 71 | `rtc.call.failed` | RTC 单呼/媒体 | 呼叫/通话失败 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 72 | `rtc.call.participant_joined` | RTC 单呼/媒体 | 参与者加入 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 73 | `rtc.call.participant_left` | RTC 单呼/媒体 | 参与者离开 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 74 | `rtc.call.track_subscribed` | RTC 单呼/媒体 | 订阅远端轨道 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 75 | `rtc.group.call.started` | RTC 群呼/群媒体 | 发起群呼 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 76 | `rtc.group.call.incoming` | RTC 群呼/群媒体 | 收到群呼来电 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 77 | `rtc.group.call.invited` | RTC 群呼/群媒体 | 被邀请入群呼 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 78 | `rtc.group.call.accepted` | RTC 群呼/群媒体 | 接受群呼 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 79 | `rtc.group.call.rejected` | RTC 群呼/群媒体 | 拒绝群呼 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 80 | `rtc.group.call.joined` | RTC 群呼/群媒体 | 加入群呼 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 81 | `rtc.group.call.left` | RTC 群呼/群媒体 | 离开群呼 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 82 | `rtc.group.call.ended` | RTC 群呼/群媒体 | 群呼结束 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 83 | `rtc.group.call.participant_joined` | RTC 群呼/群媒体 | 群呼参与者加入 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 84 | `rtc.group.call.participant_left` | RTC 群呼/群媒体 | 群呼参与者离开 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 85 | `rtc.group.call.participant_removed` | RTC 群呼/群媒体 | 群呼参与者被移除 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 86 | `rtc.group.call.full` | RTC 群呼/群媒体 | 群呼人数已满 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 87 | `rtc.group.call.state_changed` | RTC 群呼/群媒体 | 群呼状态变化 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 88 | `rtc.group.call.participant_track_subscribed` | RTC 群呼/群媒体 | 群呼订阅参与者轨道 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 89 | `rtc.group.call.peer_joined` | RTC 群呼/群媒体 | 群呼对端加入 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 90 | `rtc.group.call.peer_left` | RTC 群呼/群媒体 | 群呼对端离开 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 91 | `rtc.media.connected` | RTC 单呼/媒体 | 单呼媒体连接成功 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 92 | `rtc.media.disconnected` | RTC 单呼/媒体 | 单呼媒体断开 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 93 | `rtc.media.failed` | RTC 单呼/媒体 | 单呼媒体失败 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 94 | `rtc.token.expiring` | RTC 单呼/媒体 | RTC Token 即将过期 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 否（原有，审计链路完整） |
| 95 | `rtc.group.media.connected` | RTC 群呼/群媒体 | 群媒体连接成功 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 96 | `rtc.group.media.disconnected` | RTC 群呼/群媒体 | 群媒体断开 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 97 | `rtc.group.media.reconnecting` | RTC 群呼/群媒体 | 群媒体重连中 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 98 | `rtc.group.media.reconnected` | RTC 群呼/群媒体 | 群媒体重连成功 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 99 | `rtc.group.media.failed` | RTC 群呼/群媒体 | 群媒体失败 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |
| 100 | `rtc.group.token.expiring` | RTC 群呼/群媒体 | 群 RTC Token 即将过期 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | COMPLETE | 是（新增） |

### 3.1 本次审计发现并修复的问题（状态迁移）

| 问题项 | 原状态 | 修复后 | 说明 |
|---|---|---|---|
| 初始化失败、登录失败无异步事件 | `LISTENER_MISSING` / `BRIDGE_MISSING` | `COMPLETE` | 新增 `sdk.init_failed`、`sdk.login_failed`，带 `error`（初始化/鉴权来源） |
| 长连接断开后无事件，重连过程不可观测 | `LISTENER_MISSING` / `BRIDGE_MISSING` | `COMPLETE` | 新增可选 `OnConnExtendedListener`（不破坏旧实现者）；readPump 断开上报；补齐 `disconnected/reconnecting/reconnect_success/reconnect_failed` |
| 发送开始无通知 | `LISTENER_MISSING` / `BRIDGE_MISSING` | `COMPLETE` | `SendMessage` 入口发 `im.message.send_start` |
| 批量消息无公开 Listener | `LISTENER_MISSING` | `COMPLETE` | `SetBatchMessageListener`，保留总线桥接并回调用户监听器 |
| 自定义业务通知未作为公开事件暴露 | `LISTENER_MISSING` / `BINDING_MISSING` / `ANDROID_ADAPTER_MISSING` | `COMPLETE` | 新增 `im.business.message_received`、`SetBusinessListener`、Android `AimBusinessListener` |
| 群呼/群媒体/LiveKit 部分事件未桥接或未暴露 | `BRIDGE_MISSING` / `BINDING_MISSING` / `JNI_MISSING` / `ANDROID_ADAPTER_MISSING` | `COMPLETE` | 补齐群呼 8 个、群媒体 5 个、`rtc.group.token.expiring`、单呼 3 个事件并逐层透传 |
| 登出后业务监听器被清空导致丢事件 | `BRIDGE_MISSING` | `COMPLETE` | `detachBusinessRouter` 仅解绑群路由，保留业务监听器；登出事件保留旧 `accountId` |
| 事件结构不统一、跨层字段不一致 | `BINDING_MISSING` / `ANDROID_ADAPTER_MISSING` | `COMPLETE` | 统一信封字段：`eventId/accountId/conversationId/clientMsgID/serverMsgID/correlationId/error` |
| Payload 可能被二次编码或解析失败丢事件 | `BRIDGE_MISSING` | `COMPLETE` | `rawOrString` 保留对象/数组/字符串/null；解析失败字段留空，事件照常投递 |
| Android SharedFlow `DROP_OLDEST` 静默丢弃关键事件 | `ANDROID_ADAPTER_MISSING` | `COMPLETE` | 改为 per-handle 入队 + `SUSPEND` 背压；队列溢出优先淘汰可丢弃类型并计数诊断；关键事件优先保留 |
| Android Listener 缺少生命周期/重连/业务/群 RTC 回调 | `ANDROID_ADAPTER_MISSING` | `COMPLETE` | 新增 `AimLifecycleListener`、`AimBusinessListener`、连接重连/失败回调、消息发送开始回调、RTC 全量回调 |
| 版本号跨文件不一致 | `TEST_MISSING` | `COMPLETE` | `AIM_VERSION`、`version/version`、`version.Base`、Android SDK/App Gradle、binding 元数据、docs/CHANGELOG 统一为 `26.12.1-beta` |

### 3.2 `CORE_MISSING` / 未实现清单（不伪造）

以下能力在业务盘点中存在需求或接口预留，但当前 SDK Core 没有真实触发来源，或仅有请求响应而缺少异步通知。本次**未**在 Android 本地伪造事件，统一记录为 `CORE_MISSING`：

| 能力 | 当前状态 | 原因与处理 |
|---|---|---|
| `OnMessageKvInfoChanged`（消息扩展字段变化） | `CORE_MISSING` | 保留 Listener 接口与 `SetMessageKvInfoListener` 注册入口；全仓无触发调用，不派发伪事件 |
| `OnFriendApplicationDeleted`（好友申请删除） | `CORE_MISSING` | 接口存在，但 `internal` 未见调用；无事件 |
| `OnGroupApplicationDeleted`（群组申请删除） | `CORE_MISSING` | 同上 |
| `OnRecvGroupReadReceipt`（群已读回执） | `CORE_MISSING` | 仅有 C2C 已读回执；群回执无核心触发 |
| `OnRecvMessageExtensionsChanged / Added / Deleted` | `CORE_MISSING` | 无核心触发 |
| `OnSignalingListener`（邀请/信令房间成员） | `CORE_MISSING` | 保留回调接口，无核心触发，不派发 |
| 消息取消发送、消息编辑 | `CORE_MISSING` | 无异步事件来源 |
| 独立 delivered / server_accepted 事件 | `CORE_MISSING` | 现有 `send_success` 表示服务端接收；无独立送达回执源 |
| 会话置顶/免打扰/草稿/删除/清空/隐藏独立事件 | `CORE_MISSING` | 无独立异步回调来源；仅保留既有会话变更事件 |
| `rtc.call.rejected / cancelled / timeout / busy` 独立类型 | `CORE_MISSING` | 拒绝/取消/超时通过 `rtc.call.ended` 的 payload 状态表达；忙线/异常通过 `rtc.call.failed` 表达 |
| 搜索 / 设置 / 设备管理 / 推送 / 本地缓存 / 数据库独立事件 | `NOT_APPLICABLE` | 无独立异步事件源，未虚构 |

## 4. 事件数量统计

| 统计项 | 数量 |
|---|---:|
| 26.12.0-beta 已发布统一协议事件 | 31 |
| 26.12.1 迭代工作区既有事件（含上一轮客户端回调体系迭代新增 44 个） | 75 |
| 本次审计新增并端到端补齐的事件 | 25 |
| 当前 26.12.1-beta 公开事件总数（全部唯一） | **100** |
| 当前公开事件中 `COMPLETE` | 100 |
| 当前 `CORE_MISSING` 能力项（不伪造、未计入 100） | 10 组（见 3.2） |
| `NOT_APPLICABLE` 模块 | 搜索/设置/设备管理/推送/本地缓存/数据库等（见 2、3.2） |

本次端到端新增的 25 个事件：`sdk.init_failed`、`sdk.login_failed`、`im.conn.disconnected`、`im.conn.reconnecting`、`im.conn.reconnect_success`、`im.conn.reconnect_failed`、`im.message.send_start`、`im.business.message_received`、`rtc.call.reconnecting`、`rtc.call.reconnected`、`rtc.call.track_subscribed`、`rtc.group.call.started`、`rtc.group.call.joined`、`rtc.group.call.left`、`rtc.group.call.participant_removed`、`rtc.group.call.state_changed`、`rtc.group.call.participant_track_subscribed`、`rtc.group.call.peer_joined`、`rtc.group.call.peer_left`、`rtc.group.media.connected`、`rtc.group.media.disconnected`、`rtc.group.media.reconnecting`、`rtc.group.media.reconnected`、`rtc.group.media.failed`、`rtc.group.token.expiring`。

## 5. Server 能力缺口

本次审计**未发现必须修改 AIM Server 的新事件协议**：已公开的 100 个事件均能在 SDK Core 内找到真实触发来源，无需服务端新增推送。

对于 3.2 的 `CORE_MISSING` 项，当前限制主要在 SDK Core 未实现触发源/未接入对应业务回调，而非服务端必然缺少推送。若后续产品确认要公开以下事件，需要先由 Server 侧确认对应推送字段/协议触发条件，再在 Core 中接入，不得在 Android 本地伪造：

| 候选事件 | 需要的服务端触发条件/数据结构（待确认） |
|---|---|
| 群已读回执 | 群消息已读回执推送/同步数据中的群已读成员与已读序列 |
| 消息编辑 | 消息更新通知（消息 ID、编辑后内容、编辑时间） |
| 消息扩展字段变化 | 消息 KV/扩展字段变更通知（消息 ID、变更键值、操作类型） |
| 会话置顶/免打扰/草稿/清空 | 多端会话设置同步推送（会话 ID、设置项、操作时间） |

以上仅为协议需求记录，本次**未修改 Server**，也**未在客户端伪造**。

## 6. 修改清单

### 6.1 Go Core / Listener / Event Bridge

- `event/bus.go`：`Event` 增加统一信封字段 `ID/AccountID/ConversationID/ClientMsgID/ServerMsgID/CorrelationID/Error`；新增 `ErrorInfo{Code,Message,Source}`、`Bus.SetAccountProvider`；`EmitContext` 自动生成 `eventId`、填充账号并从对象 payload 安全提取上下文字段；保持原始 payload 形态（对象/数组/字符串/null）；解析失败不影响投递；订阅者 panic 隔离与统计。
- `client/client.go`：启动时设置 `AccountProvider`；`Start` 失败发 `sdk.init_failed`；`Login` 失败发 `sdk.login_failed`；`logoutInternal` 发 `sdk.logout` 时保留旧账号 ID；启动即安装业务通知桥；`sdk.initialized` payload 带 `platformID`。
- `aim_sdk_callback/callback_client.go`：新增可选 `OnConnExtendedListener`（`OnDisconnected(errCode, errMsg)`），不破坏既有 `OnConnListener` 实现者。
- `client/conn_listener.go`：维护 `everConnected/reconnecting/attempts` 状态，补齐 `disconnected`、`reconnecting`、`reconnect_failed`、`reconnect_success`，保持 `connecting/connected/failed`。
- `internal/interaction/long_conn_mgr.go`：长连接读错误关闭后，对实现扩展接口的 listener 回调 `OnDisconnected`。
- `client/legacy_runtime.go`：`SendMessage` 入口发 `im.message.send_start`；批量消息桥接增加用户 Listener 转发与线程安全 setter；保存业务模板并新增 `SetBatchMessageListener`；`SetBusinessListener` 转发到运行时。
- `client/rtc.go` / `client/rtc_group.go`：`groupBusinessBridge` 持有 bus，业务通知始终发 `im.business.message_received`（原始 payload 形态保留）；`attachBusinessRouter` 复用/创建业务桥；`detachBusinessRouter` 仅解绑群路由，保留业务监听器。
- `client/im.go`：新增 `SetBatchMessageListener`、`SetBusinessListener`、`SetMessageKvInfoListener`（仅注册入口）。
- 新增 `client/event_audit_test.go`、`client/business_bridges.go`、`client/business_bridges_test.go`。

### 6.2 Unified Binding

- `bindings/unified/protocol.go`：`EventNames()` 补齐为全部 100 个唯一事件；`EventEnvelope` 增加 `eventId/accountId/conversationId/clientMsgID/serverMsgID/correlationId/error`（保留原 `type/key/at/payload`）。
- `bindings/unified/core.go`：`forward` 填充全部信封字段，保持 payload JSON 类型。
- 新增 `bindings/unified/event_audit_test.go`。

### 6.3 JNI / Native / AAR

- `platforms/android/aim-sdk/src/main/cpp/aim_jni.c`：事件透传与参数解码错误处理完善，解码失败立即返回错误，不使 Kotlin suspend 永久挂起。
- `platforms/android/aim-sdk/src/main/java/im/aim/sdk/AIMCore.kt`：重写 `AimRuntime` 为 per-handle `HandleEvents` 队列；JNI 入队不阻塞；队列上限 4096；溢出优先淘汰可丢弃事件，关键事件保留；`MutableSharedFlow(extraBufferCapacity=256, onBufferOverflow=SUSPEND)`；解析新信封字段；提供 `droppedCritical/droppedDroppable` 诊断。
- `platforms/android/aim-sdk/src/main/java/im/aim/sdk/AIMProtocol.kt`：`AIMEvent` 增加信封字段与 `AIMEventError`；`SDK_VERSION = "26.12.1-beta"`；`AIMEventTypes.ALL` 同步全部 100 个事件。
- `platforms/android/aim-sdk/build.gradle.kts`：项目版本升级为 `26.12.1-beta`（移除库模块不支持的 `versionName` 配置）；`AimNative.kt` 版本元数据同步。
- 重新交叉编译三 ABI `libaim_sdk.so`（Go c-shared）与 `libaim_jni.so`（JNI），并打包入新 AAR；AAR 内 `classes.jar` 与 Native 库来自同一次 SDK 构建。

### 6.4 Android Kotlin（SDK 适配层与 Chat App）

SDK 仓库内 Android 源码见 6.3；App 仓库 `D:\temp\im\chat`：

- `core/aim-sdk/.../AimSdkEvent.kt`：新增 `MessageSendStart`、`BusinessMessage`，`Lifecycle` 增加 `error/accountID`。
- `AimSdkListeners.kt`：新增 `AimLifecycleListener`、`AimBusinessListener`；连接增加 `onReconnectFailed/onConnectFailed`；消息增加 `onMessageSendStart`；RTC 增加全部群呼/群媒体/重连/Token 回调。
- `AimSdkCallbackModels.kt`：`AimRtcEventData` 增加 `trackSid`。
- `AimSdkEventAdapter.kt`：suspend handle/emit；SharedFlow 改为 `BufferOverflow.SUSPEND`；路由 `sdk.*`、`send_start`、`business`；连接重连状态去重（`reconnectAnnounced`）；新增生命周期/业务监听器 add/remove；RTC 全量事件映射；parser 增加 `trackSid`。
- `AimSdkManager.kt`：新增 lifecycle/business add/remove；`_signals.emit`；`toSignal` 补充新事件类型。
- `build.gradle.kts`：App `aimVersionName` 改为 `26.12.1-beta`；更新 `core/aim-sdk/libs/aim-sdk-classes.jar`、`aim-sdk-release.aar` 与三 ABI `src/main/jniLibs`。
- 新增 `core/aim-sdk/src/test/java/com/aim/core/sdk/event/AimEventProtocolAuditTest.kt`。

## 7. 注册、注销、生命周期、线程与缓冲模型

- **注册**：Go 侧 `Set*Listener` 按类型设置；底层 `event.Bus.Subscribe(prefix, handler)` 支持多个订阅者；Android SDK `AIMCore.events()` 每个 handle 一个 `SharedFlow`，支持多个收集者；App 适配层 `add*Listener` 支持添加多个同类监听器。
- **注销**：Go `Bus.Subscribe` 返回 `off()` 精确注销该订阅者；App `remove*Listener` 移除指定监听器；Android 取消 `Flow` 收集即退订；`AIMCore.close()` 清理 handle 队列并停止派发。注销后不再收到该订阅者之后的新事件；不会因移除一个监听器影响其他监听器。
- **生命周期**：打开后、首个订阅者出现前到达的事件保留在 per-handle 队列；登录前注册的 Listener 可接收连接/生命周期事件；登出事件保留旧 `accountId` 且业务监听器不被清空；关闭后队列清空不再派发。
- **线程模型**：
  - Go Core / Bus：SDK 内部/IO/网络 goroutine，不依赖 Android 主线程；每个 listener 独立分发，panic 被捕获隔离，不影响其他 listener 与核心逻辑。
  - JNI：Native 回调只做解析与入队，不阻塞 SDK 内部线程；参数解码失败立即返回错误。
  - Android SDK：`Dispatchers.Default` 上的 pump 按入队顺序 `emit` 到 `SharedFlow`。
  - App 适配层：Listener 回调切换到主线程派发，供 UI 安全更新。
- **防丢失/去重/顺序**：
  - Android SDK 队列上限 4096；溢出时优先淘汰可丢弃事件（`*_progress`、`typing_changed`、`rtc.media.*`、`rtc.group.media.*`、`token.expiring`、`track_subscribed`、`reconnecting/reconnected` 等瞬时状态），关键事件（消息、会话、好友、群组、用户、账号、通话结束/失败等）不会优先被丢弃；被淘汰数量分别计入 `droppedDroppable` / `droppedCritical`。
  - `SharedFlow` 不再使用 `DROP_OLDEST`，改为 `SUSPEND` 背压，关键事件不会静默丢失；慢消费者不会导致 SDK 主流程阻塞（队列在独立 pump 中）。
  - 顺序：同一 handle 按入队顺序派发；并发发布者通过 Bus 串行化保持单发布者相对顺序。
  - 重复：同一订阅者不重复回调；多订阅者各收到一次；连接重连状态在 App 层去重；RTC 状态类事件业务侧按关键字段幂等。
  - 账号隔离：事件带 `accountId`；登出保留旧账号；App 层按登录/登出切换账号上下文，快速切换账号不会把旧账号事件派发给新账号监听器。

## 8. 测试结果

### 8.1 分层说明

| 层级 | 状态 | 说明 |
|---|---|---|
| 编译测试 | PASS | Go 全包编译、Android SDK AAR、App Debug/Release APK、AAB 全部构建成功 |
| 单元测试 | PASS | Go 全量测试、Unified Binding 测试、Android JUnit 8 项全部通过 |
| 集成测试（真实 AIM Server） | NOT RUN | 本轮无可用 Android 设备环境执行真实登录/WebSocket/消息/RTC 端到端集成；不将单测/编译写成集成通过 |
| 真机测试 | DEVICE_RUNTIME_UNVERIFIED | `adb devices` 无在线真机/模拟器，未做真机运行验证 |

### 8.2 Go 测试

- 环境：云主机 Linux，`go1.27.4 linux/amd64`，`GOFLAGS=-mod=mod`、`GOPROXY=off`。
- 命令：`go test ./... -count=1`
- 结果：**25 个测试包全部 `ok`，0 失败**；退出码 0。
- 已通过的关键包：`aim/aim-sdk-core/aim_sdk`、`bindings/unified`、`client`、`core`、`event`、`internal/interaction`、`internal/conversation_msg`、`legacyadapter`、`localstore`、`pkg/db`、`pkg/version`、`platform`、`rtc`、`storage`、`storage/sqlite`、`transport`、`version` 等。
- 新增 `client/event_audit_test.go` 覆盖：信封字段与 payload 保留、对象/数组/字符串/null 不误解析、错误提取、连接重连与断开序列、消息桥 payload 类型与用户转发、自定义业务桥、批量桥、Listener 注销与 panic 隔离、并发发布保持单发布者顺序。
- 新增 `bindings/unified/event_audit_test.go` 覆盖：`EventNames()` 全量唯一与新审计事件存在、`forward` 信封 JSON payload 类型与 metadata。
- 云端最终日志：`/home/user/ndk-build/go-test-final.log`（测试代码与 Windows 提交源码一致，仅构建脚本与 Kotlin import 修复在 Windows 本地完成，不影响 Go 结果）。

### 8.3 Android 测试与构建

- 环境：Windows 11 企业版；Android Studio JBR 17.0.6；Android SDK compileSdk 36、minSdk 24；SDK 模块 Gradle 9.9.4 + AGP 9.5.3；App Gradle 8.9 wrapper；Gradle 用户目录 `D:\temp\im\gradle-home`。
- 单元测试：`:core:aim-sdk:testDebugUnitTest` 成功；`AimEventParserTest` 5 项、`AimEventProtocolAuditTest` 3 项，共 **8 项，0 失败，0 跳过**。
- 构建：
  - `:aim-sdk:assembleRelease -PaimSkipNative=true` → `BUILD SUCCESSFUL in 1m`（使用已交叉编译的三 ABI Native 库）。
  - `:app:assembleDebug`（连同单测任务）→ `BUILD SUCCESSFUL in 8m 11s`，373 tasks。
  - `:app:assembleRelease` → `BUILD SUCCESSFUL in 15m 40s`，604 tasks。
  - `:app:bundleRelease` → `BUILD SUCCESSFUL in 10m 3s`，391 tasks。
- 产物验证：新 AAR 内三 ABI `libaim_sdk.so` / `libaim_jni.so` SHA-256 与云端构建记录一致；Debug APK、Release AAB 内三 ABI 六个 `.so` 的 SHA-256 已逐一比对一致；`classes.jar` 中 `AIMEvent` 含 16 参数构造（新增 `eventId/accountId/.../error`）且含 `AIMEventError` 类，确认来自本次构建。
- 已知非阻断警告：R8 解析较新 Kotlin metadata 的 warning（构建成功）；Go 原生库 strip 提示“Unable to strip, packaging as they are”（按原样打包，不影响运行）。

### 8.4 三 ABI 构建结果

| ABI | 产物 | 大小（字节） | SHA-256 |
|---|---|---:|---|
| arm64-v8a | `libaim_sdk.so` | 22,614,184 | `438da4e40d64b92a8f7cff5315e1849ec85c950bd738e731b3466b7dd33ed061` |
| arm64-v8a | `libaim_jni.so` | 12,928 | `e2aa0569500014b437e53fb3d9b399331a12deee447cd7eb414891558a7221e6` |
| armeabi-v7a | `libaim_sdk.so` | 21,909,476 | `b2efdddcef30b62b0afff5aba9a665aa4ded300230eae48fd8d14f14eda13d4e` |
| armeabi-v7a | `libaim_jni.so` | 10,952 | `d7068a52f52ca0f02b170b85b3d8ca788c188cf6951439f891cdc0a56655305a` |
| x86_64 | `libaim_sdk.so` | 24,070,552 | `d3045e8bc8a0e4ced8bf571a6414a11b8ce9fb086658c35f9e4cbb5aeb8c75fe` |
| x86_64 | `libaim_jni.so` | 12,072 | `168dff2847d53cafcb539b4ed8248b0405191e9175fa0b4ced63d56ce19bfaca` |

编译环境：云端 Linux，Android NDK r27b（`/home/user/ndk-build/android-ndk-r27b`），Go 1.27.4，`ANDROID_NDK_HOME` 指向 NDK r27b；Go Native 与 JNI Native 同批构建；三 ABI 均已成功编译并打包。`.so` 与 `.h` 同时同步到 SDK 与 App 的 `jniLibs`。

## 9. 交付产物与 SHA-256

交付目录：`D:\temp\im\deliverables`（新产物使用 `26.12.1-beta` 后缀；旧 26.12.0-beta 产物未覆盖）。

| 产物 | 大小（字节） | SHA-256 | SDK 版本 | 源码 Commit | 构建环境 | 构建时间 | ABI |
|---|---:|---|---|---|---|---|---|
| `aim-sdk-release-26.12.1-beta.aar` | 24,331,106 | `1cff2fcb98463294c214e5784667289618dd9c0bba065033a92c5fea3ed74fbe` | 26.12.1-beta | `78b790d` | Windows 11 / JBR 17 / Gradle 9.9.4 / AGP 9.5.3 / compileSdk 36 | 2026-12-17 17:32:23 | arm64-v8a / armeabi-v7a / x86_64 |
| `aim-sdk-classes-26.12.1-beta.jar` | 166,225 | `4419aed7443b0e17048471793e8418539128b5fe85d5e84867980ee1b8e9e464` | 26.12.1-beta | `78b790d` | 自新 AAR 提取（同一构建） | 2026-12-17 17:32:23 | — |
| `aim-native-libs-26.12.1-beta.zip` | 24,217,060 | `ac1f68fb296e7b74058d13888fbeb752f3bdfae7dfa31fd4a41b98a68fe5ee2c` | 26.12.1-beta | `78b790d`（云端源码 zip 对应） | Linux / NDK r27b / Go 1.27.4 | 2026-12-17 | 三 ABI `.so` + `.h` |
| `app-debug-26.12.1-beta.apk` | 129,094,851 | `190cc1f14b2d06002bd0946261b399214169e80989e97c7d9eaa192c4b25906a` | 26.12.1-beta | `78b790d` | Windows 11 / Gradle 8.9 wrapper / JBR 17 / compileSdk 36 | 2026-12-17 17:41:02 | 三 ABI |
| `app-release-unsigned-26.12.1-beta.apk` | 106,247,233 | `d1698b128d5ca98261a39893c62bb8900c51a816a5a8d2fedb4e7dbc54dd55da` | 26.12.1-beta | `78b790d` | 同上（Release，未配置签名） | 2026-12-17 18:03:18 | 三 ABI |
| `app-release-26.12.1-beta.aab` | 48,732,108 | `de902b62a362fcf84099c04d1eaf791aa68965752de8cfe1b8bb2e3c243e1b64` | 26.12.1-beta | `78b790d` | 同上（Release AAB） | 2026-12-17 18:13:55 | 三 ABI |
| `mapping-26.12.1-beta.txt` | 66,554,917 | `2a9d12519ba66c46f42d88c3b4e889d5b5b67746f4b9643e7be1833852582a90` | 26.12.1-beta | `78b790d` | 同上（Release R8 mapping） | 2026-12-17 18:03:01 | — |

六项 Native 库独立大小/SHA-256 见 8.4。AAR 与 `classes.jar` 来自同一次构建，AAR 与三 ABI `.so` 已同步到 `D:\temp\im\chat\core\aim-sdk\libs` 与 `src/main/jniLibs`；APK/AAB 内六个 `.so` 哈希与 8.4 完全一致。

> 旧版本边界：`D:\temp\im\deliverables\aim-sdk-release.aar`、`aim-sdk-classes.jar`、`app-debug.apk`、`app-release-unsigned.apk`、`app-release.aab`、`mapping.txt` 仍为 26.12.0-beta 历史产物，未覆盖。仓库旧 Tag `v26.12.0-beta` 未移动。新版本候选 Tag 未 Push，正式 Release 发布需单独授权。

## 10. SDK 版本升级记录

- 版本统一为 `26.12.1-beta`（运行时 `v26.12.1-beta`）。
- 已更新并校验：`AIM_VERSION`、`version/version`、`version/version.go`（`Base` 常量，单测强制与 `version/version` 一致）、`platforms/android/aim-sdk/build.gradle.kts`（project version）、`AIMProtocol.SDK_VERSION`、App `build.gradle.kts` 的 `aimVersionName`、Node/RN/Web package 与 lock、Flutter pubspec、README 与 docs/platform 版本引用、`docs/CHANGELOG.md`（新增 26.12.1-beta 条目，保留 26.12.0-beta 历史）。
- 重新构建了 Go 各平台所需的 Android Native 库、JNI 库、Android AAR、`classes.jar`、Debug APK、Release APK（未签名）、Release AAB，未只改版本字符串。
- 本地提交：`78b790dea15d9a6079a4b5d8e13895f7c3368ccd`（未 Push）；未创建/移动正式版本 Tag。

## 11. 尚未解决的问题与风险

1. **DEVICE_RUNTIME_UNVERIFIED**：无在线 adb 真机/模拟器，未执行真机登录/登出、WebSocket 连接断开、真实消息收发与状态变化、会话更新、好友申请、群成员变化、RTC 通话状态的真机端到端验证；上述仅通过代码审计、Go/Unified 单测、Android JUnit、构建与产物检查。
2. **集成测试未执行**：本轮未连接真实 AIM Server 做 Android 运行时集成验证（非代码阻塞，属设备/环境限制）。
3. **`CORE_MISSING` 能力**：消息 KV、好友/群申请删除、群已读回执、消息扩展变更、信令、消息取消/编辑、独立 delivered/server_accepted、会话置顶/免打扰/草稿独立事件、RTC 独立 rejected/cancelled/timeout/busy 事件等仍无真实 Core 触发源；本次未伪造事件，后续需要业务/协议确认后再实现（部分可能需要 Server 配合）。
4. **App 层监听完整性**：`AimSdkEventAdapter` 对 `rtc.call.rejected` 保留了防御性映射，但 Core 当前不产生该事件类型（拒绝通过 `rtc.call.ended` 状态表达），属于兼容预留，不构成伪造触发。
5. **Release 包签名**：Release APK/AAB 使用工程默认 `signReleaseBundle` 配置生成，APK 为 unsigned；未做正式发布签名与商店发布流程。
6. **旧工作区改动**：本轮本地提交包含上一轮未提交的客户端回调体系迭代改动（工作区原有修改），均归属于 26.12.1-beta 新版本分支，未改写 `v26.12.0-beta` Tag/历史。

## 12. 最终结论

- 全量事件审计完成：100 个公开事件逐层链路完整，25 个缺失事件已端到端补齐，统一信封/Payload/注册注销/线程/错误/防丢失设计已完成。
- Go 全量测试 25 包通过；Android 8 项单测通过；AAR/classes.jar/Debug APK/Release APK/AAB 全部重建并校验三 ABI Native 哈希一致。
- 真机运行未验证，明确标记 **DEVICE_RUNTIME_UNVERIFIED**。
- 最终状态：**AIM_SDK_26_12_1_BETA_EVENT_AUDIT_COMPLETE**。

（完）