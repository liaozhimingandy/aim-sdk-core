# AIM Go SDK 弱网络风险生产化修复报告

- 项目：`aim-core-sdk`
- 仓库：`D:\temp\im\workspace\aim-core-sdk`
- 分支：`quality/code-audit`
- 基线 HEAD：`def68c1b`（`ci: harden SDK builds and trim client artifacts`）
- 服务端参考：`D:\temp\im\workspace\aim-server`，HEAD `baef09d3`
- 日期：2026-12-13
- 状态标记：`PRODUCTION_HARDENING_CODE_COMPLETE_REAL_NETWORK_VALIDATION_PENDING`

## 1. 结论

已把审计中确认的 P0/P1 通讯风险落到代码，并完成本机全量编译、`go vet`、`go test -race`、Windows DLL 和 WASM 产物重建。当前代码层面的阻塞耦合、不可取消入队、握手锁、离线补拉截断、Seq 水位提前推进、重复响应死锁、媒体分片无超时等问题均已处理。

但本次**没有**完成真实弱网注入，也没有在真实 AIM Server 上做丢包/延迟/断网端到端复现；因此不能把本报告当作“真实弱网已验收”。真实网络、Android/iOS 真机和服务端联调仍需下一阶段验证。

## 2. 风险与修复对照

| 风险 | 可行性判断 | 已实施修复 | 关键位置 |
|---|---|---|---|
| 写协程同步等待响应，心跳被阻塞 | 可直接解耦，风险低 | `writePump` 只负责写；每个请求单独启动 `waitMessageResp`，10 秒定时器 + 调用方 ctx 取消 | `internal/interaction/long_conn_mgr.go` |
| `SendReqWaitResp` 入队不可取消 | 可取消，需处理停止后的竞态 | 入队改为 `select` 监听 `send`、`sendClosed` 和 `ctx.Done()`；写协程退出时 `stopSend` 关闭信号并清空队列，逐个回错误 | 同上 |
| 300 次 × 1 秒写重试 | 删除固定长重试，改为上层超时 | 移除 `maxReconnectAttempts` 和 `writeBinaryMsgAndRetry`；写失败立即关闭连接并通知调用方 | 同上 |
| 重连握手持 `connWrite` 锁 | 可把锁范围缩到发布连接和首个订阅写 | `Dial` 不再持锁；握手超时限制为 10 秒；发布 `Connected` 与状态检查原子化 | `long_conn_mgr.go`、`ws_default.go` |
| 重连后每会话只拉 1 条 | 可循环补拉，需上限防死循环 | `connectPullNums` 改为 10；`syncAndTriggerMsgs` 按 `IsEnd` 和最后 Seq 循环，最多 100 轮、每轮最多 50 个会话 | `internal/interaction/msg_sync.go` |
| 推送先推水位、后落库 | 可改为先消费成功再推水位 | `pushTriggerAndSync` 先触发本地消费，成功后才 `setSyncedMaxSeq`；失败把区间合并进待补拉 | 同上 |
| 重复响应持锁无限重试 | 可改为单次非阻塞投递 | `NotifyResp` 单次投递，满/无 waiter 立即返回错误；`GetCh` 改读锁，新增 `getChLocked` | `internal/interaction/ws_resp_asyn.go` |
| 读循环遇到异常帧永久退出 | 可区分可恢复帧错误 | 解压/解码/未知协议错误记录后跳过；文本帧、未知类型、Close 帧不再永久退出 | `long_conn_mgr.go` |
| 心跳写失败只记日志 | 可主动断连触发重连 | Ping 写失败设置错误并 `close()` | 同上 |
| 推送同步阻塞读协程 | 可移到后台 worker | `MessageBatcher` 增加队列、cond、worker；`Enqueue` 只入队；队列超过 256 项时合并到末项，不丢消息 | `internal/interaction/message_batcher.go` |
| 同步锁固定 5 秒复位 | 可按实际完成复位 | `startSync` 真锁，`finishSync` 在 goroutine defer 中释放；忙碌期间到达的触发记录为 pending，结束后补一次连接同步 | `msg_sync.go` |
| 前后台唤醒依赖 WS 请求 | 可本地先触发 | 回到前台时先触发 `CmdWakeUpDataSync`，再发 `SetBackgroundStatus` | `aim_sdk/userRelated.go` |
| 媒体分片 PUT 无超时、无重试 | 可加每片超时和有限重试 | 每片 2 分钟超时、最多 3 次、500ms/1s 退避、按偏移重置文件游标、MD5 校验；已上传分片按偏移跳过 | `internal/third/file/upload.go` |
| 文件偏移使用 `int` | 改为 `int64`，避免大文件溢出 | `StartSeek(whence int64)`；修正 `os.File.Seek` 参数顺序；JS 文件读取改为 `int64` | `file.go`、`file_default.go`、`file_js.go` |
| 服务端 50KB / 客户端 1MB 不一致 | 客户端本地提前拒绝超限帧 | 压缩后的出站帧超过 50KB 返回明确 SDK 错误，不再让服务端断连 | `long_conn_mgr.go` |
| 重连退避无 jitter | 可加随机抖动 | 1/2/4/8/16 秒基础上 ±20% | `internal/interaction/reconnect.go` |
| HTTP 连接无调优 | 可复用连接并缩短握手预算 | `apiClient` 使用克隆 Transport：TLS 5s、响应头 10s、空闲连接 90s；上传使用独立客户端 | `pkg/network/http_client.go`、`upload.go` |
| 日志泄露 token/body | 可脱敏 | WS URL 的 token 改为 `***`；HTTP 请求/响应日志只记录长度 | `long_conn_mgr.go`、`http_client.go` |

## 3. 关键实现说明

### 3.1 发送链路

`SendReqWaitResp` 只负责把请求交给写队列并等待响应通道；队列满、写协程停止或调用方 ctx 取消都能退出。`writePump` 收到请求后只做一次写，不等待响应；写成功后启动独立等待协程。

`stopSend` 先关闭 `sendClosed` 信号，再取 `sendMu` 清空队列。这个顺序保证：正在等待队列空位的发送方能被信号唤醒，不会因为停止流程拿不到锁而死锁；已经入队但不会被写出的请求会收到 `ErrClientClosed`。

### 3.2 离线同步与水位

`syncAndTriggerMsgs` 现在按“拉取 → 本地消费 → 水位推进 → 计算下一段”执行。只有本地消费成功才推进水位；消费失败直接返回错误，下一轮从原水位重拉。

当服务端返回 `IsEnd=true` 但本次没有消息时，水位推进到请求区间末尾，避免同一空区间被反复拉取；当 `IsEnd=false` 时只推进到实际收到的最后一条 Seq。

同步忙碌期间到达的连接/唤醒事件不再直接丢弃，而是记录 `pendingSync`，当前同步结束后自动补一次连接同步。

### 3.3 响应分发与读循环

`NotifyResp` 不再持锁无限重试。重复响应、迟到响应、waiter 已删除时快速失败并记录；不会卡住 `DelCh` 和后续响应。

读循环遇到可恢复的解压/解码/未知协议错误时跳过当前帧并继续；文本帧、未知消息类型、Close 帧也继续重连路径。只有登录退出、被踢等终止性错误才退出。

### 3.4 媒体上传

每个未上传分片最多尝试 3 次。每次尝试都从 `fileOffset` 重新 seek、重建 `Md5Reader` 和进度 Reader，PUT 使用 2 分钟 ctx 超时；失败按 500ms、1s 退避。成功后校验分片 MD5，再更新 bitmap 和进度。已上传分片按偏移跳过，不再从头读取。

### 3.5 HTTP 与日志

HTTP 客户端克隆默认 Transport，设置连接池、TLS 握手 5 秒、响应头 10 秒、空闲连接 90 秒；总请求仍为 10 秒。没有对非幂等 POST 做自动重试，避免重复创建群/重复发送；重试仍由业务层按幂等键决定。

WS 连接日志不再输出完整 token；HTTP 请求和响应日志不再输出 token、完整 body。

## 4. 验证结果

### 4.1 编译与静态检查

```text
go build -tags aim_sdk ./...        exit 0
go vet -tags aim_sdk ./...          exit 0
GOOS=js GOARCH=wasm go build ...    exit 0
```

### 4.2 测试

```text
go test -tags aim_sdk -race -count=1 ./...   exit 0
```

关键包结果：

```text
ok  github.com/aim-im/aim-core-sdk/v3/internal/interaction
ok  github.com/aim-im/aim-core-sdk/v3/internal/third/file
ok  github.com/aim-im/aim-core-sdk/v3/pkg/network
ok  github.com/aim-im/aim-core-sdk/v3/aim_sdk
```

新增测试覆盖：

- `TestSyncAndTriggerMsgsLoopsUntilIsEnd`：服务端截断后必须从下一段继续，直到 `IsEnd`。
- `TestSyncAndTriggerMsgsKeepsWatermarkOnTriggerError`：本地消费失败时水位不前进。
- `TestPushTriggerAndSyncKeepsWatermarkOnTriggerError`：推送消费失败时水位不前进。
- `TestAdvanceSyncedSeqByPullEmptyIsEndMovesToRangeEnd`：空区间且 `IsEnd=true` 时水位推进到区间末尾。
- `TestNotifyRespDuplicateDoesNotHoldLock`：重复响应快速失败，`DelCh` 不阻塞。
- `TestNotifyRespUnknownRequest`：未知 `MsgIncr` 返回错误。
- `TestStopSendFailsQueuedRequests`：写协程停止后，已入队请求收到错误。
- `TestRedactURLToken`：WS 日志中的 token 被脱敏。
- `TestDefaultFileStartSeekReadsFromOffset`：文件从指定偏移读取，验证 `Seek` 参数顺序修复。

### 4.3 产物

| 产物 | 路径 | 大小 |
|---|---|---|
| Windows DLL | `artifacts/windows-production/aim_sdk.dll` | 18,846,208 bytes |
| Windows 头文件 | `artifacts/windows-production/aim_sdk.h` | 2,567 bytes |
| WASM | `artifacts/wasm-production/aim.wasm` | 32,813,055 bytes |

WASM 已执行 Node smoke：

```text
runtime env wasm js
WASM exports OK
```

## 5. 仍未解决 / 未验证

1. **真实弱网注入未做**：本机没有可用的 Toxiproxy、netem、稳定双端服务端环境。当前验证是源码审计 + 单元测试 + `-race`，不是真实丢包/延迟/断网实测。
2. **Android/iOS 未构建**：本机没有 Android NDK 和 macOS/Xcode，AAR/XCFramework 需在对应 runner 上验证。
3. **服务端未改动**：服务端 `pongHandler`、`readMessage` 同步 RPC、服务端侧 50KB 限制仍是既有限制。客户端已提前拒绝超限帧，但服务端读超时策略仍建议后续评估。
4. **HTTP 非幂等重试未启用**：未对 `ApiPost` 做自动重试，避免重复创建群等副作用；业务层仍需按接口幂等性决定重试。
5. **发送失败消息恢复策略未改**：进程重启后 `MsgStatusSending` 仍只会被标记失败，不会自动重发；属于产品策略，不在本次通讯链路修复范围。
6. **媒体下载不在 SDK 统一层**：下载超时/重试仍由平台层决定。
7. **MessageBatcher 关闭不等待队列排空**：退出时 worker 会继续处理剩余队列，但 `Close` 不阻塞等待；极端退出场景仍可能丢失内存中未处理推送，依赖下次连接按 Seq 补拉。

## 6. 下一阶段建议

1. 用真实 AIM Server + Toxiproxy/netem 做 200/500/1000ms RTT、5%/20%/50% 丢包、断网 10s/60s/5min、半开连接测试。
2. 在 Android/iOS runner 上构建并跑前后台切换、Wi-Fi/4G 切换、进程被杀恢复。
3. 给 `MessageBatcher` 增加待处理队列持久化或至少增加“推送处理失败触发补拉”的指标。
4. 评估服务端 `pongHandler` 重置读超时、服务端同步 RPC 解耦。
5. 对 `ApiPost` 按接口标注幂等性，再决定是否启用有限重试。

## 7. 最终判断

代码层面的弱网络生产化修复已完成，质量门禁通过；真实网络、移动端和服务端端到端验证尚未完成。建议标记为 `PRODUCTION_HARDENING_CODE_COMPLETE_REAL_NETWORK_VALIDATION_PENDING`，不要直接标记为“真实弱网生产可用”。
