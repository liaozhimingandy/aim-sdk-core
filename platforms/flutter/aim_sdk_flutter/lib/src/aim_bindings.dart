import 'dart:ffi';
import 'dart:io';

import 'package:ffi/ffi.dart';

typedef _OpenNative = Pointer<Utf8> Function(Pointer<Utf8> configJson);
typedef _OpenDart = Pointer<Utf8> Function(Pointer<Utf8> configJson);

typedef _CloseNative = Pointer<Utf8> Function(Pointer<Utf8> handle);
typedef _CloseDart = Pointer<Utf8> Function(Pointer<Utf8> handle);

typedef _CallNative = Void Function(
  Pointer<Utf8> handle,
  Pointer<Utf8> method,
  Pointer<Utf8> argsJson,
  Pointer<Void> callback,
  Pointer<Void> userData,
);
typedef _CallDart = void Function(
  Pointer<Utf8> handle,
  Pointer<Utf8> method,
  Pointer<Utf8> argsJson,
  Pointer<Void> callback,
  Pointer<Void> userData,
);

typedef _EngineEventNative = Pointer<Utf8> Function(Pointer<Utf8> handle, Pointer<Utf8> eventJson);
typedef _EngineEventDart = Pointer<Utf8> Function(Pointer<Utf8> handle, Pointer<Utf8> eventJson);

typedef _EngineReplyNative = Void Function(Int32 cmdId, Pointer<Utf8> resultJson, Pointer<Utf8> errMsg);
typedef _EngineReplyDart = void Function(int cmdId, Pointer<Utf8> resultJson, Pointer<Utf8> errMsg);

/// 结果回调的 native / Dart 侧形状（由 NativeCallable.listener 承接）。
typedef AimResultNative = Void Function(Int32 code, Pointer<Utf8> data, Pointer<Utf8> errMsg, Pointer<Void> userData);
typedef AimResultDart = void Function(int code, Pointer<Utf8> data, Pointer<Utf8> errMsg, Pointer<Void> userData);
typedef AimEventNative = Void Function(Pointer<Utf8> eventJson, Pointer<Void> userData);
typedef AimEventDart = void Function(Pointer<Utf8> eventJson, Pointer<Void> userData);
typedef AimEngineNative = Void Function(Int32 cmdId, Pointer<Utf8> method, Pointer<Utf8> paramsJson, Pointer<Void> userData);
typedef AimEngineDart = void Function(int cmdId, Pointer<Utf8> method, Pointer<Utf8> paramsJson, Pointer<Void> userData);

typedef _SetEventCbNative = Void Function(Pointer<NativeFunction<AimEventNative>> cb, Pointer<Void> userData);
typedef _SetEventCbDart = void Function(Pointer<NativeFunction<AimEventNative>> cb, Pointer<Void> userData);
typedef _SetEngineCbNative = Void Function(Pointer<NativeFunction<AimEngineNative>> cb, Pointer<Void> userData);
typedef _SetEngineCbDart = void Function(Pointer<NativeFunction<AimEngineNative>> cb, Pointer<Void> userData);

/// C ABI 绑定：只暴露 aim_unified_* 七个函数。
class AimBindings {
  AimBindings._(DynamicLibrary lib)
      : open = lib.lookupFunction<_OpenNative, _OpenDart>('aim_unified_open'),
        close = lib.lookupFunction<_CloseNative, _CloseDart>('aim_unified_close'),
        call = lib.lookupFunction<_CallNative, _CallDart>('aim_unified_call'),
        engineEvent = lib.lookupFunction<_EngineEventNative, _EngineEventDart>('aim_unified_engine_event'),
        engineReply = lib.lookupFunction<_EngineReplyNative, _EngineReplyDart>('aim_unified_engine_reply'),
        _setEventCb = lib.lookupFunction<_SetEventCbNative, _SetEventCbDart>('aim_unified_set_event_callback'),
        _setEngineCb = lib.lookupFunction<_SetEngineCbNative, _SetEngineCbDart>('aim_unified_set_engine_callback');

  final _OpenDart open;
  final _CloseDart close;
  final _CallDart call;
  final _EngineEventDart engineEvent;
  final _EngineReplyDart engineReply;
  final _SetEventCbDart _setEventCb;
  final _SetEngineCbDart _setEngineCb;

  static AimBindings? _instance;

  static AimBindings get instance => _instance ??= AimBindings._(_load());

  static DynamicLibrary _load() {
    if (Platform.isIOS) {
      // iOS 静态链接进主二进制。
      return DynamicLibrary.process();
    }
    if (Platform.isAndroid) {
      return DynamicLibrary.open('libaim_sdk.so');
    }
    if (Platform.isMacOS) {
      return DynamicLibrary.open('libaim_sdk.dylib');
    }
    if (Platform.isWindows) {
      return DynamicLibrary.open('aim_sdk.dll');
    }
    return DynamicLibrary.open('libaim_sdk.so');
  }

  void registerEventCallback(NativeCallable<AimEventNative> cb) {
    _setEventCb(cb.nativeFunction, nullptr);
  }

  void registerEngineCallback(NativeCallable<AimEngineNative> cb) {
    _setEngineCb(cb.nativeFunction, nullptr);
  }
}

/// 释放 Go 侧用 C.malloc 分配的字符串。
void freeCString(Pointer<Utf8> ptr) {
  if (ptr == nullptr) return;
  malloc.free(ptr);
}
