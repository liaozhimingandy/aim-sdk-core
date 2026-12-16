/// AIM 跨语言协议常量（唯一真源：Go bindings/unified/protocol.go）。
library;

const String aimProtocolVersion = 'aim.v1';

const List<String> aimMethods = <String>[
  'client.status',
  'auth.login',
  'auth.logout',
  'auth.setToken',
  'client.close',
  'user.self',
  'im.sendText',
  'im.history',
  'im.conversations',
  'im.friends',
  'im.groups',
  'im.invoke',
  'rtc.startCall',
  'rtc.acceptCall',
  'rtc.rejectCall',
  'rtc.cancelCall',
  'rtc.endCall',
  'rtc.getState',
  'rtc.activeCall',
  'rtc.participants',
  'rtc.incomingCalls',
  'rtc.media.microphone',
  'rtc.media.camera',
  'rtc.media.speaker',
  'rtc.media.switchCamera',
  'rtc.media.videoQuality',
  'rtc.media.devices',
  'rtc.media.state',
  'rtc.group.start',
  'rtc.group.invite',
  'rtc.group.accept',
  'rtc.group.reject',
  'rtc.group.join',
  'rtc.group.leave',
  'rtc.group.end',
  'rtc.group.remove',
  'rtc.group.state',
  'rtc.group.participants',
  'rtc.group.active',
  'rtc.group.incoming',
  'rtc.group.mediaState',
];

abstract final class AimErrorCode {
  static const int ok = 0;
  static const int invalidArgument = 4001;
  static const int notInitialized = 4002;
  static const int notLoggedIn = 4003;
  static const int alreadyInitialized = 4004;
  static const int unknownMethod = 4005;
  static const int internal = 4099;

  static const int callNotFound = 1801;
  static const int illegalTransition = 1802;
  static const int noPermission = 1803;
  static const int callBusy = 1804;
  static const int callTerminated = 1805;
  static const int rtcDisabled = 1806;
  static const int rtcInvalidArgs = 1807;
  static const int deviceUnauthorized = 1808;
  static const int groupCallNotFound = 1809;
  static const int groupCallFull = 1810;
  static const int groupCallActive = 1811;
  static const int notGroupMember = 1812;
  static const int groupForbidden = 1813;
  static const int engineNotReady = 1820;
  static const int mediaNotConnected = 1821;
}

class AimException implements Exception {
  const AimException(this.code, this.kind, this.message, {this.retryable = false});

  final int code;
  final String kind;
  final String message;
  final bool retryable;

  @override
  String toString() => 'AimException(code: $code, kind: $kind, message: $message)';
}

/// 稳定事件类型（与 Go EventNames() 一致，平台按前缀订阅）。
const aimEventTypes = <String>[
  'sdk.initialized',
  'sdk.login',
  'sdk.logout',
  'sdk.closed',
  'sdk.rtc_ready',
  'im.conn.connecting',
  'im.conn.connected',
  'im.conn.failed',
  'im.conn.kicked_offline',
  'im.message.new',
  'im.message.offline',
  'rtc.call.started',
  'rtc.call.incoming',
  'rtc.call.accepted',
  'rtc.call.connected',
  'rtc.call.ended',
  'rtc.call.failed',
  'rtc.call.participant_joined',
  'rtc.call.participant_left',
  'rtc.group.call.incoming',
  'rtc.group.call.invited',
  'rtc.group.call.accepted',
  'rtc.group.call.rejected',
  'rtc.group.call.ended',
  'rtc.group.call.participant_joined',
  'rtc.group.call.participant_left',
  'rtc.group.call.full',
  'rtc.media.connected',
  'rtc.media.disconnected',
  'rtc.media.failed',
  'rtc.token.expiring',
];
