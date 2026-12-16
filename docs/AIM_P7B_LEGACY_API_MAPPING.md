# AIM P7-B 旧 API 与新 Client 映射表

> 口径：P7-A 审计的 136 个 `aim_sdk` 包级业务 API（不含 `LoginMgr` 方法和 4 个辅助导出 `Invoke`/`MethodKind`/`NewLoginMgr`/`CheckResourceLoad`）。完整签名见 `aim_sdk/testdata/p7b_public_api.golden.txt`（140 行 = 136 业务 + 4 辅助），注册表清单见 `aim_sdk/testdata/p7b_invoke_registry.golden.txt`（128 项）。
>
> **兼容策略**：P7-B 不改 `aim_sdk` 任何导出函数签名、不改 `zz_invoke_registry.go`、不改 `sdk_struct` JSON tag、不改 `aim_sdk_callback`。旧包级 API 仍是默认 Legacy Adapter，内部使用旧全局 `aim_sdk.UserForSDK`/`LoginMgr`。新 `client.Client` 每个实例持有独立 `*aim_sdk.LoginMgr`（经 `IMRuntime` 接口），不读写 `UserForSDK` 全局单例；已门面化的接口走 typed `Client.IM()`，其余通过统一 `IMRuntime` 边界保留后续迁移空间，未在本阶段扩大迁移面。
>
> **委托状态（P7-B 收口落地）**：`aim_sdk.Delegate`（5 方法）+ 实例级 `LoginMgr.SetDelegate` + `legacyadapter.Adapter.Attach/Detach`。已实际委托 5 个：`GetLoginStatus`、`GetLoginUserID`、`SendMessage`、`GetAdvancedHistoryMessageList`、`GetAllConversationList`。委托是**opt-in**且带 `ok` 回退：未 Attach、Client 未登录、或参数形式超出托管条件时，一律 `ok=false` 走回原遗留实现，旧调用方无需改代码。其余 API 未委托的原因见每行说明与 `reports/AIM_P7B_FINAL_ACCEPTANCE_REPORT.md` 第 6 节。

| # | API | 源文件 | 职责（P7-A） | P7-B 委托/映射路径 |
|---:|---|---|---|---|
| 1 | `GetAllConversationList` | `conversation_msg.go` | 查询会话列表/会话详情 | Client.IM().Conversations(ctx) |
| 2 | `GetConversationListSplit` | `conversation_msg.go` | 查询会话列表/会话详情 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 3 | `GetOneConversation` | `conversation_msg.go` | 查询会话列表/会话详情 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 4 | `GetMultipleConversation` | `conversation_msg.go` | 查询会话列表/会话详情 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 5 | `SetConversation` | `conversation_msg.go` | 会话属性/草稿/隐藏设置 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 6 | `HideConversation` | `conversation_msg.go` | 会话属性/草稿/隐藏设置 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 7 | `SetConversationDraft` | `conversation_msg.go` | 会话属性/草稿/隐藏设置 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 8 | `GetTotalUnreadMsgCount` | `conversation_msg.go` | 查询未读消息总数 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 9 | `GetAtAllTag` | `conversation_msg.go` | 获取 @全体成员 标签 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 10 | `CreateAdvancedTextMessage` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 11 | `CreateTextAtMessage` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 12 | `CreateTextMessage` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | IMRuntime.CreateTextMessage（Client.IM().SendTextMessage 内部使用） |
| 13 | `CreateLocationMessage` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 14 | `CreateCustomMessage` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 15 | `CreateQuoteMessage` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 16 | `CreateAdvancedQuoteMessage` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 17 | `CreateCardMessage` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 18 | `CreateVideoMessageFromFullPath` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 19 | `CreateImageMessageFromFullPath` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 20 | `CreateSoundMessageFromFullPath` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 21 | `CreateFileMessageFromFullPath` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 22 | `CreateImageMessage` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 23 | `CreateImageMessageByURL` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 24 | `CreateSoundMessageByURL` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 25 | `CreateSoundMessage` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 26 | `CreateVideoMessageByURL` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 27 | `CreateVideoMessage` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 28 | `CreateFileMessageByURL` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 29 | `CreateFileMessage` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 30 | `CreateMergerMessage` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 31 | `CreateFaceMessage` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 32 | `CreateForwardMessage` | `conversation_msg.go` | 构造消息对象（返回消息 JSON 字符串） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 33 | `GetConversationIDBySessionType` | `conversation_msg.go` | 按会话类型与目标生成会话 ID | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 34 | `SendMessage` | `conversation_msg.go` | 发送单聊/群聊消息 | **已委托**：`Delegate.SendMessage` → `Client.IM().SendMessage`；仅当 `offlinePushInfo` 为空/`{}`/`null` 且 `isOnlineOnly=false` 时接管，否则 `ok=false` 交回遗留实现 |
| 35 | `SendMessageNotOss` | `conversation_msg.go` | 发送单聊/群聊消息 | Legacy Adapter；语义由 IMRuntime.SendMessage 边界约束 |
| 36 | `FindMessageList` | `conversation_msg.go` | 搜索本地消息/会话 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 37 | `GetAdvancedHistoryMessageList` | `conversation_msg.go` | 分页查询历史消息 | **已委托**：`Delegate.HistoryMessages` → `Client.IM().HistoryMessages`；仅 `viewType==0` 时接管，其余 `ok=false` 交回遗留实现 |
| 38 | `GetAdvancedHistoryMessageListReverse` | `conversation_msg.go` | 分页查询历史消息 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 39 | `RevokeMessage` | `conversation_msg.go` | 撤回消息 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 40 | `TypingStatusUpdate` | `conversation_msg.go` | 输入状态/Typing 同步 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 41 | `MarkConversationMessageAsRead` | `conversation_msg.go` | 标记消息已读 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 42 | `MarkAllConversationMessageAsRead` | `conversation_msg.go` | 标记消息已读 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 43 | `MarkMessagesAsReadByMsgID` | `conversation_msg.go` | 标记消息已读 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 44 | `DeleteMessageFromLocalStorage` | `conversation_msg.go` | 删除/清理消息或会话 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 45 | `DeleteMessage` | `conversation_msg.go` | 删除/清理消息或会话 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 46 | `HideAllConversations` | `conversation_msg.go` | 删除/清理消息或会话 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 47 | `DeleteAllMsgFromLocalAndSvr` | `conversation_msg.go` | 删除/清理消息或会话 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 48 | `DeleteAllMsgFromLocal` | `conversation_msg.go` | 删除/清理消息或会话 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 49 | `ClearConversationAndDeleteAllMsg` | `conversation_msg.go` | 删除/清理消息或会话 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 50 | `DeleteConversationAndDeleteAllMsg` | `conversation_msg.go` | 删除/清理消息或会话 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 51 | `InsertSingleMessageToLocalStorage` | `conversation_msg.go` | 插入消息到本地存储 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 52 | `InsertGroupMessageToLocalStorage` | `conversation_msg.go` | 插入消息到本地存储 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 53 | `SearchLocalMessages` | `conversation_msg.go` | 搜索本地消息/会话 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 54 | `SetMessageLocalEx` | `conversation_msg.go` | 设置消息本地扩展字段 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 55 | `SearchConversation` | `conversation_msg.go` | 搜索本地消息/会话 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 56 | `ChangeInputStates` | `conversation_msg.go` | 输入状态/Typing 同步 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 57 | `GetInputStates` | `conversation_msg.go` | 输入状态/Typing 同步 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 58 | `CreateGroup` | `group.go` | 群创建/成员/申请管理 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 59 | `JoinGroup` | `group.go` | 群创建/成员/申请管理 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 60 | `QuitGroup` | `group.go` | 群创建/成员/申请管理 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 61 | `DismissGroup` | `group.go` | 群创建/成员/申请管理 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 62 | `ChangeGroupMute` | `group.go` | 群创建/成员/申请管理 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 63 | `ChangeGroupMemberMute` | `group.go` | 群创建/成员/申请管理 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 64 | `TransferGroupOwner` | `group.go` | 群创建/成员/申请管理 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 65 | `KickGroupMember` | `group.go` | 群创建/成员/申请管理 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 66 | `SetGroupInfo` | `group.go` | 群创建/成员/申请管理 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 67 | `SetGroupMemberInfo` | `group.go` | 群创建/成员/申请管理 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 68 | `GetJoinedGroupList` | `group.go` | 群信息/群成员/群申请查询 | Client.IM().JoinedGroups(ctx) |
| 69 | `GetJoinedGroupListPage` | `group.go` | 群信息/群成员/群申请查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 70 | `GetSpecifiedGroupsInfo` | `group.go` | 群信息/群成员/群申请查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 71 | `SearchGroups` | `group.go` | 群信息/群成员/群申请查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 72 | `GetGroupMemberOwnerAndAdmin` | `group.go` | 群信息/群成员/群申请查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 73 | `GetGroupMemberListByJoinTimeFilter` | `group.go` | 群信息/群成员/群申请查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 74 | `GetSpecifiedGroupMembersInfo` | `group.go` | 群信息/群成员/群申请查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 75 | `GetGroupMemberList` | `group.go` | 群信息/群成员/群申请查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 76 | `GetGroupApplicationListAsRecipient` | `group.go` | 群信息/群成员/群申请查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 77 | `GetGroupApplicationListAsApplicant` | `group.go` | 群信息/群成员/群申请查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 78 | `SearchGroupMembers` | `group.go` | 群信息/群成员/群申请查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 79 | `IsJoinGroup` | `group.go` | 群信息/群成员/群申请查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 80 | `GetUsersInGroup` | `group.go` | 群信息/群成员/群申请查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 81 | `InviteUserToGroup` | `group.go` | 群创建/成员/申请管理 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 82 | `AcceptGroupApplication` | `group.go` | 群创建/成员/申请管理 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 83 | `RefuseGroupApplication` | `group.go` | 群创建/成员/申请管理 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 84 | `GetGroupApplicationUnhandledCount` | `group.go` | 群信息/群成员/群申请查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 85 | `GetSdkVersion` | `init_login.go` | 查询 SDK 版本 | Client 版本查询（保持旧 Legacy 签名不变） |
| 86 | `InitSDK` | `init_login.go` | 初始化旧版 SDK（全局单例） | Client.Start(ctx) / Legacy Adapter（旧全局 LoginMgr） |
| 87 | `UnInitSDK` | `init_login.go` | 反初始化/释放旧版 SDK | Client.Close(ctx) / Legacy Adapter |
| 88 | `Login` | `init_login.go` | 用户登录 | Client.Login(ctx,userID,token) + TokenProvider.SetToken / Legacy Adapter |
| 89 | `Logout` | `init_login.go` | 用户登出 | Client.Logout(ctx) / Legacy Adapter |
| 90 | `SetAppBackgroundStatus` | `init_login.go` | 设置应用前后台状态 | 保持 Legacy Adapter（应用生命周期回调，P7-C 统一事件） |
| 91 | `NetworkStatusChanged` | `init_login.go` | 通知网络状态变化 | 保持 Legacy Adapter（网络状态回调，P7-C 统一事件） |
| 92 | `GetLoginStatus` | `init_login.go` | 查询登录状态 | **已委托**：`Delegate.LoginStatus`（返回 `Client.State()/LoginStatus()`；Client 未登录时 `ok=false` 交回遗留实现） |
| 93 | `GetLoginUserID` | `init_login.go` | 查询当前登录用户 ID | **已委托**：`Delegate.LoginUserID`（Client `UserID()` 非空时接管，否则交回遗留实现） |
| 94 | `SetGroupListener` | `listener.go` | 注册事件监听器（旧回调接口） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 95 | `SetConversationListener` | `listener.go` | 注册事件监听器（旧回调接口） | Client.IM().SetConversationListener + Client.Events 桥接 |
| 96 | `SetAdvancedMsgListener` | `listener.go` | 注册事件监听器（旧回调接口） | Client.IM().SetMessageListener + Client.Events 桥接 |
| 97 | `SetBatchMsgListener` | `listener.go` | 注册事件监听器（旧回调接口） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 98 | `SetUserListener` | `listener.go` | 注册事件监听器（旧回调接口） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 99 | `SetFriendListener` | `listener.go` | 注册事件监听器（旧回调接口） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 100 | `SetCustomBusinessListener` | `listener.go` | 注册事件监听器（旧回调接口） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 101 | `SetMessageKvInfoListener` | `listener.go` | 注册事件监听器（旧回调接口） | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 102 | `SubscribeUsersStatus` | `online.go` | 用户在线状态订阅/查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 103 | `UnsubscribeUsersStatus` | `online.go` | 用户在线状态订阅/查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 104 | `GetSubscribeUsersStatus` | `online.go` | 用户在线状态订阅/查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 105 | `GetUserStatus` | `online.go` | 用户在线状态订阅/查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 106 | `GetStrangerMsgPolicy` | `privacy.go` | 陌生人消息策略与请求处理 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 107 | `SetStrangerMsgPolicy` | `privacy.go` | 陌生人消息策略与请求处理 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 108 | `GetStrangerMsgRequests` | `privacy.go` | 陌生人消息策略与请求处理 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 109 | `RespondStrangerMsgRequest` | `privacy.go` | 陌生人消息策略与请求处理 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 110 | `GetSpecifiedFriendsInfo` | `relation.go` | 好友/申请/黑名单查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 111 | `GetFriendList` | `relation.go` | 好友/申请/黑名单查询 | Client.IM().Friends(ctx) |
| 112 | `GetFriendListPage` | `relation.go` | 好友/申请/黑名单查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 113 | `SearchFriends` | `relation.go` | 好友/申请/黑名单查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 114 | `CheckFriend` | `relation.go` | 好友/申请/黑名单查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 115 | `AddFriend` | `relation.go` | 好友申请/关系/黑名单操作 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 116 | `UpdateFriends` | `relation.go` | 好友申请/关系/黑名单操作 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 117 | `DeleteFriend` | `relation.go` | 好友申请/关系/黑名单操作 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 118 | `GetFriendApplicationListAsRecipient` | `relation.go` | 好友/申请/黑名单查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 119 | `GetFriendApplicationListAsApplicant` | `relation.go` | 好友/申请/黑名单查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 120 | `AcceptFriendApplication` | `relation.go` | 好友申请/关系/黑名单操作 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 121 | `RefuseFriendApplication` | `relation.go` | 好友申请/关系/黑名单操作 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 122 | `AddBlack` | `relation.go` | 好友申请/关系/黑名单操作 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 123 | `GetBlackList` | `relation.go` | 好友/申请/黑名单查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 124 | `RemoveBlack` | `relation.go` | 好友申请/关系/黑名单操作 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 125 | `GetFriendApplicationUnhandledCount` | `relation.go` | 好友/申请/黑名单查询 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 126 | `UpdateFcmToken` | `third.go` | 日志/角标/FCM Token/文件上传 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 127 | `SetAppBadge` | `third.go` | 日志/角标/FCM Token/文件上传 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 128 | `UploadLogs` | `third.go` | 日志/角标/FCM Token/文件上传 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 129 | `Logs` | `third.go` | 日志/角标/FCM Token/文件上传 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 130 | `UploadFile` | `third.go` | 日志/角标/FCM Token/文件上传 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 131 | `GetUsersInfo` | `user.go` | 用户资料与用户命令 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 132 | `SetSelfInfo` | `user.go` | 用户资料与用户命令 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 133 | `GetSelfUserInfo` | `user.go` | 用户资料与用户命令 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 134 | `AddUserCommand` | `user.go` | 用户资料与用户命令 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 135 | `DeleteUserCommand` | `user.go` | 用户资料与用户命令 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |
| 136 | `GetAllUserCommands` | `user.go` | 用户资料与用户命令 | Legacy Adapter（aim_sdk 导出签名/JSON/Invoke 不变）；新架构归属 IMRuntime 边界，迁移待 P7-C/后续门面扩展 |

## 4 个辅助导出（不计入 136 业务 API）

| API | 兼容角色 |
|---|---|
| `Invoke` | 泛型 JSON 入口；保留 128 项注册表与同步/异步回调语义；已由 `TestP7BInvokeRegistryCompatibility`、`TestP7BLegacyJSONAndCallbackCompatibility` 及原有 `invoke_test.go` 覆盖。 |
| `MethodKind` | 依据注册表首参返回 `sync`/`async`；签名与行为保持。 |
| `NewLoginMgr` | 旧默认实例入口；新 `client.legacyIMRuntime` 使用它构造每 Client 独立实例。 |
| `CheckResourceLoad` | 兼容保留的注册表项，保持原行为。 |
