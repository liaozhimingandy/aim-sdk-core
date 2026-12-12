# 协议兼容性（aim-core-sdk）

## 1. 原则

- 本基线**未修改** SDK 与 Server 之间的协议：WS 请求标识、HTTP 路由、消息结构、错误码均与 `aim-server@v0.1.0` 基线一致。
- SDK 的对外 API（`aim_sdk`）与回调接口不变，不影响既有客户端集成。
- 协议兼容性以 `AIM_V1_COMPATIBILITY_MATRIX.md` 记录的“SDK Commit + Server Commit”组合为准。

## 2. 依赖的协议面

| 协议面 | 位置 | 兼容约束 |
| --- | --- | --- |
| WS 请求/响应 | `pkg/network`、`internal/login` | `reqIdentifier`、`operationID` 必须与服务端一致 |
| HTTP API | `pkg/network` + `internal/*` | 请求头必须带 `operationID`；路径与字段与服务端 `openim-api` 对应 |
| 消息结构 | `sdk_struct`、`internal/conversation_msg` | `clientMsgID`/`serverMsgID`/`seq` 语义不变 |
| 对象存储 | `pkg/s3`、`internal/third` | 依赖服务端 `third-rpc` 返回的凭证/预签名地址 |
| 错误码 | `pkg/common`、`aim_sdk_callback` | 与服务端 errCode 保持映射 |

## 3. 兼容性风险

1. **Seq 语义**：服务端允许 Seq 空洞、并保证不复用已持久化 Seq；SDK 端按序补齐逻辑需容忍空洞（已具备，联合测试覆盖）。
2. **ClientMsgID 幂等**：服务端对相同 `clientMsgID` 返回原 `serverMsgID`/`Seq`；SDK 需能接受“重复请求返回同一结果”，不得视为异常。
3. **版本字符串**：SDK 内嵌版本为 AIM 产品版本 `v0.1.0`（`version/version`），与根目录 `AIM_VERSION` 保持一致；Go 模块发布 tag 仍需遵守 `/v3` 路径，使用 `v3.x.y`。
4. **品牌名称**：对外包名已改为 `aim_sdk` / `aim_sdk_callback`，绑定产物名已改为 `aim_sdk.aar`、`AIMCore.xcframework`；旧工程引用需要同步改名。

## 4. 变更流程

任何协议变更必须：

1. 在 `aim-server` 与 `aim-core-sdk` 同步评估影响；
2. 更新兼容矩阵中的协议版本；
3. 提供旧客户端迁移说明；
4. 通过联合测试后再标记为可用。
