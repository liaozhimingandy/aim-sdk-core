# AIM SDK Core 贡献指南

AIM SDK Core 是 AIM 项目的闭源客户端核心库，由 AIM 团队独立维护。

## 仓库定位

- 本仓库**不跟踪、不同步、不合并**任何上游项目；OpenIM SDK Core 仅作为初始代码来源记录在 `NOTICE` 与 `docs/UPSTREAM_PROVENANCE.md`。
- 不接受上游补丁；所有改动以 AIM 自身需求和 AIM 协议（`aim.v1`）为准。
- 代码、模块路径、构建脚本、CI 统一使用 AIM 命名：模块路径 `aim/aim-sdk-core`。

## 开发环境

| 项 | 要求 |
|----|------|
| Go | 1.27.x（`go.mod` 声明 `go 1.27.0`） |
| Node | 22.x（Web SDK 与 E2E 脚本） |
| CGO | 默认关闭（`CGO_ENABLED=0`），`-race` 需在 CI 的 linux runner 上执行 |

## 提交前检查

```bash
go build ./...
go vet ./...
go test ./bindings/... ./client/... ./rtc/... ./event/... ./platform/...

# 一致性门禁（GO 需指向本机 go 可执行文件）
GO=/path/to/go node tools/consistency/check.mjs
```

Web SDK：

```bash
cd packages/web
npx tsc -p tsconfig.json
node --test test/*.test.mjs
```

## 代码约定

- 公开面：`aim_sdk/`、`aim_sdk_callback/`、`client/`；内部实现：`internal/`，不对外暴露。
- 协议方法、错误码、事件类型只在 `bindings/unified/protocol.go` 定义，其他平台由 `tools/genprotocol` 生成，禁止手写副本。
- 修改协议必须同时更新 `spec/aim-protocol.json` 并跑一致性门禁。
- 不提交构建产物、日志、本地数据库、真实 Secret。
- 版权头、`LICENSE`、`NOTICE` 不得删除或改写；来源说明保留在 `NOTICE`。

## 分支与提交

- 主开发分支 `quality/code-audit`。
- 提交信息使用 `type(scope): summary`，例如 `fix(rtc): reconcile connected call`。
- 不重写已发布历史，不强推。
