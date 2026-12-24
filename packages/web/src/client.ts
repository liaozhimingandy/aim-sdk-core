/**
 * Web SDK 主入口：一个 Client 同时提供 IM 与 RTC，方法名与 Go Core 协议一一对应。
 *
 * 使用方式：
 *   const client = new AIMClient({ apiUrl, wsUrl, platformID: 5 });
 *   await client.initialize();
 *   await client.login({ userID, token });
 *   await client.im.sendText({ recvID, text });
 *   await client.rtc.startCall(calleeID, 1);
 */

import { EventBus, type Unsubscribe, type WaitForOptions } from "./events.js";
import { LiveKitMediaEngine, type LiveKitModuleLike, type MediaCommand } from "./livekit-media.js";
import {
  AIMError,
  ErrorCode,
  PROTOCOL_VERSION,
  type AIMConfig,
  type CallSnapshot,
  type ClientStatus,
  type EventEnvelope,
  type GroupCallSnapshot,
} from "./protocol.js";
import { WasmRuntime, type WasmSource } from "./wasm-runtime.js";

export interface LoginOptions {
  userID: string;
  token: string;
}

export interface MediaAdapter {
  /** Core 下发的媒体命令处理器。 */
  handler: MediaCommand;
  dispose(): Promise<void>;
}

export interface AIMClientOptions extends AIMConfig {
  /** 注入自定义媒体适配器；默认使用 livekit-client（需宿主已安装）。 */
  media?: MediaAdapter;
  /** 已构建好的 wasm 字节/URL，测试或自托管场景使用。 */
  wasm?: WasmSource;
  /** 复用已启动的 WASM 运行时（多 Client 共享一个 Go 实例）。 */
  runtime?: WasmRuntime;
  /** livekit-client 模块注入（测试替身或宿主自带实例）。 */
  livekit?: LiveKitModuleLike;
  /** 自动挂载远端音频到页面（默认关闭；打开后可由宿主或 E2E 验证真实播放）。 */
  attachAudio?: boolean;
  /** 自动挂载远端视频到页面（默认关闭；E2E 用来验证真实渲染）。 */
  attachVideo?: boolean;
}

type CallFn = <T>(method: string, args?: Record<string, unknown>) => Promise<T>;

export class AuthAPI {
  constructor(private readonly call: CallFn) {}

  login(options: LoginOptions): Promise<{ userID: string; login: number }> {
    return this.call("auth.login", { userID: options.userID, token: options.token });
  }

  logout(): Promise<{ login: number }> {
    return this.call("auth.logout");
  }

  setToken(token: string, expiresAt?: number): Promise<{ ok: boolean }> {
    return this.call("auth.setToken", { token, expiresAt: expiresAt ?? 0 });
  }
}

export class UserAPI {
  constructor(private readonly call: CallFn) {}

  /**
   * 当前登录身份视图：userID/deviceID/login/state。
   * 只反映 Core 自己的状态，不包含昵称、头像等服务端资料（那些用 im.invoke 或业务 API）。
   */
  self<T = Record<string, unknown>>(): Promise<T> {
    return this.call("user.self");
  }
}

export class DeviceAPI {
  constructor(private readonly status: () => Promise<ClientStatus>) {}

  /** 设备标识与平台信息从 client.status 派生，避免再维护第二份设备管理逻辑。 */
  async info(): Promise<{ deviceID: string; platform: string; protocol: string }> {
    const st = await this.status();
    return { deviceID: st.deviceID, platform: "web", protocol: st.protocol };
  }
}

export class IMAPI {
  constructor(private readonly call: CallFn) {}

  sendText(recvID: string, text: string): Promise<{ clientMsgID: string }> {
    return this.call("im.sendText", { recvID, text });
  }

  /** 通用发消息：content 为 Core 约定的 JSON 结构，clientMsgID 可由宿主生成用于乐观更新/撤回。 */
  sendMessage(input: {
    recvID?: string;
    groupID?: string;
    contentType: number;
    content: unknown;
    clientMsgID?: string;
    ex?: string;
  }): Promise<Record<string, unknown>> {
    return this.call("im.sendMessage", input);
  }

  /** 撤回消息（默认 2 分钟窗口由 Go Core 校验，客户端 UI 需同步做倒计时/禁用）。 */
  revokeMessage(conversationID: string, clientMsgID: string): Promise<{ ok: boolean }> {
    return this.call("im.revokeMessage", { conversationID, clientMsgID });
  }

  markConversationRead(conversationID: string): Promise<{ ok: boolean }> {
    return this.call("im.markConversationRead", { conversationID });
  }

  setConversation(conversationID: string, patch: { isPinned?: boolean; recvMsgOpt?: number }): Promise<{ ok: boolean }> {
    return this.call("im.setConversation", { conversationID, ...patch });
  }

  setConversationDraft(conversationID: string, draftText: string): Promise<{ ok: boolean }> {
    return this.call("im.setConversationDraft", { conversationID, draftText });
  }

  clearConversation(conversationID: string): Promise<{ ok: boolean }> {
    return this.call("im.clearConversation", { conversationID });
  }

  getUsersInfo<T = Record<string, unknown>>(userIDs: string[]): Promise<T> {
    return this.call("user.getUsersInfo", { userIDs });
  }

  updateSelfInfo(nickname: string, faceURL = "", ex?: string): Promise<{ ok: boolean }> {
    return this.call("user.updateSelfInfo", ex === undefined ? { nickname, faceURL } : { nickname, faceURL, ex });
  }

  friendApplications<T = unknown[]>(_unused?: never): Promise<T> {
    return this.call("im.friendApplications");
  }

  addFriend(toUserID: string, reqMsg = ""): Promise<{ ok: boolean }> {
    return this.call("im.addFriend", { toUserID, reqMsg });
  }

  respondFriendApplication(fromUserID: string, accept: boolean, handleMsg = ""): Promise<{ ok: boolean }> {
    return this.call("im.respondFriendApplication", { fromUserID, accept, handleMsg });
  }

  deleteFriend(friendUserID: string): Promise<{ ok: boolean }> {
    return this.call("im.deleteFriend", { friendUserID });
  }

  updateFriend(friendUserID: string, patch: { remark?: string; isPinned?: boolean; ex?: string }): Promise<{ ok: boolean }> {
    return this.call("im.updateFriend", { friendUserID, ...patch });
  }

  blacklist<T = unknown[]>(): Promise<T> {
    return this.call("im.blacklist");
  }

  addBlack(blackUserID: string, ex = ""): Promise<{ ok: boolean }> {
    return this.call("im.addBlack", { blackUserID, ex });
  }

  removeBlack(blackUserID: string): Promise<{ ok: boolean }> {
    return this.call("im.removeBlack", { blackUserID });
  }

  groupsInfo<T = unknown[]>(groupIDs: string[]): Promise<T> {
    return this.call("im.groupsInfo", { groupIDs });
  }

  groupMembers<T = unknown[]>(groupID: string, filter = 0, offset = 0, count = 500): Promise<T> {
    return this.call("im.groupMembers", { groupID, filter, offset, count });
  }

  createGroup(groupName: string, memberUserIDs: string[]): Promise<Record<string, unknown>> {
    return this.call("im.createGroup", { groupName, memberUserIDs });
  }

  updateGroup(
    groupID: string,
    patch: { groupName?: string; faceURL?: string; introduction?: string; notification?: string },
  ): Promise<{ ok: boolean }> {
    return this.call("im.updateGroup", { groupID, ...patch });
  }

  inviteGroupMembers(groupID: string, userIDs: string[], reason = ""): Promise<{ ok: boolean }> {
    return this.call("im.inviteGroupMembers", { groupID, userIDs, reason });
  }

  kickGroupMember(groupID: string, userID: string, reason = ""): Promise<{ ok: boolean }> {
    return this.call("im.kickGroupMember", { groupID, userID, reason });
  }

  quitGroup(groupID: string): Promise<{ ok: boolean }> {
    return this.call("im.quitGroup", { groupID });
  }

  dismissGroup(groupID: string): Promise<{ ok: boolean }> {
    return this.call("im.dismissGroup", { groupID });
  }

  setGroupMemberRole(groupID: string, userID: string, roleLevel: number): Promise<{ ok: boolean }> {
    return this.call("im.setGroupMemberRole", { groupID, userID, roleLevel });
  }

  transferGroupOwner(groupID: string, newOwnerUserID: string): Promise<{ ok: boolean }> {
    return this.call("im.transferGroupOwner", { groupID, newOwnerUserID });
  }

  history<T = Record<string, unknown>>(
    conversationID: string,
    count = 20,
    startClientMsgID = "",
  ): Promise<T> {
    return this.call("im.history", { conversationID, startClientMsgID, count });
  }

  conversations<T = unknown[]>(): Promise<T> {
    return this.call("im.conversations");
  }

  friends<T = unknown[]>(): Promise<T> {
    return this.call("im.friends");
  }

  groups<T = unknown[]>(): Promise<T> {
    return this.call("im.groups");
  }

  /** 调用未封装的 Core 方法（受 Core 注册表约束，不是任意透传）。args 必须是 JSON 数组字符串。 */
  invoke<T = unknown>(method: string, args = "[]"): Promise<T> {
    return this.call("im.invoke", { method, args });
  }
}

export class MediaAPI {
  constructor(private readonly call: CallFn) {}

  microphone(enabled: boolean): Promise<{ ok: boolean }> {
    return this.call("rtc.media.microphone", { enabled });
  }

  camera(enabled: boolean): Promise<{ ok: boolean }> {
    return this.call("rtc.media.camera", { enabled });
  }

  speaker(enabled: boolean): Promise<{ ok: boolean }> {
    return this.call("rtc.media.speaker", { enabled });
  }

  switchCamera(): Promise<{ ok: boolean }> {
    return this.call("rtc.media.switchCamera");
  }

  videoQuality(quality: "low" | "medium" | "high"): Promise<{ ok: boolean }> {
    return this.call("rtc.media.videoQuality", { quality });
  }

  devices<T = unknown[]>(): Promise<T> {
    return this.call("rtc.media.devices");
  }

  state(): Promise<{ state: string }> {
    return this.call("rtc.media.state");
  }
}

export class GroupCallAPI {
  constructor(private readonly call: CallFn) {}

  start(groupID: string, inviteUserIDs: string[] = [], callType: 1 | 2 = 2): Promise<GroupCallSnapshot> {
    return this.call("rtc.group.start", { groupID, inviteUserIDs, callType });
  }

  invite(callID: string, userIDs: string[]): Promise<string[]> {
    return this.call("rtc.group.invite", { callID, userIDs });
  }

  accept(callID: string): Promise<GroupCallSnapshot> {
    return this.call("rtc.group.accept", { callID });
  }

  reject(callID: string, reason = ""): Promise<GroupCallSnapshot> {
    return this.call("rtc.group.reject", { callID, reason });
  }

  join(callID: string): Promise<GroupCallSnapshot> {
    return this.call("rtc.group.join", { callID });
  }

  leave(callID: string, reason = ""): Promise<GroupCallSnapshot> {
    return this.call("rtc.group.leave", { callID, reason });
  }

  end(callID: string, reason = ""): Promise<GroupCallSnapshot> {
    return this.call("rtc.group.end", { callID, reason });
  }

  remove(callID: string, userID: string, reason = ""): Promise<GroupCallSnapshot> {
    return this.call("rtc.group.remove", { callID, userID, reason });
  }

  state(callID: string): Promise<GroupCallSnapshot> {
    return this.call("rtc.group.state", { callID });
  }

  participants<T = unknown[]>(callID: string): Promise<T> {
    return this.call("rtc.group.participants", { callID });
  }

  active(): Promise<GroupCallSnapshot | Record<string, never>> {
    return this.call("rtc.group.active");
  }

  incoming<T = unknown[]>(): Promise<T> {
    return this.call("rtc.group.incoming");
  }

  mediaState(): Promise<{ state: string }> {
    return this.call("rtc.group.mediaState");
  }
}

export class RTCAPI {
  readonly media: MediaAPI;
  readonly group: GroupCallAPI;

  constructor(private readonly call: CallFn) {
    this.media = new MediaAPI(call);
    this.group = new GroupCallAPI(call);
  }

  startCall(calleeID: string, callType: 1 | 2 = 2): Promise<CallSnapshot> {
    return this.call("rtc.startCall", { calleeID, callType });
  }

  acceptCall(callID: string): Promise<CallSnapshot> {
    return this.call("rtc.acceptCall", { callID });
  }

  rejectCall(callID: string, reason = ""): Promise<CallSnapshot> {
    return this.call("rtc.rejectCall", { callID, reason });
  }

  cancelCall(callID: string): Promise<CallSnapshot> {
    return this.call("rtc.cancelCall", { callID });
  }

  endCall(callID: string, reason = ""): Promise<CallSnapshot> {
    return this.call("rtc.endCall", { callID, reason });
  }

  getState(callID: string): Promise<Record<string, unknown>> {
    return this.call("rtc.getState", { callID });
  }

  activeCall(): Promise<CallSnapshot | Record<string, never>> {
    return this.call("rtc.activeCall");
  }

  participants<T = unknown[]>(): Promise<T> {
    return this.call("rtc.participants");
  }

  incomingCalls<T = unknown[]>(): Promise<T> {
    return this.call("rtc.incomingCalls");
  }
}

export class AIMClient {
  readonly events = new EventBus();
  readonly auth: AuthAPI;
  readonly user: UserAPI;
  readonly device: DeviceAPI;
  readonly im: IMAPI;
  readonly rtc: RTCAPI;
  /** 统一门面：群通话挂在 Client 根上，与 iOS/Android/Flutter/RN 一致。 */
  readonly group: GroupCallAPI;

  private readonly config: AIMClientOptions;
  private readonly runtime: WasmRuntime;
  private ownsRuntime = false;
  private handle?: string;
  private media?: MediaAdapter;
  private lifecycleUnbind?: () => void;
  private eventSinkUnbind?: () => void;
  private closed = false;

  constructor(config: AIMClientOptions) {
    if (!config?.apiUrl) throw new AIMError(ErrorCode.InvalidArgument, "invalid_argument", "apiUrl is required");
    if (!config.wsUrl && config.engine !== "none") {
      throw new AIMError(ErrorCode.InvalidArgument, "invalid_argument", "wsUrl is required");
    }
    this.config = config;
    this.runtime = config.runtime ?? new WasmRuntime();
    this.ownsRuntime = !config.runtime;
    this.auth = new AuthAPI((m, a) => this.call(m, a));
    this.user = new UserAPI((m, a) => this.call(m, a));
    this.device = new DeviceAPI(() => this.status());
    this.im = new IMAPI((m, a) => this.call(m, a));
    this.rtc = new RTCAPI((m, a) => this.call(m, a));
    this.group = this.rtc.group;
  }

  /** 协议版本，与 Go Core 一致。 */
  get protocol(): string {
    return PROTOCOL_VERSION;
  }

  /** 加载 WASM 并创建 Client 句柄。重复调用是幂等的。 */
  async initialize(): Promise<void> {
    if (this.handle) return;
    await this.runtime.start(this.config.wasm ?? {});
    this.eventSinkUnbind?.();
    this.eventSinkUnbind = undefined;

    if (this.config.engine !== "none") {
      this.media =
        this.config.media ??
        new LiveKitMediaEngine({
            module: this.config.livekit,
            attachAudio: this.config.attachAudio,
            attachVideo: this.config.attachVideo,
            onEvent: (evt) => this.emitMediaEvent(evt),
          });
      this.runtime.setEngineHandler((method, params) => this.media!.handler(method, params));
    }

    const payload = {
      apiUrl: this.config.apiUrl,
      wsUrl: this.config.wsUrl ?? this.config.apiUrl,
      platformID: this.config.platformID ?? 5,
      systemType: this.config.systemType ?? "web",
      deviceID: this.config.deviceID ?? "",
      operationID: this.config.operationID ?? "aim",
      dataDir: this.config.dataDir ?? "",
      logLevel: this.config.logLevel ?? 0,
      logToStdout: this.config.logToStdout ?? false,
      engine: this.config.engine ?? "remote",
    };
    this.handle = await this.runtime.open(JSON.stringify(payload));
    // 按 handle 订阅，多个 Client 共享 runtime 时事件不会串到其它实例。
    this.eventSinkUnbind = this.runtime.addEventSink(this.handle, (env) => this.events.emit(env));
    this.closed = false;
  }

  /** 登录；成功后 Core 内部完成 WS 连接、离线同步与 RTC 初始化。 */
  login(options: LoginOptions): Promise<{ userID: string; login: number }> {
    return this.auth.login(options);
  }

  logout(): Promise<{ login: number }> {
    return this.auth.logout();
  }

  async status(): Promise<ClientStatus> {
    return this.call<ClientStatus>("client.status");
  }

  /** 订阅事件，返回退订函数；页面卸载后不再投递。 */
  on(type: string, handler: (env: EventEnvelope) => void): Unsubscribe {
    return this.events.on(type, handler);
  }

  onAny(handler: (env: EventEnvelope) => void): Unsubscribe {
    return this.events.onAny(handler);
  }

  once(type: string, handler: (env: EventEnvelope) => void): Unsubscribe {
    return this.events.once(type, handler);
  }

  onPrefix(prefix: string, handler: (env: EventEnvelope) => void): Unsubscribe {
    return this.events.onPrefix(prefix, handler);
  }

  waitFor<T = unknown>(type: string, options?: WaitForOptions<T>): Promise<EventEnvelope<T>> {
    return this.events.waitFor<T>(type, options);
  }

  /**
   * 绑定页面生命周期：pagehide/卸载时自动释放 WASM 与媒体资源。
   * 返回解绑函数，便于宿主自行控制。
   */
  bindPageLifecycle(target?: EventTarget): Unsubscribe {
    const t = target ?? (globalThis as unknown as EventTarget);
    if (!t?.addEventListener) return () => undefined;
    const onHide = () => {
      void this.close();
    };
    t.addEventListener("pagehide", onHide);
    t.addEventListener("beforeunload", onHide);
    this.lifecycleUnbind = () => {
      t.removeEventListener("pagehide", onHide);
      t.removeEventListener("beforeunload", onHide);
    };
    return this.lifecycleUnbind;
  }

  /**
   * 媒体诊断：房间连接态、参与者、轨道与 RTP 统计。
   *
   * 用于区分「信令连接 / ICE / 轨道发布订阅 / 真实媒体流动」；
   * 未使用 LiveKit 适配层（engine: "none" 或自定义适配器无 stats）时返回 unsupported。
   */
  async mediaDiagnostics(): Promise<Record<string, unknown>> {
    const media = this.media as unknown as { stats?: () => Promise<Record<string, unknown>> };
    if (!media?.stats) return { room: "unsupported" };
    return media.stats();
  }

  /** 关闭 Client：退订事件、断开媒体、释放句柄。幂等。 */
  async close(): Promise<void> {
    if (this.closed) return;
    this.closed = true;
    this.lifecycleUnbind?.();
    this.lifecycleUnbind = undefined;
    this.eventSinkUnbind?.();
    this.eventSinkUnbind = undefined;
    const handle = this.handle;
    this.handle = undefined;
    if (handle) {
      try {
        this.runtime.close(handle);
      } catch (err) {
        if (!(err instanceof AIMError && err.code === ErrorCode.NotInitialized)) throw err;
      }
    }
    if (this.media) {
      await this.media.dispose();
      this.media = undefined;
    }
    this.runtime.setEngineHandler(undefined);
    this.events.clear();
    if (this.ownsRuntime) {
      this.runtime.dispose();
    }
  }

  private async call<T>(method: string, args: Record<string, unknown> = {}): Promise<T> {
    if (!this.handle) {
      throw new AIMError(ErrorCode.NotInitialized, "not_initialized", "call initialize() before login/IM/RTC");
    }
    const raw = await this.runtime.call(this.handle, method, args);
    if (!raw) return {} as T;
    return JSON.parse(raw) as T;
  }

  private emitMediaEvent(evt: Record<string, unknown>): void {
    if (!this.handle) return;
    try {
      this.runtime.engineEvent(this.handle, evt);
    } catch {
      // 媒体事件回灌失败不影响 JS 侧继续运行；Core 会以超时/未连接报错。
    }
  }
}

/** 公开用户名状态（set=false 表示未设置）。 */
export interface AIMUserNameState {
  userName: string;
  set: boolean;
  normalized?: string;
}

/** 用户名可用性检查结果。 */
export interface AIMUserNameCheck {
  available: boolean;
  reason: string;
  normalized?: string;
}

/** 用户名精确搜索结果（只含公开字段）。 */
export interface AIMUserNameSearchResult {
  found: boolean;
  user?: {
    userID: string;
    nickname?: string;
    faceURL?: string;
    ex?: string;
    userName?: string;
  };
}