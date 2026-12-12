# SDK 仓库独立化报告（AIM 质量治理第二轮）

- 仓库：`D:\temp\im\workspace\aim-core-sdk`
- 分支：`quality/code-audit`
- 本轮提交：`27354c6c`（独立化）、`2438b401`（日志脱敏）
- 时间：2026-12-12

## 1. 目标与结论

目标是消除 SDK 对 `github.com/openimsdk/*` 上游模块的依赖，使其与 Server 仓库彼此不依赖、各自可独立构建。

**结论：已完成。** `go.mod`、`go.sum` 与全部源码中不再存在 `github.com/openimsdk` 依赖；模块路径改为 `github.com/aim-im/aim-core-sdk/v3`；协议与工具模块本地化为 `github.com/aim-im/aim-protocol`、`github.com/aim-im/aim-tools`，放在 SDK 自己的 `third_party/` 下。构建、vet、单元测试、`msgtest` 集成测试与端到端回归均通过。

## 2. 改造前状态

```
module github.com/openimsdk/openim-sdk-core/v3
require github.com/openimsdk/protocol v0.0.73-alpha.12
require github.com/openimsdk/tools    v0.0.50-alpha.80
```

Server 已使用 `github.com/aim-im/aim-server/v3` 与本地 `third_party/aim-protocol`、`aim-tools`，但 SDK 仍直接引用上游 tag。

## 3. 方案选择

有两条路：

1. 复制 SDK 当前锁定的上游版本（`protocol@v0.0.73-alpha.12`、`tools@v0.0.50-alpha.80`）到 SDK 自己的 `third_party`；
2. 直接复用 Server 仓库的本地副本。

**采用方案 1。** 理由是 Server 副本与 SDK 锁定版本并不等价：对比两仓库 `third_party/aim-protocol` 的 48 个 Go 文件，哈希差异达 90 项（含模块路径差异与内容版本差异），直接替换存在 API 漂移风险。方案 1 保证 SDK 行为与改造前逐字节一致，两仓库各自持有副本、互不引用。

## 4. 实施步骤与数据

| 步骤 | 内容 | 规模 |
| --- | --- | --- |
| 1 | 复制 protocol / tools 到 `third_party/aim-protocol`、`third_party/aim-tools` | 约 2.58 MB |
| 2 | 重写副本内模块路径与 import | 133 处文件 |
| 3 | SDK 全仓库重写模块路径与 import | 214 个源码/文档文件 |
| 4 | `go.mod` 增加本地 `replace`，移除上游 require 与 go.sum 条目 | 11 行变更 |
| 5 | 修正生成代码内嵌描述符 | 14 个 `.pb.go` |

首次构建通过，但运行测试时 `wrapperspb` 初始化 panic：`slice bounds out of range [-1:]`。原因是生成代码的 `rawDesc` 字节串中内嵌了 `go_package` 路径，直接替换使长度前缀与实际字节数不一致，protobuf 解析描述符时越界。

修正方式：只恢复 `.pb.go` 中 `rawDesc` 行内的 `go_package` 原始字节（`github.com/openimsdk/protocol`），保留文件头 import 为 `github.com/aim-im/aim-protocol`。恢复后描述符长度自洽，测试全部通过。`.proto` 源文件的 `go_package` 已改为 aim 路径，后续重新生成时描述符会与当前内嵌值不同（仅元数据差异，不影响运行）。

## 5. 验证结果

| 检查 | 命令 | 结果 |
| --- | --- | --- |
| 构建 | `go build ./...` | PASS |
| 静态检查 | `go vet ./...` | PASS |
| 单元测试 | `go test ./...` | PASS |
| SDK 集成测试 | `go test -tags integration ./msgtest/ -count=1` | PASS |
| 依赖残留 | `go.mod`/`go.sum` 检索 `openimsdk` | 0 处 |
| Server 依赖 SDK | Server `go.mod` 检索 `aim-core-sdk`/`openim-sdk-core` | 0 处 |
| wasm 构建 | `GOOS=js GOARCH=wasm go build ./...` | NOT_VERIFIED（离线缓存缺少 `coder/websocket` 模块包，`GOPROXY=off` 无法补取） |

端到端回归（Server 侧重建 msggateway/msgtransfer 后执行）：`ws`、`send`、`offline`、`multi`、`unread`、`media`、`reconnect`、`seqlist`、`idem` 全部 PASS；`dup` 存储条数为 OBSERVED。

## 6. 两仓库独立性矩阵

| 方向 | 是否依赖 | 证据 |
| --- | --- | --- |
| SDK → Server | 否 | SDK `go.mod` 无 `aim-server`；无相对路径 replace 指向 Server |
| Server → SDK | 否 | Server `go.mod` 无 `aim-core-sdk`；Server 只用自身 `third_party` |
| SDK → OpenIM 上游 | 否 | 无 `github.com/openimsdk/*` require；仅 `tools/changelog` 中保留上游仓库名字符串用于发布链接 |
| Server → OpenIM 上游 | 否（上轮已完成） | Server 已本地化 protocol/tools |

## 7. 遗留风险与后续建议

1. **协议副本双份维护**：两仓库各持一份 protocol/tools，版本不同源。建议后续建立独立发布的 `aim-protocol`/`aim-tools` 仓库或私有 module proxy，用版本号对齐，避免长期分叉。
2. **同一二进制不要同时链接两份 protocol**：两份副本的 proto 文件名相同（如 `sdkws/sdkws.proto`），若同一进程同时 import SDK 与 Server 的协议包，protobuf 全局注册表会报重复注册。客户端进程只引 SDK 副本即可。
3. **外部使用方 import 路径变更**：模块由 `github.com/openimsdk/openim-sdk-core/v3` 改为 `github.com/aim-im/aim-core-sdk/v3`，所有下游 import 必须同步替换；本轮未修改版本标签，未推远程。
4. **`go mod tidy` 未能完整执行**：离线模式下缺少仅测试用的 `testify`/`goleak`/`websocket` 模块包，tidy 中止；已手工移除 `go.sum` 中指向不存在 aim 版本的 4 条校验和，构建与测试不受影响。
5. **`third_party` 夹带上游元数据**：副本包含上游 `.github` 工作流、mage 脚本等非运行必需文件（约 2.58 MB）。不影响构建，若需精简可后续裁剪。
6. **描述符元数据不一致**：`.pb.go` 内嵌 `go_package` 仍为上游路径，属运行无关的元数据；重新生成会变为 aim 路径。

## 8. 日志脱敏（同轮附带修复）

`msgtest/module/manager.go` 的 `ApiRequest`/`ApiResponse` Debug 日志此前直接打印请求/响应体，管理员 `secret` 与 JWT `token` 会进入日志。新增 `redactJSON`：

- 对 `secret`、`token`、`password` 及 `data` 下的同名字段替换为 `***`；
- 非 JSON 内容返回固定 `<redacted>`，不回退原文；
- 新增 `TestRedactJSON` 验证不泄露，测试 PASS。

提交：`2438b401`。
