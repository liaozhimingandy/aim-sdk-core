# AIM P7-B Legacy Adapter 缺口审计（P7-B-R1.1）

| 项目 | 值 |
|---|---|
| 审计对象 | `D:\temp\im\workspace\aim-core-sdk` 的旧 `aim_sdk` 包与 P7-B 新增统一 `client` 包 |
| 分支 / HEAD | `quality/code-audit` / `ceea3aea` 起，本轮新增 8 个 P7-B 基线提交（见快照报告） |
| 审计方式 | 只读：AST 抽取 + 源码定位 + 实跑测试（不改旧 API 生产代码） |
| 审计结论 | **部分委托已落地并验证；完整 136 API 委托未完成，`aim_sdk` 仍以 Legacy Adapter 形态存在** |

## 1. 审计方法与工具

- 自建只读 AST 工具 `tools/apimap`（module `apimap`，仅依赖标准库），扫描 `aim_sdk/*.go` 非测试文件，输出每个导出函数的签名、包级包装器与实际实现目标，结果落在 `apimap_out.tsv`。
- 结果口径：`TOTAL_EXPORTED=140`，其中 136 个业务 API，另 4 个为 `Invoke`、`MethodKind`、`NewLoginMgr`、`CheckResourceLoad`（内部/逃生口用途）。
- 另外抽取 `LoginMgr` 方法清单 48 项，用于判断"能力是否已在新 Client 侧有对应门面"。
- 依赖方向用 `go list` + 源码 import 校验：`client → aim_sdk`（新 Client 的默认 `IMRuntime` 会构造 `aim_sdk.LoginMgr`），因此 `aim_sdk` **不能反向 import `client`**，Legacy Adapter 必须独立成包（本轮落在 `legacyadapter/`）。

## 2. 旧 aim_sdk 的全局状态事实

| 事实 | 位置 | 说明 |
|---|---|---|
| 包级默认实例 | `aim_sdk/userRelated.go:65` `var UserForSDK *LoginMgr` | 全局唯一指针 |
| 默认实例创建点 | `aim_sdk/init_login.go:77`（`InitSDK` 内 `UserForSDK = new(LoginMgr)`） | 旧宿主必须调用 `InitSDK` 才有实例 |
| 默认实例销毁点 | `aim_sdk/init_login.go:86`（`UnInitSDK` 内 `UserForSDK = nil`） | 全局状态可被置空 |
| 实例工厂 | `aim_sdk/userRelated.go:274` `NewLoginMgr()` | keyed literal `&LoginMgr{info: &ccontext.GlobalConfig{}}`，可安全构造多实例 |
| `LoginMgr` 字段 | `aim_sdk/userRelated.go:91` 起 | `relation / group / conversation / user / file / db / longConnMgr / msgSyncer / third / token / loginUserID / connListener / 各 listener / 各 channel / ctx / cancel / info / id2MinSeq` |
| 包级包装器 | `aim_sdk/caller.go`：`call_` / `call` / `syncCall` / `messageCall_` / `listenerCall` | 全部以 `UserForSDK` 为宿主：`CheckResourceLoad(UserForSDK, funcName)`、`ccontext.WithOperationID(UserForSDK.Context(), operationID)`；`listenerCall` 在 `UserForSDK == nil` 时直接返回 |
| 旧 Invoke 注册表 | `aim_sdk/zz_invoke_registry.go`（128 项）+ `aim_sdk/invoke.go:39` | `Invoke(callback, operationID, method, argsJSON)` 按方法名查表 |
| 新 Client 的独立实例 | `client/legacy_runtime.go:88` `mgr := aim_sdk.NewLoginMgr()` | 每个 Client 一个，不读写 `UserForSDK` |

结论：旧包级状态集中在**一个指针 + 一个结构体**，因此"实例化可复用、全局入口单例"是可行前提；真正的耦合点在 `caller.go` 的四个包装器与 `zz_invoke_registry.go`。

## 3. 136 个旧 API 的实际调用链与委托判定

分类统计（完整逐条映射见附录 A）：

| 判定 | 数量 | 说明 |
|---|---|---|
| 可委托（能力对齐后迁移） | 119 | 形态为 `call(callback, operationID, UserForSDK.Xxx().Method, args...)`，或 `syncCall(...)`、`messageCall_`；新 Client 侧多数已有对应门面或可经 `IMRuntime` 对齐 |
| 监听器注册（暂不能委托） | 8 | 8 个 `Set*Listener` 全部走 `listenerCall`，语义是"写入旧实例的 listener 槽位"，需要 instance 级 listener 归属设计后才能迁移 |
| 生命周期（暂不能委托） | 6 | `InitSDK` / `UnInitSDK` / `Login` / `Logout` / `SetAppBackgroundStatus` / `NetworkStatusChanged`：直接操作包级实例与 DB、长连接、goroutine，属于宿主级生命周期 |
| 逃生口（保留旧契约） | 2 | `Invoke`、`MethodKind` |
| 已委托（读状态，本轮落地） | 2 | `GetLoginStatus`、`GetLoginUserID` |
| 常量（无需委托） | 1 | `GetSdkVersion` |
| 内部辅助（不参与业务迁移） | 2 | `NewLoginMgr`、`CheckResourceLoad` |

按管理器的能力分布（可委托部分）：Conversation 30+（含 24 个 `Create*` 方法值）、Group 24、Relation 19、User 6、LongConnMgr 3、Third 4、File 1，另加无管理器的直连调用（`InitSDK`/`UnInitSDK`/`Login`/`Logout`/`SetAppBackgroundStatus`/`NetworkStatusChanged`）与 2 个纯读状态。

## 4. 本轮已落地的低风险委托（R1.2）

设计原则：**旧入口零改动、新能力 opt-in、失败自动回退旧语义**。

| 组件 | 文件 | 作用 |
|---|---|---|
| `aim_sdk.Delegate` 接口 | `aim_sdk/delegate.go` | 声明 `LoginStatus(operationID) (int, bool)`、`LoginUserID() (string, bool)`；`(*LoginMgr).SetDelegate/Delegate` 提供实例级注入点；`ok=false` 表示"交回遗留实现" |
| `LoginMgr` 扩展字段 | `aim_sdk/userRelated.go` | `delegate Delegate` + `delegateMu sync.RWMutex`，keyed literal 初始化，不影响既有字段 |
| 读状态委托 | `aim_sdk/init_login.go`（`GetLoginStatus`、`GetLoginUserID`） | 委托优先 → 回退旧路径；`UserForSDK == nil` 时语义保持 `constant.Uninitialized` / `""` |
| 实例级 Invoke | `client/invoke.go`、`client/client.go`、`client/im.go` | `Config.InvokeRunner` + `Client.invoke`；新增 `IM.InvokeWith` / `IM.InvokeWithCallback`，未注入 runner 时回落 `aim_sdk.Invoke`；`IM.Invoke` 注释明确"不提供实例隔离" |
| Legacy Adapter | `legacyadapter/adapter.go` | `Adapter` 持有 `*client.Client` + 前一 delegate；`Attach` 拒绝在 Created/Starting/Closing/Closed 挂接，要求旧实例已存在；`LoginStatus`/`LoginUserID` 仅在新 Client 已登录时接管 |

验证（真实执行，均通过）：

- `go build ./...` 通过；`go vet ./aim_sdk ./client ./legacyadapter` 干净。
- `go test -count=1 ./aim_sdk ./client ./legacyadapter` → 三包 `ok`，退出码 0。
- `go test -run TestP7B ./aim_sdk -v` → 4 个 P7-B golden 测试 + 2 个本轮新增测试全 PASS；**140 行签名 golden 与 128 项 Invoke 注册表 golden 未发生变化**。
- 新增测试：`aim_sdk/p7br_delegate_test.go`（2）、`client/p7br_invoke_test.go`（2）、`legacyadapter/adapter_test.go`（3）。

## 5. 当前无法无损迁移的 API 与原因

| 类别 | 代表 API | 为什么现在不能迁移 |
|---|---|---|
| 宿主生命周期 | `InitSDK`、`UnInitSDK`、`Login`、`Logout` | 旧实现直接创建/销毁包级实例并初始化 DB、长连接、同步器、goroutine；迁移等于替换宿主生命周期契约，会改变 `InitSDK` 后可立即调用其他 API 的既有保证 |
| 后台/网络状态 | `SetAppBackgroundStatus`、`NetworkStatusChanged` | 语义是操作旧实例的长连接与同步器，新 Client 有自建 `connListener` 与生命周期，双写会冲突 |
| 监听器注册 | 8 个 `Set*Listener` | 旧槽位属于 `UserForSDK` 实例；新 Client 已有 instance 级 holder（`msgListener`/`convListener`）。迁移需要"同一宿主内旧槽位映射到哪个 Client"的显式规则，否则多 Client 场景互相覆盖 |
| 依赖旧回调结构的异步 API | `call`/`syncCall` 形态中的 `callback` 响应路径 | 新 Client 以 `context` + 返回值/事件为主，旧 `Base` 回调的 `OnSuccess/OnError/OnProgress` 时序需逐 API 对齐才无损 |

明确未做、也不建议在本阶段做的动作：**不重写 136 个 API 的函数体**，不改变任何公开签名、JSON 结构、认证协议与数据库 schema。

## 6. 双状态风险与一致性

| 风险 | 现状 | 本轮控制措施 | 后续要求 |
|---|---|---|---|
| 新旧同时维护登录状态 | 旧 `UserForSDK.getLoginStatus` 与新 `Client.lifecycle` 各自持有状态 | 委托只在 `State()==StateLoggedIn` 或 `UserID()!=""` 时返回 `ok=true`，其余交回旧实现；未 Attach 时不改变旧行为 | 迁移时明确"谁是唯一真源"，建议新 Client 为真源、旧状态位降级为镜像 |
| Token 双份 | 旧 `LoginMgr.token` 与新 `core.TokenManager` | 新 Client 的 `IMRuntime` 在 `Login` 时把 token 交给旧实例，旧实例仍是自己的字段；RTC 信令默认用 `rtc.WithTokenSource(c.auth)` 共享新 Client 的 token | 旧 `token` 字段应改为从 `TokenProvider` 读取，避免刷新后不一致（未做，属后续包） |
| Device ID | 新 `core.Device` 持久化；旧实例无统一 device 概念（RTC 里按调用传 `deviceID`） | 新 Client 的 `Config.DeviceID` 统一注入 | 旧 API 迁移到新包时需从 Client 取 deviceID |
| 生命周期 | 新 Client 有 `Start/Login/Logout/Close`；旧实例有 `login/logout/initResources` | `Adapter.Attach` 拒绝在非运行态挂接；Client `Close` 后 `LoginStatus` 回 `Uninitialized` | 迁移到 `InitSDK` 级别时需引入"Client 由宿主创建"的显式契约 |

## 7. 分批迁移建议（按能力，不按文件）

1. **B1 只读状态（已完成）**：`GetLoginStatus`、`GetLoginUserID`。
2. **B2 无状态查询类**：Conversation/Group/Relation/User 的 `Get*` 类，先补 `IMRuntime`/门面缺口再切 Adapter，用 golden 校验签名与 JSON 不变。
3. **B3 写操作类**：`Create*` 消息构造、`Send*`、`Set*`，必须先解决本轮 E2E 暴露的"新账号发送返回 `null`"问题（见 E2E 报告）。
4. **B4 生命周期类**：`InitSDK`/`Login`/`Logout` 最后迁移，需配套宿主契约变更与回归。
5. 每一批都必须满足：旧调用方代码不变、128 项 Invoke 注册表不变、旧 Callback 时序不变。

## 8. 验收判定

- 本轮**完成**：只读审计、136 API 调用链映射与分类、低风险委托实现与验证、Invoke 实例隔离方案、Legacy Adapter 分层。
- 本轮**未完成**：136 API 的完整委托（旧 API 生产代码零改动仍是事实）。
- 因此 P7-B 不能标记 `COMPLETE`；结论为 `AIM_P7B_PARTIAL_WAITING_FOR_ACCEPTANCE`，且本审计给出的两条硬缺口是"完整委托"与"IM 发送链路"。

## 附录 A：140 个导出 API 的逐条调用链与委托判定

| # | 旧 API | 位置 | 包级包装器 | 实际实现目标 | 委托判定 |
|---|--------|------|-----------|--------------|----------|
| 1 | `AcceptFriendApplication` | relation.go:59 | call | `UserForSDK.Relation().AcceptFriendApplication` | 可委托（能力对齐后迁移） |
| 2 | `AcceptGroupApplication` | group.go:115 | call | `UserForSDK.Group().AcceptGroupApplication` | 可委托（能力对齐后迁移） |
| 3 | `AddBlack` | relation.go:67 | call | `UserForSDK.Relation().AddBlack` | 可委托（能力对齐后迁移） |
| 4 | `AddFriend` | relation.go:39 | call | `UserForSDK.Relation().AddFriend` | 可委托（能力对齐后迁移） |
| 5 | `AddUserCommand` | user.go:41 | call | `UserForSDK.User().ProcessUserCommandAdd` | 可委托（能力对齐后迁移） |
| 6 | `ChangeGroupMemberMute` | group.go:39 | call | `UserForSDK.Group().ChangeGroupMemberMute` | 可委托（能力对齐后迁移） |
| 7 | `ChangeGroupMute` | group.go:35 | call | `UserForSDK.Group().ChangeGroupMute` | 可委托（能力对齐后迁移） |
| 8 | `ChangeInputStates` | conversation_msg.go:220 | call | `UserForSDK.Conversation().ChangeInputStates` | 可委托（能力对齐后迁移） |
| 9 | `CheckFriend` | relation.go:35 | call | `UserForSDK.Relation().CheckFriend` | 可委托（能力对齐后迁移） |
| 10 | `CheckResourceLoad` | userRelated.go:69 | direct | `（无直接目标，见源码）` | 待确认 |
| 11 | `ClearConversationAndDeleteAllMsg` | conversation_msg.go:193 | call | `UserForSDK.Conversation().ClearConversationAndDeleteAllMsg` | 可委托（能力对齐后迁移） |
| 12 | `CreateAdvancedQuoteMessage` | conversation_msg.go:77 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 13 | `CreateAdvancedTextMessage` | conversation_msg.go:58 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 14 | `CreateCardMessage` | conversation_msg.go:80 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 15 | `CreateCustomMessage` | conversation_msg.go:71 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 16 | `CreateFaceMessage` | conversation_msg.go:124 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 17 | `CreateFileMessage` | conversation_msg.go:118 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 18 | `CreateFileMessageByURL` | conversation_msg.go:115 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 19 | `CreateFileMessageFromFullPath` | conversation_msg.go:93 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 20 | `CreateForwardMessage` | conversation_msg.go:127 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 21 | `CreateGroup` | group.go:19 | call | `UserForSDK.Group().CreateGroup` | 可委托（能力对齐后迁移） |
| 22 | `CreateImageMessage` | conversation_msg.go:96 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 23 | `CreateImageMessageByURL` | conversation_msg.go:99 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 24 | `CreateImageMessageFromFullPath` | conversation_msg.go:87 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 25 | `CreateLocationMessage` | conversation_msg.go:68 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 26 | `CreateMergerMessage` | conversation_msg.go:121 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 27 | `CreateQuoteMessage` | conversation_msg.go:74 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 28 | `CreateSoundMessage` | conversation_msg.go:106 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 29 | `CreateSoundMessageByURL` | conversation_msg.go:103 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 30 | `CreateSoundMessageFromFullPath` | conversation_msg.go:90 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 31 | `CreateTextAtMessage` | conversation_msg.go:61 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 32 | `CreateTextMessage` | conversation_msg.go:64 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 33 | `CreateVideoMessage` | conversation_msg.go:112 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 34 | `CreateVideoMessageByURL` | conversation_msg.go:109 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 35 | `CreateVideoMessageFromFullPath` | conversation_msg.go:84 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 36 | `DeleteAllMsgFromLocal` | conversation_msg.go:189 | call | `UserForSDK.Conversation().DeleteAllMessageFromLocalStorage` | 可委托（能力对齐后迁移） |
| 37 | `DeleteAllMsgFromLocalAndSvr` | conversation_msg.go:185 | call | `UserForSDK.Conversation().DeleteAllMsgFromLocalAndServer` | 可委托（能力对齐后迁移） |
| 38 | `DeleteConversationAndDeleteAllMsg` | conversation_msg.go:197 | call | `UserForSDK.Conversation().DeleteConversationAndDeleteAllMsg` | 可委托（能力对齐后迁移） |
| 39 | `DeleteFriend` | relation.go:47 | call | `UserForSDK.Relation().DeleteFriend` | 可委托（能力对齐后迁移） |
| 40 | `DeleteMessage` | conversation_msg.go:177 | call | `UserForSDK.Conversation().DeleteMessage` | 可委托（能力对齐后迁移） |
| 41 | `DeleteMessageFromLocalStorage` | conversation_msg.go:173 | call | `UserForSDK.Conversation().DeleteMessageFromLocalStorage` | 可委托（能力对齐后迁移） |
| 42 | `DeleteUserCommand` | user.go:46 | call | `UserForSDK.User().ProcessUserCommandDelete` | 可委托（能力对齐后迁移） |
| 43 | `DismissGroup` | group.go:31 | call | `UserForSDK.Group().DismissGroup` | 可委托（能力对齐后迁移） |
| 44 | `FindMessageList` | conversation_msg.go:140 | call | `UserForSDK.Conversation().FindMessageList` | 可委托（能力对齐后迁移） |
| 45 | `GetAdvancedHistoryMessageList` | conversation_msg.go:144 | call | `UserForSDK.Conversation().GetAdvancedHistoryMessageList` | 可委托（能力对齐后迁移） |
| 46 | `GetAdvancedHistoryMessageListReverse` | conversation_msg.go:148 | call | `UserForSDK.Conversation().GetAdvancedHistoryMessageListReverse` | 可委托（能力对齐后迁移） |
| 47 | `GetAllConversationList` | conversation_msg.go:23 | call | `UserForSDK.Conversation().GetAllConversationList` | 可委托（能力对齐后迁移） |
| 48 | `GetAllUserCommands` | user.go:51 | call | `UserForSDK.User().ProcessUserCommandGetAll` | 可委托（能力对齐后迁移） |
| 49 | `GetAtAllTag` | conversation_msg.go:54 | syncCall | `UserForSDK.Conversation` | 可委托（能力对齐后迁移） |
| 50 | `GetBlackList` | relation.go:71 | call | `UserForSDK.Relation().GetBlackList` | 可委托（能力对齐后迁移） |
| 51 | `GetConversationIDBySessionType` | conversation_msg.go:130 | direct | `UserForSDK.Conversation().GetConversationIDBySessionType` | 可委托（能力对齐后迁移） |
| 52 | `GetConversationListSplit` | conversation_msg.go:27 | call | `UserForSDK.Conversation().GetConversationListSplit` | 可委托（能力对齐后迁移） |
| 53 | `GetFriendApplicationListAsApplicant` | relation.go:55 | call | `UserForSDK.Relation().GetFriendApplicationListAsApplicant` | 可委托（能力对齐后迁移） |
| 54 | `GetFriendApplicationListAsRecipient` | relation.go:51 | call | `UserForSDK.Relation().GetFriendApplicationListAsRecipient` | 可委托（能力对齐后迁移） |
| 55 | `GetFriendApplicationUnhandledCount` | relation.go:79 | call | `UserForSDK.Relation().GetFriendApplicationUnhandledCount` | 可委托（能力对齐后迁移） |
| 56 | `GetFriendList` | relation.go:23 | call | `UserForSDK.Relation().GetFriendList` | 可委托（能力对齐后迁移） |
| 57 | `GetFriendListPage` | relation.go:27 | call | `UserForSDK.Relation().GetFriendListPage` | 可委托（能力对齐后迁移） |
| 58 | `GetGroupApplicationListAsApplicant` | group.go:95 | call | `UserForSDK.Group().GetGroupApplicationListAsApplicant` | 可委托（能力对齐后迁移） |
| 59 | `GetGroupApplicationListAsRecipient` | group.go:91 | call | `UserForSDK.Group().GetGroupApplicationListAsRecipient` | 可委托（能力对齐后迁移） |
| 60 | `GetGroupApplicationUnhandledCount` | group.go:123 | call | `UserForSDK.Group().GetGroupApplicationUnhandledCount` | 可委托（能力对齐后迁移） |
| 61 | `GetGroupMemberList` | group.go:87 | call | `UserForSDK.Group().GetGroupMemberList` | 可委托（能力对齐后迁移） |
| 62 | `GetGroupMemberListByJoinTimeFilter` | group.go:79 | call | `UserForSDK.Group().GetGroupMemberListByJoinTimeFilter` | 可委托（能力对齐后迁移） |
| 63 | `GetGroupMemberOwnerAndAdmin` | group.go:75 | call | `UserForSDK.Group().GetGroupMemberOwnerAndAdmin` | 可委托（能力对齐后迁移） |
| 64 | `GetInputStates` | conversation_msg.go:224 | call | `UserForSDK.Conversation().GetInputStates` | 可委托（能力对齐后迁移） |
| 65 | `GetJoinedGroupList` | group.go:59 | call | `UserForSDK.Group().GetJoinedGroupList` | 可委托（能力对齐后迁移） |
| 66 | `GetJoinedGroupListPage` | group.go:63 | call | `UserForSDK.Group().GetJoinedGroupListPage` | 可委托（能力对齐后迁移） |
| 67 | `GetLoginStatus` | init_login.go:105 | direct | `UserForSDK.GetLoginStatus` | 已委托（读状态） |
| 68 | `GetLoginUserID` | init_login.go:112 | direct | `UserForSDK.GetLoginUserID` | 已委托（读状态） |
| 69 | `GetMultipleConversation` | conversation_msg.go:35 | call | `UserForSDK.Conversation().GetMultipleConversation` | 可委托（能力对齐后迁移） |
| 70 | `GetOneConversation` | conversation_msg.go:31 | call | `UserForSDK.Conversation().GetOneConversation` | 可委托（能力对齐后迁移） |
| 71 | `GetSdkVersion` | init_login.go:35 | direct | `（无直接目标，见源码）` | 常量（无需委托） |
| 72 | `GetSelfUserInfo` | user.go:36 | call | `UserForSDK.User().GetSelfUserInfo` | 可委托（能力对齐后迁移） |
| 73 | `GetSpecifiedFriendsInfo` | relation.go:19 | call | `UserForSDK.Relation().GetSpecifiedFriendsInfo` | 可委托（能力对齐后迁移） |
| 74 | `GetSpecifiedGroupMembersInfo` | group.go:83 | call | `UserForSDK.Group().GetSpecifiedGroupMembersInfo` | 可委托（能力对齐后迁移） |
| 75 | `GetSpecifiedGroupsInfo` | group.go:67 | call | `UserForSDK.Group().GetSpecifiedGroupsInfo` | 可委托（能力对齐后迁移） |
| 76 | `GetStrangerMsgPolicy` | privacy.go:21 | call | `UserForSDK.Relation().GetStrangerMsgPolicy` | 可委托（能力对齐后迁移） |
| 77 | `GetStrangerMsgRequests` | privacy.go:33 | call | `UserForSDK.Relation().GetStrangerMsgRequests` | 可委托（能力对齐后迁移） |
| 78 | `GetSubscribeUsersStatus` | online.go:18 | call | `UserForSDK.LongConnMgr().GetSubscribeUsersStatus` | 可委托（能力对齐后迁移） |
| 79 | `GetTotalUnreadMsgCount` | conversation_msg.go:51 | call | `UserForSDK.Conversation().GetTotalUnreadMsgCount` | 可委托（能力对齐后迁移） |
| 80 | `GetUserStatus` | online.go:23 | call | `UserForSDK.LongConnMgr().SubscribeUsersStatus` | 可委托（能力对齐后迁移） |
| 81 | `GetUsersInGroup` | group.go:107 | call | `UserForSDK.Group().GetUsersInGroup` | 可委托（能力对齐后迁移） |
| 82 | `GetUsersInfo` | user.go:21 | call | `UserForSDK.User().GetUsersInfo` | 可委托（能力对齐后迁移） |
| 83 | `HideAllConversations` | conversation_msg.go:181 | call | `UserForSDK.Conversation().HideAllConversations` | 可委托（能力对齐后迁移） |
| 84 | `HideConversation` | conversation_msg.go:43 | call | `UserForSDK.Conversation().HideConversation` | 可委托（能力对齐后迁移） |
| 85 | `InitSDK` | init_login.go:44 | direct | `UserForSDK.ImConfig` | 生命周期（暂不能委托） |
| 86 | `InsertGroupMessageToLocalStorage` | conversation_msg.go:205 | call | `UserForSDK.Conversation().InsertGroupMessageToLocalStorage` | 可委托（能力对齐后迁移） |
| 87 | `InsertSingleMessageToLocalStorage` | conversation_msg.go:201 | call | `UserForSDK.Conversation().InsertSingleMessageToLocalStorage` | 可委托（能力对齐后迁移） |
| 88 | `InviteUserToGroup` | group.go:111 | call | `UserForSDK.Group().InviteUserToGroup` | 可委托（能力对齐后迁移） |
| 89 | `Invoke` | invoke.go:39 | direct | `（无直接目标，见源码）` | 逃生口（保留旧契约） |
| 90 | `IsJoinGroup` | group.go:103 | call | `UserForSDK.Group().IsJoinGroup` | 可委托（能力对齐后迁移） |
| 91 | `JoinGroup` | group.go:23 | call | `UserForSDK.Group().JoinGroup` | 可委托（能力对齐后迁移） |
| 92 | `KickGroupMember` | group.go:47 | call | `UserForSDK.Group().KickGroupMember` | 可委托（能力对齐后迁移） |
| 93 | `Login` | init_login.go:90 | call | `UserForSDK.Login` | 生命周期（暂不能委托） |
| 94 | `Logout` | init_login.go:94 | call | `UserForSDK.Logout` | 生命周期（暂不能委托） |
| 95 | `Logs` | third.go:35 | call | `UserForSDK.Third().Log` | 可委托（能力对齐后迁移） |
| 96 | `MarkAllConversationMessageAsRead` | conversation_msg.go:165 | call | `UserForSDK.Conversation().MarkAllConversationMessageAsRead` | 可委托（能力对齐后迁移） |
| 97 | `MarkConversationMessageAsRead` | conversation_msg.go:161 | call | `UserForSDK.Conversation().MarkConversationMessageAsRead` | 可委托（能力对齐后迁移） |
| 98 | `MarkMessagesAsReadByMsgID` | conversation_msg.go:169 | call | `UserForSDK.Conversation().MarkMessagesAsReadByMsgID` | 可委托（能力对齐后迁移） |
| 99 | `MethodKind` | invoke.go:131 | direct | `（无直接目标，见源码）` | 逃生口（保留旧契约） |
| 100 | `NetworkStatusChanged` | init_login.go:101 | call | `UserForSDK.NetworkStatusChanged` | 生命周期（暂不能委托） |
| 101 | `NewLoginMgr` | userRelated.go:270 | direct | `（无直接目标，见源码）` | 待确认 |
| 102 | `QuitGroup` | group.go:27 | call | `UserForSDK.Group().QuitGroup` | 可委托（能力对齐后迁移） |
| 103 | `RefuseFriendApplication` | relation.go:63 | call | `UserForSDK.Relation().RefuseFriendApplication` | 可委托（能力对齐后迁移） |
| 104 | `RefuseGroupApplication` | group.go:119 | call | `UserForSDK.Group().RefuseGroupApplication` | 可委托（能力对齐后迁移） |
| 105 | `RemoveBlack` | relation.go:75 | call | `UserForSDK.Relation().RemoveBlack` | 可委托（能力对齐后迁移） |
| 106 | `RespondStrangerMsgRequest` | privacy.go:39 | call | `UserForSDK.Relation().RespondStrangerMsgRequest` | 可委托（能力对齐后迁移） |
| 107 | `RevokeMessage` | conversation_msg.go:152 | call | `UserForSDK.Conversation().RevokeMessage` | 可委托（能力对齐后迁移） |
| 108 | `SearchConversation` | conversation_msg.go:216 | call | `UserForSDK.Conversation().SearchConversation` | 可委托（能力对齐后迁移） |
| 109 | `SearchFriends` | relation.go:31 | call | `UserForSDK.Relation().SearchFriends` | 可委托（能力对齐后迁移） |
| 110 | `SearchGroupMembers` | group.go:99 | call | `UserForSDK.Group().SearchGroupMembers` | 可委托（能力对齐后迁移） |
| 111 | `SearchGroups` | group.go:71 | call | `UserForSDK.Group().SearchGroups` | 可委托（能力对齐后迁移） |
| 112 | `SearchLocalMessages` | conversation_msg.go:209 | call | `UserForSDK.Conversation().SearchLocalMessages` | 可委托（能力对齐后迁移） |
| 113 | `SendMessage` | conversation_msg.go:133 | messageCall | `UserForSDK.Conversation().SendMessage` | 可委托（能力对齐后迁移） |
| 114 | `SendMessageNotOss` | conversation_msg.go:136 | messageCall | `UserForSDK.Conversation().SendMessageNotOss` | 可委托（能力对齐后迁移） |
| 115 | `SetAdvancedMsgListener` | listener.go:29 | listenerCall | `（无直接目标，见源码）` | 监听器注册（暂不能委托） |
| 116 | `SetAppBackgroundStatus` | init_login.go:98 | call | `UserForSDK.SetAppBackgroundStatus` | 生命周期（暂不能委托） |
| 117 | `SetAppBadge` | third.go:27 | call | `UserForSDK.Third().SetAppBadge` | 可委托（能力对齐后迁移） |
| 118 | `SetBatchMsgListener` | listener.go:33 | listenerCall | `（无直接目标，见源码）` | 监听器注册（暂不能委托） |
| 119 | `SetConversation` | conversation_msg.go:39 | call | `UserForSDK.Conversation().SetConversation` | 可委托（能力对齐后迁移） |
| 120 | `SetConversationDraft` | conversation_msg.go:47 | call | `UserForSDK.Conversation().SetConversationDraft` | 可委托（能力对齐后迁移） |
| 121 | `SetConversationListener` | listener.go:25 | listenerCall | `（无直接目标，见源码）` | 监听器注册（暂不能委托） |
| 122 | `SetCustomBusinessListener` | listener.go:46 | listenerCall | `（无直接目标，见源码）` | 监听器注册（暂不能委托） |
| 123 | `SetFriendListener` | listener.go:42 | listenerCall | `（无直接目标，见源码）` | 监听器注册（暂不能委托） |
| 124 | `SetGroupInfo` | group.go:51 | call | `UserForSDK.Group().SetGroupInfo` | 可委托（能力对齐后迁移） |
| 125 | `SetGroupListener` | listener.go:21 | listenerCall | `（无直接目标，见源码）` | 监听器注册（暂不能委托） |
| 126 | `SetGroupMemberInfo` | group.go:55 | call | `UserForSDK.Group().SetGroupMemberInfo` | 可委托（能力对齐后迁移） |
| 127 | `SetMessageKvInfoListener` | listener.go:50 | listenerCall | `（无直接目标，见源码）` | 监听器注册（暂不能委托） |
| 128 | `SetMessageLocalEx` | conversation_msg.go:212 | call | `UserForSDK.Conversation().SetMessageLocalEx` | 可委托（能力对齐后迁移） |
| 129 | `SetSelfInfo` | user.go:26 | call | `UserForSDK.User().SetSelfInfo` | 可委托（能力对齐后迁移） |
| 130 | `SetStrangerMsgPolicy` | privacy.go:27 | call | `UserForSDK.Relation().SetStrangerMsgPolicy` | 可委托（能力对齐后迁移） |
| 131 | `SetUserListener` | listener.go:37 | listenerCall | `（无直接目标，见源码）` | 监听器注册（暂不能委托） |
| 132 | `SubscribeUsersStatus` | online.go:8 | call | `UserForSDK.LongConnMgr().SubscribeUsersStatus` | 可委托（能力对齐后迁移） |
| 133 | `TransferGroupOwner` | group.go:43 | call | `UserForSDK.Group().TransferGroupOwner` | 可委托（能力对齐后迁移） |
| 134 | `TypingStatusUpdate` | conversation_msg.go:156 | call | `UserForSDK.Conversation().TypingStatusUpdate` | 可委托（能力对齐后迁移） |
| 135 | `UnInitSDK` | init_login.go:80 | direct | `UserForSDK.UnInitSDK` | 生命周期（暂不能委托） |
| 136 | `UnsubscribeUsersStatus` | online.go:13 | call | `UserForSDK.LongConnMgr().UnsubscribeUsersStatus` | 可委托（能力对齐后迁移） |
| 137 | `UpdateFcmToken` | third.go:23 | call | `UserForSDK.Third().UpdateFcmToken` | 可委托（能力对齐后迁移） |
| 138 | `UpdateFriends` | relation.go:43 | call | `UserForSDK.Relation().UpdateFriends` | 可委托（能力对齐后迁移） |
| 139 | `UploadFile` | third.go:43 | call | `UserForSDK.File().UploadFile` | 可委托（能力对齐后迁移） |
| 140 | `UploadLogs` | third.go:31 | call | `UserForSDK.Third().UploadLogs` | 可委托（能力对齐后迁移） |

> 说明：`实际实现目标` 取自 AST 抽取的 `UserForSDK` 调用链；`委托判定` 是按上文规则自动归类，"可委托"表示签名与能力面上可行，不代表本轮已迁移。
