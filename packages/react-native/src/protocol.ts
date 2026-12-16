/** AIM 跨语言协议常量。唯一真源：Go bindings/unified/protocol.go。 */
export const PROTOCOL_VERSION = "aim.v1";

export const METHODS = [
  "client.status",
  "auth.login",
  "auth.logout",
  "auth.setToken",
  "client.close",
  "user.self",
  "im.sendText",
  "im.history",
  "im.conversations",
  "im.friends",
  "im.groups",
  "im.invoke",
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

export type AIMMethod = (typeof METHODS)[number];

export const ErrorCode = {
  ok: 0,
  invalidArgument: 4001,
  notInitialized: 4002,
  notLoggedIn: 4003,
  alreadyInitialized: 4004,
  unknownMethod: 4005,
  internal: 4099,
  callNotFound: 1801,
  illegalTransition: 1802,
  noPermission: 1803,
  callBusy: 1804,
  callTerminated: 1805,
  rtcDisabled: 1806,
  rtcInvalidArgs: 1807,
  deviceUnauthorized: 1808,
  groupCallNotFound: 1809,
  groupCallFull: 1810,
  groupCallActive: 1811,
  notGroupMember: 1812,
  groupForbidden: 1813,
  engineNotReady: 1820,
  mediaNotConnected: 1821,
} as const;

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

  static parse(payload: unknown): AIMError {
    if (typeof payload === "string") {
      try {
        return AIMError.parse(JSON.parse(payload));
      } catch {
        return new AIMError(ErrorCode.internal, "internal", payload);
      }
    }
    if (payload && typeof payload === "object") {
      const obj = payload as Record<string, unknown>;
      return new AIMError(
        Number(obj.code ?? ErrorCode.internal),
        String(obj.kind ?? "internal"),
        String(obj.message ?? ""),
        Boolean(obj.retryable),
      );
    }
    return new AIMError(ErrorCode.internal, "internal", "unknown error");
  }
}

export interface AIMEvent {
  protocol: string;
  handle: string;
  seq: number;
  category: string;
  type: string;
  key: string;
  at: number;
  payload?: unknown;
}

export interface AIMCall {
  callID: string;
  roomName: string;
  callType: number;
  callerID: string;
  calleeID: string;
  state: number;
  stateName: string;
  terminal: boolean;
  endReason?: string;
  createTime: number;
  answeredTime: number;
  endTime: number;
  participants: AIMParticipant[];
}

export interface AIMParticipant {
  userID: string;
  identity: string;
  deviceID: string;
}

export interface AIMGroupCall {
  callID: string;
  groupID: string;
  roomName: string;
  callType: number;
  initiatorID: string;
  businessState: number;
  businessStateName: string;
  endReason?: string;
  maxParticipants: number;
  occupiedParticipants: number;
  createdAt: number;
  startedAt: number;
  endedAt: number;
  selfState: number;
  selfStateName: string;
  selfDeviceID: string;
  selfIdentity: string;
  mediaState: string;
  localAudioEnabled: boolean;
  localVideoEnabled: boolean;
  localSpeakerEnabled: boolean;
  participants: AIMGroupParticipant[];
}

export interface AIMGroupParticipant {
  userID: string;
  deviceID: string;
  identity: string;
  state: number;
  stateName: string;
  joinedAt: number;
  leftAt: number;
  isLocal: boolean;
}

/** 稳定事件类型（与 Go EventNames() 一致，平台按前缀订阅）。 */
export const EVENT_TYPES = [
  "sdk.initialized",
  "sdk.login",
  "sdk.logout",
  "sdk.closed",
  "sdk.rtc_ready",
  "im.conn.connecting",
  "im.conn.connected",
  "im.conn.failed",
  "im.conn.kicked_offline",
  "im.message.new",
  "im.message.offline",
  "rtc.call.started",
  "rtc.call.incoming",
  "rtc.call.accepted",
  "rtc.call.connected",
  "rtc.call.ended",
  "rtc.call.failed",
  "rtc.call.participant_joined",
  "rtc.call.participant_left",
  "rtc.group.call.incoming",
  "rtc.group.call.invited",
  "rtc.group.call.accepted",
  "rtc.group.call.rejected",
  "rtc.group.call.ended",
  "rtc.group.call.participant_joined",
  "rtc.group.call.participant_left",
  "rtc.group.call.full",
  "rtc.media.connected",
  "rtc.media.disconnected",
  "rtc.media.failed",
  "rtc.token.expiring",
] as const;
export type AIMEventType = (typeof EVENT_TYPES)[number];
