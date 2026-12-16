# AIM P7-B Client / Core 接口设计文档

- 适用阶段：P7-B（统一 Client 与共享基础设施）
- 代码基线：`D:\temp\im\workspace\aim-core-sdk`，分支 `quality/code-audit`，HEAD `ceea3aea…`
- 设计原则：**渐进式重构**。旧 `aim_sdk` 136 个公开 API 签名/JSON/Invoke 注册表/回调全部冻结；新架构以新增包 + `client` 演进方式接入，不搬迁无关代码、不改协议、不改消息库。

## 1. 包分层与依赖方向

```
client        (统一运行时门面：Client / IM / RTC 门面 / 事件桥接)
  ├── core    (Lifecycle / Auth(TokenProvider) / Device / Config / Logger / Error)
  ├── event   (有界异步 EventBus)
  ├── transport (HTTP Transport 抽象 + 标准 http.Client 构造)
  ├── storage (Storage 契约 + Memory / SQLite 实现 + 契约测试)
  ├── rtc     (既有 RTC 能力，新增 TokenSource 注入点)
  └── aim_sdk (仅作为 Legacy Adapter：LoginMgr 实例由 client 注入式创建)
```

允许依赖：`client → core/event/transport/storage/rtc/aim_sdk`；`rtc/storage/transport/event → core`；`core` 不依赖任何上层包。
禁止依赖：`core/event/transport/storage/client` 不得 import `wasm/*`、`syscall/js`、`os/exec`、`C`（由 `core/boundary_test.go` 静态门禁）。

依赖注入边界（`client.Config`，所有可选字段为 nil 时取默认实现）：

| 字段 | 类型 | 注入目的 |
|---|---|---|
| `Logger` | `core.Logger` | 外部日志接入；内部自动套 `SanitizingLogger` |
| `HTTPClient` | `*http.Client` | 复用一个受管理的连接池 |
| `Transport` | `transport.HTTP` | 替换 HTTP 实现（测试/平台代理） |
| `DeviceStore` | `core.DeviceStore` | 平台安全存储（Keychain/Keystore/SecureStorage） |
| `TokenProvider` | `*core.TokenManager` | 外部持有/共享统一 Token 状态 |
| `Storage` | `storage.Storage` | 平台存储（SQLite/IndexedDB） |
| `IMRuntime` | `IMRuntime` | 替换 IM 运行时（测试用 fake，或未来平台实现） |
| `RTC.Engine` / `RTC.Signaling` | `rtc.MediaEngine` / `rtc.Signaling` | 平台媒体引擎与信令实现 |
| `RTC.Disabled` | `bool` | 关闭 RTC 启动（纯 IM 场景/测试） |

## 2. Client 创建方式

```go
c1, err := client.NewClient(client.Config{ /* ... */ })
if err != nil { /* 配置/设备/存储初始化失败，返回 core.Error */ }
err = c1.Start(ctx)                        // Created → Ready
err = c1.Login(ctx, "userA", "tokenA")     // Ready → LoggedIn
err = c1.Close(ctx)                        // 任意状态 → Closed
```

- 一个 `Client` 拥有：`device`、`lifecycle`、`auth`（`*core.TokenManager`）、`events`（`*event.Bus`）、`transport`、`storage`、`imRuntime`、`rtcState`、`runtimeCtx`。
- 多个 Client **互不共享**上述任何字段；唯一共享的是可显式注入的对象（同一 `DeviceStore` 路径、同一 `Transport`），由调用方负责。
- 门面：`c.IM()`、`c.RTC()`、`c.Events()`、`c.DeviceInfo()`、`c.Auth()`、`c.Storage()`、`c.Transport()`、`c.Logger()`、`c.State()`。
- 未初始化调用返回 `ErrNotInitialized`（旧导出变量保留），不 panic、不读全局单例。

## 3. Lifecycle 设计

状态机（单一状态持有者 `core.Lifecycle`，Client 内所有模块只读 `State()`）：

```
Created ──Start──> Starting ──> Ready ──Login──> LoggingIn ──> LoggedIn
                                     ^                              │
                                     └────────Logout──── LoggingOut ┘

任意非 Closed 状态 ──Close──> Closing ──> Closed
```

| 操作 | 合法前置 | 重复调用行为 | 失败行为 |
|---|---|---|---|
| `Start` | Created | Ready/LoggedIn → `nil`（幂等）；Starting/其他 → `ErrInvalidState` | 回到 Created，可重试 |
| `Login` | Ready | LoggedIn/LoggingIn → `ErrAlreadyLoggedIn` | 回到 Ready |
| `Logout` | LoggedIn | Ready → `nil`（no-op） | 回到 LoggedIn |
| `Close` | 任意非 Closed | Closed → `nil`（幂等） | 仍置 Closed，返回清理错误 |

- 所有操作在 `opMu` 上串行化，避免并发 Login/Close 交错。
- 每个操作入口先检查 `ctx.Err()`（取消立即返回 `core.KindCanceled`），并把调用方 ctx 透传给底层回调（IM 初始化/登录、RTC 启停）。
- `Close` 回调签名 `func(prev State, ctx context.Context) error`，用于按“进入 Close 前的状态”决定是否需要 best-effort logout。
- 本阶段只建立 Client/Core 生命周期；**RTC 媒体释放顺序、多通话状态机不在本阶段**（P7-C）。

## 4. Auth / TokenProvider

```go
type TokenProvider interface {
    Token(ctx context.Context) (string, error)
    Refresh(ctx context.Context, failedToken string) (string, error)
    SetToken(token string, expiresAt time.Time)
    Clear()
    UserID() string
}
```

- 实现 `core.TokenManager`，IM 与 RTC 共用同一实例（`Client.auth`）。
- **Single-flight**：并发 `Refresh` 只发起一次底层刷新，其余等待同一次结果；`inflight` 完成后清理。
- **generation 防覆盖**：刷新期间发生 `SetToken/Clear`（手动换 token/登出）时以新状态为准，不写回旧刷新结果。
- 过期判定：`expiresAt` 非零且已过期 → 有 `RefreshFunc` 则刷新，否则返回 `ErrTokenExpired`；缺失返回 `ErrTokenMissing`。
- 失败：包装为 `KindTokenRefresh` 的 `core.Error`，保留底层 cause；`ctx` 取消立即终止等待（`KindCanceled`）。
- RTC 接线：`rtc.TokenSource` 由 `core.TokenManager` 满足，`rtc.WithTokenSource(c.auth)`；`rtc.HTTPClient.post` 每请求取 token，遇到 401 或 1501/1502/1507 时最多刷新一次并重试一次。
- 不变更：服务端 `token` 头协议、LiveKit `JoinToken` 由服务端签发；客户端不持有 LiveKit API Key/Secret。
- 已知遗留（P7-C）：IM 内部旧 `LoginMgr` 仍保存自己的 token 副本，`TokenManager.Refresh` 不会回写它。

## 5. Device

```go
type DeviceStore interface {
    Load(ctx context.Context) (string, error)
    Save(ctx context.Context, id string) error
}
type DeviceLoaderCreator interface { // 可选能力：原子 load-or-create
    LoadOrCreate(ctx context.Context, generate func() (string, error)) (string, bool, error)
}
```

- `core.Device`：`NewDevice(ctx, DeviceConfig{DataDir, DeviceID, PlatformID, SystemType, Store})`；访问器 `ID()/PlatformID()/SystemType()/Ephemeral()`。
- 默认存储 `FileDeviceStore`：`<DataDir>/device_id`，目录 `0700`、文件 `0600`、临时文件 + fsync + rename 原子写；首建用 `.lock`（O_EXCL）防并发重复生成，2s 超时。
- 生成：UUID v4（`crypto/rand`），不可预测；`ValidateDeviceID` 拒绝空白/超长/控制字符。
- 语义：同一安装实例重启后不变；不同安装实例不同；显式 `DeviceID` 优先（用于既有宿主迁移）。
- **不是认证凭证**：只用于 RTC 设备维度绑定与诊断；不进入 token 头、不作为鉴权依据。
- 显式提供 `MemoryDeviceStore`（测试/无文件系统平台），为 Keychain/Keystore/IndexedDB 预留同一接口。
- 服务端协议未改：`/rtc/*` 的 `deviceID` 字段名与校验逻辑保持。

## 6. Config

- `core.Config`（共享校验）：`SystemType/PlatformID/APIURL/WSURL/DataDir/LogLevel/IsLogStandardOutput/LogFilePath/OperationID/DeviceID`。
- `Validate()`：必填 `APIURL`、`WSURL`、`PlatformID != 0`（与旧 `NewClient` 约束一致）；URL/OperationID/DeviceID 做 Trim；错误为 `KindInvalidArgument` + `ErrInvalidConfig`。
- `DefaultOperationID()`：空则 `"aim-sdk"`（与旧默认一致）。
- 旧配置兼容：`sdk_struct.IMConfig` 的 JSON 字段未改（`systemType/platformID/apiAddr/wsAddr/dataDir/logLevel/...`），由 `client` 映射到 `core.Config` 与 `aim_sdk.IMConfig`；`TestP7BLegacyJSONAndCallbackCompatibility` 冻结该 JSON 契约。
- 不允许 IM/RTC 各自维护重复配置：RTC 只从 `Client.cfg`/`Client.auth`/`Client.device` 取值。

## 7. Logger

```go
type Field struct{ Key string; Value any }
type Logger interface {
    Debug(ctx context.Context, msg string, f ...Field)
    Info(ctx context.Context, msg string, f ...Field)
    Warn(ctx context.Context, msg string, f ...Field)
    Error(ctx context.Context, msg string, err error, f ...Field)
    With(f ...Field) Logger
}
```

- 可注入外部 Logger；`NopLogger()` 为默认。
- `NewSanitizingLogger(inner)` 统一包裹：对 `token/secret/password/key/authorization/cookie/credential` 等字段名脱敏，对 `Bearer …`、长随机串样式的值脱敏；`With` 叠加字段后再脱敏。
- 统一字段：`op`（operationID）、`client`、`component`、`user`（可用时）；错误统一走 `Error(ctx,msg,err,...)` 保留 cause。
- 硬约束：日志不得输出 Token、Secret、私钥、LiveKit 凭证（脱敏层 + 测试覆盖）。

## 8. Error

```go
type Error struct {
    Code int32; Kind ErrorKind; OperationID, Message string; Cause error; Retryable bool
}
```
- `NewError/WrapError/AsError/Code/IsContextError`；`Error()` 文本形如 `aim: storage op=aim-sdk: open storage failed: …`。
- `ErrorKind` 覆盖 invalid_argument/invalid_state/not_initialized/not_logged_in/already_logged_in/closed/canceled/timeout/token_invalid/token_refresh/device_store/storage/transport/internal。
- **`Code` 保留服务端/业务错误码语义，不重新分配**：旧 `sdkError`/`CodeError`/`UnknownCode` 仍由 `client` 映射，`core.Code(err)` 可取出原码。
- 支持 `errors.Is/As/Unwrap` 追因；`client.mapRuntimeError` 把旧错误转统一类型，`wrapIfNotCore` 避免重复包装。

## 9. EventBus

```go
func New() *Bus
func NewWithOptions(Options) *Bus
func (b *Bus) Subscribe(prefix string, h Handler) func()      // 返回取消函数
func (b *Bus) SubscribeAll(h Handler) func()
func (b *Bus) SubscribeContext(ctx context.Context, prefix string, h Handler) func()
func (b *Bus) Emit(evt Event)                                  // 兼容旧签名（丢弃策略下无错误返回）
func (b *Bus) EmitContext(ctx context.Context, evt Event) error
func (b *Bus) Close(); func (b *Bus) CloseContext(ctx) error
func (b *Bus) QueueCap() int; QueueLen() int; Stats() Stats; Dropped() uint64; Closed() bool
```

- 结构：**单 dispatcher + 每订阅者独立有界 channel + 独立 worker**；订阅表 `RWMutex`，取消订阅 O(1) 删除并 `stop` 停止 worker。
- 默认参数：`QueueSize=1024`（入口）、`SubscriberBuffer=256`（每人）、`Backpressure=DropNewest`、`EnqueueTimeout=100ms`、`CloseTimeout=2s`。
- 背压策略（`Options.Backpressure`）：`DropNewest`（丢新事件并计数）、`DropOldest`（挤掉最旧）、`Block`（带 `EnqueueTimeout` 阻塞，超时即丢弃并计数；`EmitContext` 返回 `ErrQueueFull`）。
- 隔离：fanout 非阻塞，单个订阅者慢/阻塞只影响自身队列；每个 handler 调用 `recover()`，panic 计入 `Stats.Panics`，可配 `PanicHandler`，事件循环不退出。
- 顺序：单订阅者 FIFO；同 prefix（同类别/同 Session 用 `Key` 或 `Type` 前缀区分）在同一订阅者内保序。
- 关闭：`Close` 先置 closed 拒绝新写入（`ErrBusClosed`），关闭入口 channel → dispatcher drain → 逐订阅者 drain（超时/ctx 取消可强制停止），最终关闭全部 worker；重复 `Close` 幂等。
- 投递失败策略：仅计丢弃指标（`DroppedQueue/DroppedSubscriber`），不向生产者回传（旧 `Emit` 无错误返回）；需要感知丢弃时用 `EmitContext` 或读 `Stats()`。

## 10. Storage

```go
type Storage interface {
    Open(ctx context.Context, opts Options) error
    Close(ctx context.Context) error
    Ping(ctx context.Context) error
    KV() KV
    Transaction(ctx context.Context, fn func(Tx) error) error
}
type KV interface { Reader; Writer }   // Get/List(prefix)/Set/Delete
type Tx interface { KV() KV; Commit() error; Rollback() error }
type Options struct{ DataDir, ClientID, UserID, DSN string }
```

- 命名空间：`ClientID` 隔离（SQLite 用 `aim_storage_kv(client_id, key, value)` 独立表 + 每 Client 独立实例）；不同 Client 不串数据。
- 事务：`Transaction` 支持提交/回滚/显式 Commit/Rollback；事务内 KV 只在事务视图可见。
- SQLite 实现（`storage/sqlite`，`//go:build !js`）：`database/sql` + `mattn/go-sqlite3`，`MaxOpenConns=1` + WAL + `busy_timeout`，保证并发安全与顺序写。
- 契约测试：`storage/storagetest.RunContract(t, factory)` + `RunIsolation`，Memory 与 SQLite 共用同一套断言。
- **不重写消息库**：`pkg/db` 表结构、Seq、增量同步、离线补发保持不变；本包只承载新增的通用 KV/事务能力。不做“一个大接口吃掉所有存储”。

## 11. HTTP Transport

```go
type HTTP interface {
    Do(ctx context.Context, req *http.Request) (*http.Response, error)
    DoJSON(ctx context.Context, req JSONRequest, out any) error
    DoRaw(ctx context.Context, req RawRequest) (*http.Response, error)
    Client() *http.Client
}
type Config struct{ BaseURL, Timeout, HTTPClient, TokenSource, Logger, UserAgent, MaxResponseBytes }
func New(cfg Config) *Client
func NewStdHTTPClient(StdOptions) *http.Client   // 统一连接池/TLS/响应头/总超时
```

- 统一行为：默认 10s JSON 超时；上传/下载用无总超时的 raw client（由请求 ctx 控制）；`DoJSON` 自动附 `token` + `operationID`，`Auth` 指针可关闭；`MaxResponseBytes` 限制响应体。
- **Token 泄漏防护**：`Upload/Download` 默认不附加 AIM token（用于预签名外部 URL），需要时显式开启。
- 错误：非 2xx → `transport.StatusError`；网络/超时/取消映射为 `core.Error`（`KindTransport/KindTimeout/KindCanceled`）。
- 既有路径复用：`pkg/network/http_client.go`（`newAPIClient`）、`internal/third/file/upload.go`、`rtc/client.go` 改为走 `NewStdHTTPClient`，**API 路径、请求字段、响应结构、认证头不变**，上传/下载行为保持。
- 已知限制：`transport.HTTP` 接口只暴露 `Do/DoJSON/DoRaw/Client`；`Upload/Download` 在具体 `*transport.Client` 上（文件上传路径仍直接用具体类型）。后续如需全平台替换，可扩接口（登记为后续项）。

## 12. Legacy API 适配关系

- 旧 `aim_sdk` 包级 140 个导出 API（136 业务 + 4 辅助）**签名零改动**，golden 见 `aim_sdk/testdata/p7b_public_api.golden.txt`（140 行）。
- `aim_sdk` 仍是**默认 Legacy 实例**（全局 `UserForSDK`）；新 `Client` 通过 `IMRuntime` 持有**自己的** `*aim_sdk.LoginMgr`，不读写 `UserForSDK`。
- 委托机制（`aim_sdk/delegate.go` + `legacyadapter`）：
  - `aim_sdk.Delegate` 是**可选桥接口**（`LoginStatus`/`LoginUserID`/`SendMessage`/`HistoryMessages`/`Conversations`），每个方法都返回 `ok`：`ok=false` 表示委托方此刻不拥有该状态，调用方必须继续走遗留实现。
  - 挂钩点是**实例级** `LoginMgr.SetDelegate/Delegate`，不是包级变量；`legacyadapter.Adapter.Attach()` 才会把 adapter 挂到 `aim_sdk.UserForSDK`，`Detach()` 恢复挂接前的委托。未 Attach 时遗留行为完全不变。
  - 该接口只新增类型与方法，**不新增包级导出函数**，因此 140 行签名 golden 与 128 项 Invoke 注册表 golden 均不受影响。
- 已委托（5）：`GetLoginStatus`、`GetLoginUserID`（读状态）、`SendMessage`、`GetAdvancedHistoryMessageList`（仅 `viewType==0`）、`GetAllConversationList`。托管条件严格等价：`offlinePushInfo` 非空/非 `{}`、`isOnlineOnly=true`、`viewType!=0` 一律返回 `ok=false` 交回遗留实现，避免静默改变离线推送/在线消息语义。
- 未委托原因（后续阶段）：监听器 8 个（绑定旧默认实例的回调注册表）、生命周期 6 个（`InitSDK/UnInitSDK/Login/Logout/SetAppBackgroundStatus/NetworkStatusChanged` 会改写旧全局身份）、逃生口 2 个（`Invoke`/`MethodKind` 与 128 项注册表耦合）、其余 100+ 读写 API（依赖旧全局身份与旧 DB 句柄）。逐项见 `docs/AIM_P7B_LEGACY_API_MAPPING.md`。
- `IM.Invoke(ctx, fn)` 逃生口保留：闭包内仍是 `aim_sdk` 包级调用（受旧全局实例约束）。`Client.Invoke`/`InvokeRunner` 是**实例级**调度器：注入 runner 时完全走宿主自有分发表，未注入时退化为 `aim_sdk.Invoke`（行为与文案不变），多 Client 互不共享 runner（`client.TestP7BRInvokeRunnerIsolation`）。
- 不允许：删除旧 API、改 `Invoke` 注册表（128 项）、破坏 `aim_sdk_callback` 接口、改 `sdk_struct` JSON tag、破坏旧示例调用方式。

## 13. 平台边界（P7-B-7）

- Core 新包不直接依赖浏览器/桌面专有 API：`syscall/js`、`wasm/exec`、`os/exec`、`C` 均被静态门禁拒绝（`core/boundary_test.go`、`platform/platform_test.go`）。
- 平台能力通过接口注入：媒体 → `rtc.MediaEngine` / `platform.Factory` / `platform.Transport`；存储 → `storage.Storage`；设备安全存储 → `core.DeviceStore`；HTTP → `transport.HTTP`。
- `platform/` 是 **P7-B 必要依赖**：`MediaEngine` 平台适配契约（`Register/NewEngine/Transport/NewRemoteEngine` + 事件回灌），无 build tag，只依赖 `rtc`，native 与 `GOOS=js` 均可构建，被 `client/client_test.go` 引用（缺它 `client` 提交点无法独立构建）。
- WASM 构建保持可用（`GOOS=js GOARCH=wasm CGO_ENABLED=0 go build ./...` 通过），`storage/sqlite` 以 `!js` 标签排除；C ABI v1 不变、本阶段不扩 v2、不做 iOS/Android/Flutter/RN 适配层。
- 已知遗留（不在本阶段修）：`pkg/db/db_js.go`、`internal/third/file/file_js.go`、`wasm/indexdb` 仍直接 import `wasm/exec`（它们在 `js,wasm` 构建标签内，属于平台实现层而非 Core），完整抽离登记为后续平台化工作。
