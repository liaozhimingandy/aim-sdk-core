# SDK QR / Invite URI 协议说明

日期：2026-12-22
代码依据：`qr/uri.go`、`qr/uri_test.go`、Server `internal/rpc/qr/README.md`

## 1. 最终采用的格式

**正式邀请链接格式由 Server 决定，SDK 不自行构造 URL。**

- Server 默认返回相对路径：`/invite/{token}`。
- 当 Server 配置 `AIM_QR_BASE_URL` 时返回：`${AIM_QR_BASE_URL}/invite/{token}`。
- `{token}` 是 Server 使用 `crypto/rand` 生成 32 字节后 Base64URL（无填充）编码的 43 字符字符串，字符集为 `[A-Za-z0-9_-]`。

域名与 API 地址是两个独立概念：

- API 请求：`https://api-im.alsoapp.com`（由 SDK 配置的 `apiUrl` 决定）。
- 邀请链接：以 Server 返回的 `uri` 或其配置的公开 HTTPS 域名为准，不能把 API 域名当成邀请链接域名。

## 2. SDK 本地解析规则

`qr.ParseInviteToken(raw string)` 把输入统一归一化为 43 位明文 Token，再交给 Server `/qr/resolve`、`/qr/friend/accept`、`/qr/group/accept`。

### 2.1 接受

1. 裸 Token：43 位 `[A-Za-z0-9_-]`。
2. 相对路径：`/invite/{token}`。
3. 绝对 HTTPS 链接：`https://<official-host>/invite/{token}`，官方域名白名单：
   - `aim.alsoapp.com`（任务文档列出的邀请域名）
   - `www.alsoapp.com`
   - `im.alsoapp.com`
   - `alsoapp.com`
4. 绝对链接允许一个可选的尾斜杠（如 `/invite/{token}/`）。
5. 绝对链接允许 query 和 fragment，解析时忽略；Token 只能出现在路径中。

### 2.2 拒绝

- 旧协议：`aim-qr://...`（明确返回错误，不静默兼容）。
- 非 `https` 的绝对链接（包括 `http://`、`//host/...`）。
- 非白名单域名，即使路径形似 `/invite/{token}`。
- 带端口、带 userinfo 的链接。
- 额外路径段、路径穿越、空 Token、非法 Token 长度或字符。
- 空白字符串。

所有本地校验错误返回统一 `4001 invalid_argument`，错误消息不回显原始 Token。

## 3. 版本与兼容策略

- SDK 当前不解析或承诺 `aim-qr://v1/...` 旧协议；发现旧链接时直接拒绝并提示使用 Server `/invite/{token}` 链接。
- 公开链接域名白名单故意保持狭窄，避免把不可信域名的链接当作合法邀请链接。
- 如果 Server 的 `AIM_QR_BASE_URL` 正式启用白名单之外的域名，发布前必须同步更新 `qr/uri.go` 并在测试中覆盖，不能放宽为任意域名。
- Server 目前生产配置未发现 `AIM_QR_BASE_URL` 环境变量，实际返回相对路径 `/invite/{token}`；客户端展示二维码时应以创建/刷新接口返回的 `token` 或 `uri` 原样使用，不要自行拼接 API 地址。

## 4. 测试覆盖

`qr/uri_test.go` 已覆盖：合法裸 Token、相对路径、带尾斜杠、官方域名 HTTPS、带 query/fragment；拒绝旧协议、`http`、非白名单域名、端口、userinfo、额外路径、空值、42/44 位及非法字符 Token。

## 5. 待确认项

- 生产最终邀请域名需由 Server `AIM_QR_BASE_URL` 配置确认；当前 SDK 兼容任务文档中的 `aim.alsoapp.com` 以及 `www.alsoapp.com`、`im.alsoapp.com`、`alsoapp.com`，正式对外文档应以最终 `AIM_QR_BASE_URL` 为准。