/**
 * AIM 统一协议常量与类型（aim.v1）。
 *
 * 这些值与 Go Core 的 `bindings/unified` 一一对应：
 * 方法名、错误码、事件信封字段都不能单方面修改。
 * 修改流程：先改 Go 侧协议 → 同步本文件 → 跑 `npm run check:protocol`。
 */

export const PROTOCOL_VERSION = "aim.v1";

/** 统一错误码（Web/iOS/Android/Flutter/RN 完全一致）。 */
export const ErrorCode = {
  OK: 0,
  InvalidArgument: 4001,
  NotInitialized: 4002,
  NotLoggedIn: 4003,
  AlreadyInitialized: 4004,
  UnknownMethod: 4005,
  Internal: 4099,

  CallNotFound: 1801,
  IllegalTransition: 1802,
  NoPermission: 1803,
  CallBusy: 1804,
  CallTerminated: 1805,
  RTCDisabled: 1806,
  RTCInvalidArgs: 1807,
  DeviceUnauthorized: 1808,
  GroupCallNotFound: 1809,
  GroupCallFull: 1810,
  GroupCallActive: 1811,
  NotGroupMember: 1812,
  GroupForbidden: 1813,
  EngineNotReady: 1820,
  MediaNotConnected: 1821,
  InviteNotFound: 1901,
  InviteExpired: 1902,
  InviteRevoked: 1903,
  InviteExhausted: 1904,
  InviteNoPermission: 1905,
  InviteTargetNotFound: 1906,
  InviteFriendRequestExists: 1907,
  InviteGroupMemberExists: 1908,
  InviteGroupFull: 1909,
  InviteGroupMemberBanned: 1910,
} as const;

export type ErrorCodeValue = (typeof ErrorCode)[keyof typeof ErrorCode];

/** 协议方法名。跨平台必须保持同一集合。 */
export const METHODS = [
  "client.status",
  "client.setBackgroundStatus",
  "auth.login",
  "auth.logout",
  "auth.setToken",
  "auth.devices",
  "auth.deviceEvents",
  "auth.revokeDevice",
  "auth.revokeOtherDevices",
  "auth.logoutAll",
  "auth.getSettings",
  "auth.saveSettings",
  "auth.qrScan",
  "auth.qrConfirm",
  "client.close",
  "user.self",
  "user.getUsersInfo",
  "user.updateSelfInfo",
"user.getUserName",
"user.setUserName",
"user.checkUserName",
"user.searchByUserName",
"util.parseToken",
"util.healEndpoint",
  "im.sendText",
  "im.sendMessage",
  "im.history",
  "im.searchMessages",
  "im.searchConversations",
  "im.unreadSummary",
  "im.notificationPolicy",
  "im.addReaction",
  "im.removeReaction",
  "im.reactionList",
  "im.conversations",
  "im.friends",
  "im.groups",
  "im.invoke",
  "im.friendApplications",
  "im.addFriend",
  "im.respondFriendApplication",
  "im.deleteFriend",
  "im.updateFriend",
  "im.blacklist",
  "im.addBlack",
  "im.removeBlack",
  "im.groupsInfo",
  "im.groupMembers",
  "im.createGroup",
  "im.updateGroup",
  "im.inviteGroupMembers",
  "im.kickGroupMember",
  "im.quitGroup",
  "im.dismissGroup",
  "im.setGroupMemberRole",
  "im.transferGroupOwner",
  "im.markConversationRead",
  "im.setConversation",
  "im.setConversationDraft",
  "im.clearConversation",
  "im.revokeMessage",
  "im.uploadFile",
  "im.createFriendInvite",
  "im.refreshFriendInvite",
  "im.createGroupInvite",
  "im.resolveInvite",
  "im.acceptFriendInvite",
  "im.acceptGroupInvite",
  "im.revokeInvite",
  "im.getInviteList",
  "rtc.startCall",
  "rtc.acceptCall",
  "rtc.rejectCall",
  "rtc.cancelCall",
  "rtc.endCall",
  "rtc.getState",
  "rtc.activeCall",
  "rtc.participants",
  "rtc.incomingCalls",
  "rtc.media.microphone",
  "rtc.media.camera",
  "rtc.media.speaker",
  "rtc.media.switchCamera",
  "rtc.media.videoQuality",
  "rtc.media.devices",
  "rtc.media.state",
  "rtc.group.start",
  "rtc.group.invite",
  "rtc.group.accept",
  "rtc.group.reject",
  "rtc.group.join",
  "rtc.group.leave",
  "rtc.group.end",
  "rtc.group.remove",
  "rtc.group.state",
  "rtc.group.participants",
  "rtc.group.active",
  "rtc.group.incoming",
  "rtc.group.mediaState",
] as const;

export type MethodName = (typeof METHODS)[number];

/** Core 返回的 RTC 通话/群通话快照（字段与 Go 的 CallDTO/GroupCallDTO 对齐）。 */
export interface CallParticipant {
  userID: string;
  identity?: string;
  deviceID?: string;
  joinedAt?: number;
  leftAt?: number;
  state?: number;
  stateName?: string;
  isLocal?: boolean;
}

export interface CallSnapshot {
  callID: string;
  roomName?: string;
  callType?: number;
  callerID?: string;
  calleeID?: string;
  state?: number;
  stateName?: string;
  terminal?: boolean;
  endReason?: string;
  createTime?: number;
  answeredTime?: number;
  endTime?: number;
  participants?: CallParticipant[];
}

export interface GroupCallSnapshot {
  callID: string;
  groupID?: string;
  roomName?: string;
  callType?: number;
  state?: number;
  stateName?: string;
  businessState?: number;
  businessStateName?: string;
  terminal?: boolean;
  endReason?: string;
  maxParticipants?: number;
  occupiedParticipants?: number;
  selfState?: number;
  mediaState?: string;
  localAudioEnabled?: boolean;
  localVideoEnabled?: boolean;
  localSpeakerEnabled?: boolean;
  participants?: CallParticipant[];
}

export interface ClientStatus {
  handle: string;
  protocol: string;
  state: string;
  /** Core 的 LoginStatus 数值：-1001 未登录。 */
  login: number;
  userID: string;
  deviceID: string;
  initialized: boolean;
}

/** Core 推给平台的事件信封。 */
export interface EventEnvelope<T = unknown> {
  protocol: string;
  handle: string;
  seq: number;
  category: string;
  type: string;
  key: string;
  at: number;
  payload?: T;
}

/** 与所有平台同构的错误对象。 */
export class AIMError extends Error {
  readonly code: number;
  readonly kind: string;
  readonly retryable: boolean;

  constructor(code: number, kind: string, message: string, retryable = false) {
    super(message);
    this.name = "AIMError";
    this.code = code;
    this.kind = kind;
    this.retryable = retryable;
  }

  /** 是否属于可重试错误（网络抖动、引擎超时）。 */
  get canRetry(): boolean {
    return this.retryable;
  }

  toJSON(): { code: number; kind: string; message: string; retryable: boolean } {
    return { code: this.code, kind: this.kind, message: this.message, retryable: this.retryable };
  }
}

/** 把 Go 侧返回的错误 JSON 转成 AIMError；无法解析时归为 Internal。 */
export function parseError(raw: string): AIMError {
  if (!raw) {
    return new AIMError(ErrorCode.Internal, "internal", "unknown error");
  }
  try {
    const obj = JSON.parse(raw) as Partial<{ code: number; kind: string; message: string; retryable: boolean }> & {
      error?: Partial<{ code: number; kind: string; message: string; retryable: boolean }>;
    };
    // open() 失败时返回 {ok:false,error:{...}}，其它调用直接返回错误对象。
    const src = typeof obj.code === "number" ? obj : obj.error ?? obj;
    if (typeof src.code === "number") {
      return new AIMError(src.code, src.kind ?? "internal", src.message ?? raw, Boolean(src.retryable));
    }
    return new AIMError(ErrorCode.Internal, "internal", obj.message ?? raw);
  } catch {
    return new AIMError(ErrorCode.Internal, "internal", raw);
  }
}

/** 平台初始化配置，与 Go `unified.Config` 字段同名。 */
export interface AIMConfig {
  /** HTTP API 基址，例如 http://127.0.0.1:10002 */
  apiUrl: string;
  /** WebSocket 基址，例如 ws://127.0.0.1:10001 */
  wsUrl?: string;
  /** 平台标识，Web 固定为 5（与服务端 PlatformID 对齐）。 */
  platformID?: number;
  systemType?: string;
  deviceID?: string;
  operationID?: string;
  dataDir?: string;
  logLevel?: number;
  logToStdout?: boolean;
  /** "remote"（默认，使用 livekit-client 媒体）| "none"（纯业务，无媒体）。 */
  engine?: "remote" | "none";
  /** WASM 二进制地址；默认随包发布的 wasm/aim.wasm。 */
  wasmUrl?: string;
  /** Go 官方 wasm_exec.js 地址；默认随包发布的 wasm/wasm_exec.js。 */
  wasmExecUrl?: string;
}

/** 稳定事件类型（与 Go EventNames() 一致，平台按前缀订阅）。 */
export const EVENT_TYPES = [
  "sdk.initialized",
  "sdk.init_failed",
  "sdk.login",
  "sdk.login_failed",
  "sdk.logout",
  "sdk.closed",
  "sdk.rtc_ready",
  "im.conn.connecting",
  "im.conn.connected",
  "im.conn.failed",
  "im.conn.disconnected",
  "im.conn.reconnecting",
  "im.conn.reconnect_success",
  "im.conn.reconnect_failed",
  "im.conn.kicked_offline",
  "im.conn.token_expired",
  "im.conn.token_invalid",
  "im.message.new",
  "im.message.offline",
  "im.message_received",
  "im.offline_message",
  "im.online_only_message",
  "im.read_receipt",
  "im.message_revoked",
  "im.message_deleted",
  "im.message.send_start",
  "im.message.send_progress",
  "im.message.send_success",
  "im.message.send_failed",
  "im.business.message_received",
  "im.conversation.sync_start",
  "im.conversation.sync_finish",
  "im.conversation.sync_progress",
  "im.conversation.sync_failed",
  "im.conversation.new",
  "im.conversation.changed",
  "im.conversation.unread_changed",
  "im.conversation.typing_changed",
  "im.friend.application_added",
  "im.friend.application_deleted",
  "im.friend.application_accepted",
  "im.friend.application_rejected",
  "im.friend.added",
  "im.friend.deleted",
  "im.friend.info_changed",
  "im.friend.black_added",
  "im.friend.black_deleted",
  "im.group.joined_added",
  "im.group.joined_deleted",
  "im.group.member_added",
  "im.group.member_deleted",
  "im.group.application_added",
  "im.group.application_deleted",
  "im.group.info_changed",
  "im.group.dismissed",
  "im.group.member_info_changed",
  "im.group.application_accepted",
  "im.group.application_rejected",
  "im.user.self_updated",
  "im.user.status_changed",
  "im.user.command_add",
  "im.user.command_delete",
  "im.user.command_update",
  "rtc.call.started",
  "rtc.call.incoming",
  "rtc.call.accepted",
  "rtc.call.connected",
  "rtc.call.reconnecting",
  "rtc.call.reconnected",
  "rtc.call.ended",
  "rtc.call.failed",
  "rtc.call.participant_joined",
  "rtc.call.participant_left",
  "rtc.call.track_subscribed",
  "rtc.group.call.started",
  "rtc.group.call.incoming",
  "rtc.group.call.invited",
  "rtc.group.call.accepted",
  "rtc.group.call.rejected",
  "rtc.group.call.joined",
  "rtc.group.call.left",
  "rtc.group.call.ended",
  "rtc.group.call.participant_joined",
  "rtc.group.call.participant_left",
  "rtc.group.call.participant_removed",
  "rtc.group.call.full",
  "rtc.group.call.state_changed",
  "rtc.group.call.participant_track_subscribed",
  "rtc.group.call.peer_joined",
  "rtc.group.call.peer_left",
  "rtc.media.connected",
  "rtc.media.disconnected",
  "rtc.media.failed",
  "rtc.token.expiring",
  "rtc.group.media.connected",
  "rtc.group.media.disconnected",
  "rtc.group.media.reconnecting",
  "rtc.group.media.reconnected",
  "rtc.group.media.failed",
  "rtc.group.token.expiring",
] as const;
export type AIMEventType = (typeof EVENT_TYPES)[number];
