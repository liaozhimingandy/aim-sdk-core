# AIM P7-B WASM 平台依赖边界审计（P7-B-R1.3）

| 项目 | 值 |
|---|---|
| 审计对象 | 新 Core 包（`core`/`event`/`transport`/`storage`/`client`）与旧平台实现（`pkg/db/db_js.go`、`internal/third/file/file_js.go`、`wasm/exec`、`wasm/indexdb`） |
| 审计方式 | `GOOS=js GOARCH=wasm go list -deps` 与实际构建 + 源码 import/build tag 校验（只读） |
| 结论 | **新 Core 包不依赖 `wasm/exec`、`wasm/indexdb`、`syscall/js`（SDK 侧）；WASM 依赖只存在于旧平台文件；非 WASM 构建无污染；`wasm/indexdb` 无反向依赖 Core** |

## 1. 证据：依赖闭包（`go list -deps` 过滤 `wasm/(exec|indexdb)|syscall/js`）

| 目标包 | `GOOS=js GOARCH=wasm` 命中数 | 命中内容 | 判定 |
|---|---|---|---|
| `./core` | 1 | 仅 `syscall/js` | 标准库内部依赖（`crypto/rand` 在 js/wasm 下走 `syscall/js`），非 SDK 平台代码 |
| `./event` | 1 | 仅 `syscall/js` | 同上 |
| `./transport` | 1 | 仅 `syscall/js` | 同上 |
| `./storage` | 1 | 仅 `syscall/js` | 同上 |
| `./storage/sqlite` | 0 | — | 平台隔离正确 |
| `./client` | 4 | `syscall/js`、`wasm/exec`、`wasm/indexdb/temp_struct`、`wasm/indexdb` | 经默认 `IMRuntime`（旧 `aim_sdk.LoginMgr`）间接引入 |
| `./aim_sdk` | 4 | 同上 | 旧包本身依赖 `pkg/db` |
| `./pkg/db` | 4 | 同上 | `db_js.go` 直接 import `wasm/exec` + `wasm/indexdb` |
| `./internal/third/file` | 2 | `syscall/js`、`wasm/exec` | `file_js.go` 直接 import `wasm/exec` |

`core` 自身 import 清单（实测）：`context / crypto/rand / encoding/hex / errors / fmt / os / path/filepath / strings / sync / time` —— 无任何 SDK 内部包，`syscall/js` 来自标准库。

反向检查：`wasm/indexdb` **未** import `core`/`client`/`aim_sdk`/`storage`/`transport`/`event`；`wasm/exec` 只 import `pkg/utils`。因此不存在"平台代码反向依赖 Core"。

## 2. 证据：构建可用性

- `GOOS=js GOARCH=wasm go build ./core ./event ./transport ./storage/... ./client` → **退出码 0**（wasm 编译链路当前可用）。
- `GOOS=linux go list -deps ./core ./event ./transport ./storage/... ./client` → 命中 `wasm/(exec|indexdb)|syscall/js` 为空（非 WASM 构建无平台污染）。

## 3. Build tag 隔离现状

| 文件 | Build tag | 作用 | 是否被 Core 引用 |
|---|---|---|---|
| `pkg/db/db_js.go` | `js && wasm` | WASM 版 DB（IndexedDB + wasm 执行器） | 否（只被旧 `aim_sdk`/`client` 的 legacy runtime 间接引用） |
| `internal/third/file/file_js.go` | `js && wasm` | WASM 版文件读写（依赖 `wasm/exec`） | 否 |
| `wasm/indexdb/*.go` | `js && wasm`（17 个文件） | IndexedDB 存储实现 | 否（且不反向依赖 Core） |
| `wasm/exec/*.go` | `js && wasm` | 浏览器侧执行桥 | 否 |

静态门禁已存在：`core/boundary_test.go` 的 `TestP7BPlatformBoundary`，对 `core`/`event`/`transport`/`storage`/`storage/sqlite`/`client` 禁止出现 `syscall/js`、`C`、`os/exec`。

## 4. 问题清单（按"文件位置 / 依赖方向 / 问题 / 预期接口 / 推荐阶段"）

| # | 文件位置 | 当前依赖方向 | 具体问题 | 预期接口 | 推荐处理阶段 |
|---|---|---|---|---|---|
| 1 | `pkg/db/db_js.go` | `pkg/db → wasm/exec + wasm/indexdb` | WASM 存储实现挂在旧 DB 包上；新 `storage.Storage` 抽象没有 WASM 实现，导致 WASM 端必须走旧链路 | `storage/wasm` 包实现 `storage.Storage`（`storage/storage.go` 已定义接口与 `storagetest` 契约） | P7-D（平台化阶段） |
| 2 | `internal/third/file/file_js.go` | `internal/third/file → wasm/exec` | 文件上传/下载的平台执行被硬编码在旧 file 包 | 抽出 `FileTransport`（或 `platform.FileIO`）接口，WASM 实现独立包 | P7-D |
| 3 | `wasm/exec` | 被 2 处旧文件引用；自身依赖 `pkg/utils` | 定位模糊：既像 SDK 内部实现又像对外桥接 | 明确为 `platform/wasm` 内部包，禁止 Core 引用（门禁已覆盖 Core） | P7-D |
| 4 | `client`（wasm 构建） | `client → IMRuntime(legacy) → aim_sdk → pkg/db → wasm/*` | WASM 构建下 Client 必然携带旧运行时；若要纯 WASM 轻量客户端，需要 wasm 专属 `IMRuntime` 或构建标签裁剪 | `IMRuntime` 已有接口边界，可新增 `client/runtime_wasm.go` 实现 | P7-D |
| 5 | `core/boundary_test.go` | —（门禁） | 门禁只覆盖 Core 新包，不覆盖"新包通过旧包间接引入 WASM 依赖" | 增加 `go list -deps` 级门禁脚本（本次审计命令可直接复用） | 可立即做（建议 P7-B-R 后续小项） |

明确不在本阶段范围（按指令）：不重写 IndexedDB、不重写文件上传下载、不做 iOS/Android/Flutter/RN 适配层，也不要求完成全部 WASM 平台重构。

## 5. 判定

- 属于 P7-B 的 Core 平台边界问题：**未发现**（Core 侧边界是干净的）。
- 属于"遗留平台实现尚未抽象"的问题：5 项，已登记到上表，推荐 P7-D 处理。
- 因此 WASM 边界**没有阻塞 P7-B 验收**；但它无法支撑"WASM 端完全脱离旧链路"的表述，报告中不得宣称。
