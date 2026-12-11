# 测试说明（aim-core-sdk）

## 1. 基础检查

```powershell
$env:GOFLAGS='-mod=mod'; $env:GOPROXY='off'; $env:GOSUMDB='off'
go build ./...
go vet ./...
go test ./... -count=1
```

## 2. 测试分层

| 层 | 内容 | 是否依赖服务端 |
| --- | --- | --- |
| 单元测试 | `pkg/`、`internal/` 下 `*_test.go`（工具函数、转换、存储） | 否 |
| 集成测试 | `integration_test/`、`test/`（登录、消息、好友、群、第三方） | 是，需要运行中的服务端 |
| 联合测试 | 与 `aim-server` 一起构建并运行完整闭环 | 是 |

## 3. 集成测试前置

- 服务端地址、WS 地址、管理员账号、`secret` 配置在 `test/config.go`。
- 服务端需已初始化（用户、好友、群数据），否则用例会因前置数据缺失失败。
- 测试会写入隔离环境的 MongoDB/Redis/MinIO，禁止指向生产。

## 4. 证据

每项结果需记录：命令、Commit SHA、环境（OS/Go/CGO）、输出摘要。PASS/FAIL/BLOCKED/NOT_TESTED 必须有实际输出支撑。

## 5. 已知限制

- 平台绑定（Android/iOS/WASM 运行）不在自动化测试范围，见 `PLATFORM_SUPPORT.md`。
- 部分集成用例依赖固定测试账号与群，环境重建后需重新准备数据。
