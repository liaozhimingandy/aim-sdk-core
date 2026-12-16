# AIM Go SDK 弱网络通讯能力审计

- 仓库：`D:\temp\im\workspace\aim-core-sdk`
- 分支：`quality/code-audit`
- HEAD：`def68c1b`（`ci: harden SDK builds and trim client artifacts`）
- 服务端参考：`D:\temp\im\workspace\aim-server`，HEAD `baef09d3`
- 审计日期：2026-12-13
- 结论标记：`WEAK_NETWORK_AUDIT_SOURCE_REVIEWED_LOCAL_TESTS_PASS_REAL_NETWORK_FAULT_INJECTION_PENDING`

## 1. 总体结论

SDK 已经具备完整的弱网络基础能力：WebSocket 长连接、心跳、断线重连、请求响应匹配、消息 Seq 水位、离线补拉、ClientMsgID 幂等、媒体分片续传。正常网络下的链路是通的，现有单元测试和 `-race` 也通过。

但在**真实弱网络**下，这套实现只能算“能恢复”，还不能算“稳定”。核心问题不是协议缺失，而是**阻塞耦合、超时策略和同步完整性**：

- 写协程会被单个请求的响应等待阻塞，最长 10 秒；期间心跳、Pong 和后续消息都发不出去。
- 连接握手持有写锁，最长可等默认 45 秒；弱网下会同时卡住写消息和心跳。
- 发送重试是 300 次 × 1 秒的固定循环，期间调用方没有可取消的入队等待，最坏可阻塞约 5 分钟。
- 离线重连后每个会话只拉 1 条消息，且客户端不根据服务端 `IsEnd` 继续翻页；离线积压可能长期补不全。
- 消息推送在写入本地库之前就推进同步水位，回调通道超时后错误被忽略，存在“水位已前进但消息没落库”的丢消息窗口。
- 媒体上传使用无超时的 `http.DefaultClient`，弱网下单个分片 PUT 可能无限挂起，且没有自动分片重试。

如果目标是移动端、地铁/电梯/弱 Wi-Fi 场景，当前版本需要先修 P0，再做真实弱网注入验证，不能直接按“生产可用”验收。

## 2. 审计范围和验证方式

本次做了三层检查：

1. 源码链路审计：建连、心跳、重连、请求响应、消息发送、推送接收、离线同步、媒体上传、HTTP API、生命周期。
2. 服务端对照：确认心跳周期、读超时、消息大小限制、`PullMessageBySeqs` 的 `Num` 和 `IsEnd` 语义。
3. 本机验证：`go test -tags aim_sdk -race -count=1 ./internal/interaction ./pkg/network`，退出码 0。

未完成：真实弱网注入。本机没有可用的 Toxiproxy/Docker 网络故障环境，也没有稳定的双端服务端联调环境，因此本报告不把“源码推断”写成“真实弱网实测”。

## 3. 关键链路逐项结论

### 3.1 建连和断线重连

已有能力：

- WebSocket 使用 gorilla，原生平台默认 Dialer；WASM 使用 `coder/websocket` 单独实现。
- 重连间隔为 `1s → 2s → 4s → 8s → 16s` 循环，成功后 Reset。
- 读失败会关闭连接、通知订阅状态，然后进入下一轮 `reConn`。
- 服务端 token 类错误会停止重连并触发 token 回调，不会无限重试无效 token。

主要问题：

- `reConn` 在持有 `connWrite` 写锁的情况下执行 `Dial`。gorilla 默认握手超时约 45 秒，这期间所有 `writeBinaryMsg`、心跳 `sendPingMessage` 都必须等锁。
- 重连退避没有 jitter，所有客户端会在 1/2/4/8/16 秒节点同时重连，弱网或服务端抖动时容易形成同步重连风暴。
- `NetworkStatusChanged` 只调用 `longConnMgr.Close`；如果当前状态是 `Connecting`，`close()` 直接返回，无法中断正在进行的握手。
- `readPump` 遇到协议解码错误、未知 `ReqIdentifier`、非二进制消息时直接 `return`，不会进入重连循环；一次异常帧可能让 SDK 永久离线。
- `maxReconnectAttempts = 300` 实际用于写重试，不是重连次数；重连本身没有明确上限和总时长策略。

证据：

- `internal/interaction/long_conn_mgr.go:791-860`：`reConn` 先锁 `connWrite`，再 `Dial`，再写首个订阅消息。
- `internal/interaction/long_conn_mgr.go:841-848`：首个订阅消息失败会关闭刚建立的连接。
- `internal/interaction/long_conn_mgr.go:250-264`：读消息错误后 `continue` 重连；协议错误直接 `return`。
- `internal/interaction/reconnect.go:19`：固定 `{1,2,4,8,16}` 秒，无随机抖动。
- `internal/interaction/long_conn_mgr.go:899-910`：`Close` 仅在 `Connected` 时真正关闭。

### 3.2 心跳和连接保活

已有能力：

- 客户端每 24 秒发一次 WebSocket Ping，Pong 或 Ping 到达时重置 30 秒读超时。
- 服务端每 27 秒发 Ping，读超时 30 秒，写等待 10 秒。
- 双方都会处理 Ping/Pong 控制帧，协议上没有缺心跳。

主要问题：

- 客户端心跳和业务写共用 `connWrite` 锁。只要 `dispatchMessage` 正在等一个请求的响应（最长 10 秒），或 `writeBinaryMsgAndRetry` 在重试，心跳就拿不到锁。
- 心跳写失败只记录日志，不主动关闭连接或触发重连；要等读超时 30 秒才被动发现。
- 客户端读协程在 `doPushMsg` 中同步调用 `MessageBatcher.Enqueue`，最终可能阻塞在 10 秒的 `sendCmd` 上；阻塞期间不处理服务端 Ping，读超时会被动断开。
- 服务端收到客户端 Ping 会重置读超时并回 Pong；但服务端自己的 `pongHandler` 不重置读超时，依赖客户端每 24 秒的 Ping 维持。因此客户端心跳一旦被业务阻塞，服务端 30 秒后就会断开。

证据：

- `internal/interaction/long_conn_mgr.go:48-55`：`writeWait=10s`、`pongWait=30s`、`pingPeriod=24s`。
- `internal/interaction/long_conn_mgr.go:447-461`：心跳写失败只 `return`。
- `internal/interaction/long_conn_mgr.go:924-951`：Ping/Pong 处理最终都要拿 `connWrite` 写锁。
- `aim-server/internal/msggateway/constant.go:59-70`：服务端 `pongWait=30s`、`pingPeriod=27s`。
- `aim-server/internal/msggateway/client_conn.go:181-196`：服务端 `pingHandler` 重置读超时，`pongHandler` 不重置。

### 3.3 单聊发送

已有能力：

- 发送任务进入 256 容量队列，4+ 个工作协程消费。
- 文本和媒体分两条 lane，按 `SendOrderInfo.Seq` 排序。
- `ClientMsgID` 由 SDK 生成，服务端按它做幂等；超时后会回查本地消息是否已成功。
- 发送失败会把消息状态改为 `MsgStatusSendFailed`，不会静默成功。

主要问题：

- `SendReqWaitResp` 直接 `c.send <- msg`，没有 `select` 监听 `ctx.Done()`；`send` 缓冲只有 10，写协程一旦卡住，调用方会无限阻塞。
- 写重试是 `for i < 300 { write; sleep 1s }`，没有指数退避、抖动和总 deadline；弱网下单个发送可占用约 5 分钟。
- `writePump` 对有序 lane 是“发一条 → 等响应 → 再发下一条”。`dispatchMessage` 内 `sendAndWaitResp` 最长 10 秒，所以同一 lane 的消息吞吐上限约 1 条/10 秒，弱网下文本消息会排队。
- 发送队列满时 `submit` 最多忙等 100×5ms=0.5 秒，然后返回“队列满”；不持久化排队任务。
- `RegisterSendOrder` 当前是空实现，lane 的实际排序完全依赖写协程内部 `expected`；没有发送 deadline 的实际调度。
- 进程被杀或崩溃后，`checkSendingMessage` 只把 `MsgStatusSending` 改成 `MsgStatusSendFailed`，不会自动重发。

证据：

- `internal/interaction/long_conn_mgr.go:182`：无 `select` 的 `c.send <- msg`。
- `internal/interaction/long_conn_mgr.go:517-551`：10 秒响应等待 + 300 次写重试。
- `internal/interaction/long_conn_mgr.go:396-417`：`dispatchMessage` 同步等待响应。
- `internal/interaction/long_conn_mgr.go:288-321`：`writePump` 单协程串行处理 `send`。
- `internal/conversation_msg/send_queue.go:69-81`：队列满忙等 0.5 秒。
- `internal/conversation_msg/send_queue.go:120-137`：工作协程直接执行 `sendMessage`。
- `aim_sdk/userRelated.go:285-325`：启动时把 sending 改成 failed，不重发。

### 3.4 消息接收和推送

已有能力：

- 服务端推送通过 `PushMsg` 进入 `MessageBatcher`，低负载 50ms、高负载最多 1 秒聚合。
- 推送消息会按会话比较本地水位，发现缺口时触发 `PullMsgByRange`。
- Seq 水位有单调保护，乱序回调不会回退。

主要问题：

- `MessageBatcher.Enqueue` 在低负载时直接同步 `dispatch`，最终调用 `TriggerCmdPushMsg`；`sendCmd` 最多等 10 秒，超时直接丢命令。读协程会被这个同步调用拖住。
- `pushTriggerAndSync` 先 `setSyncedMaxSeq(conversationID, lastSeq)`，再调用 `triggerFunc`，并且忽略 `triggerFunc` 的 error。只要本地消费通道超时或回调失败，水位已经前进，但消息没有落库，后续同步会跳过这段 Seq。
- 推送路径没有持久化“待消费队列”；消息在内存中，进程崩溃会丢。
- 服务端单条 WebSocket 消息最大 50KB，客户端读上限是 1MB；双方上限不一致，超限时表现为连接被服务端关闭，而不是明确的业务错误。

证据：

- `internal/interaction/message_batcher.go:185-237`：`Enqueue` 内同步 `dispatch`。
- `pkg/common/trigger_channel.go:31`、`pkg/common/cmd.go:34-49`：命令通道 10 秒超时后丢弃。
- `internal/interaction/msg_sync.go:401-406`：先推进水位，再触发，错误被忽略。
- `internal/interaction/long_conn_mgr.go:58`：客户端 `maxMessageSize=1MB`。
- `aim-server/internal/msggateway/constant.go:70`：服务端 `maxMessageSize=51200`。

### 3.5 离线消息同步

已有能力：

- 登录/重连后请求 `GetNewestSeq`，与本地每个会话的 `syncedMaxSeqs` 比较，生成待拉区间。
- 按会话批量拉取，单次总量达到 100 条时切批。
- 截断返回时只把水位推进到实际收到的最后一条，保留缺口，避免直接跳到区间末尾。
- 支持通知会话和普通会话分别拉取。

主要问题：

- 重连后的首次同步使用 `connectPullNums = 1`，即每个会话只拉 1 条。服务端 `PullMessageBySeqs` 会按 `seq.Num` 截断，因此一次重连只能补每个会话 1 条，之后没有自动继续拉取。
- `syncAndTriggerMsgs` 发完一轮就返回，不检查服务端返回的 `IsEnd`，也不循环到区间结束。离线积压超过 1 条/会话时，剩余消息要等下一次重连、唤醒或手动同步。
- `doConnected` 的 `GetNewestSeq` 失败只记录错误并触发 `MsgSyncFailed`，没有重试；如果这次失败，用户会一直停留在旧水位，直到下一次触发。
- `startSync` 用固定 5 秒定时器复位 `isSyncing`，不是按实际同步完成复位。同步超过 5 秒时，新的连接/唤醒事件可能被忽略，也可能在上一次未完成时再次进入。
- `doWakeupDataSync` 和 `doIMMessageSync` 也没有失败重试和完成后的续拉。

证据：

- `internal/interaction/msg_sync.go:39`：`connectPullNums = 1`。
- `internal/interaction/msg_sync.go:423-443`：`doConnected` 只请求一次 max seq，再调用一次 `compareSeqsAndBatchSync`。
- `internal/interaction/msg_sync.go:473-531`：`syncAndTriggerMsgs` 一轮结束即返回，未使用 `IsEnd` 续拉。
- `aim-server/internal/rpc/msg/sync_msg.go:62`：服务端返回 `IsEnd`。
- `aim-server/internal/rpc/msg/sync_msg.go:73-78`：通知会话按 `seq.Num` 截断。
- `internal/interaction/msg_sync.go:342-363`：5 秒假同步锁。
- `internal/interaction/msg_sync.go:430-434`、`449-452`、`460-462`：失败只记录，不重试。

### 3.6 请求响应匹配和重复响应

已有能力：

- 每个请求生成 `MsgIncr`，响应按 `MsgIncr` 找回对应 channel；`OperationID` 单独用于日志链路。
- 响应 channel 容量 1，正常路径下能匹配请求和响应。

主要问题：

- `NotifyResp` 在持有全局 `wsMutex` 的情况下，对超时响应做无限 `for { notifyCh(...) }` 循环。只要 channel 已满且没有读者，它会一直持有锁，导致 `DelCh` 和其他响应全部阻塞。
- 弱网下写重试可能导致服务端对同一个 `MsgIncr` 返回两次；第二次响应遇到已满的 channel，就可能触发上面的死循环。
- `DelCh` 会 `close(ch)`；如果发送方和通知方竞争，存在向已关闭 channel 发送的 panic 风险。
- `AddChByIncr` 遇到重复 key 只记录日志并覆盖旧 channel，不关闭旧 channel；当前主链路未使用，但属于潜在泄漏点。

证据：

- `internal/interaction/ws_resp_asyn.go:103-116`：`notifyCh` 1 秒超时。
- `internal/interaction/ws_resp_asyn.go:119-135`：`NotifyResp` 无限重试且全程持锁。
- `internal/interaction/ws_resp_asyn.go:93-100`：`DelCh` 关闭并删除。
- `internal/interaction/long_conn_mgr.go:533-551`：同一 `MsgIncr` 可被重复写出。

### 3.7 媒体上传

已有能力：

- 分片上传、分片 MD5 校验、已上传 bitmap 持久化、断点续传。
- 单文件按服务端 part limit 自动计算分片大小。
- 上传进度回调。

主要问题：

- 分片 PUT 使用 `http.DefaultClient`，没有 `Timeout`，只有传入的 `ctx`；如果上层 ctx 是登录长生命周期 ctx，弱网下单个 PUT 可能无限挂起。
- 分片 PUT 没有重试；一个分片失败，整个消息发送失败，需要用户重新触发发送。
- 分片顺序串行，没有并发上传和分片级重试；大文件在弱网下吞吐和恢复能力都有限。
- 上传接口 `InitiateMultipartUpload`、`AuthSign` 走 `apiClient` 的 10 秒总超时；弱网下获取分片签名可能先超时。
- 下载路径不在 SDK 内统一实现，媒体下载的重试/超时能力取决于平台层，当前 SDK 不能给出统一保证。

证据：

- `internal/third/file/upload.go:191`：`f.doPut(ctx, http.DefaultClient, ...)`。
- `internal/third/file/upload.go:505-533`：`doPut` 无显式 timeout、无重试。
- `internal/third/file/upload.go:170-210`：分片串行上传。
- `pkg/network/http_client.go:38-40`：`apiClient` 总超时 10 秒，无重试。

### 3.8 HTTP API 和登录/Token

已有能力：

- API 使用 `http.Client{Timeout: 10s}`，请求带 `operationID` 和 `token`。
- Token 过期、无效、被踢有独立回调。
- HTTP 响应 gzip 解码、业务错误码解析完整。

主要问题：

- HTTP 没有重试、没有指数退避、没有幂等键；弱网下 10 秒超时后直接失败，业务层需要自己重试。
- 登录只建立本地对象和长连接，不做 HTTP 登录；Token 由外部传入，SDK 不自动刷新。Token 过期只能回调给业务层。
- `ApiPost` 在 debug 日志中打印 `token` 和完整请求体；`reConn` 日志打印带 `token` 的 WebSocket URL。生产环境必须确认日志脱敏。
- `GetPageAll` 等分页循环没有最大页数保护；服务端异常持续返回满页时可能无限翻页。

证据：

- `pkg/network/http_client.go:38-40`：10 秒总超时。
- `pkg/network/http_client.go:96-104`：日志打印 token、body。
- `internal/interaction/long_conn_mgr.go:799-805`：日志打印带 token 的 WS URL。
- `aim_sdk/apicb.go:33-52`：Token 回调。
- `pkg/network/http_client.go:179-199`：分页循环无上限。

### 3.9 多端、前后台和生命周期

已有能力：

- 前后台状态通过 `SetAppBackgroundStatus` 同步给服务端；回到前台触发 `CmdWakeUpDataSync`。
- 服务端支持同账号多端在线，SDK 有 `platformID` 和 `isBackground` 参数。
- 网络变化有 `NetworkStatusChanged` 入口。

主要问题：

- `setAppBackgroundStatus` 先发 WebSocket 请求，成功后才触发前台同步。弱网下这个请求失败，前台唤醒同步不会触发。
- `NetworkStatusChanged` 只关闭连接，不区分“无网络”和“网络切换”；无网络时仍会按 1/2/4/8/16 秒无限重连，增加移动端耗电。
- 没有网络可达性探测、没有 `ConnectivityManager`/`NWPathMonitor` 的平台状态注入约定；SDK 只能被动等 TCP/WS 失败。
- 前后台切换、进程被杀、数据库关闭与发送协程之间没有统一的生命周期屏障；`writePump` 关闭 `send` 时，其他协程仍可能向已关闭 channel 发送。

证据：

- `aim_sdk/userRelated.go:462-475`：先发 background 请求，成功才触发 wakeup sync。
- `aim_sdk/init_login.go:130-132`：网络变化只 `Close`。
- `internal/interaction/long_conn_mgr.go:284-287`：`writePump` 退出时 `close(c.send)`。
- `internal/interaction/long_conn_mgr.go:182`：其他协程仍可向 `c.send` 发送。

## 4. 问题分级

| 级别 | 问题 | 弱网下的实际后果 | 证据 |
|---|---|---|---|
| P0 | 写协程同步等待单个响应 | 心跳、Pong、后续消息被阻塞，30 秒后断连；同一 lane 吞吐约 1 条/10 秒 | `long_conn_mgr.go:396-417` |
| P0 | `c.send <- msg` 无 ctx 取消 | 队列满或写协程卡住时调用方无限阻塞 | `long_conn_mgr.go:182` |
| P0 | 写重试 300×1s 无 deadline | 单次发送最坏阻塞约 5 分钟，应用层无法取消 | `long_conn_mgr.go:533-551` |
| P0 | 重连握手持写锁，默认 45 秒 | 握手期间心跳和业务写全部停摆，形成“握手→超时→再握手” | `long_conn_mgr.go:791-806`、`ws_default.go:72-78` |
| P0 | 重连后每会话只拉 1 条，且不按 `IsEnd` 续拉 | 离线积压补不全，用户看到消息缺失 | `msg_sync.go:39`、`423-443`、`473-531`；服务端 `sync_msg.go:62-78` |
| P0 | 推送先推进水位、后落库，错误被忽略 | 回调通道超时即可能永久丢消息 | `msg_sync.go:401-406`、`trigger_channel.go:31` |
| P0 | `NotifyResp` 持锁无限重试 | 重复响应可卡死全局响应分发，后续所有请求超时 | `ws_resp_asyn.go:119-135` |
| P1 | 媒体 PUT 无 timeout、无重试 | 弱网下单分片无限挂起，整个发送失败 | `upload.go:191`、`505-533` |
| P1 | HTTP 10 秒超时、无重试 | 弱网下 API 直接失败，业务层需自行补偿 | `http_client.go:38-40` |
| P1 | 重连退避无 jitter | 大规模断网时同步重连风暴 | `reconnect.go:19` |
| P1 | 协议异常直接退出读循环 | 一次异常帧可让 SDK 永久离线 | `long_conn_mgr.go:250-264` |
| P1 | `startSync` 5 秒假锁 | 同步超过 5 秒时重复进入或忽略唤醒 | `msg_sync.go:342-363` |
| P1 | 前后台同步依赖 WS 请求成功 | 弱网下回前台不补拉 | `userRelated.go:462-475` |
| P2 | 服务端 50KB / 客户端 1MB 上限不一致 | 超限表现为断连，错误不直观 | `long_conn_mgr.go:58`、服务端 `constant.go:70` |
| P2 | 日志打印 token/body | 生产日志泄露凭据和消息内容 | `http_client.go:96-104`、`long_conn_mgr.go:799-805` |
| P2 | 进程重启只把 sending 改 failed | 用户需要手工重发，弱网下失败消息堆积 | `userRelated.go:285-325` |

## 5. 已经做得好的部分

- Seq 水位单调保护、截断返回只推进到实际最后一条，这两点已经比“直接跳到区间末尾”安全。
- ClientMsgID 幂等 + 发送超时后回查本地消息，正常网络下能避免“已到服务端但客户端报失败”的误判。
- 消息批处理降低了高频推送时的回调次数。
- 媒体分片有 MD5 校验和 bitmap 断点续传，重发同一 ClientMsgID 时可以续传。
- Token 过期/无效/被踢有独立回调，不会把无效 token 当成普通网络错误无限重试。
- 服务端有读写超时、Ping/Pong 和写队列满关闭策略，协议层不是“无保护”的。

## 6. 建议的修复顺序

### P0，先做，否则弱网验收没有意义

1. **把响应等待从写协程拆出去**：`writePump` 只负责写，不等待响应；为每个请求单独起等待协程，或把 `sendAndWaitResp` 从 `dispatchMessage` 移到请求调用方。写协程永远不被业务响应阻塞。
2. **所有入队改成可取消**：`c.send <- msg` 改为 `select { case c.send <- msg: case <-ctx.Done(): }`；发送重试循环加总 deadline，删除 300 次固定重试，改成有限次数 + 指数退避 + 抖动。
3. **握手不持写锁**：`reConn` 先 Dial，成功后再拿 `connWrite` 切换 `c.conn`；给 Dial 设置 10–15 秒独立超时，失败立即返回，不阻塞心跳。
4. **离线同步改为循环直到 `IsEnd`**：重连首次 `connectPullNums` 不要固定 1；至少按 100 条一批循环，直到每个会话 `IsEnd=true`，并给总时长/总条数上限，避免超大积压拖死启动。
5. **推送先落库、后推进水位**：`triggerFunc` 成功后再 `setSyncedMaxSeq`；失败时保留水位并触发补拉。命令通道满时不能丢消息，改为阻塞到有容量或写入本地待处理表。
6. **修 `WsRespAsyn` 重复响应**：`NotifyResp` 不能在持锁时无限重试；改为单次非阻塞投递，失败即记录并返回；`DelCh` 与发送方用状态机/关闭标志避免向已关闭 channel 发送。

### P1，弱网稳定性

7. 心跳与业务写分离：心跳使用独立连接写入口或独立 goroutine，不能被 `dispatchMessage` 拖住；心跳连续失败 2 次主动关闭并重连。
8. 重连退避加 jitter，加入“无网络时不重连”的平台状态输入；网络恢复时立即触发一次重连，而不是等下一个退避点。
9. 媒体分片 PUT 使用带 Timeout 的专用 `http.Client`（按分片大小动态设置），每个分片有限重试 + 指数退避；失败分片保留 bitmap，下次续传。
10. `startSync` 改为按实际同步结束复位，不要用固定 5 秒定时器；同步失败保留待同步标记，下一次连接/唤醒继续。
11. 读循环遇到可恢复的解码/未知消息错误时，记录并跳过当前帧；只有连接级错误才退出并重连。
12. 前后台切换不依赖 WS 请求成功：本地先记录前台状态，连接可用后补发；前台唤醒同步独立触发。

### P2，工程和可观测性

13. 统一客户端/服务端最大消息大小，或在超限时返回明确错误码。
14. 日志脱敏：token、完整 URL query、消息 body 只在显式 debug 且脱敏后输出。
15. 为弱网增加指标：重连次数、握手耗时、心跳失败数、发送等待时长、离线补拉轮数、补拉剩余条数、媒体分片重试数。
16. 发送失败消息提供批量重发 API，或在登录后按策略自动重发 `MsgStatusSendFailed`，不要只改状态。

## 7. 建议的真实弱网测试矩阵

当前只有源码审计和单测，下一步应做可重复的故障注入：

| 场景 | 注入方式 | 观察指标 | 通过标准 |
|---|---|---|---|
| 高延迟 | 200/500/1000ms RTT | 心跳间隔、发送 P95、断连次数 | 1s RTT 下不断连，消息不丢 |
| 丢包 | 5%/20%/50% | 重连次数、重试次数、消息重复率 | 不重复落库，最终一致 |
| 抖动 | 50–1000ms 随机延迟 | 写锁等待、心跳失败 | 心跳不被业务阻塞 |
| 断网 10s/60s/5min | 直接切断 | 重连耗时、离线补拉条数 | 恢复后补全所有 Seq |
| 半开连接 | 只断下行/只断上行 | 读超时、写失败、重连 | 30–60s 内恢复 |
| 弱网 + 大消息 | 50KB/200KB/1MB | 连接关闭原因、错误码 | 有明确错误，不静默断连 |
| 媒体上传中断 | 分片 PUT 50% 失败 | 续传 bitmap、重试次数 | 重发后续传，不从头传 |
| 前台/后台切换 | 弱网下切后台再回前台 | wakeup sync、补拉水位 | 回前台后补齐 |
| 多端并发 | 两端同时收发 | Seq 连续性、重复消息 | 不丢不重 |

建议用 Toxiproxy 或 Linux `tc netem` 做代理层注入，服务端保持真实 AIM Server，不要用 Mock 代替。测试脚本应记录每次重连、每次 `PullMsgByRange` 的 `Begin/End/IsEnd/Num` 和本地水位，才能判断“消息缺失”是服务端没返、客户端没拉，还是水位提前推进。

## 8. 无法确认的部分

- 媒体下载的重试和超时不在 SDK 统一层，当前无法从本仓库确认平台侧行为。
- 服务端不同部署形态（单机/集群、网关多实例）下的 WS 路由和重连粘性未在本机验证。
- 真实移动端系统网络切换（Wi-Fi ↔ 4G、IPv6、代理、VPN）未做设备级测试。
- `MsgSyncEnd` 之后是否存在其他模块继续触发补拉，需要结合客户端业务层确认；仅从 SDK 源码看，没有自动续拉循环。
- 服务端 `IsEnd` 在普通消息分支的 `GetMsgBySeqsRange` 截断行为需要真实数据验证；当前只确认通知分支显式按 `Num` 截断，普通分支由数据库层决定。

## 9. 最终判断

当前 SDK 的通讯链路“功能完整、正常网络可用”，但“弱网络鲁棒性不足”。最需要先修的是四件事：

1. 写协程不再等响应；
2. 发送/重连全部可取消、有总 deadline；
3. 离线补拉循环到 `IsEnd`；
4. 推送先落库再推水位。

在这四项完成前，不建议把当前版本标记为弱网络生产可用；可以先按 `WEAK_NETWORK_AUDIT_SOURCE_REVIEWED_LOCAL_TESTS_PASS_REAL_NETWORK_FAULT_INJECTION_PENDING` 进入修复阶段。
