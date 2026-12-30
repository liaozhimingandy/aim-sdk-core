/// AIM 跨语言协议常量（唯一真源：Go bindings/unified/protocol.go）。
library;

const String aimProtocolVersion = 'aim.v1';

const List<String> aimMethods = <String>[
  'client.status',
  'client.setBackgroundStatus',
  'auth.login',
  'auth.logout',
  'auth.setToken',
  'auth.devices',
  'auth.deviceEvents',
  'auth.revokeDevice',
  'auth.revokeOtherDevices',
  'auth.logoutAll',
  'auth.getSettings',
  'auth.saveSettings',
  'auth.qrScan',
  'auth.qrConfirm',
  'client.close',
  'user.self',
  'user.getUsersInfo',
  'user.updateSelfInfo',
  'user.getUserName',
  'user.setUserName',
  'user.checkUserName',
  'user.searchByUserName',
  'util.parseToken',
  'util.healEndpoint',
  'im.sendText',
  'im.sendMessage',
  'im.history',
  'im.searchMessages',
  'im.searchConversations',
  'im.unreadSummary',
  'im.notificationPolicy',
  'im.addReaction',
  'im.removeReaction',
  'im.reactionList',
  'im.conversations',
  'im.friends',
  'im.groups',
  'im.invoke',
  'im.friendApplications',
  'im.addFriend',
  'im.respondFriendApplication',
  'im.deleteFriend',
  'im.updateFriend',
  'im.blacklist',
  'im.addBlack',
  'im.removeBlack',
  'im.groupsInfo',
  'im.groupMembers',
  'im.createGroup',
  'im.updateGroup',
  'im.inviteGroupMembers',
  'im.kickGroupMember',
  'im.quitGroup',
  'im.dismissGroup',
  'im.setGroupMemberRole',
  'im.transferGroupOwner',
  'im.markConversationRead',
  'im.setConversation',
  'im.setConversationDraft',
  'im.clearConversation',
  'im.revokeMessage',
  'im.uploadFile',
  'im.createFriendInvite',
  'im.refreshFriendInvite',
  'im.createGroupInvite',
  'im.resolveInvite',
  'im.acceptFriendInvite',
  'im.acceptGroupInvite',
  'im.revokeInvite',
  'im.getInviteList',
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
  static const int inviteNotFound = 1901;
  static const int inviteExpired = 1902;
  static const int inviteRevoked = 1903;
  static const int inviteExhausted = 1904;
  static const int inviteNoPermission = 1905;
  static const int inviteTargetNotFound = 1906;
  static const int inviteFriendRequestExists = 1907;
  static const int inviteGroupMemberExists = 1908;
  static const int inviteGroupFull = 1909;
  static const int inviteGroupMemberBanned = 1910;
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
  'sdk.init_failed',
  'sdk.login',
  'sdk.login_failed',
  'sdk.logout',
  'sdk.closed',
  'sdk.rtc_ready',
  'im.conn.connecting',
  'im.conn.connected',
  'im.conn.failed',
  'im.conn.disconnected',
  'im.conn.reconnecting',
  'im.conn.reconnect_success',
  'im.conn.reconnect_failed',
  'im.conn.kicked_offline',
  'im.conn.token_expired',
  'im.conn.token_invalid',
  'im.message.new',
  'im.message.offline',
  'im.message_received',
  'im.offline_message',
  'im.online_only_message',
  'im.read_receipt',
  'im.message_revoked',
  'im.message_deleted',
  'im.message.send_start',
  'im.message.send_progress',
  'im.message.send_success',
  'im.message.send_failed',
  'im.business.message_received',
  'im.conversation.sync_start',
  'im.conversation.sync_finish',
  'im.conversation.sync_progress',
  'im.conversation.sync_failed',
  'im.conversation.new',
  'im.conversation.changed',
  'im.conversation.unread_changed',
  'im.conversation.typing_changed',
  'im.friend.application_added',
  'im.friend.application_deleted',
  'im.friend.application_accepted',
  'im.friend.application_rejected',
  'im.friend.added',
  'im.friend.deleted',
  'im.friend.info_changed',
  'im.friend.black_added',
  'im.friend.black_deleted',
  'im.group.joined_added',
  'im.group.joined_deleted',
  'im.group.member_added',
  'im.group.member_deleted',
  'im.group.application_added',
  'im.group.application_deleted',
  'im.group.info_changed',
  'im.group.dismissed',
  'im.group.member_info_changed',
  'im.group.application_accepted',
  'im.group.application_rejected',
  'im.user.self_updated',
  'im.user.status_changed',
  'im.user.command_add',
  'im.user.command_delete',
  'im.user.command_update',
  'rtc.call.started',
  'rtc.call.incoming',
  'rtc.call.accepted',
  'rtc.call.connected',
  'rtc.call.reconnecting',
  'rtc.call.reconnected',
  'rtc.call.ended',
  'rtc.call.failed',
  'rtc.call.participant_joined',
  'rtc.call.participant_left',
  'rtc.call.track_subscribed',
  'rtc.group.call.started',
  'rtc.group.call.incoming',
  'rtc.group.call.invited',
  'rtc.group.call.accepted',
  'rtc.group.call.rejected',
  'rtc.group.call.joined',
  'rtc.group.call.left',
  'rtc.group.call.ended',
  'rtc.group.call.participant_joined',
  'rtc.group.call.participant_left',
  'rtc.group.call.participant_removed',
  'rtc.group.call.full',
  'rtc.group.call.state_changed',
  'rtc.group.call.participant_track_subscribed',
  'rtc.group.call.peer_joined',
  'rtc.group.call.peer_left',
  'rtc.media.connected',
  'rtc.media.disconnected',
  'rtc.media.failed',
  'rtc.token.expiring',
  'rtc.group.media.connected',
  'rtc.group.media.disconnected',
  'rtc.group.media.reconnecting',
  'rtc.group.media.reconnected',
  'rtc.group.media.failed',
  'rtc.group.token.expiring',
];
