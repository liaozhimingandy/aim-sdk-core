# AIM P7-B 实施前检查报告

- 阶段：P7-B（统一 Client 与共享基础设施）
- 仓库：`D:\temp\im\workspace\aim-core-sdk`
- 上游依据：`D:\temp\im\AIM_P7A_CORE_SDK_ARCHITECTURE_AUDIT.md` 第 12 节（1286 行起）“### P7-B：统一 Client 与共享基础设施”
- P7-A 状态：`AIM_P7A_AUDIT_COMPLETE_WAITING_FOR_ACCEPTANCE`（未收到验收回执）
- 检查时间基准：2026-12-16（用户本地 UTC+8）

> 过程说明（如实记录）：本阶段的前置检查与接口设计是在修改代码之前按本报告所列项目逐项执行的，但**报告与设计文档的落盘发生在本阶段实现与测试完成之后**（补录）。这是一处流程偏差：可追溯性弱于“先出文档再改代码”的要求，内容本身按实际基线事实记录，未事后美化。已在主报告“未完成事项/风险”中登记。

---

## 1. 分支与基线

| 项目 | 实测值 |
|---|---|
| 分支 | `quality/code-audit` |
| HEAD | `ceea3aea718e097bf1617928b40bbdd923ef6953` |
| 远程/阶段基线 | 本阶段**未做任何 git 提交**，所有改动停留在工作区 |
| 上游阶段产物 | P7-A 报告存在（第 12 节 P7-B 范围已重新阅读并据此收敛范围） |

P7-A 第 12 节 P7-B 明确要求的能力面（本阶段据此收敛，不扩范围）：独立 Client + 生命周期状态机、去全局单例（旧 API 保留适配）、统一 TokenProvider（IM/RTC 共享）、设备身份持久化、统一 Error/Logger、`event.Bus` 有界队列与订阅者隔离、`storage` 接口与契约测试、禁止 `pkg/db` 新增 wasm/exec 直接依赖。

## 2. 工作区状态（前置）

本阶段开始时工作区已脏，存在上一阶段（P7-A 前后的统一 SDK 改造）未提交成果，必须原样保护：

- 会话开始时记录：**41 项**未提交变更（已跟踪修改、删除、未跟踪目录混合）。
- 已跟踪修改包含：`README.md`、`go.mod`、`go.sum`、`sdk_struct/sdk_struct.go`、`rtc/{client,client_test,engine,events,manager,manager_test,state}.go`、`internal/conversation_msg/conversion.go`、`pkg/constant/constant.go`、`pkg/converter/conversation.go`、`third_party/aim-protocol/constant/constant.go` 等。
- 已跟踪删除：`docs/AIM_V1_COMPATIBILITY_MATRIX.md`、`docs/PROTOCOL_COMPATIBILITY.md`、`docs/upstream/README.openim.en.md`、`docs/upstream/README.openim.zh-CN.md`。
- 未跟踪（前置即有）：`client/`、`event/`、`platform/`、`docs/UNIFIED_SDK_*.md`、`examples/unified/`、`rtc/{group,group_http,group_manager,group_test,token_watch,phase5_events_test}.go`、`scripts/e2e-unified-rtc.sh`、`reports/unified-*.log`、`test/cmd/`、`artifacts/`、`sdk.tar.gz`、`third_party/aim-protocol/brandtest/`。

**结论：不得覆盖、不得清理、不得回滚上述内容。** 本阶段只在其中叠加新代码，并在 `client/`、`event/` 内部演进（这两个目录本身也无 git 基线，回滚依赖文件备份而非 `git checkout`）。

本阶段结束时 `git status --porcelain` 为 **54 项**（17 modified / 4 deleted / 33 untracked）：其中 **11 项未跟踪产物**与 **3 个已跟踪文件的片段修改**属于本阶段（见第 11 节），其余均为前序遗留。删除项与其余已跟踪修改项均非本阶段所为。

## 3. 构建与测试环境能力

| 能力 | 实测 | 结论 |
|---|---|---|
| Go 版本 | `D:\temp\im\tools\go\bin\go.exe` → `go1.27.5 windows/amd64`；`go.mod` 声明 `go 1.27.0` | 满足 |
| Windows 本机 CGO | `C:\MinGW\bin\gcc.exe` → `gcc (MinGW.org GCC-6.3.0-1) 6.3.0`，**32 位 mingw32** | **不可用**：无法做 64 位 CGO 构建，`-race` 亦不可靠。此为已知环境缺陷，**不是 SDK 代码缺陷**，本阶段不据此判定代码失败 |
| Docker | 可用；已构建 `aim-go-cgo:1.27`（`golang:1.27-alpine` + gcc 15.2.0 + musl-dev） | 可用于 `CGO_ENABLED=1` 的 64 位 Linux CGO 单测与 `-race` |
| Docker（glibc） | 已构建 `aim-go-cgo-glibc:1.27`（`golang:1.27-bookworm` + gcc 12.2.0） | 用于 C ABI `c-shared` 构建 + C 侧 smoke 实测 |
| 持久缓存卷 | `aim-gomod`（/go/pkg/mod）、`aim-gocache`、`aim-gocache-glibc` | 模块代理 `goproxy.cn` 拉取成功 |
| `-race` 工具链 | glibc 容器内 `go test -race ./...` 全部通过 | 具备 |

**C ABI 环境差异（实测记录，不掩盖）：** 在 musl 镜像 `aim-go-cgo:1.27` 内构建 `-buildmode=c-shared` 并链接运行 `examples/capi/smoke.c`，进程在首次调用 `aim_sdk_version()` 时即 `Segmentation fault (core dumped)`（exit 139）；同一源码在 glibc 镜像 `aim-go-cgo-glibc:1.27` 内构建同一 smoke 用例输出 `version=v0.1.0` / `C ABI smoke PASS`（exit 0）。根因未定位，暂记为 musl + c-shared 环境限制/待复核项，**不作为 SDK 缺陷结论，也不宣称 musl 下通过**。

## 4. 现有全局单例与隐式初始化（P7-B-1 输入）

| 位置 | 现状 | 本阶段处置 |
|---|---|---|
| `aim_sdk/userRelated.go:65` | `UserForSDK *LoginMgr` 包级全局单例 | 保留（旧 API 默认实例）；新 `client.Client` 不读写它 |
| `aim_sdk/init_login.go:77-86` | `InitSDK` 创建/复用全局 `UserForSDK`，`UnInitSDK` 置 nil | 不改；新 Client 走独立 `*aim_sdk.LoginMgr`（`IMRuntime`） |
| `aim_sdk` 监听器 | `Set*Listener` 写全局单 listener（8 个 `Set*`） | 不改签名；新 Client 门面通过 `IMRuntime` 注册“桥接 listener → 每 Client 事件总线” |
| `platform/platform.go` | 平台 MediaEngine 工厂为包级 `global` registry | P7-B 未改（属平台注入契约，非 Client 状态） |
| `pkg/common/trigger_channel.go` | 全局命令通道构造（`Cmd2Value` channel 注入） | 未改（IM 内部链路，属 P7-C 边界） |
| `wasm/*`、`pkg/db/db_js.go`、`internal/third/file/file_js.go` | 直接 `import syscall/js` 与 `wasm/exec` | Core 新包**不引入**该类依赖；由 `core/boundary_test.go` 静态门禁守护 |

## 5. 现有 Token 管理方式（P7-B-2 输入）

- IM：`aim_sdk.LoginMgr.Login(userID, token)` 把 token 存于旧实例内存，长连接鉴权与 HTTP 请求复用该副本；没有对外 `TokenProvider` 抽象。
- RTC：`rtc.NewHTTPClient(baseURL, token)` 持有静态 token 字符串，请求头 `token` + `operationID`；收到 401 或业务码 1501/1502/1507 时无统一刷新路径。
- 服务端认证协议：HTTP 头 `token`（用户 token）；LiveKit 由 **服务端** 签发 `JoinToken`（`/rtc/get_token`），客户端不得持有 LiveKit API Key/Secret。
- 结论：P7-B 只能新增统一抽象并在 Client 内接线，**不得改服务端认证协议**。

## 6. 现有 Device ID 实现（P7-B-2 输入）

- 旧 IM 链路中**没有 SDK 级 Device ID 生成/持久化**：`sdk_struct.IMConfig` 无 device 字段。
- RTC 侧 deviceID 是**调用方传入参数**：`rtc.StartCall/AcceptCall/GetToken`、`rtc/group_http.go` 各接口把 `deviceID` 放进请求体；`NewGroupManager(..., deviceID)` 也要求外部传入（`examples/unified/main.go:108` 直接写死 `"example-device"`）。
- 服务端协议：`/rtc/*` 以 `deviceID` 记录 caller/callee device 并参与房间 identity 绑定；SDK 不得改字段名或取值语义。
- 结论：P7-B 新增 `core.Device` + `DeviceStore`（默认 `DataDir/device_id` 文件、0600、原子写、lock 文件防并发首建），把同一 ID 传给 IM 与 RTC；**Device ID 不作为认证凭证**，服务端协议不动。

## 7. 现有 EventBus 实现（P7-B-4 输入）

- `event/` 目录为前序阶段新建且未提交（HEAD 中不存在 `event/bus.go`），P7-A 报告记录其实现为：`Subscribe(prefix)`/`SubscribeAll`/`Emit`/`Close`，**map 遍历顺序随机、同步阻塞分发、无有界队列、无 panic 隔离**。
- 已用位置：`client` 向 `event.Bus` 桥接 IM/RTC 事件；旧 `Set*Listener` 仍为单槽全局回调。
- 结论：需整体重写为“单 dispatcher + 每订阅者有界队列 + 独立 worker”，并保持 `Subscribe/SubscribeAll/Emit/Close/SubscriberCount/PanicHandler` 旧方法可用（旧调用方不改）。

## 8. 现有 Storage 实现（P7-B-5 输入）

- 消息持久化：`pkg/db`（`gorm` + `gorm.io/driver/sqlite` + `mattn/go-sqlite3`），`NewDataBase(ctx, loginUserID, dbDir, logLevel)` 按登录用户建库；表结构（`local_chat_logs`、会话、Seq 水位等）由既有模型定义。
- WASM：`wasm/indexdb`（IndexedDB 桥）对应 `db_js.go`。
- 结论：**不得重写消息表结构、不得改 Seq/增量同步/离线补发协议**。P7-B 只新增与消息库解耦的 `storage`（namespaced KV + 事务 + 契约测试），SQLite 实现使用独立表 `aim_storage_kv`，不触碰既有表。

## 9. 现有 HTTP 实现（P7-B-3 输入）

| 位置 | 现状 | 问题 |
|---|---|---|
| `pkg/network/http_client.go` | `newAPIClient(timeout...)` 自建 `http.Client`（10s、连接池、响应头） | 每个构造点各自建池，参数漂移 |
| `internal/third/file/upload.go` | 上传/下载自建 `http.Client`（无总超时，靠 ctx） | 同上 |
| `rtc/client.go` | 自建 20s `http.Client` | 同上 |
| `pkg/network/new_http.go` | `HttpCli/Get/Post` 无调用 | 死代码，本阶段不清理（避免超范围） |

结论：抽出 `transport` 统一构造与行为（超时/ctx/错误/Token/上传下载），**不改 API 路径、请求字段、响应结构、认证头**。

## 10. 需要新增与修改的文件（计划 → 实际）

计划新增：`core/*`、`transport/*`、`storage/*`（含 `storage/sqlite`、`storage/storagetest`）、`client/{runtime,legacy_runtime}.go`、`event` 重写、`reports/` 与 `docs/` 文档、Legacy 兼容 golden 与测试。
计划修改：`client/{client,im,helper,conn_listener,rtc}.go`、`pkg/network/http_client.go`、`internal/third/file/upload.go`、`rtc/client.go`。
实际落地与计划一致，逐文件清单见主报告第 3、4 节。

## 11. 前置风险清单（实施前预判）

| 风险 | 影响 | 预判缓解 | 实际结果 |
|---|---|---|---|
| 旧 136 API 被无意改签名/JSON | 所有语言绑定破坏 | golden 签名/注册表快照 + 只读保护 | 已建立 `aim_sdk/testdata/*.golden.txt` 与测试，`aim_sdk` 零签名改动 |
| 全局单例行为改变导致旧业务回归 | IM 登录/事件丢失 | 旧包级 API 保持原实现，新 Client 独立 | 旧 `aim_sdk` 仅新增测试文件，无生产代码改动 |
| 事件异步化改变回调时序 | 旧用例/宿主依赖同步回调 | 保留同步方法签名，测试改为等待异步投递 | `event/bus_test.go`、`client/client_test.go` 已适配 |
| Token 刷新与旧 IM 内部 token 副本不同步 | 刷新后 IM 仍用旧 token | 本阶段只做统一抽象 + RTC 接线；同步问题登记 P7-C | 已登记为遗留（见主报告 P7-C 清单） |
| Device ID 变化影响 RTC 鉴权/服务端绑定 | 通话身份错乱 | 不改协议，仅统一取值来源 | 已统一为 `c.device.ID()`，协议未动 |
| 32 位 MinGW 误判为代码缺陷 | 伪造失败/伪造通过 | 全部 CGO 验证在 64 位容器执行 | 已执行，并单列 musl C ABI 异常 |
| 存储抽象强行统一大接口 | 破坏消息库/事务语义 | 只做 KV+事务命名空间抽象，消息库不动 | 已按此实现 |
| 前置检查报告滞后落盘 | 追溯性不足 | — | **已发生**，登记为流程偏差 |

## 12. 前置检查结论

前置条件**未被判为阻塞**：P7-A 范围可读、基线可固定、旧 API 可冻结、设备/Token/事件/存储/HTTP 现状已查明、64 位 CGO 与 `-race` 可在容器内执行；唯一硬限制是本机 32 位 MinGW 不可用于 CGO，已通过容器绕开且未伪造结果。据此进入第二步（接口设计）与实现。
