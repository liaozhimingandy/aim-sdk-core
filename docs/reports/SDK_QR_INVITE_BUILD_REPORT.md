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
- 构建时间：2026-12-22 18:19:06 +08:00
- 大小：24,611,229 字节
- SHA256：`5e025ddad544a8dfeb3710cc100cf13be7bd0e620a6053c914ca2bac44181a03`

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
| arm64-v8a | `platforms/android/aim-sdk/src/main/jniLibs/arm64-v8a/libaim_sdk.so` | 22,862,304 | `3b7dc316f9aaf2b74d9eb61831494b9e17d26672239a1610a25f672ac70acc41` |
| armeabi-v7a | `platforms/android/aim-sdk/src/main/jniLibs/armeabi-v7a/libaim_sdk.so` | 22,148,232 | `c6e601fc686828900597c252340cec634f58ce8c23bed805cec71f15621c36ab` |
| x86_64 | `platforms/android/aim-sdk/src/main/jniLibs/x86_64/libaim_sdk.so` | 24,327,888 | `3c15715f037043f3960707761b41702fefb94b840eb295794cc6e117f67039dc` |

`llvm-nm -D --defined-only` 确认三架构均导出 `aim_unified_call_engine`、`aim_call_event`、`aim_call_result` 等 C ABI 符号。

> 说明：`.gitignore` 忽略了 `*.so` 与 `platforms/android/**/build/`，因此上述二进制产物保留在本地工作区并可由 CI 重新生成，不纳入 Git 提交。

## 3. iOS XCFramework

**未在本地构建。**

- 原因：当前环境为 Windows，无 `xcodebuild`。
- CI 配置：`.github/workflows/build.yml` 的 `ios` job 在 macOS 上运行 `scripts/build-ios-xcframework.sh 26.12.1-beta`，产物命名为 `dist/aim-sdk-ios-26.12.1-beta.zip` 与 `AIMCore-26.12.1-beta.xcframework.zip`，并运行 `AIMProtocolTests`。
- 状态：等待代码推送后由远程 macOS CI 构建验证；本地不能宣称 XCFramework 已生成。

## 4. 其他受影响产物

- `spec/aim-protocol.json` 已通过 `go run ./tools/genprotocol` 更新（76 方法、32 错误码）。
- Web/RN/Flutter 协议文件已更新并通过一致性检查；本任务未在本地生成 Web wasm/RN/Flutter 二进制产物。
- Android AAR 未替换 `D:\temp\im\chat\core\aim-sdk\libs` 中的客户端旧产物（Android 业务仓库不在本任务范围内，待客户端接入时更新）。

## 5. 产物校验汇总

| 产物 | 本地状态 | 校验 |
|---|---|---|
| Android AAR | 已生成 | 24.6 MB，classes 含 8 个 QR 接口和模型 |
| Android arm64-v8a `.so` | 已生成 | 22.86 MB，符号已检查 |
| Android armeabi-v7a `.so` | 已生成 | 22.15 MB，符号已检查 |
| Android x86_64 `.so` | 已生成 | 24.33 MB，符号已检查 |
| iOS XCFramework | 未生成 | Windows 环境阻塞，待 macOS CI |
| `spec/aim-protocol.json` | 已更新 | consistency check 通过 |