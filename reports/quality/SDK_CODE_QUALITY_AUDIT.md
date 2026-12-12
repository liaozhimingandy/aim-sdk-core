# AIM Core SDK 专项质量审计

- 仓库：`D:\temp\im\workspace\aim-core-sdk`
- 分支：`quality/code-audit`
- 基线：`b55b34ed`
- 修复提交：`216100d0`
- 日期：2026-12-12

## 1. 范围与结果

覆盖：`open_im_sdk` 对外 API、`internal/interaction`（消息同步）、`internal/network`（WS）、`pkg/db`、`msgtest`、`test`、`integration_test`。

| 项 | 结果 |
|---|---|
| `go build -p 1 ./...` | PASS |
| `go vet ./...` | PASS（修复前 2 条） |
| `go test ./...` | PASS |
| `go test -tags integration ./msgtest/` | PASS |
| `go test -race` | BLOCKED（32 位 MinGW） |
| sqlite DAO 测试 | BLOCKED（CGO 关闭） |

## 2. 已修复问题

### 2.1 消息同步水位并发写（P1）

`syncedMaxSeqs` 为无锁 map，而 `syncedMaxSeqsLock` 从未使用。WS 推送触发的同步与定时同步并发读写，可导致运行时 panic 或水位错乱。

修复：

- 新增 `getSyncedMaxSeq`、`setSyncedMaxSeq`、`snapshotSyncedMaxSeqs`；
- 读 `RLock`，写 `Lock`；
- `setSyncedMaxSeq` 单调递增，避免乱序回调回退。

### 2.2 截断拉取导致漏消息（P1）

原代码在一次拉取后直接把水位设为请求区间末尾 `seqs[1]`。服务端单次返回受 `Num` 限制时，区间中段消息永远不会再拉取。

修复：`advanceSyncedSeqByPull` 只推进到真实收到的最后一条 Seq；无消息不推进。

### 2.3 通知消息水位（P1）

修复 2.2 时发现通知消息位于 `resp.NotificationMsgs`，初版只统计 `resp.Msgs` 会导致通知水位停滞。已同时统计两张 map。

### 2.4 死代码与空指针（P2）

- 删除无调用、且含死循环/未填请求参数/吞错误的 `syncMsgBySeqs` 与 `splitSeqs`。
- `checkMessagesAndGetLastMessage` 增加 nil map value 与 nil 消息保护。

### 2.5 vet 问题（P2）

- `syncMsgBySeqs` 删除后，打印含 mutex 的 protobuf 的 vet 报错同步消失。
- `msg_sender.go` 未导出字段 `sendTime` 的 json tag 移除（未导出字段本来不会被序列化）。

### 2.6 测试基础设施（P3）

- `msgtest/config.go` 支持 `AIM_TEST_HOST`、`AIM_TEST_SECRET`、`AIM_TEST_ADMIN_USER` 环境变量；默认管理员改为 `imAdmin`，与 AIM Server 一致。
- `MetaManager.GetServerTime` 与 `getUserToken` 在请求前确保已获取管理员 token，解决“首次调用 401/1001”问题。
- 依赖真实 Server/外网的测试加 `//go:build integration`；sqlite 测试加 `//go:build cgo`。
- 重写 `internal/third/log_test.go` 为表驱动，覆盖当前 `open-im-sdk-core.<date>` 命名。

## 3. 未解决 / 需决策

1. **模块路径与依赖未独立化（架构级）**
   - `go.mod` 仍为 `module github.com/openimsdk/openim-sdk-core/v3`；
   - 依赖 `github.com/openimsdk/protocol v0.0.73-alpha.12`、`github.com/openimsdk/tools v0.0.50-alpha.80`；
   - Server 已使用 `third_party/aim-protocol`、`aim-tools` 与 `github.com/aim-im/*`。
   - 影响：品牌与供应链上仍依赖 OpenIM 上游；协议版本可能与 Server 本地副本漂移。
   - 未实施原因：改动覆盖全仓库 import 与依赖树，属任务书要求“先记录、等人工确认”的架构变更。
2. **网络层连接生命周期**：`ResetClient` 重置写锁、`closedErr` 无同步，未重构。
3. **SDK 同步错误可见性**：服务端对单个会话拉取失败时返回缺省，SDK 依赖水位不前进触发重试，缺少显式错误回传。
4. **跨平台验证**：Windows/macOS/Linux/Android/iOS/WASM 未做真机或交叉编译矩阵验证，不能声明“已支持”。
5. **集成测试强度**：`msgtest` 仅覆盖登录与基础在线模拟，未覆盖离线补拉、断线重连、Seq 空洞。

## 4. 建议后续

1. 单独立项：模块改名 + 本地化 protocol/tools，保持协议字段兼容。
2. 补 SDK 网络层单测：请求响应匹配、超时、重连、关闭后写入。
3. 在 CI（amd64 + CGO）上跑 `go test -race ./internal/interaction/...`。
4. 增加“服务端截断返回”“通知与普通消息混合”两类故障注入测试。
