import { NativeEventEmitter, NativeModules } from "react-native";
import { AIMError, ErrorCode, PROTOCOL_VERSION, type AIMEvent } from "./protocol";

interface AIMNativeModule {
  open(configJSON: string): Promise<string>;
  call(handle: string, method: string, argsJSON: string): Promise<string>;
  close(handle: string): Promise<void>;
  engineEvent(handle: string, eventJSON: string): void;
  engineReply(cmdId: number, resultJSON: string, errMsg: string | null): void;
}

const native: AIMNativeModule = NativeModules.AimSdk as AIMNativeModule;
const emitter = new NativeEventEmitter(NativeModules.AimSdk);

export interface AIMConfig {
  apiUrl: string;
  wsUrl: string;
  platformID?: number;
  systemType?: string;
  deviceID?: string;
  dataDir?: string;
  logLevel?: number;
  logToStdout?: boolean;
  engine?: "remote" | "none";
}

export interface AIMStatus {
  protocol: string;
  handle: string;
  initialized: boolean;
  state: string;
  login: number;
  userID: string;
  deviceID: string;
}

export interface AIMIdentity {
  userID: string;
  deviceID: string;
  login: number;
  state: string;
}

export interface AIMMessage {
  clientMsgID: string;
  serverMsgID?: string;
  sendID?: string;
  recvID?: string;
  sessionType?: number;
  contentType?: number;
  seq?: number;
  status?: number;
  createTime?: number;
  text?: string;
  [key: string]: unknown;
}

export interface AIMEngineCommand {
  cmdId: number;
  method: string;
  params: Record<string, unknown>;
}

export class AIMClient {
  private constructor(readonly handle: string) {}

  static async create(config: AIMConfig): Promise<AIMClient> {
    const payload: Record<string, unknown> = {
      apiUrl: config.apiUrl,
      wsUrl: config.wsUrl,
      platformID: config.platformID ?? 5,
      systemType: config.systemType ?? "ReactNative",
      logToStdout: config.logToStdout ?? false,
      engine: config.engine ?? "remote",
    };
    if (config.deviceID) payload.deviceID = config.deviceID;
    if (config.dataDir) payload.dataDir = config.dataDir;
    if (config.logLevel !== undefined) payload.logLevel = config.logLevel;

    const raw = await native.open(JSON.stringify(payload));
    const parsed = JSON.parse(raw) as { ok: boolean; handle?: string; error?: unknown };
    if (!parsed.ok || !parsed.handle) throw AIMError.parse(parsed.error);
    return new AIMClient(parsed.handle);
  }

  /** 原始调用：返回解析后的结果（对象或数组）。 */
  async call(method: string, args: Record<string, unknown> = {}): Promise<any> {
    const raw = await native.call(this.handle, method, JSON.stringify(args));
    return raw ? JSON.parse(raw) : {};
  }

  // ---- 生命周期 ----
  async login(userID: string, token: string): Promise<AIMIdentity> {
    return this.call("auth.login", { userID, token });
  }

  async setToken(token: string, expiresAt = 0): Promise<void> {
    await this.call("auth.setToken", { token, expiresAt });
  }

  async logout(): Promise<void> {
    await this.call("auth.logout");
  }

  async status(): Promise<AIMStatus> {
    return this.call("client.status");
  }

  async close(): Promise<void> {
    try {
      await this.call("client.close");
    } finally {
      await native.close(this.handle);
    }
  }

  // ---- 事件 ----
  /** 订阅全部事件；返回退订函数。 */
  onAny(handler: (event: AIMEvent) => void): () => void {
    const sub = emitter.addListener("AIMEvent", (raw: unknown) => {
      const event = JSON.parse(String(raw)) as AIMEvent;
      if (event.handle === this.handle) handler(event);
    });
    return () => sub.remove();
  }

  /** 按类型前缀订阅（"rtc."、"im.message" 等）。 */
  on(prefix: string, handler: (event: AIMEvent) => void): () => void {
    return this.onAny((event) => {
      if (event.type.startsWith(prefix)) handler(event);
    });
  }

  /** 媒体命令：由 JS 侧 livekit 适配层执行，然后 engineReply。 */
  onEngineCommand(handler: (command: AIMEngineCommand, reply: (result: Record<string, unknown>, error?: string) => void) => void): () => void {
    const sub = emitter.addListener("AIMEngineCommand", (raw: unknown) => {
      const command = JSON.parse(String(raw)) as AIMEngineCommand;
      handler(command, (result, error) => {
        native.engineReply(command.cmdId, JSON.stringify(result ?? {}), error ?? null);
      });
    });
    return () => sub.remove();
  }

  /** 平台媒体事件回灌（connected/disconnected/trackPublished...）。 */
  sendEngineEvent(event: Record<string, unknown>): void {
    native.engineEvent(this.handle, JSON.stringify(event));
  }

  // ---- 命名空间 ----
  get user() {
    return {
      self: (): Promise<AIMIdentity> => this.call("user.self"),
    };
  }

  get im() {
    return {
      sendText: async (recvID: string, text: string): Promise<AIMMessage> => {
        const message = await this.call("im.sendText", { recvID, text });
        return { ...message, text: message.text ?? (message as any).textElem?.content };
      },
      history: (conversationID: string, count = 20, startClientMsgID = "") =>
        this.call("im.history", { conversationID, count, startClientMsgID }),
      conversations: (): Promise<any[]> => this.call("im.conversations"),
      friends: (): Promise<any[]> => this.call("im.friends"),
      groups: (): Promise<any[]> => this.call("im.groups"),
      invoke: (method: string, argsJSON = "[]") => this.call("im.invoke", { method, args: argsJSON }),
    };
  }

  get rtc() {
    return {
      startCall: (calleeID: string, callType = 2) => this.call("rtc.startCall", { calleeID, callType }),
      acceptCall: (callID: string) => this.call("rtc.acceptCall", { callID }),
      rejectCall: (callID: string, reason = "") => this.call("rtc.rejectCall", { callID, reason }),
      cancelCall: (callID: string) => this.call("rtc.cancelCall", { callID }),
      endCall: (callID: string, reason = "") => this.call("rtc.endCall", { callID, reason }),
      getState: (callID: string) => this.call("rtc.getState", { callID }),
      activeCall: async () => {
        const call = await this.call("rtc.activeCall");
        return call && call.callID ? call : null;
      },
      participants: () => this.call("rtc.participants"),
      incomingCalls: () => this.call("rtc.incomingCalls"),
    };
  }

  get group() {
    return {
      start: (groupID: string, inviteUserIDs: string[] = [], callType = 2) =>
        this.call("rtc.group.start", { groupID, inviteUserIDs, callType }),
      invite: (callID: string, userIDs: string[]) => this.call("rtc.group.invite", { callID, userIDs }),
      accept: (callID: string) => this.call("rtc.group.accept", { callID }),
      reject: (callID: string, reason = "") => this.call("rtc.group.reject", { callID, reason }),
      join: (callID: string) => this.call("rtc.group.join", { callID }),
      leave: (callID: string, reason = "") => this.call("rtc.group.leave", { callID, reason }),
      end: (callID: string, reason = "") => this.call("rtc.group.end", { callID, reason }),
      remove: (callID: string, userID: string, reason = "") => this.call("rtc.group.remove", { callID, userID, reason }),
      state: (callID: string) => this.call("rtc.group.state", { callID }),
      participants: (callID: string) => this.call("rtc.group.participants", { callID }),
      active: async () => {
        const call = await this.call("rtc.group.active");
        return call && call.callID ? call : null;
      },
      incoming: () => this.call("rtc.group.incoming"),
      mediaState: async () => (await this.call("rtc.group.mediaState")).state,
    };
  }

  get media() {
    return {
      microphone: (enabled: boolean) => this.call("rtc.media.microphone", { enabled }),
      camera: (enabled: boolean) => this.call("rtc.media.camera", { enabled }),
      speaker: (enabled: boolean) => this.call("rtc.media.speaker", { enabled }),
      switchCamera: () => this.call("rtc.media.switchCamera"),
      videoQuality: (quality: string) => this.call("rtc.media.videoQuality", { quality }),
      devices: async () => (await this.call("rtc.media.devices")).devices ?? [],
      state: async () => (await this.call("rtc.media.state")).state,
    };
  }

  get protocolVersion(): string {
    return PROTOCOL_VERSION;
  }
}

export { AIMError, ErrorCode, PROTOCOL_VERSION };
