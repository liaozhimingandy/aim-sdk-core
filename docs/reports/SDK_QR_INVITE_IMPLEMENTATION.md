# SDK QR / Invite 实现说明

版本：`26.12.1-beta`（协议 `aim.v1`）
日期：2026-12-22

## 1. 实现架构

```text
Android ImApi / iOS QRNamespace / Web / RN / Flutter
        │ 统一方法名 + camelCase 参数
        ▼
bindings/unified/protocol.go + core.go（C ABI aim_unified_call 分发）
        ▼
client.IM（client/im_qr.go，登录态上下文 + 错误映射 + PB→平台中立模型）
        ├── qr/uri.go（本地 Token/链接校验）
        ├── qr/model.go（平台中立模型、枚举、错误定义）
        ▼
pkg/api/qr.go（Server /qr/* 接口，POST 使用 ApiPost、GET 使用新增 ApiGet）
        ▼
pkg/network/http_client.go（复用现有 HTTP Client、鉴权头、响应解包、日志）
        ▼
API Gateway -> aim-server /qr/*
```

实现原则：

- 只复用现有 HTTP Client、鉴权、Token 刷新、请求日志和错误回调体系，没有新建第二套 HTTP 请求体系。
- Android/iOS 不直接访问 Server API，SDK 不硬编码用户 Token。
- 不在 SDK 内实现 Token 生成、有效期计算、次数扣减或好友/入群业务；这些仍由 Server 负责。
- 不自动接受邀请，不在解析时消耗邀请次数。
- 未修改 Server 业务逻辑、未新增数据库表、未大范围重构 SDK。

## 2. 8 个接口实现情况

| 接口 | Go Core (`client.IM`) | 统一协议 | Android (`ImApi`) | iOS (`QRNamespace`) | 状态 |
|---|---|---|---|---|---|
| `CreateFriendInvite` | `CreateFriendInvite(ctx)` | `im.createFriendInvite` | `createFriendInvite()` | `createFriendInvite()` | 已实现 |
| `RefreshFriendInvite` | `RefreshFriendInvite(ctx)` | `im.refreshFriendInvite` | `refreshFriendInvite()` | `refreshFriendInvite()` | 已实现 |
| `CreateGroupInvite` | `CreateGroupInvite(ctx, req)` | `im.createGroupInvite` | `createGroupInvite(groupID, ...)` | `createGroupInvite(groupID:...)` | 已实现 |
| `ResolveInvite` | `ResolveInvite(ctx, tokenOrURI)` | `im.resolveInvite` | `resolveInvite(tokenOrUri)` | `resolveInvite(tokenOrURI:)` | 已实现 |
| `AcceptFriendInvite` | `AcceptFriendInvite(ctx, tokenOrURI, reqMsg, ex)` | `im.acceptFriendInvite` | `acceptFriendInvite(tokenOrUri, ...)` | `acceptFriendInvite(tokenOrURI:...)` | 已实现 |
| `AcceptGroupInvite` | `AcceptGroupInvite(ctx, tokenOrURI, reqMsg, ex)` | `im.acceptGroupInvite` | `acceptGroupInvite(tokenOrUri, ...)` | `acceptGroupInvite(tokenOrURI:...)` | 已实现 |
| `RevokeInvite` | `RevokeInvite(ctx, inviteID)` | `im.revokeInvite` | `revokeInvite(inviteID)` | `revokeInvite(inviteID:)` | 已实现 |
| `GetInviteList` | `GetInviteList(ctx, req)` | `im.getInviteList` | `getInviteList(page, ...)` | `getInviteList(page:...)` | 已实现 |

## 3. 数据模型与错误模型

- `qr.Invite`、`qr.CreateInviteResult`、`qr.CreateGroupInviteRequest`、`qr.UserProfile`、`qr.GroupProfile`、`qr.ResolveInviteResult`、`qr.AcceptFriendInviteResult`、`qr.AcceptGroupInviteResult`、`qr.GetInviteListRequest`、`qr.InviteListResult`、`qr.RevokeInviteResult` 位于 `qr/model.go`。
- 跨平台 JSON 使用 camelCase；Server HTTP 层字段保持 snake_case。
- 错误码常量 `1901–1910` 定义在 `qr/model.go`、`bindings/unified/protocol.go`、`tools/genprotocol/main.go` 以及 Web/RN/iOS/Android/Flutter 协议文件中。
- `mapQRError` 保留 Server 原始 `code`、`message`、`detail`，并生成稳定的 `kind`；未知 Server 错误码保持原样，不转为成功。
- 本地参数错误（空 groupID、非法 inviteID、非法链接/Token）返回统一 `4001 invalid_argument`。

## 4. 跨平台导出

- **Go**：`client.IM` 公开 8 个方法；`go test ./qr ./pkg/network ./pkg/api ./client ./bindings/unified ./platform` 通过。
- **统一协议**：`MethodNames()` 增加 8 个方法（总数为 76），`spec/aim-protocol.json` 已用 `go run ./tools/genprotocol` 重新生成，五平台一致性检查通过。
- **Android**：`ImApi` 增加 8 个 suspend 方法；`AIMProtocol` 增加 10 个错误常量；`AIMModels.kt` 增加 9 个邀请模型；Kotlin 编译通过并已打入新 AAR。
- **iOS**：`AIMProtocol` 增加 8 个方法和 10 个错误码；`AIMModels.swift` 增加对应 Codable 模型；`AIMClient.swift` 增加 `AIMClient.qr`、`IMNamespace.qr` 与 `QRNamespace`；`AIMProtocolTests.swift` 方法数更新为 76。
- **Web / React Native**：协议常量和错误码已更新，仍通过统一 `call(method, args)` 使用。
- **Flutter**：协议常量和错误码已更新，协议测试方法数更新为 76。

## 5. 未完成与限制

- iOS 本地 Windows 无法执行 `xcodebuild`，已由推送后的 macOS CI 完成 XCFramework 构建、iOS Simulator 编译校验和 Swift 单测；详见构建报告。
- 真实 API Gateway 联调受当前环境 DNS 与测试账号限制，未完成；详见测试报告。
- 未在 Android/iOS UI 中新增任何二维码页面或修改既有 UI（按任务范围禁止）。