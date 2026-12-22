# SDK QR / Invite Server API 审计

审计日期：2026-12-22
Server 仓库：`D:\temp\im\workspace\aim-server`
Server 源码依据：`internal/api/qr.go`、`internal/rpc/qr/`、`pkg/common/servererrs/code.go`、`pkg/common/servererrs/qr.go`、`internal/rpc/qr/README.md`

## 1. 调用链与鉴权

```text
SDK (HTTP Client)
  -> API Gateway (https://api-im.alsoapp.com)
  -> aim-api /qr/* (internal/api/qr.go)
  -> gRPC metadata: operationID / opUserID / platform
  -> aim-rpc-qr (:10340)
```

- 客户端统一访问 API Gateway 地址，不直接访问 RPC 或内部微服务地址。
- POST 请求使用 `token` 与 `operationID` 请求头；GET `/qr/list` 使用 `token` 请求头，`operationID` 缺省由网关生成。
- 操作人身份由网关鉴权后写入 `OpUserID`，通过 gRPC metadata 传给 QR 服务，不接受客户端在请求体中伪造用户 ID。
- 响应统一包装：`{ "errCode": 0, "errMsg": "", "errDlt": "", "data": {} }`；SDK 现有 `pkg/network` 响应解包链路可直接复用。

## 2. Server 实际 HTTP 接口与 SDK 映射

| SDK 统一方法 | Server HTTP 方法/路径 | 请求字段（Server 实际） | 响应 data 字段（Server 实际） | SDK 封装 |
|---|---|---|---|---|
| `im.createFriendInvite` | `POST /qr/friend/create` | 空 JSON `{}` | `token`、`uri`、`invite`、`reused`、`revoked_old` | `pkg/api.CreateFriendInvite`，`client.IM.CreateFriendInvite` |
| `im.refreshFriendInvite` | `POST /qr/friend/refresh` | 空 JSON `{}` | 同上 | `pkg/api.RefreshFriendInvite`，`client.IM.RefreshFriendInvite` |
| `im.createGroupInvite` | `POST /qr/group/create` | `group_id`、`expire_at`、`expire_seconds`、`usage_limit`、`approval_required` | 同上 | `pkg/api.CreateGroupInvite`，`client.IM.CreateGroupInvite` |
| `im.resolveInvite` | `POST /qr/resolve` | `token` 或 `uri` | `invite_type`、`user`、`group`、`approval_required`、`expire_at`、`usage_limit`、`remaining_uses` | `pkg/api.ResolveInvite`，`client.IM.ResolveInvite` |
| `im.acceptFriendInvite` | `POST /qr/friend/accept` | `token` 或 `uri`、`req_msg`、`ex` | `status`、`target_user_id`、`need_approval` | `pkg/api.AcceptFriendInvite`，`client.IM.AcceptFriendInvite` |
| `im.acceptGroupInvite` | `POST /qr/group/accept` | `token` 或 `uri`、`req_msg`、`ex` | `status`、`group_id`、`need_approval` | `pkg/api.AcceptGroupInvite`，`client.IM.AcceptGroupInvite` |
| `im.revokeInvite` | `POST /qr/revoke` | `id`（兼容 `invite_id`） | `revoked` | `pkg/api.RevokeInvite`，`client.IM.RevokeInvite` |
| `im.getInviteList` | `GET /qr/list` | query：`page`、`page_size`、`invite_type`、`status` | `total`、`list` | `pkg/api.GetInviteList`，`client.IM.GetInviteList` |

说明：SDK 使用从 Server 同步的 Protobuf Go 结构 `third_party/aim-protocol/qr`，其 JSON 标签保持 Server 的 snake_case 字段；SDK 统一协议输出再转换为跨平台 camelCase 模型。

## 3. Server 数据结构审计

### 3.1 `InviteCode`

字段：`id`、`invite_type`、`creator_user_id`、`target_id`、`expire_at`、`usage_limit`、`usage_count`、`approval_required`、`status`、`created_at`、`updated_at`。

- `invite_type`：`1` 好友邀请（`target_id = creator_user_id`），`2` 群邀请（`target_id = group_id`）。
- `status`：`1 active`、`2 revoked`、`3 expired`、`4 exhausted`。
- `expire_at = 0` 表示永不过期；`usage_limit = 0` 表示不限次数。
- 数据库只保存 `SHA256(token)`，列表接口不返回 `code_hash`，也不返回明文 Token。

### 3.2 `CreateInviteResult`

`token`（仅创建/刷新返回明文）、`uri`、`invite`、`reused`、`revoked_old`。

- 个人邀请已有有效凭证时复用（`reused=true`）；刷新会撤销旧凭证并返回新 Token。
- 群邀请默认不需要审核，`approval_required=true` 可强制进入群审核流程。

### 3.3 `ResolveInviteResult`

Server 返回 `invite_type`、`user` 或 `group` 公开资料、`approval_required`、`expire_at`、`usage_limit`、`remaining_uses`（`-1` 表示不限次数）。

SDK 的增加字段：

- `inviteType` / `inviteTypeName`：由 `invite_type` 映射；
- `targetID`：解析成功时取 `user.user_id` 或 `group.group_id`；
- `inviteStatus`：SDK 固定为 `1 active`，因为 Server 对失效邀请直接返回 1901–1904 错误，不会返回失效资料。

### 3.4 接受结果

- 好友：`status = "applied"`，`target_user_id`，`need_approval`（通过既有 `ApplyToAddFriend` 流程，不直接建立好友关系）。
- 群组：`status = "joined"`（直接入群）或 `"pending_approval"`（进入审核），`group_id`，`need_approval`。

### 3.5 邀请列表

`GET /qr/list` 返回 `{total, list}`；`page` 默认 1，`page_size` 默认 20、最大 100；`invite_type` 可选 `1/2`，`status` 可选 `1/2/3/4`。

## 4. Server 错误码审计（`pkg/common/servererrs`）

| Server 错误码 | 名称 | 场景 | SDK 映射 |
|---|---|---|---|
| `1901` | `InviteNotFound` | Token 不存在 | `1901 invite_not_found` |
| `1902` | `InviteExpired` | 邀请已过期 | `1902 invite_expired` |
| `1903` | `InviteRevoked` | 邀请已撤销 | `1903 invite_revoked` |
| `1904` | `InviteExhausted` | 使用次数耗尽 | `1904 invite_exhausted` |
| `1905` | `InviteNoPermission` | 非创建者撤销、非群主/管理员创建群邀请 | `1905 invite_no_permission` |
| `1906` | `InviteTargetNotFound` | 好友/群目标不存在 | `1906 invite_target_not_found` |
| `1907` | `FriendRequestExists` | 已存在待处理好友申请 | `1907 friend_request_exists` |
| `1908` | `GroupMemberExists` | 已经是群成员 | `1908 group_member_exists` |
| `1909` | `GroupFull` | 群成员已满 | `1909 group_full` |
| `1910` | `GroupMemberBanned` | 用户被群封禁 | `1910 group_member_banned` |

其他 Server 复用错误码：`1001` 参数错误/非法 Token（SDK 本地错误为 `4001`）、`1301` 不能添加自己、`1302` 被拉黑、`1304` 已是好友、`1201/1204` 群不存在/已解散、`1101` 用户不存在、`1502` Token 无效。SDK 保留原始 code/message/detail 透传，不强行转换。

## 5. 协议差异记录

1. **邀请链接域名**：Server 当前未配置 `AIM_QR_BASE_URL` 时返回相对路径 `/invite/{token}`；Server 文档/测试示例使用 `https://www.alsoapp.com/invite/{token}`，任务文档同时提到 `https://aim.alsoapp.com/invite/{token}/` 与历史 `im.alsoapp.com`。SDK 以 Server 实际输出 `/invite/{token}` 为规范，并允许官方域名 `aim.alsoapp.com`、`www.alsoapp.com`、`im.alsoapp.com`、`alsoapp.com` 的 HTTPS 链接，兼容一个尾斜杠。若 Server 后续配置其他域名，需要同步更新 SDK 域名白名单。
2. **旧协议 `aim-qr://`**：SDK 明确拒绝，不静默接受。
3. **Resolve 状态字段**：Server 的成功响应没有显式 `invite_status` / `target_id`，SDK 用成功响应推导为 `active` 与目标资料 ID；失效场景走错误码而非成功数据。
4. **未修改 Server**：本次任务未修改 `aim-server` 任何 QR 业务代码、接口协议或数据库表。

## 6. 结论

- Server 已具备完整的 8 个 QR/Invite HTTP 接口与 `1901–1910` 错误码，SDK 已按真实 Server 实现完成映射。
- 真实联调受当前环境 DNS/账号限制，详见 `SDK_QR_INVITE_TEST_REPORT.md`。