# SDK QR / Invite 构建报告

构建日期：2026-12-22
版本：`26.12.1-beta`
构建主机：Windows（`D:\temp\im\workspace\aim-core-sdk`）

## 1. Android AAR

- 构建命令：

```text
JAVA_HOME=D:\Program Files\Android\Android Studio\jbr
ANDROID_HOME=D:\Program Files\Android\Android SDK
gradle :aim-sdk:assembleRelease --no-daemon -PaimSkipNative=true
```

- 结果：`BUILD SUCCESSFUL`
- 产物路径：`platforms/android/aim-sdk/build/outputs/aar/aim-sdk-release.aar`
- 构建时间：2026-12-22 18:39:49 +08:00
- 大小：24,610,847 字节
- SHA256：`c6d3711f6782c32c98b1a3c6828d344d380f358bd977c3ec5a040ff90a28ad26`

AAR 内容检查：

- `classes.jar` 包含 `ImApi` 8 个邀请方法、`AIMInvite*` 模型类、更新后的 `AIMProtocol`；
- `jni/arm64-v8a/libaim_sdk.so`、`jni/armeabi-v7a/libaim_sdk.so`、`jni/x86_64/libaim_sdk.so` 与 `libaim_jni.so` 存在；
- AAR 元数据版本沿用 Gradle 配置 `26.12.1-beta`，未修改项目版本体系。

说明：使用 `-PaimSkipNative=true` 因为三架构 `libaim_sdk.so` 已在本机使用 NDK 27.0.12077973 重新构建并放入 `jniLibs`；该开关只跳过 CMake 重新编译 JNI wrapper，不跳过 native 库打包。

## 2. Android native 库

构建命令等价于 `scripts/build-android-abi.sh`，使用本机 NDK `27.0.12077973` 的 `windows-x86_64` clang 包装器（API 24）：

```text
CGO_ENABLED=1 GOOS=android GOARCH=arm64 CC=arm64-cc.bat go build -tags aim_sdk -trimpath -ldflags="-s -w" -buildmode=c-shared -o .../arm64-v8a/libaim_sdk.so ./capi
CGO_ENABLED=1 GOOS=android GOARCH=arm GOARM=7 CC=arm-cc.bat go build -tags aim_sdk -trimpath -ldflags="-s -w" -buildmode=c-shared -o .../armeabi-v7a/libaim_sdk.so ./capi
CGO_ENABLED=1 GOOS=android GOARCH=amd64 CC=x64-cc.bat go build -tags aim_sdk -trimpath -ldflags="-s -w" -buildmode=c-shared -o .../x86_64/libaim_sdk.so ./capi
```

| ABI | 路径 | 大小 | SHA256 |
|---|---|---|---|
| arm64-v8a | `platforms/android/aim-sdk/src/main/jniLibs/arm64-v8a/libaim_sdk.so` | 22,862,368 | `5f4293911c288408df1b4319bf32605c66cc7447f21d017276017a2ba8902bdb` |
| armeabi-v7a | `platforms/android/aim-sdk/src/main/jniLibs/armeabi-v7a/libaim_sdk.so` | 22,148,296 | `5469cff9437183adb0e10b94bea2dc091c4db30644d5a3611349e212fd4f0071` |
| x86_64 | `platforms/android/aim-sdk/src/main/jniLibs/x86_64/libaim_sdk.so` | 24,327,984 | `5f473304176d53ed5d7dc84c6efad8dbe469bf35d716434e42811709368e3e87` |

`llvm-nm -D --defined-only` 确认三架构均导出 `aim_unified_call_engine`、`aim_call_event`、`aim_call_result` 等 C ABI 符号。

> 说明：`.gitignore` 忽略了 `*.so` 与 `platforms/android/**/build/`，因此上述二进制产物保留在本地工作区并可由 CI 重新生成，不纳入 Git 提交。

## 3. iOS XCFramework

本地 Windows 环境无法执行 `xcodebuild`；已通过推送后的 GitHub Actions macOS 构建验证。

- CI 运行：`https://github.com/liaozhimingandy/aim-sdk-core/actions/runs/51033336162`（run #29）
- 关键步骤结果：
  - `build iOS xcframework + dist package`：success；
  - `verify artifact platform / arch / minos`：success；
  - `compile-check the dist package for iOS simulator`：success；
  - `swift build + test (macOS host)`：success；
  - `upload iOS SDK artifact`：success。
- 远程产物：`aim-sdk-ios-xcframework`，51,046,456 字节，GitHub artifact digest `sha256:85ab12c61171b792d651ecb58f55047dc7bb2617512a3159fccfc36dea740799`。
- 产物按工作流命名为 `dist/aim-sdk-ios-26.12.1-beta.zip` 与 `AIMCore-26.12.1-beta.xcframework.zip`，可在上述 CI 页面下载。

## 4. 远程构建其他产物

同一次 GitHub Actions 运行还生成了（artifact digest 为 GitHub 计算的压缩包摘要）：

| Artifact | 大小 | Digest |
|---|---|---|
| `aim-sdk-android-aar` | 50,481,378 | `sha256:3bebb84e524172bc4e60b3f3a780b575f62ad228e91518ee17f02572342270ba` |
| `aim-sdk-ios-xcframework` | 51,046,456 | `sha256:85ab12c61171b792d651ecb58f55047dc7bb2617512a3159fccfc36dea740799` |
| `aim-sdk-web-tgz` | 7,562,928 | `sha256:159f613b0750bbbbfab7b28481af616ef92e40ce3c80c50a185856c2576af31c` |
| `aim-sdk-react-native-tgz` | 3,944 | `sha256:19bb78cac8a10e68861827dd7d5e84ba1be77e748623c95296318051e25689ae` |
| `aim-sdk-flutter-tgz` | 9,869 | `sha256:9a46bbea726d90b7e83ccd5835dd51f31e643f47db375de23bb5187de59671b5` |
| `aim-sdk-wasm` | 7,527,841 | `sha256:0259d051a40cf26c9648b94421572eefffaed877b3916b1555d3935f3519ed39` |

## 5. 其他受影响产物

- `spec/aim-protocol.json` 已通过 `go run ./tools/genprotocol` 更新（76 方法、32 错误码）。
- Web/RN/Flutter 协议文件已更新并通过一致性检查；本任务未在本地生成 Web wasm/RN/Flutter 二进制产物。
- Android AAR 未替换 `D:\temp\im\chat\core\aim-sdk\libs` 中的客户端旧产物（Android 业务仓库不在本任务范围内，待客户端接入时更新）。

## 6. 产物校验汇总

| 产物 | 本地状态 | 校验 |
|---|---|---|
| Android AAR | 已生成 | 24.6 MB，classes 含 8 个 QR 接口和模型 |
| Android arm64-v8a `.so` | 已生成 | 22.86 MB，符号已检查 |
| Android armeabi-v7a `.so` | 已生成 | 22.15 MB，符号已检查 |
| Android x86_64 `.so` | 已生成 | 24.33 MB，符号已检查 |
| iOS XCFramework | 远程 CI 已生成 | 51.05 MB，Swift 单测通过，artifact digest 已记录 |
| `spec/aim-protocol.json` | 已更新 | consistency check 通过 |