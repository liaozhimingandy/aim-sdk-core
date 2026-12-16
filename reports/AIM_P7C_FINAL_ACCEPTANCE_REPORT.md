# AIM P7-C 最终验收报告

> 状态：**AIM_P7C_COMPLETE_WAITING_FOR_ACCEPTANCE**
> 阶段：P7-C 统一 Client 的 IM + RTC 架构收敛与完整接入（单阶段，未拆子工作包）
> 仓库：`D:\temp\im\workspace\aim-core-sdk`，分支 `quality/code-audit`
> 基线：P7-B 冻结于 `60017a51`（`AIM_P7B_COMPLETE_WAITING_FOR_ACCEPTANCE`）
> 环境：真实 AIM Server（`aim-server:rtc-phase5f`，WS 10001 / API 10002）+ 真实 LiveKit v1.14（7880/7881/7882）+ PostgreSQL/Redis

## 1. 验收结论

| 验收项 | 结论 | 证据位置 |
| --- | --- | --- |
| 统一 Client 架构稳定 | PASS | §4、`go test -race`、`client/p7b_test.go` |
| IM 与 RTC 共享基础设施、业务模块独立 | PASS | §4、§5 |
| 一对一 RTC 状态机正确 | PASS | §5、`rtc/p7c_state_test.go`、E2E 22 步 |
| MediaSession 生命周期正确 | PASS | §6、`client/rtc_group_test.go`、race |
| 群通话能力完整接入 | PASS | §7、E2E 群通话 14 步 |
| 服务端强制 9 人上限 | PASS | §8、`e2e/p7c` 证据 |
| 多设备身份与并发控制正确 | PASS（真实双设备并发接听除外，见 §15） | §8、§9 |
| Room / Participant 生命周期正确 | PASS | §7、§8 |
| IM 与 RTC 连接相互独立 | PASS | §6、E2E `im_after_rtc_end_recv` |
| 通话记录进入 IM 消息体系 | PASS | §10、`test/cmd/rtcprobe` |
| 多 Client 隔离 | PASS | §9、E2E `client_b_survives_close` |
| Logout / Close 无明显资源泄漏 | PASS | §9、`rtc/group_manager.go Reset`、race |
| 真实 E2E | PASS（媒体层限制见 §15） | §11 |
| Race 与构建测试 | PASS | §12 |
| 兼容性无回归 | PASS（140 签名 + 128 Invoke Golden） | §12 |
| 文档与实现一致 | PASS | §14 |
| P7-C Git 基线可独立检出 | PASS | §13 |

## 2. 阶段目标与本次交付范围

P7-C 的目标是把 AIM SDK 收敛成一个真正的统一 Client：一个 Client、一套登录与身份、一套 Token 管理、一套设备身份、一套事件设施、一套生命周期；IM 与 RTC 作为两个独立业务模块，可独立运行也可协同运行。

本次实际完成：

1. RTC 一对一状态机缺陷修复（7 类，见 §5）；
2. MediaSession 架构收敛（引擎槽位多路复用、按 callID 隔离、释放顺序，见 §6）；
3. 群通话从"仅有 `rtc` 包内实现"接入到 `client` 门面（20 余个门面 + 事件桥接 + 业务通知分流，见 §7）；
4. 群通话 9 人上限、并发抢名额、同账号多设备的行为验证（服务端权威，见 §8）；
5. 通话记录进入现有 IM 消息体系（contentType 123/124、call_id 幂等，见 §10）；
6. 全量门禁（build/vet/test/race/WASM/C ABI/C+Python smoke/Golden，见 §12）；
7. 真实 Server + 真实 LiveKit E2E（1:1 22 步、群通话 14 步、3 人与 9 人真实媒体，见 §11）；
8. 5 份文档 + README 更新（见 §14）；
9. P7-C Git 分批提交与独立检出复验（见 §13）。

范围外（未做，也不属于 P7-C）：平台侧真实采集/渲染实现、Server 协议或 DB 变更、musl 发布限制重排查。

## 3. 执行前代码保护

按用户要求先盘点再动手，未使用 `git add .`、`git reset --hard`、`git clean -fd`：

- 分支 `quality/code-audit`，起始 HEAD `60017a51`；`git status --short` 为 38 项（15 M / 4 D / 19 ??）；
- 逐项确认归属：
  - **RTC 群通话实现（P7-C 前置成果，已整合进 P7-C 提交）**：`rtc/group.go`、`rtc/group_http.go`、`rtc/group_manager.go`、`rtc/group_test.go`、`rtc/phase5_events_test.go`、`rtc/token_watch.go`，以及 `rtc/events.go`、`rtc/state.go`、`rtc/manager.go`、`rtc/client.go`、`rtc/engine.go`、`rtc/client_test.go`、`rtc/manager_test.go` 的修改；
  - **通话记录入 IM**：`internal/conversation_msg/conversion.go`、`pkg/converter/conversation.go`、`pkg/constant/constant.go`、`third_party/aim-protocol/constant/constant.go`、`sdk_struct/sdk_struct.go` 及两个新增测试；
  - **不属 P7-C，保持原状**：`README.md` 的协议文档归并改动（本次只做增量追加）、4 个 docs 删除、`go.mod`/`go.sum`、`artifacts/`、`sdk.tar.gz`、`reports/unified-*.log`、`third_party/aim-protocol/brandtest/`、`docs/UNIFIED_SDK_*.md`、`examples/unified/`、`scripts/e2e-unified-rtc.sh`。
- 未提交工作从 38 项减少到 16 项，剩余项均属上述"不属 P7-C"分类，内容未改动（README 仅追加 P7-C 段落）。
- 未改写既有提交历史，未触碰用户既有工作区 `D:/temp/aim-ci-sdk`、`D:/temp/aim-ci-sdk-dev`。

## 4. 统一 Client 架构收敛

现状（真实实现）：

- `client.Client` 持有 `lifecycle`、`auth`（`core.TokenManager`）、`device`、`logger`、`events`（`event.Bus`）、`storage`、`transport`、`imRuntime`、`rtcState`、`runtimeCtx`；
- `Login` 一次性完成：Lifecycle 启动 → Device 解析/生成 → Storage 打开 → TokenProvider 就绪 → IMRuntime 构建 → `startRTC`；
- IM 与 RTC 共用同一个 userID、DeviceID、Logger、Bus、错误体系与配置；RTC 不再单独登录、不再自建 Token 管理器；
- 多 Client 全部实例级：默认 IMRuntime 使用独立 `aim_sdk.LoginMgr`，不读 `aim_sdk.UserForSDK` 全局单例；`Config.TokenProvider` 可注入独立实例。

本次为架构收敛做的具体改动：

- `client/rtc.go` 的 `rtcState` 由"单管理器"扩展为"1:1 + 群 + 共享引擎路由 + 业务通知桥 + 双退订函数"；
- `client/rtc_group.go` 新增 `engineRouter`（解决平台只有一个引擎事件槽位，1:1 与群互相覆盖的问题）与 `groupBusinessBridge`（只消费群通话通知、其余转交宿主监听器）；
- `Client.RTC().*` 媒体控制方法统一按"当前活跃通话类型"路由，避免群与 1:1 同时接收媒体指令；
- 1:1 与群通话在同一 Client 内互斥（`ErrCallBusy`），跨 Client 不互斥。

架构文档：`docs/architecture/AIM_CLIENT_IM_RTC_ARCHITECTURE.md`。

## 5. RTC 状态机修复清单

审计发现的 7 类缺陷与修复：

| 编号 | 缺陷 | 修复 |
| --- | --- | --- |
| G1 | `AcceptCall` 媒体失败却标记 `Connected` 并发 `call.connected` | 媒体失败保持 `StateConnecting`，发 `media.failed`（State=Connecting）+ `media.disconnected`，并把错误返回调用方（签名改为 `(*Snapshot, error)`） |
| G2 | 终态不幂等（`Ended→Ended` 被判非法） | `setStateLocked` 同态返回 nil；新增 `State.IsTerminalState()`（ended/rejected/cancelled/failed） |
| G3 | Reject/Cancel/End 先改本地终态再发信令，失败后卡在终态 | 记录 `prev` 状态，信令失败 `rollback` 回原状态并发 `call.failed`；`EndCall` 本地已终态则幂等返回、只发一次信令 |
| G4 | 主叫侧无服务端状态推进（1:1 无推送，可能长期停 `Connecting`） | 新增 `Manager.Reconcile`（`GetCallState` + `ApplyServerState`），在来电轮询周期内兜底推进 |
| G5 | 单个 `MediaEngine` 被 1:1 与群各自 `SetEventHandler` 覆盖 | `engineRouter`：累积处理器 + 固定分发槽位，`dispatch` 复制切片后逐个调用，单处理器 panic 不影响其他 |
| G6 | `client` 层完全未接群通话 | `client/rtc_group.go` 20 余门面 + `bridgeGroupEvents` + `startRTC/stopRTC` 装配 |
| G7 | `GroupManager.Reset` 只关 Token watch 不断媒体 | `Reset` 统计 Connected/Connecting/Reconnecting 的本地 call，逐个 `engine.Disconnect`（5s 超时），失败发 `group.media.disconnected`，清零 `mediaState` |

回归保护：`rtc/p7c_state_test.go` 新增 4 个用例（Accept 媒体失败保持 connecting、Reject 信令失败回滚、Reconcile 推进主叫状态、终态幂等）；用户既有的并发 `EndCall` 用例改为 `TestEndCallConcurrentIdempotent`（32 并发全部成功 + 实际信令 1 次 + 终态 ended），语义变更已记录在用例注释。

状态机文档：`docs/rtc/AIM_RTC_STATE_MACHINE.md`。

## 6. MediaSession 治理

- 每个通话一个 Session：1:1 = `rtc.Call`（`Manager.active`），群 = `groupCallLocal`（`GroupManager.locals[callID]`）；群不是"全局一个会话"；
- Session 标识 = `CallID + RoomName + Identity/DeviceID`；回调按 callID 命中才处理，旧 Session 的异步回调不会写进新 Session；
- 业务通知分流：`groupBusinessBridge` 先给群管理器，返回 false 才转宿主监听器，不吞用户消息；`stopRTC` 先摘桥接器再退订，避免关闭后写已释放对象；
- Token Watcher：只监听服务端 `JoinToken.ExpiresAt` 并发 `token.expiring`，不重建 TokenProvider、不自行续签；`Reset`/`disconnectMedia` 关闭 watcher；
- 状态解耦：Room 连接成功 ≠ 通话建立（业务仍 `connecting`）；媒体 `disconnected` 不会把业务改成 ended；IM 断开不影响任何 RTC 状态；
- 释放顺序：停新事件 → 断媒体 → 清本地态；`Client.Close` 先 `stopRTC` 再取消 Client ctx 再关 Storage；
- 重连不新建重复 Session，同一 callID 复用本地态，引擎重连幂等。

文档：`docs/rtc/AIM_RTC_MEDIA_SESSION.md`。

## 7. 群通话完整接入

`client` 层新增门面（全部真实可用，非空实现/非 Mock）：

`StartGroupAudioCall`、`StartGroupVideoCall`、`InviteGroupParticipants`、`AcceptGroupCall`、`RejectGroupCall`、`JoinGroupCall`、`LeaveGroupCall`、`EndGroupCall`、`RemoveGroupCallMember`、`GetGroupCallState`、`GroupCallParticipants`、`ActiveGroupCall`、`GroupCallSnapshot`、`IncomingGroupCalls`、`GroupMediaState`、`HandleGroupBusinessNotification`、`GroupManager()`。

配套：

- 群事件桥接：`rtc.group.*` 服务端事件 → Bus 事件 `rtc.group.xxx`（`Key=CallID`，`Category=RTC`）；
- 群来电轮询兜底：`watchIncoming` 内 `ListIncomingGroupCalls` + `seen` 去重，发 `rtc.group.call.incoming`；
- 业务通知：IM WebSocket `BusinessNotification(key="rtc.group_call")` → `GroupManager.HandleBusinessNotification`，未消费转宿主；
- 媒体控制全路由：麦克风/摄像头/扬声器/切摄像头/画质/设备/媒体状态在群活跃时打到群管理器；
- 互斥：1:1 活跃时 `StartGroup*`/`JoinGroupCall` 返回 `ErrCallBusy`；群活跃时 `StartCall` 返回 `ErrCallBusy`。

文档：`docs/rtc/AIM_GROUP_CALL.md`。

## 8. 群通话 9 人上限与并发（服务端权威）

规则与实现归属：人数由 AIM Server 在 `rtc_group_calls` / `rtc_group_call_members` 上原子校验；SDK 本地不做放行、不做人数拦截（仅把 `1810` 映射为 `rtc.ErrGroupCallFull`）。

真实环境证据（`e2e/p7c`，群 `p7cgrp2`，10 个真实账号、10 个独立 Client、独立 DeviceID）：

```
ten_clients_login       10 clients online
start_group_call        callID=3debd6d2cb080d0f state=1
accept_invited          accept_fail=0
join_nine_members       joined=9
participants_nine       occupied=9 users=9 total=10
tenth_rejected          err=group call is full: RTCGroupCallFull
leave_for_race          slot released
race_last_slot          winners=1
participants_after_race occupied=9
same_account_second_device join_err=<nil> occupied=9 users=9
end_group_call          state=4
state_after_end         state=4
group_call_record_msg   clientMsgID=rtc_call_record_3debd6d2cb080d0f sessionType=3 contentType=123 msgFrom=200 record_count=1
im_group_send_after_call ok
E2E RESULT fail=0
```

解读：

- 第 9 人可加入（`joined=9`），第 10 人被服务端拒绝（`RTCGroupCallFull`）；
- 并发争抢最后一个名额只产生 1 个成功者（`winners=1`）；
- 同一账号第二台设备加入不额外占名额（`occupied=9 users=9`）；
- 成员退出后名额释放、结束时 `state=4` 且 `occupied` 清理；
- 群通话整场只生成一条通话记录消息。

真实媒体证据（`test/cmd/groupcallprobe`，真实 LiveKit，pion 媒体替身）：

| 场景 | 结果 |
| --- | --- |
| 群语音 3 人（owner m + n + k） | 3 个客户端 `ok=true`、`mediaConnectedAtJoin=true`、`finalMediaState=connected` |
| 群视频 3 人 | 3 个客户端 `ok=true`，`hasAudioPublication=true`、`hasVideoPublication=true`、`subscribedAudioTracks=2`、`subscribedVideoTracks=2`，`connects=1`、`reconnects=0` |
| 群语音 9 人 | 9 个客户端 `ok=true`、`join=true`、`subscribedAudioTracks=8`，`finalOccupied=9`；owner 结束呼叫后全部 `biz=4`、`occ=0`、`leftReason=call_ended` |

媒体层限制见 §15（无头环境，非真机）。

## 9. 事件、错误、生命周期与多 Client

事件：

- 1:1 与群事件都上 `event.Bus`，`Type` 前缀区分（`call.*` / `group.call.*` / `media.*` / `group.media.*`），`Key=CallID`；
- 单个监听器 panic 不影响其他监听器（分发器隔离）；`Close` 后不再派发过期事件；
- Legacy 回调与 EventBus 并存：IM 侧由 `connListener`/`messageBridge` 桥接，RTC 侧由 `GroupEmitter.OnAny` 兼容订阅。

错误：统一保留原始原因与上下文，支持 `errors.Is`：

`rtc.ErrCallNotFound`、`ErrIllegalTransition`、`ErrNoPermission`、`ErrCallBusy`、`ErrCallTerminated`、`ErrRTCDisabled`、`ErrInvalidArgs`、`ErrDeviceUnauthorized`、`ErrGroupCallNotFound`、`ErrGroupCallFull`、`ErrGroupCallActive`、`ErrNotGroupMember`、`ErrGroupCallForbidden`、`ErrEngineNotReady`、`ErrNotConnected`；Client 侧 `ErrNotInitialized`/`ErrAlreadyInitialized`/`ErrNotLoggedIn`。

服务端错误码映射对齐全段：1801–1808（1:1）、1809–1813（群），`rtc/client_test.go` 覆盖 1801–1808 的逐码断言，群错误码由 `rtc/group_test.go` 与 E2E 覆盖。

生命周期：

| 场景 | 行为 |
| --- | --- |
| Logout | 停 RTC（摘业务桥 → 退订 → `GroupManager.Reset` → `Manager.Reset`）、停来电轮询与 Token watcher、停 IM；保留 Storage/DeviceID |
| Close | 先阻止新任务 → 取消 Client ctx → 等 Worker 退出 → 释放媒体 → 清订阅 → 关 Storage |
| IM 断开 | RTC 业务与媒体不受影响；恢复后 `Reconcile` 对齐服务端状态，不重建媒体 |
| 媒体断开 | 只改 `MediaState`（reconnecting/disconnected），业务保持 connected |
| 多 Client | 身份/Token/Device/IM 连接/RTC Session/事件/Storage 全隔离；`Close A` 不影响 `B`（E2E `client_b_survives_close statusB=3`、`client_b_send_after_a_close ok`） |

## 10. 通话记录进入 IM 体系

1:1（`test/cmd/rtcprobe`，`p7c_user_m ↔ p7c_user_n`）：

| 场景 | 结果 |
| --- | --- |
| 语音（callType=1） | 双方 `contentType=123`、`seq=1`、`record_count=1`、`dup_in_session=1`、`synced=true`、`final_state=4` |
| 视频（callType=2） | 双方 `contentType=124`、`seq=2`、`record_count=1`、`synced=true` |

共同项：`clientMsgID=rtc_call_record_<callID>`、`msgFrom=200`、`offline_record_count=0`；消息走服务端持久化 + Seq + 离线/历史同步，SDK 不在本地伪造。

群通话：一条群聊记录（`sessionType=3`、`contentType=123`、`clientMsgID=rtc_call_record_<callID>`），`call_id` 数据库级幂等（重复推送不产生第二条）。

## 11. 真实 E2E 结果

| 探针 | 覆盖 | 结果 |
| --- | --- | --- |
| `e2e/p7br`（统一 Client 1:1） | 建立连接、发起/来电/接听/挂断、通话后 IM 收发、多 Client 隔离 | 22/22 PASS，`E2E RESULT fail=0` |
| `e2e/p7c`（群通话） | 10 账号登录、发起、邀请、接听、9 占位、第 10 人拒绝、并发抢名额、同账号第二设备、结束、状态、记录、结束后 IM 群消息 | 14/14 PASS，`fail=0` |
| `test/cmd/rtcprobe` | 1:1 通话记录（音/视频、seq、幂等、同步） | PASS |
| `test/cmd/groupcallprobe` | 真实 LiveKit 3 人 / 9 人媒体发布与订阅、结束语义 | PASS |

E2E 关键行（1:1）：

```
rtc_start_call ok
rtc_incoming_visible callID=2296f35dff4804f0
rtc_accept_call ok
rtc_end_call ok
im_after_rtc_end_recv recvLen=606
client_b_survives_close statusB=3
client_b_send_after_a_close ok
E2E RESULT fail=0
```

## 12. 构建与测试矩阵（独立检出复验）

复验方式：`git worktree add --detach D:\temp\aim-p7c-verify HEAD`（干净检出，`git status` 0 项），在 glibc 容器 `aim-go-cgo-glibc:1.27` 内执行。

| 项目 | 命令 | 结果 |
| --- | --- | --- |
| Build | `go build ./...` | `BUILD_OK` |
| Vet | `go vet ./...` | `VET_OK` |
| Test | `go test -count=1 ./...` | `TEST_EXIT=0`（`rtc`/`client`/`storage`/`storage/sqlite`/`transport`/`pkg/*`/`legacyadapter`/`msgtest` 全 ok） |
| Race | `go test -race -count=1 ./...` | `RACE_EXIT=0` |
| WASM | `CGO_ENABLED=0 GOOS=js GOARCH=wasm go build ./...` | `WASM_OK` |
| C ABI | `go build -tags aim_sdk -buildmode=c-shared ./capi` | `ABI_OK` |
| C smoke | `cc examples/capi/smoke.c -laim_sdk` | `C ABI smoke PASS` |
| Python smoke | `bindings/python/test_smoke.py` | `Python C ABI smoke PASS` |
| Legacy 签名 Golden（140 项） | `go test -run P7B ./aim_sdk` | `TestP7BPublicAPISignatures` PASS |
| Invoke 注册表 Golden（128 项） | 同上 | `TestP7BInvokeRegistryCompatibility` PASS |
| Legacy JSON/回调Golden | 同上 | `TestP7BLegacyJSONAndCallbackCompatibility` PASS |

说明：host 为 Windows，`CGO_ENABLED=0` 下 `storage/sqlite` 走 stub 会失败（既有预期），因此最终门禁以 glibc 容器结果为准；musl 的 c-shared 崩溃属既有发布限制，本阶段按要求未重复排查。

专项测试覆盖：

- `rtc/p7c_state_test.go`：4 个状态机用例；
- `rtc/manager_test.go`：并发 End 幂等（32 并发）；
- `rtc/group_test.go`、`rtc/phase5_events_test.go`：群成员合并、事件去重、Token 过期、媒体事件；
- `client/rtc_group_test.go`：引擎双管理器分发、桥接未消费转发、nil 群管理器安全、未初始化门面报错；
- `client/p7b_test.go`：多 Client 并行生命周期、TokenProvider 统一、Device 持久化、Context 取消回滚；
- `storage`/`pkg/db` 契约测试：随 `./...` 通过；
- `event` 并发与关闭：随 `./...` 通过。

## 13. Git 基线

P7-C 提交（按功能分批，未使用 `git add .`）：

| 提交 | 内容 |
| --- | --- |
| `6b89727a` | RTC 群通话实现与一对一状态机收敛（`rtc/*` 13 个文件） |
| `618e76b1` | 统一 Client 接入群通话门面与媒体路由（`client/rtc.go`、`client/rtc_group.go`、`rtc_group_test.go`、`legacy_runtime.go`） |
| `a6d41f5d` | RTC 通话记录进入 IM 消息体系（`sdk_struct`、`pkg/constant`、`internal/conversation_msg`、`pkg/converter`、协议常量 + 2 个测试） |
| `f86af7d5` | 真实环境 E2E 探针（`e2e/p7br`、`e2e/p7c`、`test/cmd/rtcprobe`、`test/cmd/groupcallprobe`） |
| `2e3f3f55` | 架构与 RTC 文档 + README 增量 |

- 未改写 P7-B 历史（`60017a51` 保持为 P7-C 的父提交基线段）；
- 未提交/未删除用户既有的 16 项未提交内容（见 §3），`git status --short` 剩余项与开工时一致（README 仅新增 P7-C 段落）；
- 独立检出可构建、可测试（§12），满足"从独立检出状态构建和运行核心 SDK"。

## 14. 文档交付

| 文档 | 内容 |
| --- | --- |
| `docs/architecture/AIM_CLIENT_IM_RTC_ARCHITECTURE.md` | 统一 Client 结构、初始化、共享设施、模块边界、调用关系、事件、互斥、多设备、Logout/Close、跨平台、服务端与端口、故障排查 |
| `docs/rtc/AIM_RTC_STATE_MACHINE.md` | 四层状态、迁移表、操作语义、媒体事件映射、群状态机、并发保护 |
| `docs/rtc/AIM_RTC_MEDIA_SESSION.md` | Session 构成、建立流程、回调绑定与隔离、Token watcher、状态解耦、重连、释放、多 Client 隔离、验证证据 |
| `docs/rtc/AIM_GROUP_CALL.md` | 接口、快照模型、事件表、业务流程、9 人规则、Room/Participant 生命周期、通话记录、服务端依赖、限制、测试 |
| `README.md` | 新增"统一 Client（IM + RTC）"用法与文档索引（保留用户既有协议兼容性说明） |

文档全部基于当前代码与实测，不写"目标态"；已明确标注 `ErrGroupCallFull` 注释残留"10 人"措辞、以服务端 `maxParticipants=9` 为准。

## 15. 未覆盖项与限制（如实记录）

1. **真实 9 人媒体不是 9 台真机**：验证使用 9 个独立客户端进程 + pion 媒体替身，连接的是真实 AIM Server 与真实 LiveKit；音频/视频的采集与渲染依赖平台侧（浏览器 `livekit-client`、iOS/Android/Flutter/RN SDK），本无头环境无摄像头/麦克风。
2. **Phone/Web 平台媒体未真机验证**：WASM 仅验证构建通过，不等于浏览器运行通过；`cross compile ≠ 平台运行通过`，与 P7-B 口径一致。
3. **真实双设备并发接听**：用同账号两个独立 Client（不同 DeviceID）验证了"不重复占名额"，但未用两台真实手机同时接听同一通话。
4. **弱网重连**：用 `simulateDrop`/`simulateReconnect` 与 LiveKit 真实断开场景验证状态不被错改，未做真机弱网（丢包/抖动）压测。
5. **App 前后台切换**：Go Core 无前后台概念，由平台层在切后台时决定是否 `SetCamera/SetMicrophone`；未在真机验证。
6. **IM 断开后 RTC 继续**：代码路径与状态机保证独立（§6），E2E 未单独构造"IM 断线但 RTC 保持"的时序（需平台层强制断 WS 才能稳定复现）。
7. 服务端源码不在本机，9 人上限的原子性以实测行为（第 10 人拒绝、并发 winners=1、多设备不重复占位）为证据，未做服务端代码级复核。

以上均为测试环境/平台侧限制，不影响 Go Core 的验收结论；如需要在真机层面复验，建议由平台适配方按 `docs/rtc/AIM_GROUP_CALL.md` §11 的探针清单执行。

## 16. 结论

P7-C 在真实 Server + 真实 LiveKit 环境下完成：统一 Client 架构收敛、一对一状态机修复、MediaSession 治理、群通话完整接入、9 人上限服务端强制、通话记录入 IM、多 Client 隔离、全量门禁与独立检出复验。

最终状态：**AIM_P7C_COMPLETE_WAITING_FOR_ACCEPTANCE**。

P7-C 开发到此停止，不再新增功能或额外重构；等待人工验收。
