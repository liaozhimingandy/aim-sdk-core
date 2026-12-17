# AIM Android SDK（Kotlin）

版本：`26.12.1-beta` / 协议 `aim.v1`
结构：Go Core → `libaim.so`（C ABI）→ JNI (`aim_jni.c`) → Kotlin 门面；媒体由 LiveKit Android SDK 承担。

> 交付边界：本机有 Android SDK 与 Java 11，但**没有 Gradle、没有 NDK**，`aim-sdk` 未编译、未产出 AAR、未在真机/模拟器运行。以下命令需在具备 NDK/Gradle 的环境执行。

## 1. 安装

Gradle（模块方式）：

```kotlin
// settings.gradle.kts
include(":aim-sdk")   // 或指向 platforms/android/aim-sdk

// app/build.gradle.kts
dependencies {
    implementation(project(":aim-sdk"))
    implementation("io.livekit:livekit-android:2.4.0")
}
```

或使用预构建 AAR（需自行产出）：

```kotlin
implementation(files("libs/aim-sdk-26.12.1-beta"))
```

要求：`compileSdk 34`、`minSdk 24`、Kotlin 1.9.x、AGP 8.1.x、NDK + CMake。

## 2. 原生库

`aim-sdk/src/main/cpp/CMakeLists.txt` 构建 `aimjni`，并把 Go 产出的 `libaim.so` 作为预编译库链接。构建前需按 ABI 放入：

```
aim-sdk/src/main/jniLibs/arm64-v8a/libaim.so
aim-sdk/src/main/jniLibs/armeabi-v7a/libaim.so
aim-sdk/src/main/jniLibs/x86_64/libaim.so
```

Go 侧交叉编译（Linux/macOS 主机，需 NDK）：

```bash
CGO_ENABLED=1 GOOS=android GOARCH=arm64 \
CC=$NDK/toolchains/llvm/prebuilt/linux-x86_64/bin/aarch64-linux-android24-clang \
go build -buildmode=c-shared -o libaim.so ./capi
```

`abiFilters` 已在 `build.gradle.kts` 声明为 `arm64-v8a, armeabi-v7a, x86_64`。

## 3. 初始化

```kotlin
val client = AIMClient.create(
    AIMConfig(
        apiUrl = "https://im.example.com",
        wsUrl = "wss://im.example.com/ws",
        systemType = "Android",
        engine = "remote",
    )
)
```

`create` 是 `suspend`，内部在 IO 线程打开 Core 句柄。

## 4. 登录 / Token

```kotlin
val identity = client.login("u1", "user-token")
client.auth.setToken("new-token", expiresAt = 0L)
client.logout()
val status = client.status()
```

全部为 `suspend`，可直接在 `viewModelScope`/`lifecycleScope` 调用。

## 5. IM

```kotlin
val msg = client.im.sendText("u2", "hello")
val page = client.im.history("si_u1_u2", count = 20)
val convs = client.im.conversations()
val groups = client.im.groups()
val me = client.user.self()
```

## 6. RTC 一对一

```kotlin
val call = client.rtc.startCall("u2", callType = 2)
client.rtc.acceptCall(call.callID)
client.rtc.endCall(call.callID, reason = "hangup")

client.media.microphone(true)
client.media.camera(true)
client.media.speaker(true)
client.media.switchCamera()
client.media.videoQuality("high")
val devices = client.media.devices()
```

媒体由 `AIMMediaEngine`（LiveKit Android）执行，命令来自 Core 的引擎回调，执行后回灌结果。

## 7. 群通话

```kotlin
val gcall = client.group.start("g1", listOf("u2", "u3"), callType = 2)
client.group.join(gcall.callID)
client.group.invite(gcall.callID, listOf("u4"))
client.group.leave(gcall.callID)
client.group.end(gcall.callID)
```

## 8. 事件

```kotlin
client.events().collect { event ->       // Flow<AIMEvent>
    Log.d("AIM", "${event.type} seq=${event.seq}")
}

val job = scope.launch {
    client.events().filter { it.type.startsWith("im.message.new") }.collect { ... }
}
job.cancel()                              // 取消即退订
```

## 9. 错误

```kotlin
try { client.im.sendText("u2", "hi") }
catch (e: AIMException) { Log.e("AIM", "${e.code} ${e.kind} ${e.message}") }
```

## 10. 权限

`AndroidManifest.xml` 已声明：

```xml
<uses-permission android:name="android.permission.INTERNET" />
<uses-permission android:name="android.permission.RECORD_AUDIO" />
<uses-permission android:name="android.permission.CAMERA" />
<uses-permission android:name="android.permission.MODIFY_AUDIO_SETTINGS" />
<uses-permission android:name="android.permission.FOREGROUND_SERVICE" />
<uses-permission android:name="android.permission.FOREGROUND_SERVICE_MICROPHONE" />
<uses-permission android:name="android.permission.FOREGROUND_SERVICE_CAMERA" />
```

运行时权限仍需宿主在 `Activity` 里请求 `RECORD_AUDIO`/`CAMERA`。

## 11. 生命周期

```kotlin
client.installLifecycle(AIMLifecycle(application))   // ProcessLifecycleOwner
```

- 前台/后台：进入后台关闭摄像头采集，回前台按原状态恢复；音频在通话中保持。
- 音频焦点：`AIMMediaEngine` 通过 `AudioManager.requestAudioFocus` 获取焦点，通话结束释放；焦点丢失时降级为静音并回灌 `audioFocusLost`。
- Activity 销毁：`client.close()` 释放 Core 句柄、断开 LiveKit、停止前台服务。
- 前台服务/来电通知：提供了方案与清单权限，**未实现真实通知 UI**，也未接 `ConnectionService`。

## 12. 构建

```bash
cd platforms/android
./gradlew :aim-sdk:assembleRelease     # 需要先安装 Gradle 与 NDK
./gradlew :aim-sdk:test                # JVM 单测
```

产出：`aim-sdk/build/outputs/aar/aim-sdk-release.aar`。

## 13. 发布

- Maven（私有仓库或本地 `mavenLocal`）：
  `im.aim:aim-sdk:26.12.1-beta`，POM 需声明 `io.livekit:livekit-android` 与 Kotlin stdlib。
- 版本与 Core 对齐：`26.12.1-beta` ↔ `aim.v1`。
- 未发布到公共仓库。

## 14. 已知风险（未验证项）

1. JNI 使用全局引用 + `AttachCurrentThread`，回调线程回收路径未经运行验证。
2. `livekit-android 2.4.0` 的 API 名称（`LocalParticipant.setCameraEnabled` 等）未编译核对。
3. C ABI 与 NDK 兼容性（Go `c-shared` 与 16KB page size、`libc++_shared`）未实测。
4. 前台服务类型 `microphone|camera` 在 Android 14 需额外声明用途，未在真机验证。

## P7-E 验证状态（2026-12-16）

- 本阶段未构建：无 Gradle、无 kotlinc，Android SDK 缺 NDK；`adb devices` 为空。
- 状态：构建 `BLOCKED`、单测 `BLOCKED`、真机 `BLOCKED`；源码为 `SOURCE_COMPLETE`。
- 工程当前无 `gradlew` wrapper，需先补齐 wrapper 或使用系统 Gradle。
- 可复现命令：

```bash
cd platforms/android
gradle :aim-sdk:assembleRelease
gradle :aim-sdk:test
```

- 详见 `reports/AIM_P7E_CROSS_PLATFORM_TEST_REPORT.md`。

