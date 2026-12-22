# 构建说明（aim-core-sdk）

## 1. 环境

| 项 | 建议值 |
| --- | --- |
| Go | 1.27+（本基线验证 go1.27.5） |
| CGO | 本地存储依赖 CGO（SQLite）；Windows 需 64 位 MinGW-w64，32 位 MinGW 无法链接 amd64 |
| 离线编译 | `GOFLAGS=-mod=mod`、`GOPROXY=off`、`GOSUMDB=off`、`GOMODCACHE`/`GOCACHE` 指向已有缓存 |

## 2. Go 库构建

```powershell
$env:GOFLAGS='-mod=mod'; $env:GOPROXY='off'; $env:GOSUMDB='off'
go build ./...
go vet ./...
go test ./... -count=1
```

产物形式：Go 库（无独立可执行文件）。`Makefile` 的 `build` 目标只做 `CGO_ENABLED=1` 的库编译检查，不再生成桌面可执行文件。

## 3. Android

前置：JDK、Android SDK/NDK、`golang.org/x/mobile/cmd/gomobile`（`go install` 后 `gomobile init`）。

```bash
make android
# 等价：
GOARCH=amd64 gomobile bind -androidapi 21 -trimpath \
  -ldflags='-s -w -extldflags "-Wl,--gc-sections,--as-needed,-z,max-page-size=16384"' \
  -o ./aim_sdk.aar -target=android ./aim_sdk/ ./aim_sdk_callback/
```

## 4. iOS

前置：macOS + Xcode（含 iPhoneOS SDK）+ Go。

```bash
make ios      # = bash scripts/build-ios-xcframework.sh
# 指定版本：
bash scripts/build-ios-xcframework.sh 26.12.1-beta
```

产出（`c-archive` 静态库，非 dylib）：

- `build/AIMCore.xcframework`：`ios-arm64`（真机）+ `ios-arm64_x86_64-simulator`（模拟器）；
- `dist/aim-sdk-ios-<version>/`：可直接被 App 以 `.package(path:)` 引用的 SwiftPM 包；
- `dist/aim-sdk-ios-<version>.zip` + `.zip.sha256`：二进制分发用。

构建结束会自动跑 `scripts/ci/verify-apple-staticlib.py` 校验切片平台/架构/最低版本，
不通过即失败。App 侧只链接这份预编译产物，构建 App 时不会再编译 Go SDK。

细节、故障排查与集成示例：`docs/platform/AIM_IOS_SDK.md`。

```bash
# 只跑 macOS 上的 Swift 门面单测（用宿主 dylib，不产出 iOS 产物）
bash scripts/build-capi.sh build/ios
DYLD_LIBRARY_PATH=$PWD/build/ios swift test --package-path platforms/ios
```

> 历史遗留：`make ios-gomobile` 仍保留旧 gomobile 绑定（`aim_sdk/` 目录，旧 API 面），
> 仅供早期接入方使用，新接入一律走 `make ios`。

## 5. WASM

```bash
make build-wasm
# GOOS=js GOARCH=wasm go build -trimpath -ldflags "-s -w" -o bin/aim.wasm wasm/cmd/main.go
```

## 6. 桌面平台

```bash
go build ./...            # Windows / Linux / macOS 均可编译库代码
```

Windows 已实测；Linux/macOS 未在本基线实测。

## 7. C ABI 动态库

```bash
make build-capi
# Linux:   build/libaim_sdk.so
# macOS:   build/libaim_sdk.dylib
# Windows: scripts\build-capi.ps1 -> build\aim_sdk.dll
```

要求 64 位 C 编译器。32 位 MinGW 会报 `64-bit mode not compiled in`。
头文件为 `capi/aim_sdk.h`，接口说明见 `capi/README.md`、`docs/BINDINGS.md`。


## 7. 依赖变更

如需 `go mod tidy`：只在独立副本执行，diff 审查 `go.mod`/`go.sum` 后再合并，禁止直接覆盖依赖状态。
