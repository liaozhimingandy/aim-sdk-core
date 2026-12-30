import AVFoundation
import Foundation

#if canImport(UIKit)
import UIKit
#endif

/// 应用生命周期：前后台切换、通话结束后的音频会话清理。
///
/// 原则：
///   - 通话中保持 AVAudioSession active，退到后台不主动断麦（由业务决定）；
///   - 通话终止事件到达时停用音频会话，避免后台残留无效会话；
///   - 进入后台自动关摄像头（隐私），回到前台按业务开关恢复。
public final class AIMLifecycle: @unchecked Sendable {
    public static let shared = AIMLifecycle()

    private weak var client: AIMClient?
    private var observers: [NSObjectProtocol] = []
    private var cameraWasOn = false

    private init() {}

    public func install(client: AIMClient) {
        uninstall()
        self.client = client
        #if canImport(UIKit)
        let center = NotificationCenter.default
        observers.append(center.addObserver(
            forName: UIApplication.didEnterBackgroundNotification, object: nil, queue: .main
        ) { [weak self] _ in
            self?.enterBackground()
        })
        observers.append(center.addObserver(
            forName: UIApplication.willEnterForegroundNotification, object: nil, queue: .main
        ) { [weak self] _ in
            self?.enterForeground()
        })
        #endif
        // 通话终止：call.ended / rtc.group.ended 等事件统一收口音频会话。
        _ = client.on("rtc.") { [weak self] event in
            guard let self else { return }
            if event.type.contains("ended") || event.type.contains("terminated") {
                self.mediaEngine?.deactivateAudioSession()
            }
        }
    }

    public func uninstall() {
        let center = NotificationCenter.default
        observers.forEach { center.removeObserver($0) }
        observers.removeAll()
        client = nil
    }

    private var mediaEngine: AIMMediaEngine? { client?.mediaEngine }

    private func enterBackground() {
        if let client {
            Task { try? await client.setBackgroundStatus(true) }
        }
        guard let engine = mediaEngine, engine.room != nil else { return }
        cameraWasOn = true
        Task { try? await client?.media.camera(enabled: false) }
    }

    private func enterForeground() {
        if let client {
            Task { try? await client.setBackgroundStatus(false) }
        }
        guard cameraWasOn else { return }
        cameraWasOn = false
        Task { try? await client?.media.camera(enabled: true) }
    }
}
