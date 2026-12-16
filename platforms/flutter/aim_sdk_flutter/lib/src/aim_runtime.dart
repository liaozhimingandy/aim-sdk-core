/// C ABI 运行时：事件分发、媒体命令分发、调用结果路由。
library;

import 'dart:async';
import 'dart:convert';
import 'dart:ffi';

import 'package:ffi/ffi.dart';

import 'aim_bindings.dart';
import 'aim_protocol.dart';

class AimEvent {
  AimEvent(this.protocol, this.handle, this.seq, this.category, this.type, this.key, this.at, this.payload);

  factory AimEvent.fromJson(Map<String, dynamic> json) => AimEvent(
        json['protocol'] as String? ?? '',
        json['handle'] as String? ?? '',
        (json['seq'] as num?)?.toInt() ?? 0,
        json['category'] as String? ?? '',
        json['type'] as String? ?? '',
        json['key'] as String? ?? '',
        (json['at'] as num?)?.toInt() ?? 0,
        json['payload'] as Map<String, dynamic>?,
      );

  final String protocol;
  final String handle;
  final int seq;
  final String category;
  final String type;
  final String key;
  final int at;
  final Map<String, dynamic>? payload;
}

/// 平台媒体实现：由 livekit_client 驱动，Go Core 只下发命令。
abstract class AimMediaEngine {
  Future<Map<String, dynamic>> handle(String method, Map<String, dynamic> params);

  /// 把媒体事件回灌给 Core。
  void emit(Map<String, dynamic> event);
}

class AimRuntime {
  AimRuntime._();

  static final AimRuntime instance = AimRuntime._();

  final _pending = <int, Completer<dynamic>>{};
  final _eventControllers = <String, StreamController<AimEvent>>{};
  int _nextToken = 1;

  AimMediaEngine? mediaEngine;
  String? _mediaHandle;

  NativeCallable<AimResultNative>? _resultCallable;
  NativeCallable<AimEventNative>? _eventCallable;
  NativeCallable<AimEngineNative>? _engineCallable;
  bool _inited = false;

  AimBindings get _bindings => AimBindings.instance;

  void ensureInit() {
    if (_inited) return;
    _inited = true;
    _resultCallable ??= NativeCallable<AimResultNative>.listener(_onResult);
    _eventCallable ??= NativeCallable<AimEventNative>.listener(_onEvent);
    _engineCallable ??= NativeCallable<AimEngineNative>.listener(_onEngine);
    _bindings.registerEventCallback(_eventCallable!);
    _bindings.registerEngineCallback(_engineCallable!);
  }

  void _onResult(int code, Pointer<Utf8> data, Pointer<Utf8> errMsg, Pointer<Void> userData) {
    final tokenAddr = userData.cast<Int64>();
    final token = tokenAddr.value;
    malloc.free(tokenAddr);
    final completer = _pending.remove(token);
    if (completer == null) return;
    if (code == 0) {
      final text = data == nullptr ? '{}' : data.toDartString();
      completer.complete(text.isEmpty ? <String, dynamic>{} : jsonDecode(text));
    } else {
      completer.completeError(_parseError(errMsg));
    }
  }

  void _onEvent(Pointer<Utf8> eventJson, Pointer<Void> _) {
    if (eventJson == nullptr) return;
    final obj = jsonDecode(eventJson.toDartString()) as Map<String, dynamic>;
    final event = AimEvent.fromJson(obj);
    _eventControllers[event.handle]?.add(event);
  }

  Future<void> _onEngine(int cmdId, Pointer<Utf8> method, Pointer<Utf8> paramsJson, Pointer<Void> _) async {
    final name = method.toDartString();
    final params = jsonDecode(paramsJson.toDartString()) as Map<String, dynamic>;
    final engine = mediaEngine;
    if (engine == null) {
      _reply(cmdId, const {}, 'no flutter media engine');
      return;
    }
    try {
      final result = await engine.handle(name, params);
      _reply(cmdId, result, null);
    } catch (e) {
      _reply(cmdId, const {}, e.toString());
    }
  }

  void _reply(int cmdId, Map<String, dynamic> result, String? err) {
    final resultPtr = jsonEncode(result).toNativeUtf8();
    final errPtr = (err ?? '').toNativeUtf8();
    _bindings.engineReply(cmdId, resultPtr, errPtr);
    malloc.free(resultPtr);
    malloc.free(errPtr);
  }

  AimException _parseError(Pointer<Utf8> errMsg) {
    if (errMsg == nullptr) {
      return const AimException(AimErrorCode.internal, 'internal', 'unknown error');
    }
    try {
      final obj = jsonDecode(errMsg.toDartString()) as Map<String, dynamic>;
      return AimException(
        (obj['code'] as num?)?.toInt() ?? AimErrorCode.internal,
        obj['kind'] as String? ?? 'internal',
        obj['message'] as String? ?? '',
        retryable: obj['retryable'] as bool? ?? false,
      );
    } catch (_) {
      return AimException(AimErrorCode.internal, 'internal', errMsg.toDartString());
    }
  }

  Map<String, dynamic> openSync(String configJson) {
    ensureInit();
    final cfgPtr = configJson.toNativeUtf8();
    final out = _bindings.open(cfgPtr);
    malloc.free(cfgPtr);
    if (out == nullptr) {
      throw const AimException(AimErrorCode.internal, 'internal', 'open returned null');
    }
    final text = out.toDartString();
    freeCString(out);
    return jsonDecode(text) as Map<String, dynamic>;
  }

  Map<String, dynamic> closeSync(String handle) {
    final hPtr = handle.toNativeUtf8();
    final out = _bindings.close(hPtr);
    malloc.free(hPtr);
    final text = out == nullptr ? '{}' : out.toDartString();
    freeCString(out);
    return jsonDecode(text) as Map<String, dynamic>;
  }

  /// 返回结果可能是 JSON 对象，也可能是 JSON 数组（conversations/incoming 等）。
  Future<dynamic> call(String handle, String method, Map<String, dynamic> args) {
    ensureInit();
    final completer = Completer<dynamic>();
    final token = _nextToken++;
    _pending[token] = completer;
    final tokenPtr = malloc<Int64>();
    tokenPtr.value = token;
    final hPtr = handle.toNativeUtf8();
    final mPtr = method.toNativeUtf8();
    final aPtr = jsonEncode(args).toNativeUtf8();
    _bindings.call(hPtr, mPtr, aPtr, _resultCallable!.nativeFunction.cast<Void>(), tokenPtr.cast<Void>());
    malloc.free(hPtr);
    malloc.free(mPtr);
    malloc.free(aPtr);
    return completer.future;
  }

  Stream<AimEvent> events(String handle) {
    final controller = _eventControllers.putIfAbsent(
      handle,
      () => StreamController<AimEvent>.broadcast(),
    );
    return controller.stream;
  }

  void clearHandle(String handle) {
    final controller = _eventControllers.remove(handle);
    controller?.close();
  }

  void attachMedia(String handle, AimMediaEngine? engine) {
    mediaEngine = engine;
    _mediaHandle = handle;
  }

  void engineEvent(Map<String, dynamic> event) {
    final handle = _mediaHandle;
    if (handle == null) return;
    final json = jsonEncode(event);
    final hPtr = handle.toNativeUtf8();
    final ePtr = json.toNativeUtf8();
    _bindings.engineEvent(hPtr, ePtr);
    malloc.free(hPtr);
    malloc.free(ePtr);
  }
}
