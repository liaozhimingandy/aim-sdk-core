import CAIM
import Foundation
import React
import AIMSDK

/// React Native 原生模块（iOS）：把 JS 的 open/call/close 转到 AIMSDK。
///
/// 媒体命令通过 "AIMEngineCommand" 事件交给 JS 侧 @livekit/react-native 执行，
/// 再由 engineReply 回灌，保持「Go Core 不做媒体」的分工。
@objc(AimSdk)
final class AimSdk: RCTEventEmitter {
    private var cores: [String: AIMCore] = [:]
    private var tasks: [String: Task<Void, Never>] = [:]
    private let lock = NSLock()

    override static func requiresMainQueueSetup() -> Bool { false }

    override func supportedEvents() -> [String]! { ["AIMEvent", "AIMEngineCommand"] }

    @objc(open:resolver:rejecter:)
    func open(
        _ configJSON: String,
        resolver resolve: @escaping RCTPromiseResolveBlock,
        rejecter reject: @escaping RCTPromiseRejectBlock
    ) {
        guard let data = configJSON.data(using: .utf8),
              let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any]
        else {
            reject("AIM_BAD_CONFIG", "config is not valid JSON", nil)
            return
        }
        let config = AIMConfig(
            apiURL: obj["apiUrl"] as? String ?? "",
            wsURL: obj["wsUrl"] as? String ?? "",
            platformID: Int32((obj["platformID"] as? NSNumber)?.intValue ?? 5),
            systemType: obj["systemType"] as? String ?? "ReactNative",
            deviceID: obj["deviceID"] as? String,
            dataDir: obj["dataDir"] as? String,
            logLevel: (obj["logLevel"] as? NSNumber)?.intValue,
            logToStdout: obj["logToStdout"] as? Bool ?? false,
            engine: obj["engine"] as? String ?? "remote"
        )
        do {
            let core = try AIMCore.open(config)
            lock.lock()
            cores[core.handle] = core
            lock.unlock()

            // 事件桥：Core 事件 → JS 事件（带 handle）。
            let task = Task { [weak self] in
                guard let self else { return }
                for await event in core.events {
                    var payload: [String: Any] = [
                        "protocol": event.protocolVersion,
                        "handle": event.handle,
                        "seq": event.seq,
                        "category": event.category,
                        "type": event.type,
                        "key": event.key,
                        "at": event.at,
                    ]
                    if let payloadData = event.payloadJSON,
                       let payloadObject = try? JSONSerialization.jsonObject(with: payloadData) {
                        payload["payload"] = payloadObject
                    }
                    if let json = try? JSONSerialization.data(withJSONObject: payload) {
                        self.sendEvent(withName: "AIMEvent", body: String(decoding: json, as: UTF8.self))
                    }
                }
            }
            lock.lock(); tasks[core.handle] = task; lock.unlock()

            let result: [String: Any] = ["ok": true, "handle": core.handle, "protocol": AIMProtocol.version]
            resolve(try? JSONSerialization.data(withJSONObject: result).map { String(decoding: $0, as: UTF8.self) })
        } catch let error as AIMError {
            reject(String(error.code), error.message, nil)
        } catch {
            reject("AIM_OPEN_FAILED", error.localizedDescription, nil)
        }
    }

    @objc(call:method:argsJSON:resolver:rejecter:)
    func call(
        _ handle: String,
        method: String,
        argsJSON: String,
        resolver resolve: @escaping RCTPromiseResolveBlock,
        rejecter reject: @escaping RCTPromiseRejectBlock
    ) {
        lock.lock()
        let core = cores[handle]
        lock.unlock()
        guard let core else {
            reject("4002", "unknown handle: \(handle)", nil)
            return
        }
        let args = (try? JSONSerialization.jsonObject(with: Data(argsJSON.utf8))) as? [String: Any] ?? [:]
        Task {
            do {
                let data = try await core.callRaw(method, args: args)
                resolve(String(decoding: data, as: UTF8.self))
            } catch let error as AIMError {
                reject(String(error.code), error.message, error)
            } catch {
                reject("4099", error.localizedDescription, nil)
            }
        }
    }

    @objc(close:resolver:rejecter:)
    func close(
        _ handle: String,
        resolver resolve: @escaping RCTPromiseResolveBlock,
        rejecter reject: @escaping RCTPromiseRejectBlock
    ) {
        lock.lock()
        let core = cores.removeValue(forKey: handle)
        let task = tasks.removeValue(forKey: handle)
        lock.unlock()
        task?.cancel()
        guard let core else { resolve(nil); return }
        try? core.close()
        resolve(nil)
    }

    @objc(engineEvent:eventJSON:)
    func engineEvent(_ handle: String, eventJSON: String) {
        lock.lock()
        let core = cores[handle]
        lock.unlock()
        guard let core else { return }
        let json = eventJSON.withCString { ev in
            handle.withCString { h in
                aim_unified_engine_event(h, ev)
            }
        }
        if let json { free(json) }
    }

    @objc(engineReply:resultJSON:errMsg:)
    func engineReply(_ cmdId: NSNumber, resultJSON: String, errMsg: String?) {
        aim_unified_engine_reply(cmdId.int32Value, resultJSON, errMsg)
    }
}
