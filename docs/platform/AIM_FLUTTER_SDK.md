# AIM Flutter SDK（Dart）

版本：`26.12.1-beta` / 协议 `aim.v1`
结构：Flutter → `dart:ffi`（`NativeCallable.listener`）→ Go Core C ABI；媒体由 `livekit_client` 承担。

> 交付边界：本机无 Dart/Flutter SDK，**未执行 `dart analyze`、未跑 `flutter test`、未构建**。代码按 null-safety 编写，但未经分析器验证。

## 1. 安装

```yaml
dependencies:
  aim_sdk_flutter:
    path: ../platforms/flutter/aim_sdk_flutter
  livekit_client: ^2.2.0
```

原生库需随 App 一起打包：

| 平台 | 文件 | 位置 |
|------|------|------|
| Android | `libaim.so`（arm64-v8a / armeabi-v7a / x86_64） | `android/app/src/main/jniLibs/<abi>/` |
| iOS | `aim.framework`（c-shared 产物） | Xcode 工程 `Frameworks`，并在 Runner 中嵌入 |
| 桌面 | `libaim.dylib` / `libaim.so` / `aim.dll` | 与可执行文件同目录 |

FFI 通过 `DynamicLibrary.process()`（iOS/Android）与 `DynamicLibrary.open("libaim.so")`（桌面）查找符号。

## 2. 初始化

```dart
import 'package:aim_sdk_flutter/aim_sdk_flutter.dart';

const config = AimConfig(
  apiUrl: 'https://im.example.com',
  wsUrl: 'wss://im.example.com/ws',
  systemType: 'Flutter',
  engine: 'remote',
);

final client = await AimClient.create(config);
```

## 3. 登录 / Token

```dart
final identity = await client.login(userID: 'u1', token: 'user-token');
await client.setToken('new-token', expiresAt: 0);
await client.logout();
final status = await client.status();
```

## 4. IM

```dart
final msg = await client.im.sendText(recvID: 'u2', text: 'hello');
final history = await client.im.history('si_u1_u2', count: 20);   // List<AimMessage>
final convs = await client.im.conversations();
final groups = await client.im.groups();
final me = await client.self();
```

## 5. RTC 一对一

```dart
final call = await client.rtc.startCall(calleeID: 'u2', callType: 2);
await client.rtc.acceptCall(call.callID);
await client.rtc.endCall(call.callID, reason: 'hangup');

await client.media.microphone(true);
await client.media.camera(true);
await client.media.speaker(true);
await client.media.switchCamera();
await client.media.videoQuality('high');
```

媒体：`AimLiveKitMedia`（`livekit_client`）接受 Core 的引擎命令，执行后 `AimRuntime.instance.engineEvent(...)` 回灌。使用前：

```dart
client.setMediaEngine(AimLiveKitMedia());
```

## 6. 群通话

```dart
final gcall = await client.group.start(groupID: 'g1', invite: ['u2', 'u3'], callType: 2);
await client.group.join(gcall.callID);
await client.group.invite(gcall.callID, ['u4']);
await client.group.leave(gcall.callID);
await client.group.end(gcall.callID);
```

## 7. 事件

```dart
final sub = client.on('im.message.new').listen((event) {
  print('${event.type} ${event.seq} ${event.payload}');
});

await sub.cancel();          // 退订
```

`events` 是按 handle 过滤的 `Broadcast Stream`；`close()` 后流关闭。

## 8. 错误

```dart
try {
  await client.im.sendText(recvID: 'u2', text: 'hi');
} on AimException catch (e) {
  print('${e.code} ${e.kind} ${e.message} retryable=${e.retryable}');
}
```

## 9. 权限

- Android：宿主 `AndroidManifest.xml` 声明 `RECORD_AUDIO`、`CAMERA`、`INTERNET`、`MODIFY_AUDIO_SETTINGS`，并在运行时请求。
- iOS：`Info.plist` 添加 `NSMicrophoneUsageDescription`、`NSCameraUsageDescription`。
- 桌面：macOS 需 `com.apple.security.device.audio-input` / `camera` 授权。

## 10. 生命周期

- `AppLifecycleState.paused` → `media.onAppPaused()`（关摄像头）；`resumed` → `onAppResumed()`。
- `close()`：释放 Core 句柄、停止媒体、关闭事件流；Flutter Engine 销毁前必须调用，否则原生线程与句柄泄漏。
- 与原生媒体协调：媒体连接在 Dart 侧 LiveKit，Core 只下发命令；`disconnect` 后再 `close` 可避免竞态。

## 11. 构建与测试

```bash
cd platforms/flutter/aim_sdk_flutter
dart analyze
flutter test            # test/aim_protocol_test.dart
flutter build apk --release
flutter build ios --no-codesign
```

## 12. 发布

```bash
dart pub publish --dry-run
```

包名 `aim_sdk_flutter`，版本 `26.12.1-beta`；未发布到 pub.dev。

## 13. FFI 方案评估

- 选择 FFI 而非 MethodChannel：Core 是同步 C ABI + 异步回调，FFI 避免每次调用跨平台通道序列化。
- 回调线程：Go 在任意 goroutine 回调，必须 `NativeCallable.listener`（可跨线程），不能用 `NativeCallable.isolateLocal`。
- 字符串所有权：Go 返回的 `char*` 由 Dart `malloc.free` 释放，已在 `aim_bindings.dart` 统一处理。
- 已知限制：`Speaker`/`setAudioOutputDevice` 在 Flutter 侧为占位；`devices` 返回空列表（`livekit_client` 未暴露统一设备枚举）。

## P7-E 验证状态（2026-12-16）

- 本阶段未构建：无 `dart` / `flutter` SDK，`dart analyze`、`flutter test`、`flutter build apk` 均未执行。
- 状态：构建 `BLOCKED`、单测 `BLOCKED`、真机 `BLOCKED`；源码为 `SOURCE_COMPLETE`。
- 已知源码层缺口：`speaker` 为占位，`devices` 返回空列表。
- 可复现命令：

```bash
cd platforms/flutter/aim_sdk_flutter
flutter pub get && dart analyze && flutter test
```

- 详见 `reports/AIM_P7E_CROSS_PLATFORM_TEST_REPORT.md`。

