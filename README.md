# AIM Core SDK

AIM Core SDK 是 AIM 即时通讯系统的客户端核心库（Go 实现，可经 gomobile 绑定到 Android/iOS）。本仓库以 OpenIM SDK Core 3.8.3 基线代码为初始技术基础，自此由 AIM 独立维护。

- 当前产品版本：`v0.1.0`（独立项目基线，非正式发布版本）；Go 模块路径带 `/v3`，发布 tag 必须使用 `v3.x.y`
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

> 本仓库不含 AIM 自研的额外协议改造；SDK 行为与基线一致，兼容性以 `docs/AIM_V1_COMPATIBILITY_MATRIX.md` 为准。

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
- `docs/PROTOCOL_COMPATIBILITY.md` — 与服务端的协议兼容约束
- `docs/TESTING.md` — 测试方法
- `docs/PROJECT_INDEPENDENCE.md` — 项目独立性
- `docs/LEGAL_AND_LICENSES.md` — 许可证与 AGPL 风险
- `docs/UPSTREAM_PROVENANCE.md` — 代码来源
- `docs/AIM_V1_COMPATIBILITY_MATRIX.md` — 兼容基线
