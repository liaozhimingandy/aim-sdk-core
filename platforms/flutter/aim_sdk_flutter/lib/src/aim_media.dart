/// LiveKit Flutter 媒体实现：Go Core 下发命令，Dart 调 livekit_client 执行。
library;

import 'dart:async';

import 'package:livekit_client/livekit_client.dart' as lk;

import 'aim_protocol.dart';
import 'aim_runtime.dart';

class AimLiveKitMedia implements AimMediaEngine {
  lk.Room? _room;
  String _quality = 'medium';
  bool _cameraOn = false;

  @override
  Future<Map<String, dynamic>> handle(String method, Map<String, dynamic> params) async {
    switch (method) {
      case 'connect':
        return _connect(params);
      case 'disconnect':
        await _disconnect();
        return {};
      case 'publishAudio':
        await setMicrophone(true);
        return {};
      case 'publishVideo':
        await setCamera(true);
        return {};
      case 'setMicrophoneEnabled':
        await setMicrophone(params['enabled'] as bool? ?? false);
        return {};
      case 'setCameraEnabled':
        await setCamera(params['enabled'] as bool? ?? false);
        return {};
      case 'setSpeakerEnabled':
        // Flutter 侧扬声器路由由宿主平台设置；此处只记录状态。
        return {};
      case 'switchCamera':
        await _switchCamera();
        return {};
      case 'setVideoQuality':
        _quality = params['quality'] as String? ?? 'medium';
        return {};
      case 'setAudioOutputDevice':
        return {};
      case 'subscribeTrack':
        await _subscribe(params['trackSID'] as String? ?? '', true);
        return {};
      case 'unsubscribeTrack':
        await _subscribe(params['trackSID'] as String? ?? '', false);
        return {};
      case 'devices':
        return {'devices': <Map<String, String>>[]};
      default:
        throw AimException(AimErrorCode.unknownMethod, 'unknown_method', 'unknown media command: $method');
    }
  }

  Future<Map<String, dynamic>> _connect(Map<String, dynamic> params) async {
    final url = params['url'] as String? ?? '';
    final token = params['token'] as String? ?? '';
    if (url.isEmpty || token.isEmpty) {
      throw const AimException(AimErrorCode.rtcInvalidArgs, 'rtc_invalid_args', 'connect requires url and token');
    }
    final room = lk.Room();
    _room = room;
    room.addListener(_onRoomEvent);
    await room.connect(url, token);
    emit({'kind': 'connected'});
    return {};
  }

  Future<void> _disconnect() async {
    final room = _room;
    if (room == null) return;
    room.removeListener(_onRoomEvent);
    await room.disconnect();
    await room.dispose();
    _room = null;
    emit({'kind': 'disconnected'});
  }

  Future<void> setMicrophone(bool enabled) async {
    final room = _room;
    if (room == null) {
      throw const AimException(AimErrorCode.mediaNotConnected, 'rtc_media_not_connected', 'media not connected');
    }
    final participant = room.localParticipant;
    if (participant == null) {
      throw const AimException(AimErrorCode.mediaNotConnected, 'rtc_media_not_connected', 'media not connected');
    }
    await participant.setMicrophoneEnabled(enabled);
  }

  Future<void> setCamera(bool enabled) async {
    final room = _room;
    if (room == null) {
      throw const AimException(AimErrorCode.mediaNotConnected, 'rtc_media_not_connected', 'media not connected');
    }
    _cameraOn = enabled;
    final participant = room.localParticipant;
    if (participant == null) {
      throw const AimException(AimErrorCode.mediaNotConnected, 'rtc_media_not_connected', 'media not connected');
    }
    await participant.setCameraEnabled(enabled);
  }

  Future<void> _switchCamera() async {
    for (final publication in _room?.localParticipant?.videoTrackPublications ?? const []) {
      final track = publication.track;
      if (track is lk.LocalVideoTrack) {
        final options = track.currentOptions;
        if (options is lk.CameraCaptureOptions) {
          final next = options.cameraPosition == lk.CameraPosition.front
              ? lk.CameraPosition.back
              : lk.CameraPosition.front;
          await track.setCameraPosition(next);
        }
        return;
      }
    }
  }

  Future<void> _subscribe(String trackSID, bool subscribed) async {
    final room = _room;
    if (room == null) return;
    for (final participant in room.remoteParticipants.values) {
      for (final publication in participant.trackPublications.values) {
        if (publication.sid == trackSID) {
          if (subscribed) {
            await publication.subscribe();
          } else {
            await publication.unsubscribe();
          }
          return;
        }
      }
    }
  }

  void _onRoomEvent() {
    final room = _room;
    if (room == null) return;
    switch (room.connectionState) {
      case lk.ConnectionState.connected:
        emit({'kind': 'connected'});
        break;
      case lk.ConnectionState.connecting:
        emit({'kind': 'connecting'});
        break;
      case lk.ConnectionState.reconnecting:
        emit({'kind': 'reconnecting'});
        break;
      case lk.ConnectionState.disconnected:
        emit({'kind': 'disconnected'});
        break;
      default:
        break;
    }
  }

  /// 前后台切换：进入后台关摄像头，回前台恢复。
  Future<void> onAppPaused() async {
    if (!_cameraOn) return;
    await setCamera(false);
  }

  Future<void> onAppResumed() async {
    if (!_cameraOn) return;
    await setCamera(true);
  }

  @override
  void emit(Map<String, dynamic> event) {
    AimRuntime.instance.engineEvent(event);
  }

  Future<void> dispose() => _disconnect();

  String get videoQuality => _quality;
}
