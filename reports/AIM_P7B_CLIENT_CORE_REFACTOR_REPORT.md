# AIM P7-B Client / Core 统一重构实施报告

- 阶段：P7-B（统一 Client 与共享基础设施）
- 仓库：`D:\temp\im\workspace\aim-core-sdk`
- 分支 / HEAD：`quality/code-audit` / `ceea3aea718e097bf1617928b40bbdd923ef6953`
- 上游依据：`D:\temp\im\AIM_P7A_CORE_SDK_ARCHITECTURE_AUDIT.md` 第 12 节“### P7-B：统一 Client 与共享基础设施”
- 配套文档：`reports/AIM_P7B_PRECHECK_REPORT.md`、`docs/AIM_P7B_CLIENT_CORE_INTERFACE_DESIGN.md`、`docs/AIM_P7B_LEGACY_API_MAPPING.md`、`docs/AIM_P7B_TEST_GUIDE.md`
- 本阶段**未做任何 git 提交**

---

## 1. P7-B 实施范围

严格按 P7-A 第 12 节 P7-B 范围执行，工作包与 P7-B-1~7 一一对应：

| 工作包 | 实际完成内容 | 状态 |
|---|---|---|
| P7-B-1 独立 Client | `client.Client` 每实例独立 device/lifecycle/auth/events/transport/storage/imRuntime/rtcState；注入式依赖；旧 `aim_sdk` 保留为 Legacy Adapter；新 Client 不读写 `aim_sdk.UserForSDK` | 完成 |
| P7-B-2 统一 Core | `core`：Lifecycle、TokenProvider、Device+DeviceStore、Config、Logger（含脱敏）、Error | 完成 |
| P7-B-3 HTTP Transport | `transport` 统一抽象 + `NewStdHTTPClient`；`pkg/network`、文件上传、`rtc` 三处重复建池改为复用 | 完成 |
| P7-B-4 EventBus | 重写为“单 dispatcher + 每订阅者有界队列 + worker”，背压/panic/FIFO/drain/泄漏测试齐备 | 完成 |
| P7-B-5 Storage | `storage` 契约 + Memory/SQLite 实现 + 契约测试 + 多 Client 隔离；消息库未动 | 完成 |
| P7-B-6 Legacy 兼容 | 136 API 签名 golden、128 项 Invoke 注册表 golden、IMConfig/回调/JSON 冻结、136 行映射表、旧示例编译 | 完成 |
| P7-B-7 WASM / exec 边界 | Core 新包零平台依赖（静态门禁测试）；WASM 构建通过；C ABI v1 构建+smoke 通过；未扩 v2、未做移动端适配 | 部分完成（平台实现层 `wasm/exec` 直连保留，见第 15 节） |

明确**未做**（属 P7-C 或后续，只记录不修）：RTC 业务状态机、IM/RTC 业务边界、MediaSession、多通话串台、Reject/Cancel/End 状态提交、媒体连接失败处理、Logout 媒体释放顺序、来电/token watcher、RTC 重连策略、IM WebSocket 协议、LiveKit 连接方式、服务端 RTC 协议/数据库、IM Seq 与同步协议。

## 2. 实施前工作区状态

详见 `reports/AIM_P7B_PRECHECK_REPORT.md`，摘要：

- 基线：`quality/code-audit` / `ceea3aea718e097bf1617928b40bbdd923ef6953`；P7-A 状态 `AIM_P7A_AUDIT_COMPLETE_WAITING_FOR_ACCEPTANCE`。
- 工作区前置已脏：41 项未提交（含 `client/`、`event/`、`platform/`、`rtc/group*.go`、`docs/UNIFIED_*` 等未跟踪产物，以及 4 项文档删除）。**全部原样保护，未覆盖、未清理、未回退。**
- 本阶段结束时 `git status --porcelain` 54 项 = 17 modified + 4 deleted + 33 untracked。其中本阶段直接改动 3 个已跟踪文件，新增 11 项未跟踪产物（见第 3、4 节）；其余改动/删除均为前序遗留。
- 环境：Go 1.27.5 windows/amd64；本机 MinGW 为 32 位（CGO 不可用，属环境缺陷）；CGO 单测/`-race` 在 `aim-go-cgo:1.27`（alpine, gcc 15.2.0）执行，C ABI 在 `aim-go-cgo-glibc:1.27`（bookworm, gcc 12.2.0）执行。

## 3. 实际新增文件

| 文件 | 行数 | 作用 |
|---|---:|---|
| `core/errors.go` | 122 | 统一 `Error{Code,Kind,OperationID,Message,Cause}`、`NewError/WrapError/AsError/Code/IsContextError` |
| `core/logger.go` | 96 | `Logger` 接口、`NopLogger`、`SanitizingLogger`（字段名 + 值样式双重脱敏） |
| `core/lifecycle.go` | 166 | 单状态机 + 串行化 Start/Login/Logout/Close、幂等、回滚、ctx 取消 |
| `core/auth.go` | 190 | `TokenProvider` + `TokenManager`（single-flight、generation、过期、错误分类） |
| `core/config.go` | 43 | 共享 `Config.Validate()` 与默认 OperationID |
| `core/device.go` | 276 | `DeviceStore`/`DeviceLoaderCreator`、`FileDeviceStore`（0600 + 原子写 + lock）、`MemoryDeviceStore`、`Device`、ID 校验与 UUID 生成 |
| `core/core_test.go` | 467 | Core 全部单测 |
| `core/boundary_test.go` | 58 | 平台依赖边界静态门禁 |
| `event/bus.go` | 408 | EventBus 重写 |
| `event/bus_p7b_test.go` | 295 | P7-B 场景测试（多订阅/背压/FIFO/panic/泄漏/隔离） |
| `transport/http.go` | 370 | HTTP Transport 抽象、`NewStdHTTPClient`、JSON/Raw/Upload/Download、StatusError |
| `transport/http_test.go` | 160 | Transport 单测 |
| `storage/storage.go` | 55 | `Storage/KV/Tx/Options` 契约 |
| `storage/memory.go` | 256 | 内存实现（事务副本提交/回滚、Client 命名空间） |
| `storage/memory_test.go` | 16 | Memory 契约 + 隔离 |
| `storage/storagetest/contract.go` | 197 | 可复用契约测试（CRUD/大 blob/事务/并发/取消/Close/隔离） |
| `storage/sqlite/sqlite.go` | 395 | SQLite 实现（`//go:build !js`，独立表 `aim_storage_kv`，MaxOpenConns=1/WAL/busy_timeout） |
| `storage/sqlite/sqlite_test.go` | 82 | 契约 + 隔离 + 重启持久化 + 既有表保留 |
| `client/runtime.go` | 23 | `IMRuntime` 注入边界 |
| `client/legacy_runtime.go` | 361 | 每 Client 独立 `*aim_sdk.LoginMgr` 实现；旧语义 JSON/错误映射；`sdkError`/`IsTokenInvalid` 保留 |
| `client/p7b_test.go` | 527 | 双 Client/生命周期/Token/Device/门面测试（fake IMRuntime） |
| `aim_sdk/p7b_compat_test.go` | 226 | 136 API 签名 + 128 注册表 + JSON/回调冻结测试 |
| `aim_sdk/testdata/p7b_public_api.golden.txt` | 140 | 140 行签名快照（136 业务 + 4 辅助） |
| `aim_sdk/testdata/p7b_invoke_registry.golden.txt` | 128 | Invoke 注册表键快照 |
| `rtc/token_source_p7b_test.go` | 76 | RTC 统一 TokenSource 刷新/失败测试 |
| 文档 | — | 本报告 + 前置检查报告 + 接口设计 + 136 行映射表 + 测试说明 |

## 4. 实际修改文件

| 文件 | 本阶段改动 | 对旧行为的保证 |
|---|---|---|
| `client/client.go` | 新增注入字段（Logger/HTTPClient/Transport/DeviceStore/TokenProvider/Storage/IMRuntime）、`Start/State/Auth/Logger/Storage/Transport/DeviceInfo/SetToken/RefreshToken`；每实例独立资源；Close 按 prev state 清理；`Initialize()` 幂等委托 `Start` | 保留 `NewClient/Initialize/Config/DeviceID/Events/IM/RTC/OperationID/SetConnListener/Login/Logout/Close/LoginStatus/UserID/Token` 与 `ErrNotInitialized` 等导出变量 |
| `client/im.go` | 门面方法改为调用 `IMRuntime` typed 方法；监听器改为“桥接到每 Client 事件总线” | 方法签名、`"{}"` offlinePushInfo、返回 JSON 语义不变；`Invoke` 逃生口保留 |
| `client/helper.go` | 新增 `syncCallWithContext` | 旧同步/回调调用行为不变 |
| `client/conn_listener.go` | user 字段加锁；用户回调 panic 恢复；可选 logger | 回调语义不变，减少竞态/崩溃 |
| `client/rtc.go` | `c.device.ID()` 统一 deviceID；重建 signaling 时使用 `c.auth`；`startRTC(ctx,userID)` | RTC 状态机/watcher/协议未改 |
| `client/client_test.go` | 适配异步事件总线（等待投递）、Close 清理 | 原断言全部保留 |
| `event/bus.go`、`event/bus_test.go` | 整体重写 + 测试改写为等待异步投递 | `Subscribe/SubscribeAll/Emit/Close/SubscriberCount/PanicHandler` 旧签名保留 |
| `pkg/network/http_client.go` | `newAPIClient` 改用 `transport.NewStdHTTPClient`（10s、原连接池参数、ResponseHeaderTimeout 10s） | `ApiPost` 路径/字段/响应/gzip 逻辑未改 |
| `internal/third/file/upload.go` | `newUploadHTTPClient` 改用 `transport.NewStdHTTPClient(Timeout:0, 原池参数)` | 上传/下载流式行为不变 |
| `rtc/client.go` | 新增 `TokenSource` 接口、`WithTokenSource`、`post()` 每请求取 token 并在 401/1501/1502/1507 时刷新一次重试；默认 http 改 `transport.NewStdHTTPClient` | 静态 token 兼容、错误映射（1801-1807）、API 路径与请求体未改 |

> `pkg/network/http_client.go`、`internal/third/file/upload.go`、`rtc/client.go` 在 P7-B 之前已有其它未提交修改；本阶段只在其上叠加上述片段，未回退前序内容。`client/`、`event/` 此前无 git 基线（未提交目录），因此这两处的“修改”没有 HEAD diff 可引用。

## 5. Client / Core 架构图

```
                       ┌────────────────────────── Client (每实例一套) ──────────────────────────┐
                       │  cfg / opID                                                              │
                       │  core.Lifecycle  ── 单一状态源 (created→…→closed)                        │
                       │  core.TokenManager (auth) ── IM & RTC 共享 TokenProvider                 │
                       │  core.Device + DeviceStore ── 稳定 Device ID                             │
                       │  core.Logger (SanitizingLogger)                                          │
                       │  event.Bus (有界异步)                                                     │
                       │  transport.HTTP (统一 HTTP)                                              │
                       │  storage.Storage (KV + 事务，ClientID 命名空间)                           │
                       │       │                                                                  │
                       │       ├── IMRuntime ── legacyIMRuntime ── 独立 *aim_sdk.LoginMgr ── pkg/db│
                       │       └── rtcState ── rtc.Manager / rtc.GroupManager ── MediaEngine      │
                       └──────────────────────────────────────────────────────────────────────────┘
                                     ▲                                   ▲
                                     │ 注入                               │ 注入
                     host: Logger/HTTPClient/Transport           platform: MediaEngine/DeviceStore
```

## 6. 新旧架构依赖关系

- 旧链路（完整保留，仍可用）：`aim_sdk`（全局 `UserForSDK *LoginMgr`）→ `internal/{conversation_msg,group,relation,user,interaction}` → `pkg/{db,network,api}`；对外 = 136 包级 API + 128 项 `Invoke` + `aim_sdk_callback` + C ABI v1 + WASM 入口。
- 新链路：`client.Client` → `core/event/transport/storage` + `IMRuntime`（内部仍是 `*aim_sdk.LoginMgr`，但**不触碰全局**）+ `rtc`。
- 两条链路关系：**新 Client 不是旧全局的包装层**，它自建 `LoginMgr` 实例；旧 API 不委托新 Client（P7-B 不切换默认实现），因此旧宿主的运行期行为完全不变，回退只需不使用新入口。
- 依赖方向合规：`core` 无上层依赖；`event/transport/storage` 仅依赖 `core`；`client` 依赖全部；无循环依赖（`go build ./...`、`go vet` 通过）。

## 7. Client 生命周期设计

状态：`created → starting → ready → logging_in → logged_in → logging_out → closing → closed`。

| 行为 | 语义 |
|---|---|
| 重复 `Start`（Ready/LoggedIn） | 返回 `nil`（幂等） |
| `Start` 失败 | 状态回 `Created`，**storage/runtime 保持可用**，可修正后重试（本轮修复的缺陷，见第 12 节） |
| 重复 `Login`（LoggedIn/LoggingIn） | `ErrAlreadyLoggedIn`（`core.KindAlreadyLoggedIn`） |
| 未 `Start` 就 `Login` | `ErrNotStarted` |
| `Logout`（Ready） | `nil` no-op |
| `Logout` 失败 | 回 `LoggedIn`，token/身份不清 |
| 重复 `Close`（Closed） | `nil` |
| `Close`（任意非 Closed） | `prev state` 交回清理回调：LoggedIn 时 best-effort logout → 停 RTC → 取消 runtime ctx → 关 runtime/storage/events；最终必达 `Closed` |
| ctx 取消 | 入场即返回 `KindCanceled`；底层回调收到同一 ctx；取消后状态回滚 |

不发散：本阶段只做 Client/Core 层，RTC 媒体释放顺序与多通话状态机留给 P7-C。

## 8. TokenProvider 设计

- 单一 `core.TokenManager`，IM 与 RTC 共用（`rtc.WithTokenSource(c.auth)`）。
- single-flight：同一 `failedToken` 的并发刷新合并为一次底层调用；`inflight` 结果广播给所有等待者。
- generation：刷新进行中发生 `SetToken/Clear`（手动换 token、登出）时以新值为准，不写回旧结果。
- 过期：`expiresAt` 到期 → 有 `RefreshFunc` 自动刷新，否则 `ErrTokenExpired`；缺失 → `ErrTokenMissing`。
- 失败/取消：`KindTokenRefresh`（含 cause）/`KindCanceled`，RTC 层刷新失败会以服务端错误上抛而不吞。
- 不变更：`token` 头议、`/rtc/*` 接口、LiveKit 由服务端签发 `JoinToken`；客户端零 LiveKit 密钥。
- 遗留：旧 `LoginMgr` 内部仍保有自己的 token 副本，`TokenManager` 刷新不会回写（P7-C，见第 16 节）。

## 9. Device ID 设计

- `core.Device` + `DeviceStore`；默认 `FileDeviceStore`：`<DataDir>/device_id`，目录 0700/文件 0600，临时文件 + `Sync` + `Rename` 原子写；首建用 `<path>.lock`（O_EXCL，2s 上限）防并发生成多值。
- 生成：UUID v4（`crypto/rand`）；`ValidateDeviceID` 拒绝空白/非法字符。
- 语义验证：同目录两次构造 → 相同 ID；不同目录 → 不同 ID；同一 `DataDir` 并发 8 路构造 → 唯一 ID（`core.TestDeviceConcurrentLoadOrCreate`）。
- 用途：RTC `deviceID` 与 IM/RTC 共用的设备身份；**不作认证凭证**（不进 token 头、不由服务端据此鉴权）。
- 预留：`DeviceStore` 接口可供 Keychain/Keystore/IndexedDB 实现；`MemoryDeviceStore` 用于测试。服务端绑定协议字段未改。

## 10. EventBus 设计

- 拓扑：`Emit → 入口有界 channel(1024) → 单 dispatcher → 每订阅者 channel(256) → 独立 worker`。
- 订阅：`Subscribe(prefix)` 返回幂等取消函数；`SubscribeContext` 在 ctx 结束时自动退订；`SubscribeAll` = 空前缀。
- 背压：默认 `DropNewest`（计数），可选 `DropOldest` / `Block`（`EnqueueTimeout=100ms`，超时丢弃；`EmitContext` 返回 `ErrQueueFull`）。
- 隔离：fanout 非阻塞；慢/阻塞订阅者只积压自身；每 handler `recover` + `Stats.Panics` + 可配 `PanicHandler`。
- 顺序：单订阅者 FIFO；同 prefix（同类别/Session 用 `Event.Key` 或类型前缀表达）保序。
- 关闭：置 closed 拒写（`ErrBusClosed`）→ 关入口 → dispatcher drain → 订阅者 drain（默认 2s，可 `CloseContext` 提前终止）→ 关 worker；重复 Close 幂等。
- 指标：`Stats{Enqueued,Dispatched,Delivered,DroppedQueue,DroppedSubscriber,Panics}`、`QueueLen/QueueCap/Dropped`。

## 11. Storage 抽象设计

- 契约：`Storage{Open,Close,Ping,KV,Transaction}` + `KV{Get,List(prefix),Set,Delete}` + `Tx{KV,Commit,Rollback}` + `Options{DataDir,ClientID,UserID,DSN}`。
- 隔离：`ClientID` 命名空间；SQLite 用独立表 `aim_storage_kv(client_id,key,value)`，不触碰 `local_chat_logs` 等既有表。
- 事务：`Transaction(fn)` 自动提交/回滚，支持显式 `Commit/Rollback`；事务内 KV 独立视图。
- 并发：SQLite `MaxOpenConns=1` + WAL + `busy_timeout`；契约测试覆盖并发读写/并发事务。
- 兼容：消息库仍由 `pkg/db` 负责，Seq/增量同步/离线补发未改；既有表在新库打开后仍可读（`TestSQLitePreservesExistingLegacyTables`）。
- 契约测试可复用：`storage/storagetest.RunContract/RunIsolation` 供未来 IndexedDB 实现。

## 12. HTTP Transport 设计

- 接口：`Do/DoJSON/DoRaw/Client`；`Config{BaseURL,Timeout,HTTPClient,TokenSource,Logger,UserAgent,MaxResponseBytes}`。
- 行为：JSON 默认 10s；上传/下载用无总超时的 raw client（请求 ctx 控时）；自动附 `token` + `operationID`，可按请求关闭；`StatusError` 保留状态码与响应体摘要。
- 安全：`Upload/Download` 默认不带 AIM token（预签名外部 URL 不泄 token），测试 `TestUploadStreamsWithoutGlobalTimeoutAndNoAuth` 守护。
- 去重：`pkg/network`（10s/池参数/响应头超时）、文件上传（0 总超时/池参数）、`rtc`（20s）全部改为复用 `NewStdHTTPClient`，参数逐项对齐原值；API 路径/字段/响应/认证头零改动。

## 13. 136 个旧 API 兼容情况

**结论：`aim_sdk` 生产代码零改动**（本阶段只新增 `aim_sdk/p7b_compat_test.go` 与 `testdata/`），因此签名、JSON、Invoke 注册表、callback 全部保持；并用测试把该契约冻结。

| 证据 | 内容 | 结果 |
|---|---|---|
| `aim_sdk/testdata/p7b_public_api.golden.txt` | 140 行导出函数签名快照；`TestP7BPublicAPISignatures` 断言“业务 API 恰为 136”且逐行相等 | PASS |
| `aim_sdk/testdata/p7b_invoke_registry.golden.txt` | 128 项注册表键快照；断言数量、每个键有函数值、`MethodKind` 非空 | PASS |
| `TestP7BLegacyJSONAndCallbackCompatibility` | `IMConfig` JSON 9 个键双向兼容；`Base/SendMsgCallBack` 可赋值；`Invoke("GetSdkVersion")` 返回字符串；未知方法报 `unknown method`；异步 `Login` 走 `OnError` 回调 | PASS |
| `TestP7BDeclaredSDKStructJSONTags` | `sdk_struct.MessageReceipt` JSON 与冻结字面量逐字相等 | PASS |
| `docs/AIM_P7B_LEGACY_API_MAPPING.md` | 136 行逐项映射（生命周期类 → `Client.Start/Login/Logout/Close`；已门面化 IM → `Client.IM()`；其余标注 Legacy Adapter + `IMRuntime` 边界） | 已交付 |
| 旧示例 | `go build ./examples/unified`（走新 `client`）与 `./examples/capi`（C smoke） | 编译/运行通过（C 侧见第 14 节） |
| 映射缺陷（如实记录） | 旧包级 API 仍是旧全局实现，**尚未委托到新 Client**；`IM.Invoke(ctx,fn)` 闭包内仍是旧包级调用 | 见第 15 节 |

## 14. WASM / C ABI 兼容情况

| 项 | 命令 | 结果 |
|---|---|---|
| WASM 构建 | `GOOS=js GOARCH=wasm CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" ./wasm/cmd` | **通过**，产物 `aim.wasm` 36.2M；`storage/sqlite` 以 `!js` 排除，未进入 wasm 依赖图 |
| C ABI v1 构建 | `CGO_ENABLED=1 go build -tags aim_sdk -buildmode=c-shared -o libaim_sdk.so ./capi`（glibc 容器） | **通过**，`libaim_sdk.so` 22.2M + 生成 `libaim_sdk.h`；导出 `aim_sdk_*` 符号 10 个，与 `capi/aim_sdk.h` 声明一致 |
| C ABI smoke | `gcc -I… examples/capi/smoke.c -laim_sdk` 后运行 | **PASS**（`version=v0.1.0` / `C ABI smoke PASS`，exit 0） |
| C ABI（musl 镜像） | 同源码在 `aim-go-cgo:1.27` 构建运行 | **FAIL：exit 139（首次调用即段错误）**。根因未定位，记录为环境限制/待复核，不宣称通过 |
| C ABI v2 | — | 本阶段**未扩展**（符合禁止项） |
| 平台适配层 | — | 未开发 iOS/Android/Flutter/RN（符合禁止项） |
| Core 平台边界 | `core/boundary_test.go`：`core/event/transport/storage/client` 不得 import `syscall/js`、`C`、`os/exec`、`wasm/*`；`storage/sqlite` 必须带 `!js` | PASS |

平台实现层仍直接依赖 `wasm/exec`（`pkg/db/db_js.go`、`internal/third/file/file_js.go`、`wasm/indexdb/*`），它们全部处于 `js,wasm` 构建标签内，本轮**只做审计与边界守护，未重构**（见第 15 节）。

## 15. 测试命令与真实执行结果

统一在容器内执行（64 位 amd64 + `CGO_ENABLED=1`），挂载 `-v "<repo>:/src"`、模块卷 `aim-gomod`、缓存卷 `aim-gocache*`、`GOFLAGS=-mod=readonly`、`GOPROXY=https://goproxy.cn,direct`。

| # | 命令 | 环境 | 真实结果 |
|---|---|---|---|
| 1 | `go build ./...` | `aim-go-cgo:1.27` | `BUILD_ALL_OK`（exit 0） |
| 2 | `go vet ./core ./event ./transport ./storage/... ./client ./aim_sdk ./rtc ./pkg/network ./internal/third/file` | glibc | exit 0，无输出 |
| 3 | `go test -count=1 -timeout 240s ./...` | glibc | **21 个包 `ok`，0 FAIL，exit 0**（含 `aim_sdk / client / core / event / transport / storage / storage/sqlite / rtc / pkg/db / pkg/network / internal/third/file / internal/conversation_msg` 等） |
| 4 | `go test -race -count=1 -timeout 300s ./...` | glibc | **21 个包 `ok`，0 FAIL，exit 0**（无 DATA RACE 报告） |
| 5 | `go test -timeout 120s ./core ./event ./transport ./storage ./storage/sqlite ./client`（阶段性） | `aim-go-cgo:1.27` | 首轮 `client` 1 个用例失败（`TestClientContextCancellationAndRollback`，`storage: closed`）；修复后 `client ok` |
| 6 | `GOOS=js GOARCH=wasm CGO_ENABLED=0 go build ./wasm/cmd` | `aim-go-cgo:1.27` | 通过，`aim.wasm` 36.2M |
| 7 | `go build -tags aim_sdk -buildmode=c-shared -o libaim_sdk.so ./capi` + `gcc examples/capi/smoke.c` + 运行 | glibc | 构建通过；smoke `PASS`（exit 0） |
| 8 | 同上（musl） | `aim-go-cgo:1.27` | `Segmentation fault (core dumped)`，exit 139 |
| 9 | `go build -o /tmp/unified-example ./examples/unified` | glibc | 通过（旧示例调用方式兼容） |
| 10 | `gofmt -l core event transport storage client` | 容器 | 空（本阶段新增/重写文件全部已格式化） |
| 11 | 签名/注册表 golden 首次生成：`go test ./aim_sdk -run TestP7B -args -p7b-update-golden` | `aim-go-cgo:1.27` | `ok`；随后按 golden 校验运行通过 |
| 12 | 本机（Windows）纯 Go 子集 `go test ./core ./event ./transport ./storage ./storage/storagetest` | 本机 Go 1.27.5 | 通过（不含 cgo 包） |

### 15.1 首轮失败与修复（真实缺陷，非测试问题）

- 现象：`client/p7b_test.go:348: start retry: aim: storage op=aim-sdk: open storage failed: storage: closed`。
- 根因：`Client.Start` 失败回调中调用了 `c.storage.Close()`，`Memory.Close` 置 closed 后不可再 `Open`，导致 `Start` 重试永久失败（也违背“失败只回滚本次新开资源”的生命周期语义）。
- 修复：`Start` 失败时**不再关闭 storage**，仅由 Lifecycle 回滚状态；资源统一由 `Close` 释放。修复后 `client` 包全绿，`-race` 亦通过。

### 15.2 未执行（不得标记通过）

| 项 | 原因 | 影响 |
|---|---|---|
| 真实 Server + LiveKit 的 IM 端到端回归（登录/收发/离线补发/已读） | 测试环境未在本次会话中提供可用 AIM Server、测试账号与 LiveKit 部署 | 无法证明“真实链路”零回归；只能证明协议未改 + 单测/编译通过 |
| 真实 RTC 通话回归（发起/接听/拒绝/房间/媒体） | 同上（需 Server + LiveKit + 双端媒体引擎） | 同上 |
| 浏览器内的 WASM 端到端 | 未启动真实 Server 与前端 | 仅证明 WASM 可构建、依赖图未引入 sqlite |
| 其它语言绑定 smoke（python/dotnet/java/node/rust） | 本轮 C ABI 已验证；绑定层未逐一跑 | 影响面：绑定层本身未改动，风险低 |
| musl 下 C ABI 运行 | 见第 14 节，段错误未定位 | 发布若使用 musl 容器需先复核 |

## 16. 未完成事项

1. **真实 IM/RTC 端到端回归未执行**（环境缺失，见 15.2）。这是本阶段唯一影响“全量验收”的硬缺项。
2. **旧 API 尚未真正委托新 Client**：新 Client 是并行入口，`aim_sdk` 仍走旧全局实现（P7-B-6 允许“逐步委托”，本轮未切换默认实现，属保守选择）。
3. **平台实现层 `wasm/exec` 直连未抽离**：`pkg/db/db_js.go`、`internal/third/file/file_js.go`、`wasm/indexdb/*` 仍 import `wasm/exec`；Core 侧已建立边界与门禁，但“完整接口化”未做。
4. **`transport.HTTP` 接口未含 `Upload/Download`**（在具体 `*transport.Client` 上），平台替换面不完整。
5. **`IM.Invoke` 逃生口仍指向旧全局包级调用**，与新 Client 的隔离不彻底（已在代码注释与本报告标注）。
6. **C ABI musl 段错误**未定位（glibc 通过）。
7. 前置检查报告/接口设计文档**晚于代码落盘**（流程偏差，内容按实际事实补录）。

## 17. 已知风险

| 风险 | 级别 | 说明与缓解 |
|---|---|---|
| 事件异步化改变回调时序 | 中 | 旧的同步假设在宿主里可能暴露（如“发送后立即读状态”）；已把测试改为等待投递，建议宿主按事件驱动而非同步假设。旧 `Set*Listener` 仍由桥接层最终回调，顺序在单订阅者内保序 |
| 桥接覆盖单槽监听器 | 中 | `SetMessageListener/SetConversationListener` 会覆盖旧全局 listener；旧 `aim_sdk.Set*Listener` 未被改写，但同一进程内新旧混用需注意（P7-C 收敛） |
| 双实例共享 `DataDir` | 中 | 两个 Client 指向同一 `DataDir` 会共用 device_id 与 SQLite 文件，语义上是“同一安装实例”；`ClientID` 只隔离 KV 命名空间，不隔离 device 身份。文档已明确 |
| Token 双份状态 | 中 | `TokenManager` 刷新不回写旧 `LoginMgr` 内部副本 → 长连接侧可能仍用旧 token（P7-C） |
| C ABI musl 行为 | 中 | 若发布流水线用 alpine/musl 构建 `c-shared`，需先复核；建议 C ABI 构建固定 glibc 或 `-buildmode=c-shared` + 静态链接复核 |
| 旧目录无 git 基线 | 中 | `client/`、`event/`、`storage/`、`transport/`、`core/` 均未提交，回滚依赖人工备份，不支持 `git checkout` 粒度回退 |
| `MaxResponseBytes` 默认值 | 低 | 超大响应会被截断为错误，需按业务调参 |
| 模块缓存/代理依赖 | 低 | 容器构建依赖 `goproxy.cn`，离线环境需预热 `aim-gomod` 卷 |

## 18. P7-C 遗留问题清单（只记录，不在本阶段修）

| # | 问题 | 位置 | 现象/风险 | P7-C 处理建议 |
|---|---|---|---|---|
| C-1 | RTC 业务状态机与 MediaSession 未统一 | `rtc/manager.go`、`rtc/state.go`、`rtc/engine.go` | 状态由多处置维护，多通话场景易串台 | 统一状态源 + session 维度隔离 |
| C-2 | 多通话 Session 回调串台 | `rtc/manager.go`、`rtc/group_manager.go`、`client/rtc.go` | 回调无 `sessionID` 区分 | 事件带 session 维度键，桥接层按 session 路由 |
| C-3 | RTC Reject/Cancel/End 业务状态提交顺序 | `rtc/manager.go`、`rtc/group_manager.go` | 先本地后服务端可能造成不一致 | 定义提交顺序与失败回滚 |
| C-4 | 媒体连接失败状态处理 | `rtc/manager.go`、`platform/platform.go`（`reconnected` 漏处理） | 失败/重连态未完整映射 | 补齐状态映射与失败事件 |
| C-5 | 完整 Logout 时 IM/RTC 媒体释放顺序 | `client/client.go`（Close/logoutInternal）、`client/rtc.go` | 当前 best-effort：logout → stopRTC → 取消 ctx → 关资源，顺序未按“先停媒体后断信令”审计 | 定义确定性释放顺序并测试 |
| C-6 | 来电 watcher / Token watcher / RTC 重连策略 | `rtc/token_watch.go`、`client/rtc.go` | 仍为旧策略，未与统一 TokenProvider 完全对齐 | 用 TokenProvider 事件驱动重建 watcher |
| C-7 | IM 内部 token 副本与 TokenManager 不同步 | `client/legacy_runtime.go` → `aim_sdk.LoginMgr` | 刷新后 IM 长连接仍可能持旧 token | 让 LoginMgr 接受 TokenProvider 或注入刷新回调 |
| C-8 | IM 业务事件模型仍走旧 listener 单槽 | `aim_sdk/listener.go`、`client/im.go` | 多订阅者语义缺失、覆盖风险 | 统一为事件总线 + 兼容桥接 |
| C-9 | IM WebSocket 协议 / Seq / 离线补发 | `internal/interaction/*`、`pkg/db/*` | 本阶段完全未动（符合约束） | 若需改造须另立阶段与协议评审 |
| C-10 | `wasm/exec` 直连与 5s 超时晚到回调 | `wasm/exec/executor.go`、`pkg/db/db_js.go`、`internal/third/file/file_js.go`、`wasm/indexdb/*` | 晚到 JS 回调可能投递到已关闭资源 | 平台能力接口化 + 回调生命周期校验 |
| C-11 | `transport.HTTP` 未覆盖上传/下载 | `transport/http.go` | 平台替换面不完整 | 扩接口或新增 `FileTransfer` 子接口 |
| C-12 | `IM.Invoke` 旧闭包逃生口 | `client/im.go` | 新 Client 隔离不彻底 | 门面补齐后废弃该逃生口 |
| C-13 | C ABI musl 段错误 | `capi/main.go`、构建环境 | 首次调用崩溃 | 定位运行时/链接差异并固定发布工具链 |
| C-14 | `pkg/network/new_http.go` 死代码 | `pkg/network/new_http.go` | 无调用但易误用 | 确认后删除或标注 |

## 19. 回滚方式

本阶段**无 git 提交**，且 `client/`、`event/`、`core/`、`storage/`、`transport/` 全部是未跟踪目录（无 HEAD 基线）。因此回滚必须按“运行期回退 / 文件级回退”两级执行，**禁止 `git checkout --` 这三个已跟踪文件**（会连带丢弃 P7-B 之前已有的未提交修改，尤其 `rtc/client.go`）。

1. **运行期回退（零风险，立即可用）**：旧 `aim_sdk` 生产代码零改动，136 API / `Invoke` / callback / C ABI / WASM 入口仍走旧实现。宿主继续调用旧 API 即等价于“回到 P7-B 之前的行为”，无需改代码；新 `client` 只是并行入口，不被旧 API 引用。
2. **局部回退（按文件）**：
   - 将 `pkg/network/http_client.go` 的 `newAPIClient` 还原为原自建 `http.Client`（10s + 原池参数）；`internal/third/file/upload.go` 的 `newUploadHTTPClient` 同法还原。
   - `rtc/client.go`：保留 `tokenSource == nil` 分支即等价原静态 token 行为；如需彻底回退，删除 `TokenSource`/`WithTokenSource` 与 `post()` 内刷新分支，并把默认 http 换回原 20s 自建 client。
   - `client/`、`event/` 若需回到前序阶段：这两目录无 git 基线，必须从上一阶段交付备份/快照恢复（**本阶段未创建该快照**，见下方建议）。
3. **整体放弃新架构**：删除 `core/`、`storage/`、`transport/` 与 `client/{runtime,legacy_runtime,p7b_test}.go`、`event/bus_p7b_test.go`、`aim_sdk/p7b_compat_test.go`、`aim_sdk/testdata/`，并把 `client/client.go` 等回退到前序版本（同上，需备份）。注意：`client/client.go` 已依赖 `core/transport/storage`，删除前必须同步回退，不能只删包。
4. **进入 P7-C 前必须做的事**：先对当前工作区做快照（`git stash` / 临时分支提交 / tar 备份 `client event core storage transport pkg/network rtc`），否则后续任何回滚都只能靠人工重写。

## 20. 下一阶段建议（P7-C 入口建议）

1. **先补真实环境回归**：用 AIM Server + LiveKit 跑 IM 登录/收发/离线补发、RTC 单聊与群通话，把本阶段的“协议未改”升级为“行为未回归”的证据；这一步建议作为 P7-C 的准入门禁。
2. **切换默认实现前先做双跑对比**：`aim_sdk` 旧实现与 `client` 新实现在同一测试账号上并行执行同一批调用，比对 JSON 与错误码（golden 已就绪），确认一致后再让旧 API 委托新 Client（P7-B-6 的“逐步委托”）。
3. **优先解决 C-5/C-7/C-1**：释放顺序、token 单一真源、RTC 状态单一真源是后续一切 RTC 改造的前提，且都已有明确落点。
4. **固定 C ABI 发布工具链**：先复现 musl 段错误并决定 glibc 固定或静态链接方案，再谈 C ABI v2。
5. **不要在本阶段遗留之上继续堆抽象**：`transport.HTTP` 上传下载缺口、`IM.Invoke` 逃生口应在门面补齐时一并收口，避免形成第二套永久兼容层。

---

## 21. 验收标准逐项证据

| # | 验收项 | 证据（真实执行） | 结论 |
|---|---|---|---|
| 1 | 两 Client 同时初始化/分别登录不同账号/token 与 Device 不覆盖/事件隔离/Close A 不影响 B/并发操作 | `client.TestClientIndependenceAndParallelLifecycle`（断言 A/B deviceID 不同、token 不交叉、事件各自收到、Close A 后 B 仍 `logged_in` 且 `B.Storage().Ping` 正常）、`event.TestMultipleBusIsolation` | PASS |
| 2 | 重复 Start/Close/Login/Logout、ctx 取消、无 goroutine 泄漏、关闭后资源可验证 | `core.TestLifecycleTransitionsAndIdempotency`、`core.TestLifecycleRollbackAndContextCancel`、`core.TestLifecycleConcurrentStartClose`、`client.TestClientLifecycleIdempotencyAndErrors`（Close 后 `storage.ErrClosed`）、`client.TestClientContextCancellationAndRollback`、`event.TestCloseDoesNotLeakGoroutines` | PASS |
| 3 | IM/RTC 统一 TokenProvider、并发刷新无重复请求、失效处理、刷新失败明确、ctx 取消 | `client.TestClientUnifiedTokenProvider`、`core.TestTokenProviderSingleFlightAndErrors`、`core.TestTokenRefreshContextCancel`、`core.TestTokenGenerationDoesNotOverwriteManualUpdate`、`rtc.TestHTTPClientUsesSharedTokenSourceAndRefreshesOnInvalidToken`（断言仅 2 次请求 = 1 次刷新）、`rtc.TestHTTPClientTokenSourceRefreshFailureSurfacesError` | PASS |
| 4 | Device 重启不变/不同实例不同/Client 间隔离/存储失败报错/不作凭证 | `core.TestDevicePersistenceAndIsolation`、`core.TestDeviceConcurrentLoadOrCreate`、`client.TestClientDevicePersistence`（同目录相同、不同目录不同） | PASS |
| 5 | EventBus 多订阅/FIFO/有界/背压/panic 隔离/取消/Close drain/无泄漏 | `event` 15 个用例（含 `TestBoundedQueueFullBackpressureDropNewest`、`TestBackpressureBlockRespectsContextAndTimeout`、`TestSlowSubscriberDoesNotBlockOthers`、`TestEmitIsolatesPanics`、`TestFIFOSameSession`、`TestCloseDrainsAndRejectsWrites`、`TestCloseDoesNotLeakGoroutines`） | PASS |
| 6 | SQLite 契约/事务/并发/多 Client 隔离/现有消息数据兼容/IM 消息流程未破 | `storage/sqlite.TestSQLiteContractAndIsolation`、`TestSQLitePersistenceAcrossRestart`、`TestSQLitePreservesExistingLegacyTables`；`pkg/db`、`internal/conversation_msg` 既有测试全绿（`go test ./...`） | PASS（单元级）；真实链路见 15.2 |
| 7 | 136 API 签名/JSON/Invoke/Callback/示例编译（须测试证据） | 第 13 节表格：golden 140 行 + 注册表 128 项 + JSON/callback 运行测试 + `examples/unified` 编译 | PASS |
| 8 | `go test ./...`、`go test -race ./...`、64 位 CGO、WASM、C ABI、旧 API 兼容、IM/RTC 回归 | 第 15 节 1–12 项：全绿（21 包 ok，race ok，CGO 构建 ok，WASM ok，C ABI glibc ok）；**IM/RTC 真实端到端未执行（15.2）**；musl C ABI 失败 | **部分通过** |

## 22. 阶段状态

```
AIM_P7B_PARTIAL_WAITING_FOR_ACCEPTANCE
```

判定依据：

- **已具备真实证据**：Client 独立性、生命周期（含幂等与取消）、统一 TokenProvider、Device ID、EventBus 全场景、Storage 契约/事务/隔离、136 旧 API 冻结（签名/注册表/JSON/callback/示例）、`go test ./...`、`go test -race ./...`、64 位 CGO 构建、WASM 构建、C ABI 构建 + C smoke。
- **非阻断缺项**：真实 Server/LiveKit 的 IM/RTC 端到端回归未执行（环境缺失）；平台实现层 `wasm/exec` 直连未抽离；`transport.HTTP` 上传下载接口缺口；旧 API 尚未委托新 Client；musl 下 C ABI 段错误未定位；前置检查/设计文档落盘晚于代码。
- **不判 COMPLETE 的理由**：验收第 8 项要求 IM/RTC 既有功能回归，本轮只有单元/编译级证据，不足以宣称“真实链路零回归”。
- **不判 BLOCKED 的理由**：关键前置条件（P7-A 范围、基线、64 位 CGO/race、旧 API 冻结、协议不改）均已满足，缺项可通过补环境执行而不需要重新设计或改协议。
