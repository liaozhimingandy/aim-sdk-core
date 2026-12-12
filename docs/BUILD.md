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

前置：macOS + Xcode + gomobile。

```bash
make ios
# GOARCH=arm64 gomobile bind -trimpath -o build/AIMCore.xcframework -target=ios ./aim_sdk/ ./aim_sdk_callback/
```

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
