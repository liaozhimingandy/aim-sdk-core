/// AIM 数据模型：字段与 Go DTO 一一对应（JSON 直读，不做二次业务加工）。
library;

class AimCall {
  const AimCall(this._raw);
  final Map<String, dynamic> _raw;

  String get callID => _raw['callID'] as String? ?? '';
  String get roomName => _raw['roomName'] as String? ?? '';
  int get callType => (_raw['callType'] as num?)?.toInt() ?? 0;
  String get callerID => _raw['callerID'] as String? ?? '';
  String get calleeID => _raw['calleeID'] as String? ?? '';
  int get state => (_raw['state'] as num?)?.toInt() ?? 0;
  String get stateName => _raw['stateName'] as String? ?? '';
  bool get terminal => _raw['terminal'] as bool? ?? false;
  String get endReason => _raw['endReason'] as String? ?? '';
  int get createTime => (_raw['createTime'] as num?)?.toInt() ?? 0;
  List<AimParticipant> get participants => ((_raw['participants'] as List?) ?? [])
      .whereType<Map<String, dynamic>>()
      .map(AimParticipant.new)
      .toList();

  Map<String, dynamic> get raw => _raw;
}

class AimParticipant {
  const AimParticipant(this.raw);
  final Map<String, dynamic> raw;
  String get userID => raw['userID'] as String? ?? '';
  String get identity => raw['identity'] as String? ?? '';
  String get deviceID => raw['deviceID'] as String? ?? '';
}

class AimGroupCall {
  const AimGroupCall(this._raw);
  final Map<String, dynamic> _raw;

  String get callID => _raw['callID'] as String? ?? '';
  String get groupID => _raw['groupID'] as String? ?? '';
  String get roomName => _raw['roomName'] as String? ?? '';
  int get callType => (_raw['callType'] as num?)?.toInt() ?? 0;
  int get businessState => (_raw['businessState'] as num?)?.toInt() ?? 0;
  String get businessStateName => _raw['businessStateName'] as String? ?? '';
  int get maxParticipants => (_raw['maxParticipants'] as num?)?.toInt() ?? 0;
  int get occupiedParticipants => (_raw['occupiedParticipants'] as num?)?.toInt() ?? 0;
  int get selfState => (_raw['selfState'] as num?)?.toInt() ?? 0;
  String get selfStateName => _raw['selfStateName'] as String? ?? '';
  String get mediaState => _raw['mediaState'] as String? ?? '';
  bool get localAudioEnabled => _raw['localAudioEnabled'] as bool? ?? false;
  bool get localVideoEnabled => _raw['localVideoEnabled'] as bool? ?? false;
  bool get localSpeakerEnabled => _raw['localSpeakerEnabled'] as bool? ?? false;
  List<AimGroupParticipant> get participants => ((_raw['participants'] as List?) ?? [])
      .whereType<Map<String, dynamic>>()
      .map(AimGroupParticipant.new)
      .toList();

  Map<String, dynamic> get raw => _raw;
}

class AimGroupParticipant {
  const AimGroupParticipant(this.raw);
  final Map<String, dynamic> raw;
  String get userID => raw['userID'] as String? ?? '';
  String get deviceID => raw['deviceID'] as String? ?? '';
  String get identity => raw['identity'] as String? ?? '';
  bool get isLocal => raw['isLocal'] as bool? ?? false;
}

class AimMessage {
  const AimMessage(this._raw);
  final Map<String, dynamic> _raw;

  String get clientMsgID => _raw['clientMsgID'] as String? ?? '';
  String get serverMsgID => _raw['serverMsgID'] as String? ?? '';
  String get sendID => _raw['sendID'] as String? ?? '';
  String get recvID => _raw['recvID'] as String? ?? '';
  int get sessionType => (_raw['sessionType'] as num?)?.toInt() ?? 0;
  int get seq => (_raw['seq'] as num?)?.toInt() ?? 0;
  int get status => (_raw['status'] as num?)?.toInt() ?? 0;
  int get createTime => (_raw['createTime'] as num?)?.toInt() ?? 0;
  String get text => (_raw['textElem'] as Map<String, dynamic>?)?['content'] as String? ?? '';
}

class AimConversation {
  const AimConversation(this.raw);
  final Map<String, dynamic> raw;
  String get conversationID => raw['conversationID'] as String? ?? '';
  int get conversationType => (raw['conversationType'] as num?)?.toInt() ?? 0;
  String get showName => raw['showName'] as String? ?? '';
  int get unreadCount => (raw['unreadCount'] as num?)?.toInt() ?? 0;
}

class AimDevice {
  const AimDevice(this.deviceID, this.label, this.kind);
  final String deviceID;
  final String label;
  final String kind;
}

class AimStatus {
  const AimStatus(this.protocol, this.handle, this.initialized, this.state, this.login, this.userID, this.deviceID);
  final String protocol;
  final String handle;
  final bool initialized;
  final String state;
  final int login;
  final String userID;
  final String deviceID;
}

class AimIdentity {
  const AimIdentity(this.userID, this.deviceID, this.login, this.state);
  final String userID;
  final String deviceID;
  final int login;
  final String state;
}
