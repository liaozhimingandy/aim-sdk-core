import { Room, RoomEvent, Track } from "livekit-client";
import type { AIMClient, AIMEngineCommand } from "./client";

/**
 * RN 侧 LiveKit 媒体宿主：接收 Go Core 的媒体命令并执行，结果回灌 Core。
 *
 * 依赖 @livekit/react-native 的 registerGlobals()（在 App 启动时调用一次），
 * 本类只使用 livekit-client 的 Room，避免重复初始化原生 WebRTC。
 */
export class AIMLiveKitMedia {
  private room?: Room;
  private unsubscribe?: () => void;
  private quality = "medium";

  constructor(private readonly client: AIMClient) {}

  start(): void {
    this.unsubscribe = this.client.onEngineCommand((command, reply) => {
      void this.handle(command, reply);
    });
  }

  stop(): void {
    this.unsubscribe?.();
    this.unsubscribe = undefined;
  }

  private async handle(
    command: AIMEngineCommand,
    reply: (result: Record<string, unknown>, error?: string) => void,
  ): Promise<void> {
    try {
      const result = await this.dispatch(command);
      reply(result ?? {});
    } catch (error) {
      reply({}, error instanceof Error ? error.message : String(error));
    }
  }

  private async dispatch(command: AIMEngineCommand): Promise<Record<string, unknown>> {
    const p = command.params as Record<string, any>;
    switch (command.method) {
      case "connect": {
        const room = new Room({ adaptiveStream: true, dynacast: true });
        this.room = room;
        room.on(RoomEvent.Connected, () => this.emit({ kind: "connected" }));
        room.on(RoomEvent.Reconnecting, () => this.emit({ kind: "reconnecting" }));
        room.on(RoomEvent.Reconnected, () => this.emit({ kind: "connected" }));
        room.on(RoomEvent.Disconnected, () => this.emit({ kind: "disconnected" }));
        room.on(RoomEvent.ParticipantConnected, (participant) =>
          this.emit({ kind: "participantJoined", identity: participant.identity }),
        );
        room.on(RoomEvent.ParticipantDisconnected, (participant) =>
          this.emit({ kind: "participantLeft", identity: participant.identity }),
        );
        room.on(RoomEvent.TrackSubscribed, (track, publication, participant) => {
          if (publication.source === Track.Source.Microphone) {
            const element = track.attach();
            element.autoplay = true;
            this.emit({ kind: "audioTrackSubscribed", trackSID: track.sid, identity: participant.identity });
          }
        });
        await room.connect(p.url, p.token);
        this.emit({ kind: "connected" });
        return {};
      }
      case "disconnect":
        await this.room?.disconnect();
        await this.room?.removeAllListeners();
        this.room = undefined;
        this.emit({ kind: "disconnected" });
        return {};
      case "publishAudio":
        await this.requireRoom().localParticipant.setMicrophoneEnabled(true);
        return {};
      case "publishVideo":
        await this.requireRoom().localParticipant.setCameraEnabled(true);
        return {};
      case "setMicrophoneEnabled":
        await this.requireRoom().localParticipant.setMicrophoneEnabled(Boolean(p.enabled));
        return {};
      case "setCameraEnabled":
        await this.requireRoom().localParticipant.setCameraEnabled(Boolean(p.enabled));
        return {};
      case "setSpeakerEnabled":
        // RN 侧扬声器路由由 react-native-audio 或平台设置控制；此处仅记录。
        return {};
      case "switchCamera":
        const room = this.requireRoom() as unknown as {
          switchCamera?: () => Promise<void>;
          localParticipant?: { switchCamera?: () => Promise<void> };
        };
        const fn = room.switchCamera ?? room.localParticipant?.switchCamera;
        if (fn) await fn.call(room.switchCamera ? room : room.localParticipant);
        return {};
      case "setVideoQuality":
        this.quality = String(p.quality ?? "medium");
        return {};
      case "setAudioOutputDevice":
        return {};
      case "subscribeTrack": {
        const trackSID = String(p.trackSID ?? "");
        const publication = this.findPublication(trackSID);
        await publication?.setSubscribed(true);
        return {};
      }
      case "unsubscribeTrack": {
        const trackSID = String(p.trackSID ?? "");
        const publication = this.findPublication(trackSID);
        await publication?.setSubscribed(false);
        return {};
      }
      case "devices":
        return { devices: [] };
      default:
        throw new Error(`unknown media command: ${command.method}`);
    }
  }

  private findPublication(trackSID: string) {
    const room = this.room;
    if (!room) return undefined;
    for (const participant of room.remoteParticipants.values()) {
      for (const publication of participant.trackPublications.values()) {
        if (publication.trackSid === trackSID) return publication;
      }
    }
    return undefined;
  }

  private requireRoom(): Room {
    if (!this.room) throw new Error("media not connected");
    return this.room;
  }

  private emit(event: Record<string, unknown>): void {
    this.client.sendEngineEvent(event);
  }

  get videoQuality(): string {
    return this.quality;
  }
}
