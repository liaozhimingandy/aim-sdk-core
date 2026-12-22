# AIM SDK Core QR / Invite 邀请模块

版本：`26.12.1-beta`（协议 `aim.v1`）

QR / Invite 模块为 Android、iOS、Web、React Native、Flutter 提供统一的二维码邀请能力。业务规则、Token 生成、有效期、使用次数和好友/入群流程全部由 `aim-server` 的 QR 服务负责；SDK 负责统一模型、本地输入校验、HTTP 调用、错误透传与跨平台协议分发。

## 目录结构

| 路径 | 说明 |
|---|---|
| `qr/model.go` | 平台无关的邀请模型、枚举与 `1901–1910` 错误码定义 |
| `qr/uri.go` | 邀请 Token / 邀请链接本地校验与归一化（`ParseInviteToken`） |
| `qr/uri_test.go` | 合法/非法 Token 与邀请链接解析测试 |
| `pkg/network/http_client.go` | 新增 `ApiGet` / `CallApiGet`，复用现有鉴权、日志和响应解析链路 |
| `pkg/api/qr.go` | Server `/qr/*` HTTP API 封装（7 个 POST + 1 个 GET） |
| `pkg/api/qr_test.go` | Server 路由、方法、字段、鉴权头和错误透传测试 |
| `client/im_qr.go` | `client.IM` 对外暴露的 8 个 Invite 方法及 PB → SDK 模型转换 |
| `client/im_qr_test.go` | 错误码映射、非法链接本地拦截、模型转换测试 |
| `bindings/unified/protocol.go` | 注册 8 个 `im.*Invite*` 方法与邀请错误码 |
| `bindings/unified/core.go` | C ABI 统一调用的参数解析、分发与 JSON 序列化 |
| `third_party/aim-protocol/qr/` | 从 Server 同步的 QR gRPC/Protobuf 协议定义 |

## 统一方法（`aim.v1`）

| 方法 | Server 接口 | 说明 |
|---|---|---|
| `im.createFriendInvite` | `POST /qr/friend/create` | 创建或复用当前用户个人好友邀请 |
| `im.refreshFriendInvite` | `POST /qr/friend/refresh` | 撤销旧个人邀请并生成新 Token |
| `im.createGroupInvite` | `POST /qr/group/create` | 创建/复用群邀请，需群主或管理员权限 |
| `im.resolveInvite` | `POST /qr/resolve` | 解析 Token 或邀请链接，返回目标公开资料 |
| `im.acceptFriendInvite` | `POST /qr/friend/accept` | 通过既有好友申请流程提交申请 |
| `im.acceptGroupInvite` | `POST /qr/group/accept` | 直接入群或进入管理员审核流程 |
| `im.revokeInvite` | `POST /qr/revoke` | 撤销本人创建的邀请 |
| `im.getInviteList` | `GET /qr/list` | 分页查询本人创建的邀请 |

Android 通过 `ImApi` 暴露同一组方法；iOS 通过 `AIMClient.qr` / `AIMClient.im.qr`（`QRNamespace`）暴露；Web、React Native、Flutter 侧已同步方法名和错误码常量，并可通过统一 `call(method, args)` 调用。

## 数据模型

- `Invite`：`id`、`inviteType`、`creatorUserID`、`targetID`、`expireAt`、`usageLimit`、`usageCount`、`approvalRequired`、`status`、`createdAt`、`updatedAt`。不保存明文 Token。
- `CreateInviteResult`：`token`、`uri`、`invite`、`reused`、`revokedOld`。`token` 只在创建/刷新时返回，客户端应缓存用于展示二维码，不要写入日志。
- `ResolveInviteResult`：`inviteType`、`inviteTypeName`、`inviteStatus`、`targetID`、`user`、`group`、`approvalRequired`、`expireAt`、`usageLimit`、`remainingUses`。`remainingUses = -1` 表示不限次数。
- `AcceptFriendInviteResult`：`status`、`targetUserID`、`needApproval`。
- `AcceptGroupInviteResult`：`status`、`groupID`、`needApproval`。
- `GetInviteListRequest`：`page`、`pageSize`、`inviteType`、`status`。
- `InviteListResult`：`total`、`list`。
- `RevokeInviteResult`：`revoked`。

枚举与 Server 对齐：`inviteType` 1=friend、2=group；`status` 1=active、2=revoked、3=expired、4=exhausted。

## 邀请链接解析策略

Server 生成并返回的正式格式为 `/invite/{token}`（配置 `AIM_QR_BASE_URL` 时为 `${AIM_QR_BASE_URL}/invite/{token}`）。SDK 不生成邀请链接，只校验并归一化用户输入，然后把 43 位 Base64URL Token 发送给 Server。

`qr.ParseInviteToken` 接受：

- 裸 43 位 Token（`[A-Za-z0-9_-]{43}`）；
- 相对路径 `/invite/{token}`；
- 官方 HTTPS 域名下的 `/invite/{token}`：`aim.alsoapp.com`、`www.alsoapp.com`、`im.alsoapp.com`、`alsoapp.com`；
- 上述链接可带一个尾斜杠，以及 query / fragment（解析时丢弃）。

拒绝：

- 旧协议 `aim-qr://...`；
- 非 HTTPS 链接、任意非白名单域名、带端口或 userinfo 的链接；
- 多段路径、空 Token、非 43 位 Base64URL Token。

如果 Server 的 `AIM_QR_BASE_URL` 最终切换到白名单之外的域名，需要同步更新 `qr/uri.go` 的域名白名单后再发布，不能静默接受任意域名。

## 错误码

| 码 | 名称 | 含义 | kind |
|---|---|---|---|
| 1901 | InviteNotFound | 邀请不存在 | `invite_not_found` |
| 1902 | InviteExpired | 邀请已过期 | `invite_expired` |
| 1903 | InviteRevoked | 邀请已撤销 | `invite_revoked` |
| 1904 | InviteExhausted | 使用次数已耗尽 | `invite_exhausted` |
| 1905 | InviteNoPermission | 无权限创建/撤销该邀请 | `invite_no_permission` |
| 1906 | InviteTargetNotFound | 好友或群目标不存在 | `invite_target_not_found` |
| 1907 | InviteFriendRequestExists | 已存在待处理好友申请 | `friend_request_exists` |
| 1908 | InviteGroupMemberExists | 已经是群成员 | `group_member_exists` |
| 1909 | InviteGroupFull | 群成员已满 | `group_full` |
| 1910 | InviteGroupMemberBanned | 用户被群封禁 | `group_member_banned` |

SDK 本地输入校验失败使用统一协议错误码 `4001`（`invalid_argument`）。Server 返回的其他业务码（例如 `1001 ArgsError`、`1304 AlreadyFriend`）按原始 code/message/detail 透传，不伪装成成功或统一内部错误。

## 安全约束

- 不记录 Token；HTTP 日志只记录请求方法、URL（不含 Token）、body 长度。
- 本地校验失败的错误消息不包含原始 Token。
- 不持久化明文 Token；重启后通过创建/刷新接口重新获取。
- 解析接口只返回公开资料，不自动接受邀请，不提前消耗邀请次数。
- SDK 不自行生成 Token、不绕过 Server 权限校验、不新增邀请相关数据库表。