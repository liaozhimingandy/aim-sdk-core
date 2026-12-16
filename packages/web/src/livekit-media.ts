/**
 * LiveKit 媒体适配：把 Core 下发的媒体命令翻译成 livekit-client 调用。
 *
 * 边界：
 *  - Go Core 只下发命令并接收事件，不碰 WebRTC；
 *  - 浏览器里绝不使用 API Secret：token 一律由服务端签发（Core 的 connect 命令携带）；
 *  - livekit-client 通过动态 import 加载，未安装时给出明确错误而不是静默降级。
 */

export interface LiveKitParticipantLike {
  identity: string;
  sid?: string;
  setMicrophoneEnabled?(enabled: boolean): Promise<unknown>;
  setCameraEnabled?(enabled: boolean): Promise<unknown>;
  setVideoQuality?(quality: unknown): Promise<unknown>;
}

export interface LiveKitRoomLike {
  connect(url: string, token: string): Promise<unknown>;
  disconnect(): Promise<void> | void;
  on(event: string, handler: (...args: any[]) => void): unknown;
  off?(event: string, handler?: (...args: any[]) => void): unknown;
  localParticipant: LiveKitParticipantLike;
  remoteParticipants?: Map<string, LiveKitParticipantLike & {
    trackPublications?: Map<string, { trackSid?: string; track?: { kind?: string; attach?: () => unknown } }>;
  }>;
}

export interface LiveKitModuleLike {
  Room: new (options?: Record<string, unknown>) => LiveKitRoomLike;
  RoomEvent: Record<string, string>;
}

export type MediaEventSink = (event: Record<string, unknown>) => void;

export interface LiveKitEngineOptions {
  /** 注入 livekit-client 模块（测试用替身或宿主自带实例）。 */
  module?: LiveKitModuleLike;
  /** 媒体事件回灌给 Core（connected/trackSubscribed/disconnected 等）。 */
  onEvent: MediaEventSink;
  /** 动态 import 失败时的兜底提示。 */
  moduleLoader?: () => Promise<LiveKitModuleLike>;
  /**
   * 自动把远端音频轨道挂到页面（默认关闭，宿主通常自行渲染）。
   * 打开后可验证浏览器真实播放进度（currentTime 前进），用于 E2E。
   */
  attachAudio?: boolean;
  /** 自动挂载远端视频轨道（默认关闭；用于验证真实渲染）。 */
  attachVideo?: boolean;
}

/** Core `platform.remoteEngine` 的命令集合（与 platform.go 一一对应）。 */
export type MediaCommand = (
  method: string,
  params: Record<string, unknown>,
) => Promise<Record<string, unknown> | void>;

export class LiveKitMediaEngine {
  private room?: LiveKitRoomLike;
  private readonly options: LiveKitEngineOptions;
  private listeners: Array<{ event: string; handler: (...args: any[]) => void }> = [];
  private mediaElements: Array<{ track: { kind?: string }; element: HTMLMediaElement; kind: string }> = [];
  private eventCounts: Record<string, number> = {};

  constructor(options: LiveKitEngineOptions) {
    this.options = options;
  }

  /** 返回可直接交给 AIMClient 的命令处理器。 */
  get handler(): MediaCommand {
    return (method, params) => this.dispatch(method, params);
  }

  async dispose(): Promise<void> {
    const room = this.room;
    this.room = undefined;
    this.detachListeners();
    this.detachMedia();
    if (room) {
      try {
        await room.disconnect();
      } catch {
        // 关闭链路的异常不应掩盖主流程错误。
      }
    }
  }

  /** 移除挂载的远端音频元素（unmount 时调用，避免页面残留媒体）。 */
  private detachMedia(): void {
    for (const { element } of this.mediaElements) {
      try {
        element.pause?.();
        element.removeAttribute?.("src");
        element.remove?.();
      } catch {
        // 元素已被宿主移除时忽略。
      }
    }
    this.mediaElements = [];
  }

  private async dispatch(method: string, params: Record<string, unknown>): Promise<Record<string, unknown> | void> {
    switch (method) {
      case "connect": {
        const lk = await this.loadModule();
        await this.ensureRoom(lk);
        const room = this.room!;
        const url = String(params.url ?? "");
        const token = String(params.token ?? "");
        if (!url || !token) throw new Error("livekit: connect requires url and token");
        this.options.onEvent({ kind: "connecting" });
        await room.connect(url, token);
        return { ok: true };
      }
      case "disconnect": {
        const room = this.room;
        this.room = undefined;
        this.detachListeners();
        if (room) await room.disconnect();
        this.options.onEvent({ kind: "disconnected", reason: "local" });
        return { ok: true };
      }
      case "publishAudio":
      case "setMicrophoneEnabled": {
        const room = await this.requireRoom();
        await room.localParticipant.setMicrophoneEnabled?.(Boolean(params.enabled));
        return { ok: true };
      }
      case "publishVideo":
      case "setCameraEnabled": {
        const room = await this.requireRoom();
        await room.localParticipant.setCameraEnabled?.(Boolean(params.enabled));
        return { ok: true };
      }
      case "setSpeakerEnabled": {
        // 浏览器通过音量/静音实现，扬声器开关是宿主 UI 语义。
        const enabled = Boolean(params.enabled);
        if (typeof globalThis !== "undefined") {
          const g = globalThis as unknown as { __aimSpeakerEnabled?: boolean };
          g.__aimSpeakerEnabled = enabled;
        }
        return { ok: true };
      }
      case "switchCamera": {
        // 浏览器没有摄像头方向概念：返回明确结果，由 Core 决定是否提示“不支持”。
        return { ok: true, supported: false };
      }
      case "setVideoQuality": {
        const room = await this.requireRoom();
        await room.localParticipant.setVideoQuality?.(params.quality);
        return { ok: true };
      }
      case "setAudioOutputDevice": {
        // 浏览器使用 setSinkId；底层由宿主在播放元素上设置。
        return { ok: true, deviceID: params.deviceID ?? "" };
      }
      case "devices": {
        const devices = await listDevices();
        return { devices };
      }
      case "subscribeTrack":
      case "unsubscribeTrack": {
        // livekit-client 默认自动订阅远端轨道，这里只记录 SID，供宿主渲染使用。
        return { ok: true, trackSID: params.trackSID ?? "" };
      }
      default:
        throw new Error(`livekit: unsupported media command ${method}`);
    }
  }

  /**
   * 媒体诊断（E2E / 运维用）：房间连接态、参与者、轨道与 RTP 统计。
   *
   * 只读，不改变媒体状态；用于区分「信令连接」「ICE 连接」「轨道发布/订阅」
   * 「真实媒体流动（RTP 包/字节）」这几个不同层级，避免用 connected 冒充通话成功。
   */
  async stats(): Promise<Record<string, unknown>> {
    const room = this.room as unknown as {
      state?: string;
      name?: string;
      localParticipant?: unknown;
      remoteParticipants?: Map<string, unknown>;
    };
    if (!this.room) return { room: "absent" };
    const participants: Array<Record<string, unknown>> = [];
    const describe = async (p: unknown, local: boolean) => {
      const participant = p as {
        identity?: string;
        sid?: string;
        trackPublications?: Map<string, { track?: unknown; source?: string; isMuted?: boolean; isSubscribed?: boolean }>;
      };
      const tracks: Array<Record<string, unknown>> = [];
      for (const [sid, pub] of participant.trackPublications ?? []) {
        tracks.push({
          sid,
          source: pub.source ?? "",
          muted: Boolean(pub.isMuted),
          subscribed: Boolean(pub.isSubscribed),
        });
      }
      participants.push({ identity: participant.identity ?? "", sid: participant.sid ?? "", local, tracks });
    };
    if (room.localParticipant) await describe(room.localParticipant, true);
    for (const [, p] of room.remoteParticipants ?? []) await describe(p, false);
    return {
      room: room.name ?? "",
      state: room.state ?? "",
      participants,
      transport: await this.transportStats(),
      audio: this.mediaStatus("audio"),
      video: this.mediaStatus("video"),
      events: this.eventCounts,
    };
  }

  /** 从房间参与者列表挂载远端音视频（不依赖 TrackSubscribed 回调参数形态）。 */
  private attachRemoteAudio(): void {
    if ((!this.options.attachAudio && !this.options.attachVideo) || !this.room) return;
    for (const [, participant] of this.room.remoteParticipants ?? []) {
      for (const [, pub] of participant.trackPublications ?? []) {
        const track = pub.track;
        if (!track || typeof track.attach !== "function") continue;
        const kind = String(track.kind ?? "");
        if (kind === "audio" && !this.options.attachAudio) continue;
        if (kind === "video" && !this.options.attachVideo) continue;
        if (kind !== "audio" && kind !== "video") continue;
        if (this.mediaElements.some((a) => a.track === track)) continue;
        try {
          const element = track.attach() as HTMLMediaElement;
          element.autoplay = true;
          element.setAttribute("data-aim-track", String(pub.trackSid ?? ""));
          element.style.display = "none";
          if (typeof document !== "undefined") {
            element.muted = kind === "video";
            document.body?.appendChild(element);
          }
          this.mediaElements.push({ track, element, kind });
        } catch {
          // 宿主浏览器禁止自动播放时保留订阅态，播放验证由调用方判定。
        }
      }
    }
  }

  /** 远端媒体元素播放状态：用于验证 Playback/Rendering，而不只是 Track Subscribed。 */
  private mediaStatus(kind?: string): Record<string, unknown> {
    const selected = kind ? this.mediaElements.filter((m) => m.kind === kind) : this.mediaElements;
    const elements = selected.map(({ element }) => ({
      currentTime: Number(element.currentTime ?? 0),
      paused: Boolean(element.paused),
      readyState: Number(element.readyState ?? 0),
      volume: Number(element.volume ?? 1),
      videoWidth: Number((element as HTMLVideoElement).videoWidth ?? 0),
      videoHeight: Number((element as HTMLVideoElement).videoHeight ?? 0),
    }));
    return {
      elements: elements.length,
      playedSeconds: elements.reduce((acc, e) => acc + e.currentTime, 0),
      paused: elements.length === 0 ? true : elements.every((e) => e.paused),
      detail: elements,
    };
  }

  /** 从 LiveKit 引擎的 RTCPeerConnection 读取 RTP 统计（inbound/outbound）。 */
  private async transportStats(): Promise<Record<string, unknown>> {
    const engine = (this.room as unknown as { engine?: unknown })?.engine as
      | {
          pcManager?: {
            publisher?: { pc?: RTCPeerConnection };
            subscriber?: { pc?: RTCPeerConnection };
          };
        }
      | undefined;
    const out: Record<string, unknown> = {};
    const collect = async (name: string, pc?: RTCPeerConnection) => {
      if (!pc || typeof pc.getStats !== "function") return;
      try {
        const report = await pc.getStats();
        const rows: Array<Record<string, unknown>> = [];
        const types: Record<string, number> = {};
        report.forEach((entry) => {
          const e = entry as unknown as Record<string, unknown>;
          types[String(e.type)] = (types[String(e.type)] ?? 0) + 1;
          if (e.type !== "inbound-rtp" && e.type !== "outbound-rtp" && e.type !== "candidate-pair") return;
          if (e.type === "candidate-pair" && e.nominated !== true) return;
          rows.push({
            type: e.type,
            kind: e.kind ?? e.mediaType ?? "",
            packets: e.packetsReceived ?? e.packetsSent ?? 0,
            bytes: e.bytesReceived ?? e.bytesSent ?? 0,
            jitter: e.jitter ?? null,
            frames: e.framesDecoded ?? e.framesEncoded ?? null,
            state: e.state ?? "",
          });
        });
        out[name] = rows;
        out[name + "Types"] = types;
      } catch (err) {
        out[name] = { error: String(err) };
      }
    };
    await collect("publisher", engine?.pcManager?.publisher?.pc);
    await collect("subscriber", engine?.pcManager?.subscriber?.pc);
    return out;
  }

  private async requireRoom(): Promise<LiveKitRoomLike> {
    if (this.room) return this.room;
    const lk = await this.loadModule();
    await this.ensureRoom(lk);
    return this.room!;
  }

  private async ensureRoom(lk: LiveKitModuleLike): Promise<void> {
    if (this.room) return;
    const room = new lk.Room({ adaptiveStream: true, dynacast: true });
    this.bindRoomEvents(room, lk);
    this.room = room;
  }

  private bindRoomEvents(room: LiveKitRoomLike, lk: LiveKitModuleLike): void {
    const emit = this.options.onEvent;
    const ev = lk.RoomEvent;
    const bind = (event: string | undefined, kind: string) => {
      if (!event) return;
      const handler = (payload: any) => {
        this.eventCounts[kind] = (this.eventCounts[kind] ?? 0) + 1;
        if (kind === "participant") {
          this.attachRemoteAudio();
          emit({ kind: "participant", participant: { userID: payload?.identity ?? "", identity: payload?.identity ?? "" } });
          return;
        }
        if (kind === "trackSubscribed") {
          this.attachRemoteAudio();
          emit({
            kind: "trackSubscribed",
            trackSID: payload?.track?.sid ?? "",
            participant: { identity: payload?.participant?.identity ?? "", userID: payload?.participant?.identity ?? "" },
          });
          return;
        }
        if (kind === "trackUnsubscribed") {
          emit({ kind: "trackUnsubscribed", trackSID: payload?.track?.sid ?? "" });
          return;
        }
        if (kind === "disconnected") {
          emit({ kind: "disconnected", reason: String(payload ?? "server") });
          return;
        }
        this.attachRemoteAudio();
        emit({ kind });
      };
      room.on(event, handler);
      this.listeners.push({ event, handler });
    };
    bind(ev.Connected, "connected");
    bind(ev.Reconnecting, "reconnecting");
    bind(ev.Reconnected, "connected");
    bind(ev.Disconnected, "disconnected");
    bind(ev.ParticipantConnected, "participant");
    bind(ev.ParticipantDisconnected, "participantLeft");
    bind(ev.TrackSubscribed, "trackSubscribed");
    bind(ev.TrackUnsubscribed, "trackUnsubscribed");
  }

  private detachListeners(): void {
    const off = this.room?.off?.bind(this.room);
    for (const l of this.listeners) off?.(l.event, l.handler);
    this.listeners = [];
  }

  private async loadModule(): Promise<LiveKitModuleLike> {
    if (this.options.module) return this.options.module;
    const loader =
      this.options.moduleLoader ??
      (async () => (await import("livekit-client" as string)) as unknown as LiveKitModuleLike);
    const mod = await loader();
    this.options.module = mod;
    return mod;
  }
}

async function listDevices(): Promise<Array<Record<string, string>>> {
  const media = (globalThis as unknown as { navigator?: { mediaDevices?: { enumerateDevices(): Promise<Array<{ deviceId: string; label: string; kind: string }>> } } })
    .navigator?.mediaDevices;
  if (!media?.enumerateDevices) return [];
  const list = await media.enumerateDevices();
  return list.map((d) => ({ deviceID: d.deviceId, label: d.label, kind: d.kind }));
}
