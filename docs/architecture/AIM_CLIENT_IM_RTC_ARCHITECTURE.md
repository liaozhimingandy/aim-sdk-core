# AIM Client：IM + RTC 统一架构

本文描述 AIM Core SDK（`aim/aim-sdk-core`）在 P7-C 收敛后的真实结构。
内容以本仓库当前代码为准（`client/`、`rtc/`、`capi/`、`storage/`、`event/`），不是设计目标稿。

## 1. 总体结构

```
                        Client (client.Client)
                              |
        +---------------------+---------------------+
        |                     |                     |
   Shared Core          Event System          rtcState（运行时容器）
        |                     |                     |
  Lifecycle / Auth      event.Bus（IM+RTC）     rtc.Manager（1:1）
  TokenProvider         Legacy 监听器桥接       rtc.GroupManager（群）
  Device / Storage                              engineRouter（媒体槽位多路复用）
  Logger / Transport                            groupBusinessBridge（业务通知分流）
        |                     |                     |
        +----------+----------+----------+----------+
                   |                     |
              IM Module             RTC Module
             （IMRuntime）        （rtc/ + LiveKit）
```

一个 `Client` 就是一套初始化、登录、身份、事件和生命周期；IM 与 RTC 是它的两个业务模块。
多个 `Client` 可以在同一进程内独立创建、独立登录、并发运行，彼此不共享全局状态。

## 2. Client 创建与初始化

```go
cfg := client.Config{
    SystemType: "pc",
    PlatformID: 5,
    APIURL:     "http://127.0.0.1:10002",
    WSURL:      "ws://127.0.0.1:10001",
    DataDir:    "/var/lib/aim",
    OperationID: "app-1",
    // DeviceID 留空时从 DeviceStore/DataDir 加载或生成，同一安装实例重启后保持一致。
}
c, err := client.NewClient(cfg)
```

`NewClient` 只构造对象，不触碰全局 SDK 状态。真正的初始化发生在 `Login`：

1. `core.Lifecycle` 进入 started 状态，派生根 `runtimeCtx`；
2. `core.Device` 解析/生成 DeviceID 并持久化到 Storage；
3. `storage.Storage` 打开（默认按 DataDir 落盘，可注入自定义实现）；
4. `core.TokenManager` 就绪（可注入），负责 Token 缓存、刷新与失效通知；
5. `IMRuntime` 构建（默认是每 Client 独立的 `aim_sdk.LoginMgr`，不读取旧 `aim_sdk.UserForSDK` 全局单例）；
6. `startRTC(ctx, userID)` 构建 RTC 运行时。

初始化只允许一次；重复 `Login` 返回 `ErrAlreadyInitialized`，未登录调用 RTC/IM 返回 `ErrNotLoggedIn`。

## 3. 共享基础设施

IM 与 RTC 共用以下设施，禁止各自再造一套：

| 设施 | 位置 | 说明 |
| --- | --- | --- |
| 生命周期 | `core.Lifecycle` + `Client.runtimeCtx` | 所有 Worker 从 Client Context 派生，Close 时统一取消 |
| 身份上下文 | `Client.userID` / `rtc.Manager` / `rtc.GroupManager` | 登录后同一 userID；RTC 不再单独登录 |
| 登录状态 | `Client.LoginStatus()` | IM 与 RTC 读同一个登录态 |
| TokenProvider | `core.TokenManager`（`Config.TokenProvider`） | 用户级 Token 刷新集中一处，RTC 的 LiveKit Token 由服务端按通话签发 |
| Token 刷新 | `rtc.Manager.watchTokenExpiry` / `rtc.GroupManager.watchTokenExpiry` | 只 watch 服务端下发的 JoinToken 过期，不重建 TokenProvider |
| 设备身份 | `core.Device`（`Config.DeviceID` / `Config.DeviceStore`） | IM 与 RTC 同一 DeviceID，RTC 设备校验以此为准 |
| 日志 | `core.Logger` | 同一 logger，模块用前缀区分 |
| 事件 | `event.Bus` | IM 事件、RTC 事件、群通话事件同一条总线，靠 `Category`/`Key` 区分 |
| 错误 | `rtc.Err*` + `client.Err*` | 保留原始错误，支持 `errors.Is` |
| 配置 | `client.Config` | RTC 不另配 LiveKit 地址，Room 由服务端下发 |
| Context | `Client.runtimeCtx` | 所有调用以调用方 ctx 为主，长任务以 Client ctx 为父 |

## 4. 模块边界

IM 模块（`client/im.go` + `IMRuntime`）负责：

- 消息发送（`SendMessage`，异步提交 + 回调确认，30s 上界）；
- 消息接收、会话、历史、离线消息、Seq 同步；
- IM WebSocket 连接与重连（`transport` + `LoginMgr`）；
- Legacy 监听器（`OnAdvancedMsgListener` / `OnConversationListener`）桥接。

RTC 模块（`rtc/`）负责：

- 1:1 语音/视频通话状态机（`rtc.Manager`）；
- 群语音/群视频通话（`rtc.GroupManager`）；
- 邀请、接听、拒绝、取消、挂断、成员管理；
- LiveKit JoinToken 获取、Room 连接、媒体发布/订阅/重连/释放（经 `rtc.MediaEngine` 抽象）；
- 通话事件（`rtc.Emitter` / `rtc.GroupEmitter`）。

**禁止**：把 IM WebSocket 与 LiveKit WebRTC 合并成一个连接管理器；把音频采集、视频渲染搬进 Go Core。

## 5. 调用关系

```
UI/平台层
   |  SendMessage / RTC().StartCall / RTC().JoinGroupCall
   v
client.Client  ── IM() ──> IMRuntime ──> aim_sdk.LoginMgr ──> IM WebSocket ──> AIM Server
       |                                                            |
       └── RTC() ──> rtc.Manager / rtc.GroupManager ──> Signaling (HTTP) ──> AIM Server
                          |
                          └── MediaEngine（平台适配）──> LiveKit Room
```

关键点：RTC 的所有服务端交互（通话记录、JoinToken、成员状态）走 AIM Server HTTP；
LiveKit 只承接媒体。SDK 从不持有 LiveKit API Key/Secret，也不自行拼 Room 名。

## 6. 事件流转

三层结构：

1. 模块事件：`rtc.Manager.Events()`（`rtc.Emitter`，1:1）与 `rtc.GroupManager.Events()`（`rtc.GroupEmitter`，群）。
2. Client 桥接：`client.bridgeRTCEvents` / `client.bridgeGroupEvents` 把这些事件转成 `event.Bus` 上的统一事件：
   - 1:1 事件 `Type` 为 `rtc.` 前缀（如 `call.started`），`Key=CallID`，`Category=RTC`；
   - 群事件 `Type` 为 `rtc.group.` 前缀（如 `rtc.group.participant_joined`），`Key=CallID`，`Category=RTC`。
3. Legacy 兼容：`connListener` / `messageBridge` 把 Bus 事件派发回旧回调；RTC 侧另有 `rtc.GroupEmitter.OnAny` 兼容订阅。

规则：

- 事件携带 Client（订阅方闭包已绑定）、CallID、SessionID（Identity/Room）；
- 单个监听器 panic 不影响其他监听器（分发器 recover 后继续）；
- `Close` 之后不再派发新事件，已入队事件被丢弃（Bus 关闭后写入返回 false）；
- 1:1 与群事件 Key 都是 CallID，且群管理器只消费 `rtc.group_call` 业务通知，避免串台。

## 7. RTC 运行时装配

`client/rtc.go` 的 `rtcState` 持有：

```go
type rtcState struct {
    manager  *rtc.Manager
    group    *rtc.GroupManager
    engine   rtc.MediaEngine   // 平台引擎或 engineRouter
    router   *engineRouter     // 多管理器共享同一引擎时的分发器
    business *groupBusinessBridge
    unsubscribe     func()
    unsubscribeGroup func()
    stopIncoming    context.CancelFunc
}
```

装配要点：

- 平台只提供一个 `MediaEngine`（`Config.RTC.Engine`），1:1 与群共用；
- `engineRouter` 是 `rtc.MediaEngine` 的包装：`SetEventHandler` 累积处理器，再把平台槽位固定指向 `dispatch`；`dispatch` 复制切片后逐个调用，任何一个处理器 panic 不影响其他；
- 引擎为 nil 时 `newEngineRouter` 返回真正的 nil 接口值（不是 typed-nil），保证"无引擎"路径不会被误判为可用；
- 群通话业务通知（`rtc.group_call`）先给 `GroupManager.HandleBusinessNotification`，返回 false 才转给宿主 `OnCustomBusinessListener`（由 `groupBusinessBridge` 实现），保证不吞用户消息。

## 8. 1:1 与群通话的互斥

同一 Client 同一时刻只允许一路通话：

- `RTC().StartCall` 在存在活跃群通话时返回 `rtc.ErrCallBusy`；
- `RTC().StartGroupAudioCall` / `StartGroupVideoCall` / `JoinGroupCall` 在存在活跃 1:1 通话时返回 `rtc.ErrCallBusy`；
- 媒体控制方法（麦克风/摄像头/扬声器/切摄像头/画质/设备列表/媒体状态）统一按"当前活跃的是群还是 1:1"路由，不会同时打到两个管理器。

不同 Client 之间没有这个互斥，各自独立（服务端按 callID/room 隔离）。

## 9. 多设备

- 同一 userID 可以有多个设备（不同 DeviceID），每个设备独立 Client、独立登录、独立媒体会话；
- RTC JoinToken 是设备绑定的：服务端只给"该通话为该用户绑定的设备"签发 Token，其它设备拿到 `rtc.ErrDeviceUnauthorized`；
- 群通话人数按 userID 去重，同账号多设备不重复占名额（服务端约束，见 `docs/rtc/AIM_GROUP_CALL.md`）；
- Room 内 Participant Identity 由服务端确定（含 DeviceID），同 Room 内唯一，不会互相覆盖。

## 10. Logout 与 Close

`Logout`（保留对象，可再次 Login）：

1. 停 RTC 运行时：`stopRTC`（先摘业务监听器 → 退订事件 → `GroupManager.Reset()` 释放群媒体 → `Manager.Reset()`）；
2. 取消来电轮询与 Token watcher；
3. 停 IM 连接，清本地会话运行时；
4. 保留 Storage 与 DeviceID（下次登录沿用同一设备身份）。

`Close`（终态）：

1. `Lifecycle` 进入 closed，禁止新任务进入；
2. `runtimeStop()` 取消 Client Context，等待 Worker 退出；
3. 释放媒体 Session、关闭事件订阅、关闭 Storage；
4. 之后任何操作返回 `ErrNotInitialized` 或 `ErrNotLoggedIn`。

`Close A` / `Logout A` 不影响 `B`：两个 Client 的 Context、Storage、TokenProvider、Session、Bus 订阅全部独立。

## 11. 跨平台适配

Go Core 只负责业务与状态，媒体操作由平台实现 `rtc.MediaEngine`：

| 平台 | LiveKit SDK | 接入方式 |
| --- | --- | --- |
| Web | `livekit-client` | WASM 构建 + JS 侧实现 Engine，通过绑定层回调 |
| iOS | LiveKit Swift SDK | 平台桥接实现 Engine |
| Android | LiveKit Android SDK | 平台桥接实现 Engine |
| Flutter | `livekit_client` | FFI/插件实现 Engine |
| React Native | `@livekit/react-native` | JSI/插件实现 Engine |

`capi/` 暴露 C ABI，`bindings/` 提供 Python 等 smoke；WASM 构建见 `docs/BUILD.md`。
Go Core 不直接调用浏览器 JS 媒体 API，也不操作 Swift/Kotlin 媒体对象。

## 12. 服务端依赖与端口

| 依赖 | 默认端口 | 说明 |
| --- | --- | --- |
| AIM API（HTTP） | 10002 | 登录、通话、群通话、JoinToken、消息 |
| AIM WebSocket | 10001 | IM 收发、BusinessNotification（含 `rtc.group_call`） |
| LiveKit 信令 | 7880 | 平台侧连接，WS/WSS |
| LiveKit RTC | 7881 (TCP) / 7882 (UDP) | 媒体传输 |
| PostgreSQL | 6432（示例） | 通话记录、群通话幂等 |
| Redis | 16379（示例） | 在线状态、来电、名额原子控制 |

`Config.APIURL` / `Config.WSURL` 只配 AIM；LiveKit 地址由服务端在 JoinToken 中下发，SDK 不接受客户端自定义 Room。

## 13. 常见故障排查

| 现象 | 常见原因 | 处理 |
| --- | --- | --- |
| `ErrNotLoggedIn` | 未 Login 或已 Logout | 先 `Login`，检查 `LoginStatus()` |
| `rtc.ErrCallBusy` | 服务端仍有未结束通话，或本地 1:1/群同时活跃 | 查 `ActiveCall()` / `ActiveGroupCall()`，等振铃超时或先 `EndCall` |
| `rtc.ErrDeviceUnauthorized` | 换设备拿 Token | 用发起通话的设备；服务端绑定不可绕过 |
| `rtc.ErrGroupCallFull` | 群通话已 9 人（含发起者） | 服务端上限，SDK 不做本地放行 |
| `rtc.ErrEngineNotReady` | 未注入 `MediaEngine` | 平台层先 `RTC().Bind(engine)` 或 `Config.RTC.Engine` |
| 媒体 `failed` 但业务仍在 `connecting` | LiveKit 连接/发布失败 | 看 `call.failed` / `media.failed`，业务状态不伪造成 connected |
| IM 断开后通话结束 | 误把 IM 断线当 RTC 结束 | 正确行为是 RTC 继续（见 §14），检查是否自行 `EndCall` |
| 事件收不到 | 订阅在 `Close` 之后，或 Bus 已关闭 | 在 `Login` 之后订阅，`Close` 前退订 |

## 14. IM 与 RTC 连接独立性

- IM WebSocket 断开：RTC 业务状态与媒体连接不受影响；`rtc.Manager` 不被 `Reset`。
- LiveKit 断开：只把 `MediaState` 置为 `reconnecting`/`disconnected`，业务状态保持 `connected`（除非服务端把通话结束）。
- IM 恢复：`watchIncoming` 里的 `Reconcile` 会用 `GetCallState` 对齐服务端真实状态，不会因重连重建媒体连接。
- 群通话同理：`GroupManager` 以服务端 `rtc_group_calls.state` 为权威，本机媒体断线不改业务状态。

## 15. 测试与构建

```bash
# 纯 Go（无 CGO）
CGO_ENABLED=0 go build ./...
CGO_ENABLED=0 go vet ./...

# glibc 容器（含 sqlite，全量单测与 race）
docker run --rm -v "$PWD:/src" -w /src -e CGO_ENABLED=1 aim-go-cgo-glibc:1.27 \
  sh -c 'go build ./... && go vet ./... && go test -count=1 ./... && go test -race -count=1 ./...'

# WASM
CGO_ENABLED=0 GOOS=js GOARCH=wasm go build ./...

# C ABI
go build -tags aim_sdk -trimpath -ldflags="-s -w" -buildmode=c-shared -o /tmp/b/libaim_sdk.so ./capi
```

E2E 探针：`e2e/p7br`（统一 Client 1:1，22 步）、`e2e/p7c`（群通话 14 步）、`test/cmd/rtcprobe`（通话记录）、
`test/cmd/groupcallprobe`（真实 LiveKit 多人媒体）。详见 `reports/AIM_P7C_FINAL_ACCEPTANCE_REPORT.md`。
