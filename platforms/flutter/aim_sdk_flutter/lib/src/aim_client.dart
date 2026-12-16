/// AIM Flutter Client：一个实例同时提供 IM 与 RTC，共享登录身份与生命周期。
library;

import 'dart:async';
import 'dart:convert';

import 'aim_models.dart';
import 'aim_protocol.dart';
import 'aim_runtime.dart';

class AimConfig {
  const AimConfig({
    required this.apiUrl,
    required this.wsUrl,
    this.platformID = 5,
    this.systemType = 'Flutter',
    this.deviceID,
    this.dataDir,
    this.logLevel,
    this.logToStdout = false,
    this.engine = 'remote',
  });

  final String apiUrl;
  final String wsUrl;
  final int platformID;
  final String systemType;
  final String? deviceID;
  final String? dataDir;
  final int? logLevel;
  final bool logToStdout;
  final String engine;

  Map<String, dynamic> toJson() => {
        'apiUrl': apiUrl,
        'wsUrl': wsUrl,
        'platformID': platformID,
        'systemType': systemType,
        'logToStdout': logToStdout,
        'engine': engine,
        if (deviceID != null) 'deviceID': deviceID,
        if (dataDir != null) 'dataDir': dataDir,
        if (logLevel != null) 'logLevel': logLevel,
      };
}

class AimClient {
  AimClient._(this.handle);

  final String handle;
  bool _closed = false;

  late final AimIm im = AimIm(this);
  late final AimRtc rtc = AimRtc(this);
  late final AimGroup group = AimGroup(this);
  late final AimMedia media = AimMedia(this);

  static Future<AimClient> create(AimConfig config) async {
    final result = AimRuntime.instance.openSync(jsonEncode(config.toJson()));
    if (result['ok'] != true) {
      throw _errorFrom(result['error'] as Map<String, dynamic>?);
    }
    final handle = result['handle'] as String? ?? '';
    if (handle.isEmpty) {
      throw const AimException(AimErrorCode.internal, 'internal', 'open returned empty handle');
    }
    return AimClient._(handle);
  }

  /// 返回 JSON 对象或数组，取决于方法（conversations 等返回数组）。
  Future<dynamic> call(String method, [Map<String, dynamic> args = const {}]) =>
      AimRuntime.instance.call(handle, method, args);

  Future<Map<String, dynamic>> callMap(String method, [Map<String, dynamic> args = const {}]) async =>
      _map(await call(method, args));

  /// 事件流：`subscription.cancel()` 即退订。
  Stream<AimEvent> get events => AimRuntime.instance.events(handle);

  Stream<AimEvent> on(String prefix) => events.where((e) => e.type.startsWith(prefix));

  Future<AimIdentity> login({required String userID, required String token}) async {
    final r = await callMap('auth.login', {'userID': userID, 'token': token});
    return AimIdentity(r['userID'] as String? ?? '', '', _int(r['login']), '');
  }

  Future<void> setToken(String token, {int expiresAt = 0}) =>
      callMap('auth.setToken', {'token': token, 'expiresAt': expiresAt});

  Future<void> logout() => callMap('auth.logout');

  Future<AimStatus> status() async {
    final r = await callMap('client.status');
    return AimStatus(
      r['protocol'] as String? ?? '',
      r['handle'] as String? ?? '',
      r['initialized'] as bool? ?? false,
      r['state'] as String? ?? '',
      _int(r['login']),
      r['userID'] as String? ?? '',
      r['deviceID'] as String? ?? '',
    );
  }

  /// 当前登录身份视图（不含昵称/头像等资料）。
  Future<AimIdentity> self() async {
    final r = await callMap('user.self');
    return AimIdentity(
      r['userID'] as String? ?? '',
      r['deviceID'] as String? ?? '',
      _int(r['login']),
      r['state'] as String? ?? '',
    );
  }

  /// 挂载 LiveKit 媒体实现；`null` 卸载。
  void setMediaEngine(AimMediaEngine? engine) {
    AimRuntime.instance.attachMedia(handle, engine);
  }

  /// 关闭：释放 Core 句柄与事件流。
  Future<void> close() async {
    if (_closed) return;
    _closed = true;
    try {
      await callMap('client.close');
    } catch (_) {}
    AimRuntime.instance.closeSync(handle);
    AimRuntime.instance.clearHandle(handle);
    setMediaEngine(null);
  }
}

class AimIm {
  AimIm(this._client);
  final AimClient _client;

  Future<AimMessage> sendText({required String recvID, required String text}) async =>
      AimMessage(await _client.callMap('im.sendText', {'recvID': recvID, 'text': text}));

  Future<List<AimMessage>> history(String conversationID, {String startClientMsgID = '', int count = 20}) async {
    final r = await _client.callMap('im.history', {
      'conversationID': conversationID,
      'startClientMsgID': startClientMsgID,
      'count': count,
    });
    return _objects(r['messageList']).map(AimMessage.new).toList();
  }

  Future<List<AimConversation>> conversations() async =>
      _objects(await _client.call('im.conversations')).map(AimConversation.new).toList();

  Future<List<AimConversation>> friends() async =>
      _objects(await _client.call('im.friends')).map(AimConversation.new).toList();

  Future<List<AimConversation>> groups() async =>
      _objects(await _client.call('im.groups')).map(AimConversation.new).toList();

  /// 调用旧注册表的同步方法；args 用 JSON 字符串（旧 SDK 约定）。
  Future<dynamic> invoke(String method, {String args = '[]'}) =>
      _client.call('im.invoke', {'method': method, 'args': args});
}

class AimRtc {
  AimRtc(this._client);
  final AimClient _client;

  Future<AimCall> startCall({required String calleeID, int callType = 2}) async =>
      AimCall(await _client.callMap('rtc.startCall', {'calleeID': calleeID, 'callType': callType}));

  Future<AimCall> acceptCall(String callID) async =>
      AimCall(await _client.callMap('rtc.acceptCall', {'callID': callID}));

  Future<AimCall> rejectCall(String callID, {String reason = ''}) async =>
      AimCall(await _client.callMap('rtc.rejectCall', {'callID': callID, 'reason': reason}));

  Future<AimCall> cancelCall(String callID) async =>
      AimCall(await _client.callMap('rtc.cancelCall', {'callID': callID}));

  Future<AimCall> endCall(String callID, {String reason = ''}) async =>
      AimCall(await _client.callMap('rtc.endCall', {'callID': callID, 'reason': reason}));

  Future<AimCall> state(String callID) async =>
      AimCall(await _client.callMap('rtc.getState', {'callID': callID}));

  Future<AimCall?> activeCall() async {
    final r = _map(await _client.call('rtc.activeCall'));
    return r.isEmpty ? null : AimCall(r);
  }

  Future<List<AimParticipant>> participants() async =>
      _objects(await _client.call('rtc.participants')).map(AimParticipant.new).toList();

  Future<List<AimCall>> incomingCalls() async =>
      _objects(await _client.call('rtc.incomingCalls')).map(AimCall.new).toList();
}

class AimGroup {
  AimGroup(this._client);
  final AimClient _client;

  Future<AimGroupCall> start({required String groupID, List<String> invite = const [], int callType = 2}) async =>
      AimGroupCall(await _client.callMap('rtc.group.start', {
        'groupID': groupID,
        'inviteUserIDs': invite,
        'callType': callType,
      }));

  Future<List<String>> invite(String callID, List<String> users) async {
    final result = await _client.call('rtc.group.invite', {'callID': callID, 'userIDs': users});
    if (result is List) return result.whereType<String>().toList();
    return ((result as Map<String, dynamic>?)?['added'] as List?)?.whereType<String>().toList() ?? const [];
  }

  Future<AimGroupCall> accept(String callID) async =>
      AimGroupCall(await _client.callMap('rtc.group.accept', {'callID': callID}));

  Future<AimGroupCall> reject(String callID, {String reason = ''}) async =>
      AimGroupCall(await _client.callMap('rtc.group.reject', {'callID': callID, 'reason': reason}));

  Future<AimGroupCall> join(String callID) async =>
      AimGroupCall(await _client.callMap('rtc.group.join', {'callID': callID}));

  Future<AimGroupCall> leave(String callID, {String reason = ''}) async =>
      AimGroupCall(await _client.callMap('rtc.group.leave', {'callID': callID, 'reason': reason}));

  Future<AimGroupCall> end(String callID, {String reason = ''}) async =>
      AimGroupCall(await _client.callMap('rtc.group.end', {'callID': callID, 'reason': reason}));

  Future<AimGroupCall> remove(String callID, String userID, {String reason = ''}) async =>
      AimGroupCall(await _client.callMap('rtc.group.remove', {'callID': callID, 'userID': userID, 'reason': reason}));

  Future<AimGroupCall> state(String callID) async =>
      AimGroupCall(await _client.callMap('rtc.group.state', {'callID': callID}));

  Future<List<AimGroupParticipant>> participants(String callID) async =>
      _objects(await _client.call('rtc.group.participants', {'callID': callID})).map(AimGroupParticipant.new).toList();

  Future<AimGroupCall?> active() async {
    final r = _map(await _client.call('rtc.group.active'));
    return r.isEmpty ? null : AimGroupCall(r);
  }

  Future<List<AimGroupCall>> incoming() async =>
      _objects(await _client.call('rtc.group.incoming')).map(AimGroupCall.new).toList();

  Future<String> mediaState() async => _string(await _client.callMap('rtc.group.mediaState'), 'state');
}

class AimMedia {
  AimMedia(this._client);
  final AimClient _client;

  Future<void> microphone(bool enabled) => _client.callMap('rtc.media.microphone', {'enabled': enabled});
  Future<void> camera(bool enabled) => _client.callMap('rtc.media.camera', {'enabled': enabled});
  Future<void> speaker(bool enabled) => _client.callMap('rtc.media.speaker', {'enabled': enabled});
  Future<void> switchCamera() => _client.callMap('rtc.media.switchCamera');
  Future<void> videoQuality(String quality) => _client.callMap('rtc.media.videoQuality', {'quality': quality});

  Future<List<AimDevice>> devices() async {
    final r = await _client.callMap('rtc.media.devices');
    return _objects(r['devices'])
        .map((d) => AimDevice(d['deviceID'] as String? ?? '', d['label'] as String? ?? '', d['kind'] as String? ?? ''))
        .toList();
  }

  Future<String> state() async => _string(await _client.callMap('rtc.media.state'), 'state');
}

Map<String, dynamic> _map(dynamic value) {
  if (value is Map<String, dynamic>) return value;
  if (value is Map) return value.cast<String, dynamic>();
  return const {};
}

List<Map<String, dynamic>> _objects(dynamic value) {
  if (value is List) return value.whereType<Map<String, dynamic>>().toList();
  if (value is Map) return _objects(value['list']);
  return const [];
}

int _int(dynamic v) => (v as num?)?.toInt() ?? 0;

String _string(Map<String, dynamic> r, String key) => r[key] as String? ?? '';

AimException _errorFrom(Map<String, dynamic>? error) {
  if (error == null) return const AimException(AimErrorCode.internal, 'internal', 'open failed');
  final code = _int(error['code']);
  return AimException(
    code == 0 ? AimErrorCode.internal : code,
    error['kind'] as String? ?? 'internal',
    error['message'] as String? ?? '',
    retryable: error['retryable'] as bool? ?? false,
  );
}
