# SDK QR / Invite 安全审计

日期：2026-12-22
范围：`qr/`、`pkg/api/qr.go`、`pkg/network/http_client.go`、`client/im_qr.go`、`bindings/unified/`、各平台协议与模型文件

## 1. Token 安全

- Token 由 Server 使用 `crypto/rand` 生成 32 字节 Base64URL，不在 SDK 中生成或伪造。
- SDK 不将 Token 持久化到本地数据库或配置文件；`qr.Invite` 模型不包含明文 Token，只有 `CreateInviteResult.Token` 在创建/刷新响应中返回给上层用于展示二维码。
- SDK 不缓存 Token；需要时重新调用创建/刷新接口。
- 本地校验失败（`qr/uri.go`）只返回通用错误描述（如 `invalid invite token format`），不包含原始输入 Token。
- 日志中未打印 Token：`pkg/network/http_client.go` 仅记录 `method`、`url`、`bodyLen`；QR 的 POST 接口 Token 在 JSON body 中，不在 URL；`GET /qr/list` URL 只包含分页/筛选参数。
- 已检查新增代码没有 `fmt.Printf` / `log` 输出 token；测试中的 Token 为模拟值。

## 2. 用户隐私

- Resolve 结果只包含 Server 返回的公开资料字段（`UserID/Nickname/FaceURL` 或群公开资料），不请求成员列表、手机号、邮箱等私密字段。
- 不记录请求/响应正文，不写用户隐私信息。
- 未引入新的本地存储表或敏感凭证持久化。

## 3. 权限与业务边界

- 客户端不携带伪造的 `opUserID`；操作人身份由 API Gateway 鉴权后注入，SDK 仅发送登录态 `token` 和 `operationID` 头。
- SDK 不绕过 Server 权限校验：群邀请权限、撤销权限、好友/群关系判断全部在 Server 执行。
- `ResolveInvite` 只解析公开信息，不自动接受邀请，不消耗邀请次数。
- `AcceptFriendInvite` / `AcceptGroupInvite` 仅在调用方显式调用时执行；SDK 不自动重试写操作，避免重复提交好友申请或入群申请。
- 没有在 SDK 中新增邀请数据库表或修改 Server 数据库。

## 4. 异常与输入校验

- 邀请链接采用严格白名单：仅接受 43 位 Base64URL Token、`/invite/{token}` 相对路径或官方 HTTPS 域名；拒绝 `aim-qr://`、非 HTTPS、任意域名、端口、userinfo、额外路径和多段路径。
- 非法输入在发起网络请求前返回 `4001 invalid_argument`，避免向不可信地址发包。
- 空 `groupID`、非正数 `inviteID` 在本地拒绝。
- 网络错误、超时、取消、Server 错误和空响应均转为统一 `*core.Error`，保留 Server 原始错误码与消息。
- `ResolveInvite` 成功但缺少 user/group 资料的情况不会 panic：字段保持可选，`targetID` 为空。

## 5. 审计结论

未发现 Token 泄露、越权绕过、静默接受邀请或破坏现有 Token 刷新/会话机制的问题。后续真实联调时仍需在日志采集侧确认上层应用不会打印 `CreateInviteResult.Token`，并避免把包含 Token 的二维码 URL 写入埋点。