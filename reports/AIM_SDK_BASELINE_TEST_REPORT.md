# AIM Core SDK 基线测试报告（AIM_SDK_BASELINE_TEST_REPORT）

- 执行时间：2026-12-11（UTC+8）
- 仓库路径：`D:\temp\im\workspace\aim-core-sdk`
- Git：分支 `main`，Commit `5f8f206ff16de81d064d3cc96a47cebd6e427ebc`，tag `v0.1.0`，无 remote
- Go：`go1.24.6 windows/amd64`（`D:\temp\im\tools\go\bin\go.exe`）
- 环境变量：`GOFLAGS=-mod=mod GOPROXY=off GOSUMDB=off GOMODCACHE=D:\temp\im\tools\gomodcache GOCACHE=D:\temp\im\tools\gocache`
- 关键依赖：`google.golang.org/grpc`、`go.mongodb.org/mongo-driver`、`mattn/go-sqlite3`（CGO）、`github.com/aim-im/aim-protocol`、`github.com/aim-im/aim-tools`
- 日志：`D:\temp\im\workspace\aim-work\sdk-test.log`、`sdk-vet.log`

## 1. 构建

| 命令 | 结果 | 证据 |
|---|---|---|
| `CGO_ENABLED=1 go build ./...` | **FAIL（环境限制）** | 本机唯一 gcc 为 `C:\MinGW\bin\gcc.exe` 6.3（32 位），报 `cc1.exe: sorry, unimplemented: 64-bit mode not compiled in` |
| `CGO_ENABLED=0 go build ./...` | **PASS** | 无输出，退出码 0 |
| `GOARCH=386 CGO_ENABLED=1 go build ./pkg/db/...` | **PASS** | 32 位 CGO 可驱动 sqlite；用于后续联合测试驱动 `sdkdrive.exe` |

结论：SDK 代码本身可编译；64 位 CGO 缺失是本机工具链限制，不是代码缺陷。

## 2. 静态检查

`go vet ./...` → **FAIL**（均为基线自带问题，本轮未修改代码）：

| 位置 | 问题 |
|---|---|
| `internal/interaction/msg_sync.go:627` | 复制包含锁的 protobuf 值（`copylocks`） |
| `msgtest/module/msg_sender.go:63` | 未导出字段带 json tag（`structtag`） |

## 3. 单元测试

`go test ./...` 结果：**9 个包 PASS，5 个包 FAIL**。

PASS 包（含 `internal/conversation_msg`、`internal/interaction`、`pkg/ccontext`、`pkg/network`、`pkg/version`、`integration_test` 下两个 utils 包等）。

FAIL 包与原因：

| 包 | 失败项 | 原因 | 归类 |
|---|---|---|---|
| `internal/third` | `TestLogMatch` | 日志匹配 0/2，断言与当前日志格式不符 | 基线缺陷 |
| `internal/third/file` | `TestUpload` | 硬编码路径 `C:\Users\openIM\Desktop\protoc.zip` 不存在 | 环境依赖 |
| `msgtest` | `Test_SimulateMultiOnline` | 连接 127.0.0.1:10002 失败（该时刻服务未启动） | 环境依赖 |
| `pkg/db` | `TestCleanDuplicateInvalidMessages` | `CGO_ENABLED=0` 下 sqlite 为 stub | 构建模式限制 |
| `test`（包级） | init | 需要真实服务端连接 | 环境依赖 |

## 4. 平台能力

| 平台 | 实际执行 | 状态 |
|---|---|---|
| Windows/amd64 | `CGO_ENABLED=0 go build ./...` PASS；`GOARCH=386 CGO_ENABLED=1` 局部构建 PASS | 部分 PASS |
| Linux | 未在本机执行交叉构建 | NOT_TESTED |
| macOS | 未在本机执行交叉构建 | NOT_TESTED |
| Android | 仓库含 gomobile 目标与 Makefile，本机无 Android NDK | BLOCKED（缺工具链） |
| iOS | 仓库含 gomobile 目标，本机无 Xcode | BLOCKED（缺工具链） |
| WebAssembly | 仓库含 `wasm/`，本轮未执行 `GOOS=js GOARCH=wasm` 构建 | NOT_TESTED |

未实际执行的平台一律不标 PASS。

## 5. 结论

- SDK 在 AIM 新仓库中可独立编译（`CGO_ENABLED=0`）并跑通大部分单元测试。
- 5 个失败包均定位为基线缺陷或环境依赖，未发现迁移引入的新问题。
- `go vet` 两处告警为继承缺陷，本轮未授权改代码，如实记录。
- 真实调用链验证见 `AIM_INTEGRATION_BASELINE_TEST_REPORT.md`（SDK 以 32 位 CGO 驱动方式参与联合测试）。
