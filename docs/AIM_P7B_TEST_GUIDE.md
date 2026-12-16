# AIM P7-B 测试说明

本文件说明 P7-B 新增/改造能力的测试组织、运行方式与证据边界。真实执行结果与限制见 `reports/AIM_P7B_FINAL_ACCEPTANCE_REPORT.md`。

## 1. 环境要求

| 用途 | 环境 | 命令要点 |
|---|---|---|
| 纯 Go 单测（无 cgo 包） | 本机 Go 1.27.5 window/amd64，或任意 Linux 容器 | `go test ./core ./event ./transport ./storage` |
| SQLite / client / 全量 / `-race` | **64 位 Linux CGO 容器** | `CGO_ENABLED=1`；本机 `C:\MinGW` 为 32 位 mingw32，**不可用** |
| C ABI `c-shared` + C smoke | **glibc** 容器（`aim-go-cgo-glibc:1.27`） | musl 镜像实测首次调用 segfault，勿在该镜像判定 C ABI |
| WASM | 任意含 Go 的容器/本机 | `GOOS=js GOARCH=wasm CGO_ENABLED=0 go build ./...` |
| 真实 IM/RTC E2E | 需可达的 AIM Server + LiveKit + 两个测试账号 | 必须 `CGO_ENABLED=1`（见 1.1） |

已构建的本地镜像/卷（本机）：

```bash
# 64 位 CGO 单测与 -race（musl）
docker run --rm -v "<repo>:/src" -v aim-gomod:/go/pkg/mod -v aim-gocache:/root/.cache/go-build \
  -w /src -e GOFLAGS=-mod=readonly -e GOPROXY=https://goproxy.cn,direct -e CGO_ENABLED=1 \
  aim-go-cgo:1.27 sh -c "go test -timeout 240s ./..."

# C ABI（glibc）
docker run --rm -v "<repo>:/src" -v aim-gomod:/go/pkg/mod -v aim-gocache-glibc:/root/.cache/go-build \
  -w /src -e GOFLAGS=-mod=readonly -e CGO_ENABLED=1 aim-go-cgo-glibc:1.27 sh -c \
  "mkdir -p /tmp/b; CGO_ENABLED=1 go build -tags aim_sdk -buildmode=c-shared -o /tmp/b/libaim_sdk.so ./capi; \
   cp capi/aim_sdk.h /tmp/b; gcc -O2 -I/tmp/b examples/capi/smoke.c -L/tmp/b -laim_sdk -Wl,-rpath,/tmp/b -o /tmp/b/smoke; /tmp/b/smoke"
```

### 1.1 真实 IM/RTC E2E（`e2e/p7br`）

E2E 探针不接受硬编码 token，全部由环境变量提供；`platformID` 固定 5（与 Server 侧测试账号一致）。

```bash
# 1) 取测试账号 token（走 Server 管理接口，secret 从运行中的 API 容器环境读取，禁止落盘入仓）
ADMIN=$(curl -s -X POST http://127.0.0.1:10002/auth/get_admin_token \
  -H "operationID: p7b" -H 'Content-Type: application/json' \
  -d '{"secret":"<SHARE_SECRET>","platformID":5,"userID":"imAdmin"}' | jq -r .data.token)
USER_TOKEN=$(curl -s -X POST http://127.0.0.1:10002/auth/get_user_token \
  -H "token: $ADMIN" -H "operationID: p7b-u" -H 'Content-Type: application/json' \
  -d '{"platformID":5,"userID":"p7b_user_a"}' | jq -r .data.token)

# 2) 在 64 位 CGO glibc 容器内执行（宿主机服务用 host.docker.internal 访问）
docker run --rm -v "<repo>:/src" -v aim-gomod:/go/pkg/mod -v aim-gocache-glibc:/root/.cache/go-build \
  -w /src -e GOFLAGS=-mod=readonly -e CGO_ENABLED=1 -e GOPROXY=https://goproxy.cn,direct \
  -e AIM_API=http://host.docker.internal:10002 -e AIM_WS=ws://host.docker.internal:10001 \
  -e AIM_USER_A=p7b_user_a -e AIM_TOKEN_A=$TA -e AIM_USER_B=p7b_user_b -e AIM_TOKEN_B=$TB \
  aim-go-cgo-glibc:1.27 sh -c 'go run ./e2e/p7br'
```

判定规则：每个 step 打印 `STEP PASS/FAIL`，末行 `E2E RESULT fail=N`，`fail>0` 即退出码 1。
`SendTextMessage` 返回字面量 `"null"` 必须判为失败（旧 API 的异步返回习惯，不代表成功）。

## 2. 测试分布

| 包 | 测试文件 | 用例数 | 覆盖能力 |
|---|---|---|---|
| `core` | `core/core_test.go`、`core/boundary_test.go` | 12 | Error 包装/码保留、Logger 脱敏、Config 校验、Lifecycle 状态与幂等/回滚/取消/并发、TokenManager single-flight/失败/取消/generation、Device 持久化/隔离/失败/并发首建、平台边界静态门禁 |
| `event` | `event/bus_test.go`、`event/bus_p7b_test.go` | 15 | 多订阅者并发、并发退订、高频、队列满（DropNewest/Block 超时与取消）、慢订阅者隔离、panic 隔离、同 Session FIFO、Close drain+拒写、Context 订阅取消、多 Bus 隔离、goroutine 泄漏、前缀订阅 |
| `transport` | `transport/http_test.go` | 6 | 认证头与解码、外部请求不带 token、注入 http.Client、StatusError、ctx 取消/超时、上传流式无总超时且不泄 token、并发请求 |
| `storage` | `storage/memory_test.go` | 2 | Memory 契约、Client 隔离 |
| `storage/sqlite` | `storage/sqlite/sqlite_test.go` | 3 | SQLite 契约+隔离、重启持久化、既有表保留 |
| `client` | `client/client_test.go`、`client/p7b_test.go`、`client/p7br_invoke_test.go` | 12 | 配置校验、未初始化错误、RTC 引擎绑定、事件总线生命周期、双 Client 并行/隔离/Close 互不影响、生命周期幂等与错误、ctx 取消回滚、TokenProvider 并发、Device 持久化、IM 门面 per-client runtime、实例级 Invoke 与旧注册表兼容 |
| `legacyadapter` | `legacyadapter/adapter_test.go` | 3 | 身份委托（登录态/UserID）、未初始化时保持旧状态、Adapter 与旧实例同源 |
| `aim_sdk`（Legacy 兼容） | `aim_sdk/p7b_compat_test.go`、`aim_sdk/p7br_delegate_test.go`（+原有 `invoke_test.go`） | 11 | 140 导出 API 签名 golden、128 项 Invoke 注册表 golden + MethodKind、JSON/Callback 兼容、`sdk_struct` tag 冻结、Delegate 钩子 opt-in/实例级隔离/业务委托派发 |
| `rtc`（Token 接线） | `rtc/token_source_p7b_test.go`（+原有测试） | 2 + 23 | 统一 TokenSource 取 token、1501 触发一次刷新后重试、刷新失败上抛；媒体断连不结束业务态 |

契约测试入口（供未来 IndexedDB 等平台实现复用）：

```go
storage/storagetest.RunContract(t, func(t *testing.T) (storage.Storage, func()) { ... })
storage/storagetest.RunIsolation(t, newStore)  // 多 Client 隔离
```

## 3. 验收项 → 用例映射

| 验收项 | 主要用例 |
|---|---|
| 1 Client 独立性 | `client.TestClientIndependenceAndParallelLifecycle`、`client.TestClientIMFacadeUsesPerClientRuntime`、`event.TestMultipleBusIsolation` |
| 2 生命周期 | `core.TestLifecycle*`（4 个）、`client.TestClientLifecycleIdempotencyAndErrors`、`client.TestClientContextCancellationAndRollback`、`event.TestCloseDoesNotLeakGoroutines` |
| 3 TokenProvider | `core.TestTokenProviderSingleFlightAndErrors`、`core.TestTokenRefreshContextCancel`、`core.TestTokenGenerationDoesNotOverwriteManualUpdate`、`client.TestClientUnifiedTokenProvider`、`rtc.TestHTTPClientUsesSharedTokenSourceAndRefreshesOnInvalidToken`、`rtc.TestHTTPClientTokenSourceRefreshFailureSurfacesError` |
| 4 Device ID | `core.TestDevicePersistenceAndIsolation`、`core.TestDeviceConcurrentLoadOrCreate`、`client.TestClientDevicePersistence` |
| 5 EventBus | `event` 全部 15 个用例 |
| 6 Storage | `storage.TestMemoryContract/Isolation`、`storage/sqlite.TestSQLite*`、`pkg/db` 既有测试（消息库未被改动的回归证据） |
| 7 Legacy API | `aim_sdk.TestP7BPublicAPISignatures`、`TestP7BInvokeRegistryCompatibility`、`TestP7BLegacyJSONAndCallbackCompatibility`、`TestP7BDeclaredSDKStructJSONTags`、`examples/unified` 编译 |
| 8 构建/回归 | 见主报告第 12 节命令与真实输出 |

## 4. 测试注意事项

- 事件总线为**异步投递**：断言必须等待投递完成（channel/`WaitGroup`/轮询），不得依赖 `Emit` 返回即已执行。已有 `event/bus_test.go` 与 `client/client_test.go` 按此改写。
- **本机 `CGO_ENABLED=0` 跑 E2E / 登录类用例会假失败**：`go-sqlite3` 退化 stub，`NewDataBase` 报错 → `Login` 返回 `10006 Internal SDK error`（现象与真实登录失败相同）。凡涉及 Login 的验证必须在 64 位 CGO 容器内执行。
- 只对**被本次改动的单个文件**执行 `gofmt`；不要对整目录执行 `go fmt`，否则会改动与本次无关的既有文件。
- 修改 `aim_sdk` 公开签名/注册表属于**兼容性破坏**：只有经评审确认后才允许用 `go test ./aim_sdk -run TestP7B -args -p7b-update-golden` 重新生成 golden，且必须在评审中展示 diff。
- `client.Start` 失败后 storage 保持可用（不永久关闭），支持修复配置后重试；该语义由 `TestClientContextCancellationAndRollback` 守护。
- `storage/sqlite` 带 `//go:build !js`；WASM 构建不得引入该包。
