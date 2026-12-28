# AIM Core SDK

AIM Core SDK 是 AIM 即时通讯系统的客户端核心库（Go 实现，可经 gomobile 绑定到 Android/iOS）。本仓库以 OpenIM SDK Core 3.8.3 基线代码为初始技术基础，自此由 AIM 独立维护。

- 当前产品版本：`27.0.0-beta`（独立项目基线；唯一来源：`version/version.go` 的 `Base` 常量，SDK 与 Server 共用同一值）；Go 模块路径 `aim/aim-sdk-core`（AIM 内部模块路径，不带版本后缀）
- 基线 Commit：`d6e0b549`（对应上游 tag `v3.8.3-patch.15`）
- Go：1.27（`go.mod` 声明 go 1.27.0），验证使用 go1.27.5
- 许可证：AGPL-3.0（继承，详见 `docs/LEGAL_AND_LICENSES.md`）

## 能力现状（截至本基线）

| 能力 | 状态 |
| --- | --- |
| WebSocket 长连接、心跳、断线重连 | 已实现（源码在 `internal/`，连接层可编译） |
| 登录/注册/Token 管理 | 已实现 |
| 单聊/群聊消息发送与接收 | 已实现 |
| 消息同步与 Seq 增量同步 | 已实现（`internal/conversation_msg/`） |
| 本地存储（SQLite）与消息去重 | 已实现 |
| 图片/文件消息（经服务端 third-rpc + MinIO） | 已实现 |
| WASM 构建入口 | 代码存在（`wasm/`），本基线未验证 |
| Android / iOS gomobile 产物 | Makefile 目标存在，本基线未验证 |
| 多平台（Linux/macOS/Windows）命令行构建 | Windows 已实测，其余未实测 |
| C ABI 动态库（C/C++/C#/Python/Java/Node.js/Qt） | 已实现，Linux `.so` 已实测 |

> 协议兼容性的唯一权威文档在服务端仓库：`aim-server/docs/protocol/SDK_SERVER_COMPATIBILITY.md`。本仓库不再保留副本，避免两份结论分叉。

## 统一 Client（IM + RTC）

`client` 包提供一个统一的 `Client`：一个实例 = 一套初始化、登录、身份（DeviceID）、TokenProvider、事件总线、存储和生命周期；
IM 与 RTC 是它的两个业务模块，各自独立运行，也可以同时运行。

```go
c, _ := client.NewClient(client.Config{
    SystemType: "pc", PlatformID: 5,
    APIURL: "http://127.0.0.1:10002", WSURL: "ws://127.0.0.1:10001",
    DataDir: "/var/lib/aim",
})
_ = c.Login(ctx, userID, token)
_, _ = c.RTC().StartCall(ctx, calleeID, rtc.CallTypeAudio)          // 1:1
_, _ = c.RTC().StartGroupAudioCall(ctx, groupID, inviteUserIDs...)  // 群通话（最多 9 人，服务端强制）
defer c.Close(ctx)
```

- 平台媒体（浏览器/手机/桌面）通过 `rtc.MediaEngine` 注入：`c.RTC().Bind(engine)` 或 `client.Config.RTC.Engine`；
- LiveKit 地址、Room、Identity、Token 全部由 AIM Server 签发，SDK 不持有 API Key/Secret；
- 群通话上限 9 人（含发起者），按 userID 去重，由服务端原子校验，SDK 本地不做放行；
- 详细文档见 `docs/architecture/AIM_CLIENT_IM_RTC_ARCHITECTURE.md`、`docs/rtc/AIM_RTC_STATE_MACHINE.md`、
  `docs/rtc/AIM_RTC_MEDIA_SESSION.md`、`docs/rtc/AIM_GROUP_CALL.md`。


## 目录结构

```
aim_sdk/            对外 API（gomobile 绑定入口）
aim_sdk_callback/   回调接口定义
sdk_struct/             对外数据结构
internal/               业务实现（login、conversation_msg、relation、group、user、third…）
pkg/                    公共库（db、network、s3、callback、common）
wasm/                   WebAssembly 入口与封装
integration_test/       集成测试入口
test/                   测试用例（依赖运行中的服务端）
msgtest/                消息测试工具
tools/                  辅助工具
version/                版本号（AIM 版本见根目录 AIM_VERSION）
docs/                   AIM 项目文档
reports/                迁移清单与基线测试报告
```

## 构建

```powershell
$env:GOFLAGS='-mod=mod'; $env:GOPROXY='off'; $env:GOSUMDB='off'
go build ./...
go vet ./...
```

Android/iOS 需 gomobile 与 NDK/Xcode 工具链，见 `docs/BUILD.md`、`docs/PLATFORM_SUPPORT.md`、`docs/BINDINGS.md`。

桌面原生语言使用 C ABI 动态库：

```bash
make build-capi
# build/libaim_sdk.so + build/aim_sdk.h
```

Windows 使用 `scripts\build-capi.ps1` 生成 `aim_sdk.dll`。

## 产物命名

| 产物 | 名称 |
| --- | --- |
| Android AAR | `aim_sdk.aar` |
| iOS XCFramework | `AIMCore.xcframework` |
| WebAssembly | `aim.wasm` |
| C ABI（Windows） | `aim_sdk.dll` + `aim_sdk.h` |
| C ABI（Linux） | `libaim_sdk.so` + `aim_sdk.h` |
| C ABI（macOS） | `libaim_sdk.dylib` + `aim_sdk.h` |
| 本地 SQLite | `AIM_<版本>_<用户ID>.db` |
| 日志 | `aim-sdk-core.<日期>` |

旧版本产生的 `OpenIM_*.db` 会在首次启动时自动重命名为 `AIM_*.db`，不会丢历史消息。

## 文档

- `docs/ARCHITECTURE.md` — 模块结构与数据流
- `docs/BUILD.md` — 各平台构建方法
- `docs/PLATFORM_SUPPORT.md` — 平台能力与验证状态
- `docs/BINDINGS.md` — C ABI、各语言绑定与集成边界
- `docs/TESTING.md` — 测试方法
- `docs/PROJECT_INDEPENDENCE.md` — 项目独立性
- `docs/LEGAL_AND_LICENSES.md` — 许可证与 AGPL 风险
- `docs/UPSTREAM_PROVENANCE.md` — 代码来源
- `docs/architecture/AIM_CLIENT_IM_RTC_ARCHITECTURE.md` — IM + RTC 统一 Client 架构
- `docs/rtc/AIM_RTC_STATE_MACHINE.md` — 一对一/群通话状态机
- `docs/rtc/AIM_RTC_MEDIA_SESSION.md` — 媒体 Session 生命周期与隔离
- `docs/rtc/AIM_GROUP_CALL.md` — 群通话接口、9 人上限与服务端依赖

协议兼容性（字段编号、握手、心跳、错误码、兼容矩阵）统一维护在服务端仓库 `aim-server/docs/protocol/SDK_SERVER_COMPATIBILITY.md`，本仓库不再保留副本。


---

## 文档入口（2026-12-28 新增）

本项目全部工程文档已统一到 `D:\temp\im\docs`，请从这里开始：

- 统一入口：[`docs/README.md`](../../docs/README.md)
- 全量索引：[`docs/DOCUMENTATION_INDEX.md`](../../docs/DOCUMENTATION_INDEX.md)
- 文档标准与治理：[`docs/DOCUMENTATION_STANDARDS.md`](../../docs/DOCUMENTATION_STANDARDS.md)
- 架构：[`docs/architecture/SYSTEM_ARCHITECTURE.md`](../../docs/architecture/SYSTEM_ARCHITECTURE.md)
- 接口：[`docs/api/API_OVERVIEW.md`](../../docs/api/API_OVERVIEW.md) / [`docs/api/WEBSOCKET_PROTOCOL.md`](../../docs/api/WEBSOCKET_PROTOCOL.md)
- 数据库：[`docs/database/DATABASE_SCHEMA.md`](../../docs/database/DATABASE_SCHEMA.md)
- SDK：[`docs/sdk/SDK_API_REFERENCE.md`](../../docs/sdk/SDK_API_REFERENCE.md)
- 部署：[`docs/deployment/DEPLOYMENT_OVERVIEW.md`](../../docs/deployment/DEPLOYMENT_OVERVIEW.md)
- 排障：[`docs/operations/OPERATIONS_AND_TROUBLESHOOTING.md`](../../docs/operations/OPERATIONS_AND_TROUBLESHOOTING.md)

> 本仓库 `docs/` 内的既有文档保持原位；与统一文档冲突时，以统一文档 + 代码为准（差异见 `docs/audit/DOCUMENTATION_AUDIT_REPORT.md`）。
