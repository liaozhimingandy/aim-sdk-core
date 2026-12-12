# 平台支持

本表记录 `aim-core-sdk` 基线（`d6e0b549`）的平台能力与**实际验证状态**。未实测一律 NOT_TESTED，不得按设计推断为 PASS。

| 平台 | 构建方式 | 代码/目标存在 | 构建验证 | 运行验证 |
| --- | --- | --- | --- | --- |
| Windows (amd64) | `go build ./...` | 是 | 见基线报告 | NOT_TESTED（无独立 GUI 客户端） |
| Linux (amd64) | `GOOS=linux go build ./...` | 是 | 见基线报告 | NOT_TESTED |
| macOS (arm64/amd64) | `go build ./...` | 是 | 见基线报告 | NOT_TESTED |
| Android (arm64/amd64) | `gomobile bind`（`make android`）→ `aim_sdk.aar` | 是（Makefile + 绑定入口） | NOT_TESTED（无 NDK/gomobile 工具链） | NOT_TESTED |
| iOS (arm64) | `gomobile bind`（`make ios`）→ `AIMCore.xcframework` | 是 | NOT_TESTED（需 macOS/Xcode） | NOT_TESTED |
| WebAssembly (js/wasm) | `make build-wasm` → `aim.wasm` | 是（`wasm/`） | 见基线报告 | NOT_TESTED |
| Windows/Linux/macOS C ABI | `make build-capi` → `aim_sdk.dll` / `libaim_sdk.so` / `libaim_sdk.dylib` | 是（`capi/`） | Linux PASS；Windows/macOS 需 64 位编译器 | 同步方法 PASS（Linux）；登录/收发需 Server |
| Node.js / Electron | 同 C ABI + `bindings/nodejs/aim_sdk.js` | 是（koffi） | PASS（Linux Node 22） | 同步方法 PASS |

## 说明

- 共享库代码在 Windows 上已实际编译通过；跨平台交叉编译（`GOOS=linux`/`darwin`）在本基线中做了纯 Go 编译校验，不含 gomobile 产物。
- C ABI 动态库已在 Linux amd64 用 gcc 11 构建，并通过 C、Python ctypes、.NET 8、Java JNA、Node.js koffi 冒烟测试；Windows DLL 需 64 位 MinGW-w64 或 MSVC，当前本机只有 32 位 MinGW。
- Android/iOS 产物需要 gomobile、NDK、Xcode 等外部工具链，当前环境不具备，标记 NOT_TESTED，需在具备工具链的环境单独验证。
- WASM 入口存在且代码可编译；浏览器端运行验证（连接、收发、索引库）未执行，标记 NOT_TESTED。

## 本地文件命名

- SQLite 数据库：`AIM_<版本>_<用户ID>.db`。
- 首次启动如果发现旧 `OpenIM_<版本>_<用户ID>.db`，会自动重命名迁移；新文件已存在时不覆盖旧文件。
- 日志文件前缀：`aim-sdk-core.<日期>`。

## 已知环境限制

- 本地存储依赖 CGO/SQLite，`CGO_ENABLED=0` 时相应构建会失败或退化，属预期行为。
- gomobile 绑定需要在目标平台上生成，无法在纯 Go 环境中替代验证。
