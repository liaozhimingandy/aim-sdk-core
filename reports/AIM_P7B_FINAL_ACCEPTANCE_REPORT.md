# AIM P7-B 最终验收报告（统一 Client 收口）

> 阶段结论：**AIM_P7B_COMPLETE_WAITING_FOR_ACCEPTANCE**（功能、兼容、构建与回归全部达标；P7-B 提交点已可脱离用户未提交工作独立检出，并通过全部要求的构建与回归门禁）
> 判定日期：2026-12-16｜分支 `quality/code-audit`｜基线提交 `ceea3aea`｜P7-B 提交 `e8014ef4`…`e4df93f8` + 最终收口 `b1a9210c` + 提交边界收口 `ade03782`（HEAD）
> 本报告是 P7-B 唯一的最终报告，取代此前分散的阶段报告（`AIM_P7B_CLIENT_CORE_REFACTOR_REPORT.md`、`AIM_P7B_PRECHECK_REPORT.md`、`AIM_P7B_R_ACCEPTANCE_REPORT.md`、`AIM_P7B_LEGACY_ADAPTER_GAP_AUDIT.md`、`AIM_P7B_WASM_PLATFORM_BOUNDARY_AUDIT.md`、`AIM_P7B_IM_RTC_E2E_TEST_PLAN.md`、`AIM_P7B_C_ABI_MUSL_DIAGNOSTIC.md`、`AIM_P7B_WORKSPACE_SNAPSHOT_REPORT.md`），那些文件保留为过程证据。

## 1. 结论摘要

| 项 | 结果 |
|---|---|
| 新 Client 独立运行 | PASS（`client` 12 个用例 + 真实 E2E） |
| 多 Client 并行隔离 | PASS（`TestClientIndependenceAndParallelLifecycle` + E2E `distinct_users`/`token_isolation`/`client_b_survives_close`） |
| 新账号首次登录后自信息同步 | PASS（`syncSelfUserInfo` + E2E 首发的 user 资料非空，`senderNickname:"P7B A"`） |
| 新账号首次 IM 私聊真实发送 | PASS（`im_send_text` 由 FAIL → PASS，返回含 `serverMsgID` 的真实消息 JSON） |
| 对端真实收到消息 | PASS（`im_recv_text` 由 FAIL → PASS，seq 4） |
| Seq 与历史消息 | PASS（本次 E2E 收到的 seq=4 连续；`[SEQ_GAP]` 已定性为服务端 seq 0 占位的历史行为，见第 7 节） |
| Legacy API 兼容 | PASS（140 行签名 golden、128 项 Invoke golden、JSON/Callback golden 全通过，签名零改动） |
| 必要旧 API 委托 | PASS（5 个已实际委托，opt-in + `ok` 回退，旧调用方零改动） |
| IM/RTC 共享基础设施 | PASS（同一 Client 共享 Lifecycle/Auth/Device/Logger/EventBus/Transport；`token_unified_state` E2E 验证同源） |
| IM 与 RTC 连接生命周期独立 | PASS（E2E：RTC 结束后 IM 仍收发；A 关闭后 B 仍在线可发） |
| platform 依赖归属 | PASS（判定为 P7-B 必要，2 文件纳入基线，native+wasm 均可构建） |
| 原生构建/race/vet/WASM/C ABI | 全 PASS（第 9 节，真实命令与输出） |
| 真实 E2E 阻塞性失败 | 0（22/22 PASS，`E2E RESULT fail=0`） |
| 文档与代码一致 | PASS（本报告 + 3 份设计/映射/测试文档同步更新） |
| 工作区归属清晰 | PASS（既有未提交工作零改动，见第 14 节） |
| **最终提交脱离工作区独立检出构建** | **PASS**（独立检出 `ade03782`：`go build ./...`/`go vet ./...`/`go test ./...`(21 包 ok)/`go test -race ./...`/WASM 构建/glibc C ABI smoke 全通过，见第 14.1 节） |
| 群通话门面归属 | 按裁决延后至 P7-C（`rtc.GroupManager`/`GroupSignaling`/`GroupCallSnapshot`/`ServerGroupMember` 从 `client/rtc.go` 移出，边界见第 14.2 节） |

**P7-B 全部验收条件满足，最终状态 `AIM_P7B_COMPLETE_WAITING_FOR_ACCEPTANCE`。** 此前唯一的"提交边界"缺口已按用户裁决（方案②）闭合：群通话门面延后到 P7-C，P7-B 提交点不依赖任何用户进行中的 `rtc` 文件。

## 2. P7-B 最终架构

```
                    ┌────────────── 宿主应用 ──────────────┐
                    │                                      │
     旧调用方 ──► aim_sdk（140 导出 API，签名冻结）         │
                    │   ├─ UserForSDK（遗留默认实例，全局） │
                    │   └─ LoginMgr.Delegate（实例级钩子）  │
                    │            ▲                          │
                    │            │ opt-in 挂接              │
                    │      legacyadapter.Adapter ───────────┼──►┐
                    │                                      │   │
                    └───────────┬──────────────────────────┘   │
                                │ 每个 Client 一份               │
                    ┌───────────▼───────────────────────────┐  │
                    │ client.Client（P7-B 新运行时）         │◄─┘
                    │  Lifecycle ─ Auth(TokenProvider) ─     │
                    │  Device ─ Events(Bus) ─ Storage ─       │
                    │  Transport(HTTP) ─ IMRuntime ─ RTC     │
                    └───────┬───────────┬───────────┬────────┘
                            │           │           │
                    ┌───────▼──┐ ┌──────▼─────┐ ┌──▼──────────┐
                    │ core     │ │ event      │ │ transport    │
                    │ 状态机   │ │ 单Dispatcher│ │ 统一 HTTP    │
                    │ Token    │ │ 有界队列    │ │ 连接池       │
                    │ Device   │ │ Worker     │ │ TokenSource  │
                    │ Config   │ │ 背压/Drain │ │              │
                    │ Logger   │ └────────────┘ └──────────────┘
                    │ Error    │
                    └───────┬──┘
                    ┌───────▼──────────┐   ┌──────────────────┐
                    │ storage（契约）   │   │ rtc（状态机/媒体） │
                    │ memory / sqlite  │   │ + platform（适配） │
                    └──────────────────┘   └──────────────────┘
```

依赖方向（单向，无环）：`client → {core, event, storage, transport, rtc, aim_sdk, platform}`；`legacyadapter → {aim_sdk, client, core}`；`aim_sdk` **不 import client**（委托只能通过 `Delegate` 接口回调注入）。这是 P7-B 最关键的结构约束，防止旧包反向依赖新运行时。

| 层 | 职责 | 不做什么 |
|---|---|---|
| Core（`core`/`event`/`storage`/`transport`） | 平台无关基础设施：生命周期、Token、设备、配置、日志、错误、事件、存储契约、HTTP | 不感知 IM/RTC 业务语义，不 import 平台实现 |
| Platform Adapter（`platform`、`rtc.MediaEngine`、`storage/sqlite`、`pkg/db/db_js.go`、`internal/third/file/file_js.go`、`wasm/indexdb`） | 平台能力具体实现（媒体引擎、SQLite、IndexedDB、文件 IO） | 不反向依赖 `client`；Core 只通过接口调用 |
| Legacy Adapter（`aim_sdk` + `legacyadapter`） | 保持 140 个旧 API 签名/JSON/Callback/Invoke 契约，按能力把调用转发到新 Client | 不复制状态、不与新运行时双重维护同一状态 |

## 3. IM 与 RTC：共享基础设施 vs 独立连接

**共享（同一 Client 内唯一一份）**：Lifecycle 状态机、身份上下文（UserID/DeviceID）、TokenProvider（`Auth` 的 `TokenManager`）、Device、Logger、EventBus、Config、错误映射、HTTP Transport。

**独立（两套连接，互不牵连）**：
- IM = 旧 `LoginMgr` 的长连 WebSocket（`internal/interaction/long_conn_mgr.go`），RTC 信令走 IM 通道。
- RTC = `rtc.Manager` 状态机 + LiveKit WebRTC 媒体会话（媒体采集/播放/渲染由平台引擎负责，不进 Go Core）。
- IM 断线：RTC **已建立的通话状态**不会被 SDK 主动结束（`rtc.TestGroupMediaDisconnectKeepsBusinessState` 守护媒体断连不改业务态）；RTC 信令的**新事件**需要 IM 长连恢复才能收到——这是协议事实，不是耦合缺陷。
- RTC 结束/重连：不重置 IM 消息状态与 seq。E2E 用 `im_after_rtc_end_send/recv` 直接验证（RTC 通话结束后 B 发消息、A 正常收到）。
- `Client.Close` 是唯一同时收两类连接的入口；关闭一个 Client 不影响另一个 Client（E2E `client_a_close` → `client_b_survives_close` → `client_b_send_after_a_close`）。

## 4. 新账号登录 → 自信息同步 → 首发消息完整调用链

```
Client.Login
 └─ legacyIMRuntime.Login (client/legacy_runtime.go)
     ├─ mgr.InitSDK(cfg, connListener)        // 每 Client 独立 LoginMgr + 独立 DB 目录
     ├─ mgr.Login(ctx, userID, token)         // 内部 userRelated.go:337 login start → NewDataBase → WS 建连
     │    └─ 服务端 get_login_user 拉取自身资料，写入 LocalUser
     └─ syncSelfUserInfo(mgr)                 // 新增：context.WithoutCancel + 10s
          └─ mgr.User().SyncLoginUserInfo(ctx) // 消除“Login 已返回、LocalUser 尚未落地”的窗口

Client.IM().SendTextMessage
 └─ legacyIMRuntime.CreateTextMessage (构造消息 JSON)
 └─ legacyIMRuntime.SendMessage
     ├─ ctx = mgr.Context() + WithOperationID + WithSendMessageCallback + 30s 上界（不再提前 cancel）
     ├─ mgr.Conversation().SendMessage(ctx, ...)   // 异步提交到 sendTaskQueue
     │    └─ sendMessage → checkID → GetMessage → InsertMessage/InsertSendingMessage
     │         → TriggerCmdUpdateConversation → sendMessageToServer
     │              └─ LongConnMgr.SendReqWaitResp(constant.SendMsg) → 服务端下发 serverMsgID
     └─ 等待 sendResultCallback（OnSuccess/OnError/OnProgress）
          ├─ 成功：返回真实消息 JSON（含 serverMsgID、status:2）
          └─ 失败：返回 &sdkError{Code, Msg}，错误码透出到调用方
```

关键点：旧 API 的“return nil, nil”异步语义保持不变（`Client.IM().SendMessage` 是同步等待版，`aim_sdk.SendMessage` 仍走回调），两条路径的落库与上行是同一条 `Conversation.SendMessage` 实现。

## 5. 首发消息失败的真实根因与修复证据

**根因（不是返回值表象）**：`client/legacy_runtime.go` 原实现用 `conversationWith(ctx)` 派生 ctx 并在函数返回时 `defer cancel()`。而 `Conversation.SendMessage` 是**异步提交**，worker 稍后才落库并走 WS 上行——此时 ctx 已被取消。更糟的是 `internal/conversation_msg/send_queue.go` 的 `notifySendError` 在 `ctx.Value(ccontext.Callback)` 为 nil 时**静默 return**，于是“上下文已取消”这一错误被彻底吞掉：表现为 `SendTextMessage` 返回字面量 `null`、消息从未上行、对端永不收到。

**证据链**：

1. `tools/e2e/e2e_run3.log`（修复前）：发送任务执行到 `internal/conversation_msg/api.go:285 "before insert message is"` 后**再无任何后续日志**——既无 `send message to send channel success`（`long_conn_mgr.go:222`），也无发送失败日志。
2. 临时诊断探针（未入仓，已删除）带 10s 超时 + `runtime.Stack` 全量 goroutine dump：send 仅耗时 2.7ms、返回 `null`、B 端 10s 未收到；dump 显示 **16 个 `messageSender.worker` 全部空闲在 `send_queue.go:122` `for task := range m.queue`**，即队列里的任务已被消费完，却没有留下任何上行痕迹或错误。
3. 对照旧路径 `aim_sdk/caller.go:398 messageCall_`：只做 `WithOperationID + WithSendMessageCallback`，**从不创建按次 cancel 的 ctx**——这解释了为什么旧包级 API 一直没有此问题。

**修复（`client/legacy_runtime.go`）**：
1. 新增 `sendResultCallback`（实现 `aim_sdk_callback.SendMsgCallBack`，`sync.Once` + 带缓冲 chan 单次投递）与 `defaultSendTimeout = 30s`。
2. `SendMessage` 改为从 `mgr.Context()` 派生、附 `WithOperationID` + `WithSendMessageCallback`、带 30s 上界的 ctx 提交，**提交返回后不 cancel**；随后同步等待回调结果，把真实消息 JSON 或 `sdkError{Code,Msg}` 返回给调用方；调用方 ctx 取消则返回上下文错误。
3. 新增 `syncSelfUserInfo`（`context.WithoutCancel(mgr.Context())` + `loginSelfInfoTimeout = 10s` 调 `SyncLoginUserInfo`），失败只 `Warn` 不改登录结论——修掉 `message_check.go:752 GetLoginUser failed` 与首个消息 user 资料为空的窗口。

**修复证据**：诊断探针 send 耗时 306ms、返回完整消息 JSON（含服务端下发的 `serverMsgID`、`status:2`），B 端 listener 收到 `seq:4` 同一条消息；完整 E2E 由 18 PASS/2 FAIL 变为 20/20 PASS；本次最终回归 22/22 PASS（第 11 节）。

**没有使用的掩盖手段**：未伪造 UserID/资料/登录态、未回退旧全局用户兜底、未跳过 `GetLoginUser` 校验、未手工伪造消息或 Seq、未吞错误、未改服务端协议。

## 6. Legacy Adapter 委托情况与未委托原因

**机制**：`aim_sdk.Delegate`（5 方法，每个方法返回 `ok`）→ `LoginMgr.SetDelegate/Delegate`（实例级）→ `legacyadapter.Adapter.Attach/Detach`（把 adapter 挂到 `aim_sdk.UserForSDK`，卸载时恢复原委托）。该设计**不新增任何包级导出函数**，所以 140 行签名 golden 与 128 项 Invoke 注册表 golden 都不受影响（实测通过）。

| 已委托 API | 委托路径 | 托管条件（不满足即 `ok=false` 回退旧实现） |
|---|---|---|
| `GetLoginStatus` | `Delegate.LoginStatus` → `Client.State()/LoginStatus()` | 仅 `StateLoggedIn` |
| `GetLoginUserID` | `Delegate.LoginUserID` → `Client.UserID()` | UserID 非空 |
| `SendMessage` | `Delegate.SendMessage` → `Client.IM().SendMessage` | `offlinePushInfo` 为空/`{}`/`null` 且 `isOnlineOnly=false` |
| `GetAdvancedHistoryMessageList` | `Delegate.HistoryMessages` → `Client.IM().HistoryMessages` | `viewType==0` 且参数可解析 |
| `GetAllConversationList` | `Delegate.Conversations` → `Client.IM().Conversations` | Client 已登录 |

**未委托（有明确原因，不是遗留借口）**：
- 监听器 8 个 `Set*Listener`：写入旧默认实例的回调注册表，新旧实例各有一份回调表；迁移会改变“谁收到回调”的语义。
- 生命周期 6 个（`InitSDK/UnInitSDK/Login/Logout/SetAppBackgroundStatus/NetworkStatusChanged`）：直接改写旧全局身份与长连状态，接管会造成“双状态源”。
- 逃生口 2 个（`Invoke`/`MethodKind`）：与 128 项注册表、`UserForSDK` 单例绑定；改造会破坏注册表契约（触及即停，本次未动）。
- 其余 100+ 读写 API：依赖旧全局身份与旧 DB 句柄，无法在不改变公开行为的条件下迁移，登记到后续阶段（P7-C 之后）。

**Invoke 逃生口隔离**：`Client.invoke` 支持注入 `InvokeRunner`，注入后完全走宿主分发表；未注入时退化为 `aim_sdk.Invoke`（错误文案不变）。不同 Client 的 runner 互不共享（`client.TestP7BRInvokeRunnerIsolation`）。旧调用方代码零改动（`client.TestP7BRInvokeWithDefaultRunnerUsesLegacyRegistry`）。

## 7. `[SEQ_GAP]` 根因判断

**结论：不是首发失败的次生现象，也不是 SDK 缺陷，是服务端 seq 0 占位消息的历史行为。**

证据：B 端首次同步时，服务端在 `[0,3]` 区间返回 4 条记录，其中含 1 条 `status:4` 的 seq 0 空占位；`internal/conversation_msg/conversation_msg.go:283` 的 `MsgStatusHasDeleted` 分支走 `handleExceptionMessages`，打印 `[SEQ_GAP_+N]` 后 `continue`（**不派发 OnRecvNewMessage**）。修复后同样的占位日志仍出现，而真实消息（seq 4）正常派发——证明二者无关。首发失败期间的 `[SEQ_GAP_+0]` 与 `triggerConversation` 是登录同步拉到的历史残留（上一轮 E2E 产生的 RTC 通话记录消息 seq 1..3）。

## 8. `platform/` 归属与构建处理

- 内容：`platform/platform.go`（8.5 KB，平台适配契约：`Kind` 常量 web/ios/android/windows/macos/flutter/reactnative、`Config/Factory`、`Register/Unregister/NewEngine/Available`、`Transport.Send`、`NewRemoteEngine` + `remoteEngine` 全媒体方法 + `HandleEvent`，`var _ rtc.MediaEngine`）、`platform/platform_test.go`（2.7 KB）。
- 依赖：只 import `rtc`，无 `//go:build` 标签，无平台专有 import。
- 构建：`go build ./platform/`（native）与 `GOOS=js GOARCH=wasm go build ./platform/` 均成功；`go test ./platform/` ok。
- 归属判定：**P7-B 必要**。唯一引用方是 `client/client_test.go`，缺它则 `client` 提交点无法独立构建；同时它是 P7-B-7 定义的“媒体平台边界契约”的唯一落地点。
- 处理：2 个文件全部纳入本次最终提交，**不移动目录、不改内容**；其余非必要文件保持原状（`docs/UNIFIED_SDK_*.md`、`rtc/group*.go`、`examples/unified/` 等属既有未提交工作，未触碰）。

## 9. 构建与测试结果（真实执行）

环境：Go 1.27.5 windows/amd64（本机）/ linux/amd64（容器）；`aim-go-cgo-glibc:1.27`（Debian bookworm，gcc 12.2.0，glibc）；全部在 `GOFLAGS=-mod=readonly CGO_ENABLED=1 GOPROXY=https://goproxy.cn,direct` 下执行。

| 检查 | 命令 | 结果 |
|---|---|---|
| 构建 | `go build ./...` | PASS（exit 0） |
| 静态检查 | `go vet ./...` | PASS（exit 0） |
| 单测 | `go test -count=1 ./...` | PASS（22 个包 ok，44 个包无测试文件，FAIL=0） |
| 竞态 | `go test -count=1 -race ./...` | PASS（exit 0，含 `client`/`rtc`/`storage/sqlite`） |
| WASM | `GOOS=js GOARCH=wasm go build ./...` | PASS（exit 0） |
| C ABI（glibc） | `scripts/test-capi.sh`（c-shared + C smoke + Python smoke） | `built libaim_sdk.so` / `C ABI smoke PASS` / `Python C ABI smoke PASS` |
| Legacy 签名 golden | `go test ./aim_sdk -run TestP7BPublicAPISignatures` | PASS（140 行，零 diff） |
| Invoke 注册表 golden | `go test ./aim_sdk -run TestP7BInvokeRegistryCompatibility` | PASS（128 项，零 diff） |
| JSON/Callback 兼容 | `go test ./aim_sdk -run TestP7BLegacyJSONAndCallbackCompatibility` | PASS |

关键包用例数：`core` 12、`event` 15、`transport` 6、`storage` 2、`storage/sqlite` 3、`client` 12、`legacyadapter` 3、`aim_sdk` 11、`rtc` 25。

本节是**当前工作区**（P7-B + 用户进行中的 RTC 改造）的结果，用于证明交付形态的质量；**P7-B 提交点单独检出**的结果见第 14.1 节（21 个包 ok，`rtc` 用例数随群通话测试不在基线内而减少）。两处均 FAIL=0。

## 10. 隔离性与基础设施测试

| 验收点 | 用例 | 结果 |
|---|---|---|
| 多 Client 并行/隔离/Close 互不影响 | `client.TestClientIndependenceAndParallelLifecycle` | PASS |
| 生命周期幂等/失败回滚/ctx 取消 | `client.TestClientLifecycleIdempotencyAndErrors`、`TestClientContextCancellationAndRollback`、`core.TestLifecycle*`（4） | PASS |
| TokenProvider 并发刷新/single-flight/generation 防覆盖 | `core.TestTokenProviderSingleFlightAndErrors`、`TestTokenGenerationDoesNotOverwriteManualUpdate`、`client.TestClientUnifiedTokenProvider` | PASS |
| IM/RTC 共用同一 TokenSource（1501 触发一次刷新） | `rtc.TestHTTPClientUsesSharedTokenSourceAndRefreshesOnInvalidToken`、`...RefreshFailureSurfacesError` | PASS |
| Device 持久化/隔离/并发首建 | `core.TestDevicePersistenceAndIsolation`、`TestDeviceConcurrentLoadOrCreate`、`client.TestClientDevicePersistence` | PASS |
| EventBus 背压/FIFO/Panic 隔离/Close Drain/goroutine 泄漏/多 Bus 隔离 | `event` 15 个用例 | PASS |
| Storage 契约/隔离/重启持久化/既有表保留 | `storage`、`storage/sqlite` 5 个用例 | PASS |
| IM 门面使用 per-client runtime | `client.TestClientIMFacadeUsesPerClientRuntime` | PASS |

## 11. 真实 AIM Server + LiveKit E2E 结果

环境：`prod-aim-server-api-01`（10001 WS / 10002 API，healthy）、`prod-aim-server-livekit-01`（7880/7881/7882udp）、`aim-postgres`、`redis`、`rustfs`、`kafka`；账号 `p7b_user_a`（P7B A）与 `p7b_user_b`（P7B B），`platformID=5`，token 经 `get_admin_token → get_user_token` 现场获取（secret 只在容器环境读取，未落盘入仓）。探针在 glibc 容器内以 `CGO_ENABLED=1` 运行，经 `host.docker.internal` 访问宿主服务。

`E2E RESULT fail=0`，22/22 PASS：

| # | 用例 | 结果 | 说明 |
|---:|---|---|---|
| 1 | `client_a_new` / `client_b_new` | PASS | 两实例创建 |
| 2 | `client_a_start` / `client_b_start` | PASS | state=ready |
| 3 | `dual_login_a` / `dual_login_b` | PASS | 两账号并行登录，status=3，UserID 正确 |
| 4 | `distinct_users` | PASS | p7b_user_a vs p7b_user_b |
| 5 | `token_isolation` | PASS | 各自 177 字符 token，互不串用 |
| 6 | `token_unified_state` | PASS | `Client.Auth().Peek() == Client.Token()`，IM/RTC 同源 |
| 7 | `legacy_global_untouched` | PASS | 旧 `UserForSDK` 仍为未登录，新 Client 不写全局 |
| 8 | `im_send_text` | PASS（原 FAIL） | 返回含 `serverMsgID` 的真实 JSON，`senderNickname:"P7B A"` |
| 9 | `im_recv_text` | PASS（原 FAIL） | B 端真实收到，`seq:4` |
| 10 | `rtc_start_call` / `rtc_incoming_visible` / `rtc_accept_call` / `rtc_state_after_accept` / `rtc_end_call` | PASS×5 | 信令发起→来电可见→接听→状态同步→结束 |
| 11 | `im_after_rtc_end_send` / `im_after_rtc_end_recv` | PASS×2 | RTC 结束后 IM 仍可收发（RTC→IM 独立性，本次新增） |
| 12 | `client_a_close` / `client_b_survives_close` / `client_b_send_after_a_close` | PASS×3 | Close 隔离 |

**旧用例映射（不静默删除失败用例）**：原 20 项探针即上表 1–9 与 10–12 的子集（`im_send_text`、`im_recv_text` 为原 2 项 FAIL）；本次保留全部原用例，仅新增 `im_after_rtc_end_send`/`im_after_rtc_end_recv` 两项以覆盖“RTC 与 IM 生命周期独立”，因此 20 → 22 项。

### 11.1 最终复跑（在 P7-B 提交的独立检出上执行）

上一轮复跑（`tools/e2e/e2e_run7.log`）出现 5 项 FAIL，全部是 `StrangerMsgRequestPending`（1405），而非 SDK 回归。定性证据来自服务端日志（`prod-aim-server-api-01`）：

```
msg/privacy.go:39 stranger message blocked by receiver policy
{"policy":1,"requestStatus":1,"msgCount":3,"maxMsgCount":3,"reason":"request_pending"}
1405 StrangerMsgRequestPending message request is pending, wait for the receiver to accept
```

即：接收方 `p7b_user_b` 的陌生人消息策略处于「请求待接受」（`requestStatus:1`），允许的 3 条请求消息额度（`maxMsgCount:3`）已在 run6 用完，第 4 条起被服务端拒绝。同一 trace 内 RTC 通话记录消息（`contentType:123`、`seq:12`）仍正常投递，说明 SDK→网关→消息服务的链路本身正常。这是**服务端陌生人策略的累计额度**，与 `client/rtc.go` 调整无关。

处置方式（不修改服务端策略、不动既有账号数据）：用管理员 `user_register` 注册一对**全新**测试账号 `p7b_user_e`/`p7b_user_f`（`platformID=5`），重新取 token，在**独立检出 worktree**（`aim-core-sdk-wt-p7b` @ `ade03782`）内以 glibc 容器 `CGO_ENABLED=1` 重跑探针，结果 `E2E RESULT fail=0`、**22/22 PASS**（`tools/e2e/e2e_run8.log`）：

```
STEP PASS im_send_text                msgID 含 serverMsgID/status:2，senderNickname:"P7B E"
STEP PASS im_recv_text                recvLen=596
STEP PASS rtc_start_call / rtc_incoming_visible(callID=51994b30fac0fe71) / rtc_accept_call / rtc_state_after_accept / rtc_end_call
STEP PASS im_after_rtc_end_send / im_after_rtc_end_recv   recvLen=606
STEP PASS client_a_close / client_b_survives_close / client_b_send_after_a_close
E2E RESULT fail=0
```

结论：E2E 在**提交点本身**（不含用户进行中的 RTC 群通话代码）全绿，覆盖首发消息修复、双实例隔离、RTC 信令闭环、RTC→IM 独立性、Close 隔离五组能力。E2E 前置条件已写入测试说明：每轮需一对「未建立会话历史」的账号，或先由接收方接受消息请求，否则第 4 条消息会被服务端策略拒绝。

在报告定稿提交（`d0559951`）上又复跑一次（`tools/e2e/e2e_run9.log`，账号 `p7b_user_g`/`p7b_user_h`），同样 `E2E RESULT fail=0`、22/22 PASS（`rtc_incoming_visible callID=2b534ae11fc89c66`、`im_after_rtc_end_recv recvLen=606`）。即 E2E 在最终提交点可重复通过，不依赖某一次偶然状态。

**未覆盖的真实 E2E 项（明确记为 BLOCKED，不记 PASS）**：
- 媒体面（真实 WebRTC 收发流、音频质量）——需平台引擎（浏览器/桌面）与 LiveKit 媒体通道，Go Core 不含媒体实现，本阶段无法在无头环境验证。
- 离线消息与重新登录同步、重启后历史/设备身份——需要可控的“断网/杀进程”窗口与多轮重登脚本，本轮未执行（计划见 `reports/AIM_P7B_IM_RTC_E2E_TEST_PLAN.md`）。

## 12. 兼容性结果

- 140 个导出 API 签名**零改动**（golden 140 行零 diff）；实现层面仅新增 `Delegate`/委托分支，不新增包级导出函数。
- 128 项 Invoke 注册表**零改动**（golden 零 diff）；`MethodKind`、`Invoke` 错误文案保持。
- `sdk_struct` JSON tag、`aim_sdk_callback` 接口、消息协议与 Seq 语义、RTC 协议均未改。
- C ABI 导出符号与 v1 契约未改（glibc c-shared 构建 + C/Python smoke 双通过）。
- 旧示例调用方式不变（`examples/unified` 编译通过；E2E 中 `aim_sdk.GetLoginStatus/GetLoginUserID` 行为保持）。

## 13. 本次修改文件清单

代码（提交 `b1a9210c`：6 文件 +376/−9；提交 `ade03782`：1 文件 +32/−206）：

| 文件 | 变更 | 目的 |
|---|---|---|
| `client/legacy_runtime.go` | +114/−9 | 首发消息修复（不提前 cancel + 回调等待 + 错误透出）、`syncSelfUserInfo` |
| `aim_sdk/delegate.go` | +32 | `Delegate` 扩到 5 方法 + `delegateErrorCode` |
| `aim_sdk/conversation_msg.go` | +42 | `SendMessage`/`GetAdvancedHistoryMessageList`/`GetAllConversationList` 委托优先分支 |
| `aim_sdk/p7br_delegate_test.go` | +115 | 业务委托派发与回退契约测试 |
| `legacyadapter/adapter.go` | +73 | `SendMessage`/`HistoryMessages`/`Conversations` 实现 + 托管条件 |
| `e2e/p7br/main.go` | +9 | 新增 RTC 结束后 IM 独立性用例 + A 端 listener |
| `aim_sdk/p7b_compat_test.go` | +6/−2 | golden 读取归一化 CRLF，消除 Windows `autocrlf` 检出上的假失败 |
| `client/rtc.go` | +32/−206 | 移除群通话门面（`GroupManager`/`GroupSignaling`/`GroupCallSnapshot`/`ServerGroupMember` 及 10 个群通话 API）；`subscribeRTCEvents` 与 `EndCall` 改为能力探测，兼容两种 `rtc` 基线 |

新增文件：`platform/platform.go`（8.5 KB）、`platform/platform_test.go`（2.7 KB）、`reports/AIM_P7B_FINAL_ACCEPTANCE_REPORT.md`（本文件）。

文档（3 文件，+50/−14）：`docs/AIM_P7B_CLIENT_CORE_INTERFACE_DESIGN.md`（§12 委托机制、§13 platform 归属）、`docs/AIM_P7B_LEGACY_API_MAPPING.md`（委托状态摘要 + 5 行明细）、`docs/AIM_P7B_TEST_GUIDE.md`（E2E 运行方法、`CGO_ENABLED=0` 假失败陷阱、用例数校准）。

临时产物（未入仓，已删除）：`e2e/p7bdiag/`（上一轮根因定位用的 goroutine dump 探针，agent 自建，非用户文件）。

## 14. Git 提交记录与工作区保护

P7-B 提交序列（新→旧）：`ade03782`（群通话门面延后 + 能力探测，1 文件 +32/−206）、`b1a9210c`（首发消息修复 + Legacy 委托 + platform 归属 + 文档与报告，13 文件 +1097/−26）、`e4df93f8`（E2E 探针 + 收口报告）、`3aa8c16c`（接口设计/API 映射/测试说明）、`1d3fc9e1`（legacyadapter 委托钩子）、`53855027`（golden 冻结）、`b9f8afcb`（client 运行时）、`6d1c66f9`（storage）、`33e9f1cf`（transport）、`34ae90e8`（event）、`e8014ef4`（core）——累计 49 文件 +8972/−232。`ade03782` 的具体 hash 以 `git log --oneline -1` 为准（本报告内容与提交内容一致，避免自引用 hash）。

**工作区保护**：开始前 `git status --short` 为 39 项既有未提交工作（15 M + 4 D + 20 ??，含 `README.md`、`go.mod`/`go.sum`、`rtc/*`、`docs/UNIFIED_SDK_*.md`、`examples/unified/`、`sdk.tar.gz` 等）。本次全程**只提交确认属 P7-B 的文件**：未执行 `git add .`、未执行 `reset --hard`/`clean -fd`/`checkout .`/`restore .`、未切换分支、未改写既有提交、未触碰既有未提交文件。提交前逐个 diff 复核（例如 `aim_sdk/conversation_msg.go` 的 42 行全为委托分支，无额外改动）。

事故与处置：早前对 `aim_sdk` 目录整体执行 `go fmt`，误格式化既有的 `aim_sdk/privacy.go`、`aim_sdk/zz_invoke_registry.go`；已从快照 `D:\temp\im\workspace\aim-core-sdk-snapshots\P7B_20261216_102541` 逐字节还原，SHA-256 与快照一致，`git status` 对二者已无输出。此后的格式操作只作用于单文件。

本次提交后 `git status` 为 38 项既有工作（15 M + 4 D + 19 ??）；与开始前的 39 项（15 M + 4 D + 20 ??）相比只少一项：`e2e/p7bdiag/` —— 上一轮为定位首发消息失败而临时创建的诊断探针（agent 自建、从未入仓），本轮定位完成后删除，与会话中记录的「是否入仓未定」一致。用户既有文件**一个都没有改动、删除或提交**。

### 14.1 提交独立构建核验（已闭合）

**发现过程**：用 `git worktree add --detach` 单独检出 `b1a9210c`（不动主工作区）执行 `go build ./...`，报：

```
client/rtc.go:18:24: undefined: rtc.GroupManager
client/rtc.go:129:43: undefined: rtc.GroupSignaling
client/rtc.go:407:103: undefined: rtc.GroupCallSnapshot
client/rtc.go:425:102: undefined: rtc.ServerGroupMember
BUILD=1
```

根因：`client/rtc.go` 的群语音/视频门面依赖 `rtc.GroupManager/GroupSignaling/GroupCallSnapshot/ServerGroupMember`，其实现位于用户**进行中且不得提交**的 `rtc/group.go`、`rtc/group_http.go`、`rtc/group_manager.go`、`rtc/token_watch.go`；仅补这 4 个文件仍缺 `ErrInvalidArgs`，说明还牵动用户对 `rtc/state.go`、`rtc/events.go`、`rtc/manager.go` 等共 11 个 `rtc` 文件的改动（Phase 5 群通话改造）。

**用户裁决**：采用方案②——不授权把 11 个 `rtc` 文件纳入 P7-B 提交，改为把群通话门面延后到 P7-C。

**执行（提交 `ade03782`，仅 `client/rtc.go` 一个文件 +32/−206）**：

1. 移除群通话门面与实现：`rtcState.group`/`unsubscribeGroup`、`RTC.GroupManager()`、`buildGroupManager`、`bridgeGroupEvents`、`groupManagerOf`、群来电轮询补偿、`Bind` 中的群引擎链式分发，以及 `StartGroupAudioCall`…`HandleGroupBusinessNotification` 整段群通话 API 与 `requireGroup`。
2. 独立检出后又暴露第二层依赖：基线 `rtc` 的 `Emitter.OnAny` **无返回值**、`rtc.Manager` **没有 `EndCallRemote`**。用户明确不得回退这些已完成的 RTC 基础能力，因此**没有**引入空实现/伪接口/Mock，而是用**能力探测**（`any(m.Events()).(interface{ OnAny(rtc.EventHandler) func() })` 与 `interface{ EndCallRemote(context.Context, string, string) (*rtc.Snapshot, error) }` 断言）：能力存在即走真实实现，不存在则保留 no-op 退订与原错误。两种 `rtc` 版本都能编译，行为不变。
3. 未改动、未回退任何其他已完成的 RTC 基础能力；未提交、未修改用户 11 个进行中 `rtc` 文件（`git status` 提交前后均为 38 项既有工作）。

**独立检出验证结果**（worktree `aim-core-sdk-wt-p7b`，先在 `ade03782` 验证、报告定稿后在 `d0559951` 复验，`tools/e2e/standalone1.log`、`standalone2.log`，glibc 容器 `GOFLAGS=-mod=readonly CGO_ENABLED=1 GOPROXY=https://goproxy.cn,direct`）：

| 检查 | 命令 | 结果 |
|---|---|---|
| 构建 | `go build ./...` | `BUILD=0` |
| 静态检查 | `go vet ./...` | `VET=0` |
| 单测 | `go test -count=1 ./...` | `TEST=0`，`TEST_OK_PKGS=21` |
| 竞态 | `go test -count=1 -race ./...` | `RACE=0` |
| WASM | `GOOS=js GOARCH=wasm CGO_ENABLED=0 go build ./...` | PASS（注意：WASM 谓词必须 `CGO_ENABLED=0`，用 1 会假失败） |
| C ABI（glibc） | `CGO_ENABLED=1 go build -tags aim_sdk -buildmode=c-shared -o /tmp/b/libaim_sdk.so ./capi` → `cc` 编译 `examples/capi/smoke.c` → `python3 bindings/python/test_smoke.py` | `version=v0.1.0` / `C ABI smoke PASS` / `Python C ABI smoke PASS` |
| 真实 E2E | 同第 11.1 节（独立检出内 `go run ./e2e/p7br`） | `E2E RESULT fail=0`，22/22 PASS |

`d0559951`（报告定稿提交）复验结果与 `ade03782` 完全一致：`BUILD=0 VET=0 TEST=0 TEST_OK_PKGS=21 RACE=0 WASM=0 CAPI_BUILD=0 CAPI_CC=0 CAPI_SMOKE=0 PY_SMOKE=0 GOLDEN=0`（140 签名 + 128 Invoke golden 用例同批通过），E2E 22/22 PASS。

说明：worktree 检出后 `scripts/test-capi.sh` 因 `core.autocrlf` 变成 CRLF（报 `/usr/bin/env: 'bash\r'`），故 C ABI 用上表的等价手工命令执行，构建参数与脚本一致。

**附带修复**：`aim_sdk/p7b_compat_test.go` 的 golden 读取先归一化 CRLF——Windows `autocrlf` 检出会让 golden 变成 CRLF，导致「140 vs 140 行全量差异」的假失败（已在 CRLF worktree 与 LF 工作区双向验证 7 个 golden 用例全 PASS）。

### 14.2 群通话门面的延后边界（P7-C 交付项）

| 归属 | 内容 |
|---|---|
| 已从 P7-B 移除（P7-C 实现） | `client/rtc.go` 中 `RTC.GroupManager()` 门面、`StartGroupAudioCall`/`StartGroupVideoCall`/`AcceptGroupCall`/`RejectGroupCall`/`EndGroupCall`/`GetGroupCallSnapshot`/`ListGroupCallMembers`/`InviteGroupMembers`/`HandleGroupBusinessNotification` 等群通话方法、`groupManager` 构建与群事件桥接、群来电轮询补偿、`Bind` 的群引擎分发 |
| 依赖的 `rtc` 群通话实现（用户进行中，未提交） | `rtc/group.go`、`rtc/group_http.go`、`rtc/group_manager.go`、`rtc/token_watch.go` 及 `rtc/state.go`、`rtc/events.go`、`rtc/manager.go` 等 11 个文件的群通话相关改动；类型 `rtc.GroupManager`/`GroupSignaling`/`GroupCallSnapshot`/`ServerGroupMember` |
| 保持不变（P7-B 已交付） | 一对一 RTC 门面（`StartCall`/`AcceptCall`/`EndCall`/`Snapshot`/事件订阅）、RTC 状态机与信令、IM/RTC 共享 Lifecycle/Auth/Device/EventBus/Transport、Legacy 140 API golden、128 项 Invoke 注册表 |
| 验收口径 | P7-B 不以任何形式提前暴露群通话能力，也不引入空实现/伪接口/Mock；P7-C 在群通话实现落地后统一恢复门面并补齐 E2E（9 人上限、并发、多设备、房间清理） |

## 15. 未完成事项与已知限制

1. **musl C ABI 不发布**：`aim-go-cgo:1.27`（alpine/musl）下 `c-shared` 首次调用 exit 139；已用**不含 SDK 代码**的最小 Go c-shared 程序在同样镜像复现，定位为 Go Runtime 与 musl 启动参数（`_rt0_amd64_lib` 对 argc/argv 走 C ABI 寄存器）的交互，非 SDK 缺陷。诊断细节见 `reports/AIM_P7B_C_ABI_MUSL_DIAGNOSTIC.md`，本轮按要求不重复无效排查。**固定发布工具链**：Go 1.27.5、`CGO_ENABLED=1`、glibc（Debian bookworm，gcc 12.2.0，镜像 `aim-go-cgo-glibc:1.27`）、C ABI smoke 在 glibc 容器内执行；musl 目标暂不支持。
2. **Legacy 委托覆盖面**：5/N。监听器、生命周期、逃生口与 100+ 依赖旧全局身份的 API 仍走遗留实现（原因见第 6 节），属 P7-C 之后的门面扩展工作。
3. **WASM 平台实现未完全抽离**：`pkg/db/db_js.go`、`internal/third/file/file_js.go`、`wasm/indexdb` 仍直接 import `wasm/exec`；它们在 `js,wasm` 构建标签内，属平台实现层，不污染 Core（`core/boundary_test.go` + `platform/platform_test.go` 门禁守护），完整抽离登记后续平台阶段。
4. **真实 E2E 未覆盖媒体面、离线/重登**：见第 11 节 BLOCKED 项与测试计划。
5. **群通话门面延后至 P7-C**：`client/rtc.go` 不再暴露 `GroupManager`/群通话 API，一对一 RTC 与既有 RTC 基础能力不变；群通话能力与其门面在 P7-C 统一实现接入（边界见第 14.2 节）。这是用户裁决的结果，不是遗留缺陷。
6. **E2E 账号前置条件**：服务端陌生人消息策略（`policy:1`、`maxMsgCount:3`）对同一账号对只放行 3 条"请求待接受"消息，第 4 条起返回 1405 `StrangerMsgRequestPending`。复跑须使用一对无会话历史的新账号（本轮用 `p7b_user_e`/`p7b_user_f`）或先由接收方接受请求；此为服务端策略约束，SDK 与协议未作改动。
7. **既有未提交工作保持原状**：38 项（15 M + 4 D + 19 ??，含 `README.md`、`rtc/group*.go` 等）未纳入本次提交，需由用户决定归属；因此 `README.md` 未在本轮更新，架构说明统一落在 `docs/AIM_P7B_*.md`。

## 16. 验收判定

验收条件全部满足：新 Client 独立运行、多 Client 隔离、自信息同步、首发消息真实发送、对端真实收到、Seq/历史正常、Legacy 兼容（140 签名 + 128 Invoke golden 零 diff）、必要委托完成、IM/RTC 共享基础设施且连接独立、平台依赖归属清晰、原生/race/vet/WASM/C ABI 全通过、真实 E2E 无阻塞性失败、文档与代码一致、工作区归属清晰。

此前唯一未闭合的**提交边界**项已按用户裁决（方案②）闭合：`ade03782` 这一提交点用 `git worktree --detach` 单独检出后，`go build ./...`、`go vet ./...`、`go test ./...`（21 包 ok）、`go test -race ./...`、WASM 构建、glibc C ABI smoke（C + Python）、真实 E2E（22/22，`fail=0`）全部通过（第 14.1、11.1 节）。群通话门面按边界延后到 P7-C，未引入任何临时实现。

**最终状态：`AIM_P7B_COMPLETE_WAITING_FOR_ACCEPTANCE`**

- 已达标：功能、隔离、兼容、构建与测试矩阵（含独立检出）、真实 E2E、文档一致性、提交边界自洽。
- 未纳入：用户进行中的 11 个 `rtc` 群通话文件与其门面（P7-C 交付），38 项既有未提交工作零改动。
- P7-B 开发到此停止，不再新增功能或重构，等待人工验收；P7-C（RTC 状态机重构、群通话门面实现、媒体 Session、资源释放治理）在验收通过后启动。
