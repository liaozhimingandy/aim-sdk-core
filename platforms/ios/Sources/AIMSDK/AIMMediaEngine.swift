import AVFoundation
import CAIM
import Foundation

#if canImport(LiveKit)
import LiveKit
#endif

/// LiveKit 媒体引擎：执行 Go Core 下发的媒体命令，并把 LiveKit 事件回灌给 Core。
///
/// 分工：
///   - Go Core 决定什么时候建连、publish 什么、切哪路摄像头；
///   - Swift 层用官方 LiveKit SDK 真正采集/渲染/播放，并管理 AVAudioSession。
public final class AIMMediaEngine: NSObject, @unchecked Sendable {
    public private(set) var room: AnyObject?
    /// 由 AIMCore.setMediaEngine 注入，用于把媒体事件回灌到正确的 Core 句柄。
    var coreHandle: String?
    private var currentRoomName = ""

    #if canImport(LiveKit)
    private var lkRoom: Room?
    #endif

    /// App 侧必须能自行创建引擎实例再交给 `AIMClient.setMediaEngine(_:)`；
    /// NSObject 在 Swift 里若不显式声明 init，跨模块调用方无法构造。
    public override init() {
        super.init()
    }

    /// 供 AIMCore 注册的命令处理函数。
    func handleCommand(cmdID: Int, method: String, paramsJSON: String, reply: @escaping (String?, String?) -> Void) {
        let params = (try? JSONSerialization.jsonObject(with: Data(paramsJSON.utf8))) as? [String: Any] ?? [:]
        Task {
            do {
                let result = try await execute(method: method, params: params)
                reply(result, nil)
            } catch {
                reply("{}", (error as? AIMError)?.description ?? error.localizedDescription)
            }
        }
    }

    private func execute(method: String, params: [String: Any]) async throws -> String {
        switch method {
        case "connect":
            try await connect(params)
        case "disconnect":
            await disconnect()
        case "publishAudio":
            try await setMicrophone(true)
        case "publishVideo":
            try await setCamera(true)
        case "setMicrophoneEnabled":
            try await setMicrophone(params["enabled"] as? Bool ?? false)
        case "setCameraEnabled":
            try await setCamera(params["enabled"] as? Bool ?? false)
        case "setSpeakerEnabled":
            try setSpeaker(params["enabled"] as? Bool ?? false)
        case "switchCamera":
            try await switchCamera()
        case "setVideoQuality":
            try setVideoQuality(params["quality"] as? String ?? "medium")
        case "setAudioOutputDevice":
            try setAudioOutput(params["deviceID"] as? String)
        case "subscribeTrack":
            try await subscribe(trackSID: params["trackSID"] as? String)
        case "unsubscribeTrack":
            try await unsubscribe(trackSID: params["trackSID"] as? String)
        case "devices":
            return try devicesJSON()
        default:
            throw AIMError(code: AIMErrorCode.unknownMethod.rawValue, kind: "unknown_method", message: method)
        }
        return "{}"
    }

    // MARK: - LiveKit

    private func connect(_ params: [String: Any]) async throws {
        guard let urlString = params["url"] as? String, let url = URL(string: urlString),
              let token = params["token"] as? String
        else {
            throw AIMError(code: AIMErrorCode.rtcInvalidArgs.rawValue, kind: "rtc_invalid_args", message: "connect requires url and token")
        }
        #if canImport(LiveKit)
        let room = Room()
        lkRoom = room
        self.room = room
        room.add(delegate: self)
        try await room.connect(url: url.absoluteString, token: token)
        currentRoomName = params["roomName"] as? String ?? ""
        emit(kind: "connected")
        #else
        throw AIMError(code: AIMErrorCode.engineNotReady.rawValue, kind: "rtc_engine_not_ready", message: "LiveKit not linked")
        #endif
    }

    private func disconnect() async {
        #if canImport(LiveKit)
        if let room = lkRoom {
            await room.disconnect()
            room.remove(delegate: self)
            emit(kind: "disconnected")
        }
        lkRoom = nil
        room = nil
        #endif
        deactivateAudioSession()
    }

    private func setMicrophone(_ enabled: Bool) async throws {
        #if canImport(LiveKit)
        guard let room = lkRoom else { throw notConnected() }
        try await room.localParticipant.setMicrophone(enabled: enabled)
        #endif
    }

    private func setCamera(_ enabled: Bool) async throws {
        #if canImport(LiveKit)
        guard let room = lkRoom else { throw notConnected() }
        try await room.localParticipant.setCamera(enabled: enabled)
        #endif
    }

    private func switchCamera() async throws {
        #if canImport(LiveKit)
        guard let room = lkRoom else { throw notConnected() }
        guard let publication = room.localParticipant.trackPublications.values.first(where: { $0.source == .camera }),
              let track = publication.track as? LocalVideoTrack,
              let capturer = track.capturer as? CameraCapturer
        else { throw notConnected() }
        _ = try await capturer.switchCameraPosition()
        #endif
    }

    private func subscribe(trackSID: String?) async throws {
        #if canImport(LiveKit)
        guard let room = lkRoom, let sid = trackSID else { throw notConnected() }
        if let publication = room.remoteParticipants.values
            .flatMap({ $0.trackPublications.values })
            .compactMap({ $0 as? RemoteTrackPublication })
            .first(where: { $0.sid.stringValue == sid })
        {
            try await publication.set(subscribed: true)
        }
        #endif
    }

    private func unsubscribe(trackSID: String?) async throws {
        #if canImport(LiveKit)
        guard let room = lkRoom, let sid = trackSID else { throw notConnected() }
        if let publication = room.remoteParticipants.values
            .flatMap({ $0.trackPublications.values })
            .compactMap({ $0 as? RemoteTrackPublication })
            .first(where: { $0.sid.stringValue == sid })
        {
            try await publication.set(subscribed: false)
        }
        #endif
    }

    // MARK: - 音频会话

    private func setSpeaker(_ enabled: Bool) throws {
        #if os(iOS)
        let session = AVAudioSession.sharedInstance()
        try session.setCategory(.playAndRecord, mode: .voiceChat, options: [.defaultToSpeaker, .allowBluetooth])
        try session.overrideOutputAudioPort(enabled ? .speaker : .none)
        try session.setActive(true)
        #else
        _ = enabled
        #endif
    }

    private func setAudioOutput(_ deviceID: String?) throws {
        #if os(iOS)
        guard let deviceID else { return }
        let session = AVAudioSession.sharedInstance()
        if let port = session.availableInputs?.first(where: { $0.uid == deviceID }) {
            try session.setPreferredInput(port)
        }
        #else
        _ = deviceID
        #endif
    }

    /// 通话结束必须显式停用，避免后台残留无效音频会话。
    public func deactivateAudioSession() {
        #if os(iOS)
        try? AVAudioSession.sharedInstance().setActive(false, options: [.notifyOthersOnDeactivation])
        #endif
    }

    private func setVideoQuality(_ quality: String) throws {
        #if canImport(LiveKit)
        // LiveKit Swift 通过 VideoPublishOptions 控制编码档位；这里只保存偏好，
        // 实际 publish 时由上层把 quality 映射到 dimensions/bitrate。
        UserDefaults.standard.set(quality, forKey: "aim.videoQuality")
        #endif
    }

    private func devicesJSON() throws -> String {
        var list: [[String: String]] = []
        #if os(iOS)
        let session = AVAudioSession.sharedInstance()
        if let inputs = session.availableInputs {
            for port in inputs {
                list.append(["deviceID": port.uid, "label": port.portName, "kind": "audioinput"])
            }
        }
        if let outputs = session.currentRoute.outputs.first {
            list.append(["deviceID": outputs.uid, "label": outputs.portName, "kind": "audiooutput"])
        }
        #endif
        let data = try JSONSerialization.data(withJSONObject: ["devices": list])
        return String(decoding: data, as: UTF8.self)
    }

    private func notConnected() -> AIMError {
        AIMError(code: AIMErrorCode.mediaNotConnected.rawValue, kind: "rtc_media_not_connected", message: "media not connected")
    }

    // MARK: - 事件回灌

    private func emit(kind: String, participant: [String: Any]? = nil, trackSID: String? = nil, reason: String? = nil) {
        var obj: [String: Any] = ["kind": kind]
        if let participant { obj["participant"] = participant }
        if let trackSID { obj["trackSID"] = trackSID }
        if let reason { obj["reason"] = reason }
        guard let handle = coreHandle, let data = try? JSONSerialization.data(withJSONObject: obj) else { return }
        let json = String(decoding: data, as: UTF8.self)
        json.withCString { ev in handle.withCString { h in _ = aim_unified_engine_event(h, ev) } }
    }
}

#if canImport(LiveKit)
extension AIMMediaEngine: RoomDelegate {
    public func room(_ room: Room, didUpdateConnectionState state: ConnectionState, from oldState: ConnectionState) {
        switch state {
        case .connected: emit(kind: "connected")
        case .connecting: emit(kind: "connecting")
        case .reconnecting: emit(kind: "reconnecting")
        case .disconnected: emit(kind: "disconnected")
        default: break
        }
    }

    public func room(_ room: Room, didFailToConnectWithError error: LiveKitError?) {
        emit(kind: "failed", reason: error?.localizedDescription)
    }

    public func room(_ room: Room, participant: RemoteParticipant, didPublishTrack publication: RemoteTrackPublication) {
        emit(kind: "trackPublished", participant: ["userID": participant.identity?.stringValue ?? ""], trackSID: publication.sid.stringValue)
    }
}
#endif
