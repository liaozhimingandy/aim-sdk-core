# SDK QR / Invite 测试报告

日期：2026-12-22
环境：Windows 11，Go 1.27.5，Node v22.23.6，Android Gradle Plugin 9.5.3，Gradle 9.9.4，JDK 17（Android Studio jbr）

## 1. 单元测试

执行命令（`CGO_ENABLED=0`，纯 Go 测试）：

```text
go test ./qr ./pkg/network ./pkg/api ./client ./bindings/unified ./platform
```

结果：全部通过。

```text
ok  aim/aim-sdk-core/qr                (cached)
ok  aim/aim-sdk-core/pkg/network       1.390s
ok  aim/aim-sdk-core/pkg/api           0.394s
ok  aim/aim-sdk-core/client            (cached)
ok  aim/aim-sdk-core/bindings/unified  (cached)
ok  aim/aim-sdk-core/platform          (cached)
```

另外使用 CGO 启用环境运行 `go test ./pkg/network ./pkg/api` 通过。

### 覆盖内容

| 测试 | 覆盖 |
|---|---|
| `TestParseInviteTokenValid` | 裸 43 位 Token、相对路径、官方域名（含 `aim.alsoapp.com`）、尾斜杠、query/fragment |
| `TestParseInviteTokenInvalid` | 空值、旧 `aim-qr://`、`http`、非白名单域名、端口、userinfo、额外路径、42/44 位 Token、非法字符 |
| `TestInviteErrorKind` | `1901–1910` 错误 kind 映射、`4001`/`1001` invalid_argument、未知码默认 kind |
| `TestQRApiRoutesAndMethods` | 8 个接口的 HTTP 方法、路径、请求字段、鉴权头、GET query 参数 |
| `TestQRApiPreservesServerErrorCodeAndMessage` | Server 错误码/消息/详情透传（以 1902 为例） |
| `TestMapQRErrorPreservesServerCode` | `errs.CodeError` → `*core.Error` 的 code/message/detail/kind |
| `TestResolveInviteRejectsInvalidLinkBeforeNetwork` | 非法邀请链接在发起网络请求前被拒绝 |
| `TestQRConversions` | 创建结果、解析结果 PB → SDK 模型转换与目标 ID 推导 |
| `bindings/unified` 测试 | 协议方法表包含 8 个 QR 方法且无重复、错误码表完整 |
| `platform` 测试 | 平台层相关单元测试通过 |

### 全量 Go 测试说明

执行 `CGO_ENABLED=0 go test ./...` 时，除 `pkg/db` 与 `storage/sqlite` 因 `go-sqlite3 requires cgo` 预期失败外，其余包通过（包括 `qr`、`pkg/network`、`pkg/api`、`client`、`bindings/unified`、`platform`、`core`、`localstore` 等）。SQLite 相关包需要在启用 CGO + C 编译器（Android NDK/目标平台）条件下单独验证，本环境默认 gcc 不支持 64 位，故未将 `CGO_ENABLED=0` 的这两个失败视为业务失败。

## 2. SDK 接口测试

- `pkg/api/qr_test.go` 使用 `httptest` 逐个验证 8 个接口的 HTTP 请求（方法、路径、字段、query、token/operationID 头）和 Server 错误透传。
- `client/im_qr_test.go` 验证错误映射、本地链接拦截、PB 转换。
- **未使用真实 Server 账号做端到端调用**（见第 3 节）；因此“正常创建/解析/撤销/过期/撤销/次数耗尽/无权限/好友申请/群申请/分页”的真实服务端联调尚未完成。

## 3. Server 联调

未完成（环境受限）：

- 目标 API Gateway `https://api-im.alsoapp.com` 在当前 Windows 环境 DNS 解析失败：`curl: (6) Could not resolve host: api-im.alsoapp.com`。
- 当前没有可用测试账号 Token/operationID 凭据。
- 按任务要求没有绕过网关直连内部 RPC/HTTP 服务，也没有用 Mock 结果冒充真实联调。
- 已通过 Server 源码审计确认路由和字段映射（见 `SDK_QR_SERVER_API_AUDIT.md`）。

后续需在可访问 API Gateway 的环境使用测试账号执行：创建个人邀请、刷新、创建群邀请、解析、接受好友、接受群邀请、撤销、列表分页，以及 1901–1910 错误场景。

## 4. 跨平台验证

### 协议一致性

执行：

```text
$env:GO='D:\temp\im\tools\goroot\go\bin\go.exe'
node tools/consistency/check.mjs
```

结果：

```text
protocol: aim.v1
  web           methods=76/76 codes=32/32 events=100/100
  react-native  methods=76/76 codes=32/32 events=100/100
  ios           methods=76/76 codes=32/32 events=100/100
  android       methods=76/76 codes=32/32 events=100/100
  flutter       methods=76/76 codes=32/32 events=100/100
  go-spec       methods=76 codes=32 events=n/a

CONSISTENCY OK
```

### Android

- `compileReleaseKotlin` 通过；AAR 已重新构建。
- 解包检查 `classes.jar` 存在 `ImApi$createFriendInvite$1`、`ImApi$refreshFriendInvite$1`、`ImApi$createGroupInvite$1`、`ImApi$resolveInvite$1`、`ImApi$acceptFriendInvite$1`、`ImApi$acceptGroupInvite$1`、`ImApi$revokeInvite$1`、`ImApi$getInviteList$1` 及 `AIMInvite*` 模型类。
- `AIMProtocol.class` 与 `AIMModels.kt` 已编译入包。
- native 三架构 `.so` 已重建，`llvm-nm` 确认导出 `aim_unified_call_engine` 等符号。

### iOS

- Swift 源码已修改：`AIMProtocol.swift`、`AIMModels.swift`、`AIMClient.swift`、`AIMProtocolTests.swift`。
- 本机为 Windows，无法本地执行 `xcodebuild`；推送后 GitHub Actions macOS `ios` job 已运行并通过关键步骤：
  - `build iOS xcframework + dist package` success；
  - `compile-check the dist package for iOS simulator` success；
  - `swift build + test (macOS host)` success；
  - `upload iOS SDK artifact` success（`aim-sdk-ios-xcframework`，51,046,456 字节）。
- 远程构建记录：`https://github.com/liaozhimingandy/aim-sdk-core/actions/runs/51033336162`。
- `node tools/consistency/check.mjs` 已确认 `AIMProtocol.swift` 方法与错误码数量、名称与 Go 规范一致（76/76、32/32）。

### Web / React Native / Flutter

- 协议文件与 Go spec 一致性检查通过（76/76、32/32）。
- Web/RN 保持通过统一 `call(method, args)` 调用；Flutter 协议测试中的方法数已更新为 76（本环境未安装 Flutter SDK，未执行 `flutter test`）。

## 5. 结论

- Go 核心、API 封装、统一分发、协议一致性、Android 本地构建与 iOS 远程 XCFramework 构建/单测均已通过。
- 真实 Server 联调尚未完成，因此整体状态为 `AIM_SDK_CORE_QR_INVITE_PARTIAL_WAITING_FOR_ACCEPTANCE`，不虚报完成。补齐 API Gateway 联调后可重新验收。