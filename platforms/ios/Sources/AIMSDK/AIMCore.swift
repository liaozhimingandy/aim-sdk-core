import CAIM
import Foundation

/// AIM 初始化配置。字段与 Go `unified.Config` 一致（JSON key 见 `json` 映射）。
public struct AIMConfig: Sendable {
    public var apiURL: String
    public var wsURL: String
    public var platformID: Int32
    public var systemType: String
    public var deviceID: String?
    public var dataDir: String?
    public var logLevel: Int?
    public var logToStdout: Bool
    /// "remote" 表示媒体由平台（LiveKit）执行；"none" 表示纯 IM。
    public var engine: String
    /// 可选的自定义根证书 PEM；私有 CA 场景下由 App 内置根证书传入，系统 CA 仍然有效。
    public var tlsCaPem: String?

    public init(
        apiURL: String,
        wsURL: String,
        platformID: Int32 = 5,
        systemType: String = "iOS",
        deviceID: String? = nil,
        dataDir: String? = nil,
        logLevel: Int? = nil,
        logToStdout: Bool = false,
        engine: String = "remote",
        tlsCaPem: String? = nil
    ) {
        self.apiURL = apiURL
        self.wsURL = wsURL
        self.platformID = platformID
        self.systemType = systemType
        self.deviceID = deviceID
        self.dataDir = dataDir
        self.logLevel = logLevel
        self.logToStdout = logToStdout
        self.engine = engine
        self.tlsCaPem = tlsCaPem
    }

    func jsonObject() -> [String: Any] {
        var obj: [String: Any] = [
            "apiUrl": apiURL,
            "wsUrl": wsURL,
            "platformID": Int(platformID),
            "systemType": systemType,
            "logToStdout": logToStdout,
            "engine": engine,
        ]
        if let deviceID { obj["deviceID"] = deviceID }
        if let dataDir { obj["dataDir"] = dataDir }
        if let logLevel { obj["logLevel"] = logLevel }
        if let tlsCaPem, !tlsCaPem.isEmpty { obj["tlsCaPem"] = tlsCaPem }
        return obj
    }
}

// MARK: - C 回调桥

/// 一次异步调用的等待盒。Go 在任意 goroutine 回调，必须 retained 传递。
final class CallBox {
    let cont: CheckedContinuation<Data, Error>
    init(_ cont: CheckedContinuation<Data, Error>) { self.cont = cont }
}

private let aimResultCallback: aim_unified_result_cb = { code, dataPtr, errPtr, userData in
    guard let userData else { return }
    let box = Unmanaged<CallBox>.fromOpaque(userData).takeRetainedValue()
    if code == 0 {
        let data = dataPtr.map { Data(String(cString: $0).utf8) } ?? Data()
        box.cont.resume(returning: data)
    } else {
        box.cont.resume(throwing: AIMError.from(json: errPtr.map { String(cString: $0) }))
    }
}

private let aimEventCallback: aim_unified_event_cb = { eventPtr, _ in
    guard let eventPtr, let data = try? Data(String(cString: eventPtr).utf8),
          let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any]
    else { return }
    AIMRuntime.shared.hub.publish(AIMEvent(json: obj))
}

private let aimEngineCallback: aim_unified_engine_cb = { cmdID, methodPtr, paramsPtr, _ in
    guard let methodPtr else { return }
    let method = String(cString: methodPtr)
    let params = paramsPtr.map { String(cString: $0) } ?? "{}"
    AIMRuntime.shared.engine.dispatch(cmdID: Int(cmdID), method: method, paramsJSON: params)
}

/// 事件广播：按 handle 分发 AsyncStream。
final class AIMEventHub: @unchecked Sendable {
    private let lock = NSLock()
    private var continuations: [String: [UUID: AsyncStream<AIMEvent>.Continuation]] = [:]

    func stream(for handle: String) -> AsyncStream<AIMEvent> {
        AsyncStream { continuation in
            let id = UUID()
            lock.lock()
            continuations[handle, default: [:]][id] = continuation
            lock.unlock()
            continuation.onTermination = { [weak self] _ in
                guard let self else { return }
                self.lock.lock()
                self.continuations[handle]?[id] = nil
                self.lock.unlock()
            }
        }
    }

    func publish(_ event: AIMEvent) {
        lock.lock()
        let targets = continuations[event.handle].map { Array($0.values) } ?? []
        lock.unlock()
        for c in targets { c.yield(event) }
    }
}

/// 媒体命令分发：Swift 侧把 LiveKit 操作注册进来，收到 Go 命令后执行并回灌。
final class AIMEngineHub: @unchecked Sendable {
    typealias Handler = (_ cmdID: Int, _ method: String, _ paramsJSON: String, _ reply: @escaping (String?, String?) -> Void) -> Void

    private let lock = NSLock()
    private var handler: Handler?

    func register(_ handler: Handler?) {
        lock.lock(); self.handler = handler; lock.unlock()
    }

    func dispatch(cmdID: Int, method: String, paramsJSON: String) {
        lock.lock()
        let h = handler
        lock.unlock()
        guard let h else {
            aim_unified_engine_reply(Int32(cmdID), "{}", "no media engine registered")
            return
        }
        h(cmdID, method, paramsJSON) { resultJSON, errMsg in
            aim_unified_engine_reply(Int32(cmdID), resultJSON ?? "{}", errMsg)
        }
    }
}

/// C ABI 运行时单例：只安装一次全局回调。
final class AIMRuntime: @unchecked Sendable {
    static let shared = AIMRuntime()
    let hub = AIMEventHub()
    let engine = AIMEngineHub()

    private init() {
        aim_unified_set_event_callback(aimEventCallback, nil)
        aim_unified_set_engine_callback(aimEngineCallback, nil)
    }
}

// MARK: - 核心句柄

/// AIMCore 是 C ABI 句柄的 Swift 封装：负责 open/call/close 与事件流。
/// 业务 API 在 `AIMClient` 里，不在这里复制 Go 逻辑。
public final class AIMCore: @unchecked Sendable {
    public let handle: String

    init(handle: String) { self.handle = handle }

    /// 打开一个 Core 句柄（= initialize：Start 已包含在 Go 侧）。
    public static func open(_ config: AIMConfig) throws -> AIMCore {
        let json = try JSONSerialization.data(withJSONObject: config.jsonObject())
        let jsonString = String(decoding: json, as: UTF8.self)
        let raw = jsonString.withCString { aim_unified_open($0) }
        guard let raw else {
            throw AIMError(code: AIMErrorCode.internal.rawValue, kind: "internal", message: "open returned null")
        }
        defer { free(raw) }
        let text = String(cString: raw)
        guard let data = text.data(using: .utf8),
              let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any]
        else {
            throw AIMError(code: AIMErrorCode.internal.rawValue, kind: "internal", message: text)
        }
        if let ok = obj["ok"] as? Bool, ok == false {
            throw AIMError.from(json: obj["error"].flatMap { try? JSONSerialization.data(withJSONObject: $0) }.map { String(decoding: $0, as: UTF8.self) })
        }
        guard let handle = obj["handle"] as? String else {
            throw AIMError(code: AIMErrorCode.internal.rawValue, kind: "internal", message: "open without handle")
        }
        return AIMCore(handle: handle)
    }

    /// 关闭句柄；幂等（Go 侧对已关闭句柄返回 not_initialized 时按成功处理）。
    public func close() throws {
        let raw = handle.withCString { aim_unified_close($0) }
        guard let raw else { return }
        defer { free(raw) }
        let text = String(cString: raw)
        guard let data = text.data(using: .utf8),
              let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any]
        else { return }
        if let ok = obj["ok"] as? Bool, ok == false {
            throw AIMError.from(json: obj["error"].flatMap { try? JSONSerialization.data(withJSONObject: $0) }.map { String(decoding: $0, as: UTF8.self) })
        }
    }

    /// 原始调用：返回方法结果 JSON。
    public func callRaw(_ method: String, args: Any = [:] as [String: Any]) async throws -> Data {
        let argsData = try JSONSerialization.data(withJSONObject: args)
        let argsString = String(decoding: argsData, as: UTF8.self)
        return try await withCheckedThrowingContinuation { (cont: CheckedContinuation<Data, Error>) in
            let box = CallBox(cont)
            let userData = Unmanaged.passRetained(box).toOpaque()
            argsString.withCString { argsPtr in
                method.withCString { methodPtr in
                    handle.withCString { handlePtr in
                        aim_unified_call(handlePtr, methodPtr, argsPtr, aimResultCallback, userData)
                    }
                }
            }
        }
    }

    /// 强类型调用：结果按 Decodable 解析。
    public func call<T: Decodable>(_ method: String, args: Any = [:] as [String: Any], as type: T.Type) async throws -> T {
        let data = try await callRaw(method, args: args)
        if data.isEmpty || (try? JSONSerialization.jsonObject(with: data)) is NSNull {
            throw AIMError(code: AIMErrorCode.internal.rawValue, kind: "internal", message: "empty result for \(method)")
        }
        return try JSONDecoder().decode(T.self, from: data)
    }

    /// 统一事件流；取消 for-await 即退订。
    public var events: AsyncStream<AIMEvent> { AIMRuntime.shared.hub.stream(for: handle) }

    /// 注册媒体引擎（LiveKit）。传 nil 表示卸载。
    public func setMediaEngine(_ engine: AIMMediaEngine?) {
        engine?.coreHandle = handle
        AIMRuntime.shared.engine.register(engine?.handleCommand)
    }
}
