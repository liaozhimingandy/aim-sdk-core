# AIM Core SDK 平台构建报告

## 1. 平台支持矩阵

| 平台 | 架构 | 构建入口 | 关键依赖 | CI 校验 | 当前状态 |
|---|---|---|---|---|---|
| Linux | amd64 | `go build ./...` + `scripts/build-capi.sh` | gcc、CGO | 动态库存在、元数据、SHA256 | 已配置，未云端运行 |
| Linux | arm64 | 同上 | `gcc-aarch64-linux-gnu` | 动态库存在、元数据 | 已配置，未云端运行 |
| Windows | amd64 | `scripts/build-capi.ps1` | MinGW GCC | `aim_sdk.dll` 存在、PE `0x8664` | 本地成功，云端未运行 |
| macOS | amd64 | `scripts/build-capi.sh` | clang | `file` + `lipo` 架构 | 已配置，未云端运行 |
| macOS | arm64 | 同上 | clang | `file` + `lipo` 架构 | 已配置，未云端运行 |
| Android | arm64-v8a、armeabi-v7a、x86_64 | `gomobile bind` | SDK 35、NDK 27.2.12479018 | AAR 内三套 `libgojni.so` | 已配置，未云端运行；基线未验证 |
| iOS | arm64 | `gomobile bind -target=ios` | Xcode、gomobile | XCFramework、`ios-arm64`、签名状态文件 | 已配置，未云端运行；仅编译+Framework |
| WASM | wasm | `go build ./wasm/cmd/main.go` | `GOOS=js GOARCH=wasm` | `.wasm`、运行时 JS 非空 | 本地编译成功；运行时宿主缺失 |

## 2. Windows

- 实际产物：`build/ci-windows-amd64/aim_sdk.dll`，21,194,752 字节。
- PE 头 Machine：`0x8664`，确认 64 位。
- 本地编译器：LLVM-MinGW clang 23.1.7。
- CI 编译器：`windows-latest` 的 `C:\msys64\mingw64\bin\gcc.exe`，若不存在则回退 `Get-Command gcc.exe`。
- 风险：GitHub Windows Runner 若未预装 MSYS2 或 gcc，构建会失败；首次云端运行需确认。

## 3. WASM

- 实际产物：`build/ci-wasm/aim.wasm`，37,353,619 字节。
- 魔数：`00 61 73 6d`。
- CI 会额外复制 `wasm_exec.js`、`go_js_wasm_exec`。
- 已知缺陷：缺少 IndexedDB/sql.js JS 宿主桥接，Web 端初始化数据库会报 `initDB is not a function`。
- 因此状态是“WASM 编译通过”，不是“Web SDK 可用”。

## 4. Android

CI 流程：
1. 安装 Temurin Java 17。
2. `setup-android`。
3. `sdkmanager` 安装 `platform-tools`、`platforms;android-35`、`build-tools;35.0.0`、`ndk;27.2.12479018`。
4. 安装固定版本 gomobile。
5. `gomobile bind` 生成 AAR，目标 `android/arm64,android/arm,android/amd64`。
6. 解压 AAR，检查 `arm64-v8a`、`armeabi-v7a`、`x86_64` 的 `libgojni.so`。
7. 生成元数据与 SHA256。

未验证项：
- Android 宿主 App 集成。
- 真机运行。
- gomobile 对当前 SDK 公开 API 的完整绑定能力。
- 首次云端构建的 NDK/gomobile 兼容性。

## 5. iOS

CI 流程：
1. macOS Runner 检查 `xcodebuild -version`。
2. 安装固定 gomobile。
3. `gomobile bind -target=ios` 生成 `AIMCore.xcframework`。
4. 用 `plutil` 输出 Info.plist，检查 `ios-arm64`。
5. 写入 `SIGNING_STATUS.txt`：仅编译与 Framework，未签名、未真机。

明确区分：
- 编译通过：CI 可验证。
- Framework 产物生成：CI 可验证。
- 签名通过：CI 不执行。
- 真机运行通过：CI 不执行。

## 6. 后续新增平台方法

1. 在 `build.yml` 增加 job，选择原生 Runner 或交叉编译。
2. 明确 `GOOS/GOARCH/CC/CGO_ENABLED`。
3. 产出可校验的真实交付格式，不只 `go build`。
4. 增加架构/格式校验与 `build-info.json`、`SHA256SUMS`。
5. 加入 summary 的 `needs`，确保失败会使汇总失败。
6. 在 `reports/ci/AIM_CI_BUILD_TARGETS.md` 更新目标矩阵。
