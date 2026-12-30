import CAIM
import Foundation

/// 会话条目：只声明稳定字段，其余由服务端返回的字段保留在 raw 里。
public struct AIMConversation: Decodable, Sendable {
    public let conversationID: String?
    public let conversationType: Int?
    public let showName: String?
    public let unreadCount: Int?
    public let latestMsg: String?
    public let groupAtType: Int?
}

/// 历史消息页（旧 SDK 回调结构）。
public struct AIMMessagePage: Decodable, Sendable {
    public let messageList: [AIMMessage]
    public let isEnd: Bool?
    public let errCode: Int?
    public let errMsg: String?
}

/// 媒体设备。
public struct AIMDevice: Decodable, Sendable {
    public let deviceID: String
    public let label: String
    public let kind: String
}

/// 登录结果。
public struct AIMLoginResult: Decodable, Sendable {
    public let userID: String
    public let login: Int
}

/// 事件订阅令牌：取消即退订（AsyncStream 的 continuation 终止）。
public final class AIMEventSubscription {
    private var task: Task<Void, Never>?
    init(task: Task<Void, Never>) { self.task = task }
    public func cancel() { task?.cancel(); task = nil }
    deinit { task?.cancel() }
}

/// 统一 Client：一个 Client 同时提供 IM 与 RTC，共享登录身份、Token 与设备标识。
public final class AIMClient: @unchecked Sendable {
    public let core: AIMCore
    public let auth: AuthNamespace
    public let im: IMNamespace
    public let rtc: RTCNamespace
    public let group: GroupNamespace
    public let user: UserNamespace
    public let media: MediaNamespace
    /// 纯函数命名空间（Token 解析 / 服务地址自愈）。
    public let util: UtilNamespace
    public let qr: QRNamespace

    private let lock = NSLock()
    private var closed = false
    /// 当前挂载的媒体引擎（LiveKit），由 setMediaEngine 注入。
    public internal(set) var mediaEngine: AIMMediaEngine?

    public init(config: AIMConfig) async throws {
        let core = try AIMCore.open(config)
        self.core = core
        self.auth = AuthNamespace(core: core)
        self.im = IMNamespace(core: core)
        self.rtc = RTCNamespace(core: core)
        self.group = GroupNamespace(core: core)
        self.user = UserNamespace(core: core)
        self.media = MediaNamespace(core: core)
        self.qr = QRNamespace(core: core)
        self.util = UtilNamespace(core: core)
    }

    /// SDK Core 版本号（例如 `v27.1.0-beta`），直接读取当前链接的静态库，
    /// 不依赖 Client 初始化、登录或网络，可在集成启动时或关于页直接调用。
    public static func version() -> String {
        if let raw = aim_sdk_version() {
            defer { free(raw) }
            let value = String(cString: raw).trimmingCharacters(in: .whitespacesAndNewlines)
            if !value.isEmpty { return value }
        }
        return "v\(AIMProtocol.sdkVersion)"
    }

    // MARK: 生命周期

    /// 登录；成功后 Core 内部已启动 IM 连接与（若启用）RTC 管理器。
    @discardableResult
    public func login(userID: String, token: String) async throws -> AIMLoginResult {
        try await core.call("auth.login", args: ["userID": userID, "token": token], as: AIMLoginResult.self)
    }

    /// 刷新 token（过期前调用，避免断线重登）。
    public func setToken(_ token: String, expiresAt: Int64 = 0) async throws {
        let _: [String: Bool] = try await core.call("auth.setToken", args: ["token": token, "expiresAt": expiresAt], as: [String: Bool].self)
    }

    public func logout() async throws {
        struct R: Decodable { let login: Int }
        let _: R = try await core.call("auth.logout", args: [:], as: R.self)
    }

    public func status() async throws -> AIMStatus {
        try await core.call("client.status", as: AIMStatus.self)
    }

    /// 通知 SDK 应用前后台状态：前台固定 120s 心跳，后台自适应拉长到 180/240/300s。
    public func setBackgroundStatus(_ isBackground: Bool) async throws {
        let _: [String: Bool] = try await core.call(
            "client.setBackgroundStatus", args: ["isBackground": isBackground], as: [String: Bool].self
        )
    }

    /// 关闭：释放 Core、停止 IM 连接、结束进行中的通话并清理媒体。
    public func close() async {
        lock.lock()
        if closed { lock.unlock(); return }
        closed = true
        lock.unlock()
        mediaEngine?.deactivateAudioSession()
        try? await core.callRaw("client.close")
        try? core.close()
        mediaEngine = nil
    }

    // MARK: 事件

    /// 订阅全部事件；取消 for-await 或 subscription.cancel() 即退订。
    public func events() -> AsyncStream<AIMEvent> { core.events }

    /// 按类型前缀订阅（如 "rtc." 或 "im.message"）。
    public func on(_ prefix: String, _ handler: @escaping (AIMEvent) -> Void) -> AIMEventSubscription {
        let stream = core.events
        let task = Task {
            for await event in stream {
                if event.type.hasPrefix(prefix) { handler(event) }
            }
        }
        return AIMEventSubscription(task: task)
    }

    /// 安装前后台/音频会话生命周期（AVAudioSession + UIApplication 通知）。
    public func installLifecycle() {
        AIMLifecycle.shared.install(client: self)
    }

    /// 挂载 LiveKit 媒体引擎；传 nil 卸载。
    public func setMediaEngine(_ engine: AIMMediaEngine?) {
        mediaEngine = engine
        core.setMediaEngine(engine)
    }
}

// MARK: - 命名空间

public struct UserNamespace: Sendable {
    let core: AIMCore
    /// 当前登录身份视图（userID/deviceID/login/state），不含昵称头像。
    public func `self`() async throws -> AIMIdentity {
        try await core.call("user.self", as: AIMIdentity.self)
    }

    /// 读取当前登录用户自己的公开用户名；`set == false` 表示未设置（空状态，不是错误）。
    public func userName() async throws -> AIMUserNameState {
        try await core.call("user.getUserName", as: AIMUserNameState.self)
    }

    /// 设置或修改当前登录用户的用户名；传空串表示清除（释放该用户名）。
    /// 唯一性、格式与保留字由服务端校验，失败时原用户名保持不变。
    public func setUserName(_ userName: String) async throws -> AIMUserNameState {
        try await core.call("user.setUserName", args: ["userName": userName], as: AIMUserNameState.self)
    }

    /// 用户名可用性检查（交互辅助），最终以 setUserName 的数据库唯一约束为准。
    public func checkUserName(_ userName: String) async throws -> AIMUserNameCheck {
        try await core.call("user.checkUserName", args: ["userName": userName], as: AIMUserNameCheck.self)
    }

    /// 按用户名精确搜索用户；未命中返回 nil（服务端不做模糊扫描）。
    public func findByUserName(_ userName: String) async throws -> AIMPublicUser? {
        let result: AIMUserNameSearchResult = try await core.call(
            "user.searchByUserName", args: ["userName": userName], as: AIMUserNameSearchResult.self
        )
        guard result.found else { return nil }
        return result.user
    }
}

public struct AuthNamespace: Sendable {
    let core: AIMCore
    public func setToken(_ token: String, expiresAt: Int64 = 0) async throws {
        struct R: Decodable { let ok: Bool }
        let _: R = try await core.call("auth.setToken", args: ["token": token, "expiresAt": expiresAt], as: R.self)
    }

    /// 当前账号登录过的设备（含 isCurrent 标记）。
    public func devices() async throws -> [AIMDeviceInfo] {
        let data = try await core.callRaw("auth.devices")
        return try AIMDevicePage.decode(data).devices
    }

    /// 设备登录事件的补偿查询；sinceMs 为 0 表示不设下界。
    public func deviceEvents(sinceMs: Int64 = 0) async throws -> AIMDeviceEventsPage {
        let data = try await core.callRaw("auth.deviceEvents", args: ["sinceMs": sinceMs])
        return try AIMDeviceEventsPage.decode(data)
    }

    /// 剔除指定设备，该设备会话与 Token 立即失效。
    public func revokeDevice(deviceID: String) async throws {
        let _ = try await core.callRaw("auth.revokeDevice", args: ["deviceID": deviceID])
    }

    /// 下线除当前设备外的其它设备，返回被撤销的设备数。
    public func revokeOtherDevices() async throws -> Int {
        let data = try await core.callRaw("auth.revokeOtherDevices")
        return try AIMRevokedCount.decode(data).revokedDevices
    }

    /// 撤销当前账号全部设备（含本机）。
    public func logoutAll() async throws -> Int {
        let data = try await core.callRaw("auth.logoutAll")
        return try AIMRevokedSessions.decode(data).revokedSessions
    }

    /// 读取多端同步设置。
    public func settings() async throws -> AIMUserSettings {
        let data = try await core.callRaw("auth.getSettings")
        return try AIMUserSettings.decode(data)
    }

    /// 上传多端同步设置，返回服务端文档（含统一 updated_at）。
    public func saveSettings(_ values: [String: Any]) async throws -> AIMUserSettings {
        let data = try await core.callRaw("auth.saveSettings", args: ["values": values])
        return try AIMUserSettings.decode(data)
    }

    /// 扫码：校验二维码票据，返回待授权设备信息（不自动登录）。
    public func qrScan(ticket: String) async throws -> AIMQRScanResult {
        let data = try await core.callRaw("auth.qrScan", args: ["ticket": ticket, "qrCode": ticket])
        return try AIMQRScanResult.decode(data)
    }

    /// 确认或拒绝扫码登录，返回服务端最新状态。
    public func qrConfirm(qrLoginID: String, approve: Bool) async throws -> String {
        let data = try await core.callRaw("auth.qrConfirm", args: ["qrLoginID": qrLoginID, "approve": approve])
        return try AIMQRStatus.decode(data).status
    }
}

public struct AIMDeviceInfo: Decodable, Sendable, Identifiable {
    public let deviceID: String
    public let deviceType: String
    public let deviceName: String
    public let platform: String
    public let osVersion: String
    public let appVersion: String
    public let status: String
    public let isCurrent: Bool
    public let firstLoginAt: String
    public let lastLoginAt: String
    public let lastActiveAt: String
    public var id: String { deviceID }

    enum CodingKeys: String, CodingKey {
        case deviceID = "device_id", deviceType = "device_type", deviceName = "device_name"
        case platform, status
        case osVersion = "os_version", appVersion = "app_version"
        case isCurrent = "is_current"
        case firstLoginAt = "first_login_at", lastLoginAt = "last_login_at", lastActiveAt = "last_active_at"
    }
}

struct AIMDevicePage: Decodable {
    let devices: [AIMDeviceInfo]
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        devices = try c.decodeIfPresent([AIMDeviceInfo].self, forKey: .devices) ?? []
    }
    enum CodingKeys: String, CodingKey { case devices }

    static func decode(_ data: Data) throws -> AIMDevicePage {
        try JSONDecoder().decode(AIMDevicePage.self, from: data)
    }
}

public struct AIMDeviceEvent: Decodable, Sendable, Identifiable {
    public let eventID: String
    public let action: String
    public let deviceID: String
    public let deviceType: String
    public let deviceName: String
    public let platform: String
    public let osVersion: String
    public let appVersion: String
    public let timestamp: Int64
    public var id: String { eventID }
}

public struct AIMDeviceEventsPage: Decodable, Sendable {
    public let events: [AIMDeviceEvent]
    public let serverTime: Int64

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        events = try c.decodeIfPresent([AIMDeviceEvent].self, forKey: .events) ?? []
        serverTime = try c.decodeIfPresent(Int64.self, forKey: .serverTime) ?? 0
    }
    enum CodingKeys: String, CodingKey { case events, serverTime = "server_time" }

    static func decode(_ data: Data) throws -> AIMDeviceEventsPage {
        try JSONDecoder().decode(AIMDeviceEventsPage.self, from: data)
    }
}

struct AIMRevokedCount: Decodable { let revokedDevices: Int
    enum CodingKeys: String, CodingKey { case revokedDevices = "revokedDevices" }

    static func decode(_ data: Data) throws -> AIMRevokedCount {
        try JSONDecoder().decode(AIMRevokedCount.self, from: data)
    }
}
struct AIMRevokedSessions: Decodable { let revokedSessions: Int
    enum CodingKeys: String, CodingKey { case revokedSessions = "revokedSessions" }

    static func decode(_ data: Data) throws -> AIMRevokedSessions {
        try JSONDecoder().decode(AIMRevokedSessions.self, from: data)
    }
}

public struct AIMUserSettings: Sendable {
    public let version: Int
    public let updatedAt: Int64
    public let values: [String: Any]

    static func decode(_ data: Data) throws -> AIMUserSettings {
        let obj = try JSONSerialization.jsonObject(with: data) as? [String: Any] ?? [:]
        return AIMUserSettings(
            version: obj["version"] as? Int ?? 0,
            updatedAt: obj["updated_at"] as? Int64 ?? 0,
            values: obj["values"] as? [String: Any] ?? [:]
        )
    }
}

public struct AIMQRScanResult: Sendable {
    public let qrLoginID: String
    public let status: String
    public let deviceType: String
    public let deviceName: String
    public let platform: String
    public let ip: String
    public let createdAt: String
    public let expiresAt: String

    static func decode(_ data: Data) throws -> AIMQRScanResult {
        let obj = try JSONSerialization.jsonObject(with: data) as? [String: Any] ?? [:]
        return AIMQRScanResult(
            qrLoginID: obj["qr_login_id"] as? String ?? "",
            status: obj["status"] as? String ?? "",
            deviceType: obj["device_type"] as? String ?? "",
            deviceName: obj["device_name"] as? String ?? "",
            platform: obj["platform"] as? String ?? "",
            ip: obj["ip"] as? String ?? "",
            createdAt: obj["created_at"] as? String ?? "",
            expiresAt: obj["expires_at"] as? String ?? ""
        )
    }
}

struct AIMQRStatus: Decodable { let status: String
    static func decode(_ data: Data) throws -> AIMQRStatus {
        try JSONDecoder().decode(AIMQRStatus.self, from: data)
    }
}

public struct IMNamespace: Sendable {
    let core: AIMCore

    @discardableResult
    public func sendText(recvID: String, text: String) async throws -> AIMMessage {
        try await core.call("im.sendText", args: ["recvID": recvID, "text": text], as: AIMMessage.self)
    }

    public func history(conversationID: String, startClientMsgID: String = "", count: Int = 20) async throws -> AIMMessagePage {
        try await core.call(
            "im.history",
            args: ["conversationID": conversationID, "startClientMsgID": startClientMsgID, "count": count],
            as: AIMMessagePage.self
        )
    }

    /// 为消息添加回应；返回该消息最新的汇总（幂等由服务端保证）。
    public func addReaction(conversationID: String, messageID: String, emoji: String) async throws -> AIMReactionResult {
        let data = try await core.callRaw(
            "im.addReaction",
            args: ["conversationID": conversationID, "messageID": messageID, "emoji": emoji]
        )
        return try AIMReactionResult.decode(data)
    }

    /// 取消回应。
    public func removeReaction(conversationID: String, messageID: String, emoji: String) async throws -> AIMReactionResult {
        let data = try await core.callRaw(
            "im.removeReaction",
            args: ["conversationID": conversationID, "messageID": messageID, "emoji": emoji]
        )
        return try AIMReactionResult.decode(data)
    }

    /// 批量拉取回应汇总：一次最多 100 条消息。
    public func listReactions(conversationID: String, messageIDs: [String] = []) async throws -> [AIMReactionEntry] {
        var args: [String: Any] = ["conversationID": conversationID]
        if !messageIDs.isEmpty { args["messageIDs"] = messageIDs }
        let data = try await core.callRaw("im.reactionList", args: args)
        return try AIMReactionPage.decode(data).items
    }

    public func conversations() async throws -> [AIMConversation] {
        try await core.call("im.conversations", as: [AIMConversation].self)
    }

    public func friends() async throws -> [AIMConversation] {
        try await core.call("im.friends", as: [AIMConversation].self)
    }

    public func groups() async throws -> [AIMConversation] {
        try await core.call("im.groups", as: [AIMConversation].self)
    }

    /// QR / Invite 子 API；同时可通过 `client.qr` 或 `client.im.qr` 访问。
    public var qr: QRNamespace { QRNamespace(core: core) }

    /// 本地消息检索（会话内或全局）。args 为 SearchLocalMessagesParams：
    /// conversationID（留空=全局）、keywordList、messageTypeList、pageIndex、count 等。
    /// 检索实现只在 SDK 内（本地 SQLite），端上不要再自己扫消息表。
    public func searchMessages(_ args: [String: Any]) async throws -> AIMSearchPage {
        let data = try await core.callRaw("im.searchMessages", args: args)
        return try AIMSearchPage.decode(data)
    }

    /// 按会话名检索本地会话。
    public func searchConversations(keyword: String) async throws -> [AIMSearchConversation] {
        try await core.call("im.searchConversations", args: ["keyword": keyword], as: [AIMSearchConversation].self)
    }

    /// 按 SDK 统一口径聚合的未读统计。
    public func unreadSummary() async throws -> AIMUnreadSummary {
        try await core.call("im.unreadSummary", as: AIMUnreadSummary.self)
    }

    /// 提醒策略判定：会话接收选项 / @ 类型 / 前台会话 / 免打扰时段交给 SDK，
    /// 返回是否弹通知、是否响铃、角标形态（number/dot/none）。
    public func notificationPolicy(_ args: [String: Any]) async throws -> AIMNotificationDecision {
        let data = try await core.callRaw("im.notificationPolicy", args: args)
        return try AIMNotificationDecision.decode(data)
    }

    /// 调用旧注册表里的同步方法；argsJSON 是 JSON 数组字符串（旧 SDK 约定）。
    public func invoke(_ method: String, argsJSON: String = "[]") async throws -> Data {
        try await core.callRaw("im.invoke", args: ["method": method, "args": argsJSON])
    }
}

public struct QRNamespace: Sendable {
    let core: AIMCore

    public func createFriendInvite() async throws -> AIMInviteCreateResult {
        try await core.call("im.createFriendInvite", args: [:], as: AIMInviteCreateResult.self)
    }

    public func refreshFriendInvite() async throws -> AIMInviteCreateResult {
        try await core.call("im.refreshFriendInvite", args: [:], as: AIMInviteCreateResult.self)
    }

    public func createGroupInvite(
        groupID: String,
        expireAt: Int64 = 0,
        expireSeconds: Int64 = 0,
        usageLimit: Int = 0,
        approvalRequired: Bool = false
    ) async throws -> AIMInviteCreateResult {
        var args: [String: Any] = ["groupID": groupID]
        if expireAt > 0 { args["expireAt"] = expireAt }
        if expireSeconds > 0 { args["expireSeconds"] = expireSeconds }
        if usageLimit > 0 { args["usageLimit"] = usageLimit }
        if approvalRequired { args["approvalRequired"] = true }
        return try await core.call("im.createGroupInvite", args: args, as: AIMInviteCreateResult.self)
    }

    public func resolveInvite(tokenOrURI: String) async throws -> AIMInviteResolveResult {
        try await core.call("im.resolveInvite", args: ["token": tokenOrURI], as: AIMInviteResolveResult.self)
    }

    public func acceptFriendInvite(
        tokenOrURI: String,
        reqMsg: String = "",
        ex: String = ""
    ) async throws -> AIMInviteAcceptFriendResult {
        try await core.call(
            "im.acceptFriendInvite",
            args: ["token": tokenOrURI, "reqMsg": reqMsg, "ex": ex],
            as: AIMInviteAcceptFriendResult.self
        )
    }

    public func acceptGroupInvite(
        tokenOrURI: String,
        reqMsg: String = "",
        ex: String = ""
    ) async throws -> AIMInviteAcceptGroupResult {
        try await core.call(
            "im.acceptGroupInvite",
            args: ["token": tokenOrURI, "reqMsg": reqMsg, "ex": ex],
            as: AIMInviteAcceptGroupResult.self
        )
    }

    public func revokeInvite(inviteID: Int64) async throws -> AIMInviteRevokeResult {
        try await core.call("im.revokeInvite", args: ["inviteID": inviteID], as: AIMInviteRevokeResult.self)
    }

    public func getInviteList(
        page: Int = 1,
        pageSize: Int = 20,
        inviteType: Int = 0,
        status: Int = 0
    ) async throws -> AIMInviteListResult {
        var args: [String: Any] = ["page": page, "pageSize": pageSize]
        if inviteType > 0 { args["inviteType"] = inviteType }
        if status > 0 { args["status"] = status }
        return try await core.call("im.getInviteList", args: args, as: AIMInviteListResult.self)
    }
}

public struct RTCNamespace: Sendable {
    let core: AIMCore

    public func startCall(calleeID: String, callType: Int = 2) async throws -> AIMCall {
        try await core.call("rtc.startCall", args: ["calleeID": calleeID, "callType": callType], as: AIMCall.self)
    }

    public func acceptCall(_ callID: String) async throws -> AIMCall {
        try await core.call("rtc.acceptCall", args: ["callID": callID], as: AIMCall.self)
    }

    public func rejectCall(_ callID: String, reason: String = "") async throws -> AIMCall {
        try await core.call("rtc.rejectCall", args: ["callID": callID, "reason": reason], as: AIMCall.self)
    }

    public func cancelCall(_ callID: String) async throws -> AIMCall {
        try await core.call("rtc.cancelCall", args: ["callID": callID], as: AIMCall.self)
    }

    public func endCall(_ callID: String, reason: String = "") async throws -> AIMCall {
        try await core.call("rtc.endCall", args: ["callID": callID, "reason": reason], as: AIMCall.self)
    }

    public func state(callID: String) async throws -> AIMCall {
        try await core.call("rtc.getState", args: ["callID": callID], as: AIMCall.self)
    }

    /// 当前活跃通话；无通话时返回 nil。
    public func activeCall() async throws -> AIMCall? {
        let data = try await core.callRaw("rtc.activeCall")
        if data.isEmpty { return nil }
        let obj = try? JSONSerialization.jsonObject(with: data)
        if obj is NSNull { return nil }
        if let dict = obj as? [String: Any], dict.isEmpty { return nil }
        return try JSONDecoder().decode(AIMCall.self, from: data)
    }

    public func participants() async throws -> [AIMParticipant] {
        try await core.call("rtc.participants", as: [AIMParticipant].self)
    }

    public func incomingCalls() async throws -> [AIMCall] {
        try await core.call("rtc.incomingCalls", as: [AIMCall].self)
    }
}

public struct MediaNamespace: Sendable {
    let core: AIMCore

    public func microphone(enabled: Bool) async throws { try await ok("rtc.media.microphone", enabled) }
    public func camera(enabled: Bool) async throws { try await ok("rtc.media.camera", enabled) }
    public func speaker(enabled: Bool) async throws { try await ok("rtc.media.speaker", enabled) }

    public func switchCamera() async throws {
        struct R: Decodable { let ok: Bool }
        let _: R = try await core.call("rtc.media.switchCamera", args: [:], as: R.self)
    }

    public func videoQuality(_ quality: String) async throws {
        struct R: Decodable { let ok: Bool }
        let _: R = try await core.call("rtc.media.videoQuality", args: ["quality": quality], as: R.self)
    }

    public func devices() async throws -> [AIMDevice] {
        try await core.call("rtc.media.devices", as: [AIMDevice].self)
    }

    public func state() async throws -> String {
        struct R: Decodable { let state: String }
        return try await core.call("rtc.media.state", as: R.self).state
    }

    private func ok(_ method: String, _ enabled: Bool) async throws {
        struct R: Decodable { let ok: Bool }
        let _: R = try await core.call(method, args: ["enabled": enabled], as: R.self)
    }
}

public struct GroupNamespace: Sendable {
    let core: AIMCore

    public func start(groupID: String, invite: [String] = [], callType: Int = 2) async throws -> AIMGroupCall {
        try await core.call(
            "rtc.group.start",
            args: ["groupID": groupID, "inviteUserIDs": invite, "callType": callType],
            as: AIMGroupCall.self
        )
    }

    public func invite(_ callID: String, users: [String]) async throws -> [String] {
        try await core.call("rtc.group.invite", args: ["callID": callID, "userIDs": users], as: [String].self)
    }

    public func accept(_ callID: String) async throws -> AIMGroupCall { try await simple("rtc.group.accept", callID) }
    public func reject(_ callID: String, reason: String = "") async throws -> AIMGroupCall {
        try await core.call("rtc.group.reject", args: ["callID": callID, "reason": reason], as: AIMGroupCall.self)
    }
    public func join(_ callID: String) async throws -> AIMGroupCall { try await simple("rtc.group.join", callID) }
    public func leave(_ callID: String, reason: String = "") async throws -> AIMGroupCall {
        try await core.call("rtc.group.leave", args: ["callID": callID, "reason": reason], as: AIMGroupCall.self)
    }
    public func end(_ callID: String, reason: String = "") async throws -> AIMGroupCall {
        try await core.call("rtc.group.end", args: ["callID": callID, "reason": reason], as: AIMGroupCall.self)
    }
    public func remove(_ callID: String, userID: String, reason: String = "") async throws -> AIMGroupCall {
        try await core.call("rtc.group.remove", args: ["callID": callID, "userID": userID, "reason": reason], as: AIMGroupCall.self)
    }
    public func state(_ callID: String) async throws -> AIMGroupCall { try await simple("rtc.group.state", callID) }

    public func participants(_ callID: String) async throws -> [AIMGroupParticipant] {
        try await core.call("rtc.group.participants", args: ["callID": callID], as: [AIMGroupParticipant].self)
    }

    public func active() async throws -> AIMGroupCall? {
        let data = try await core.callRaw("rtc.group.active")
        let obj = try? JSONSerialization.jsonObject(with: data)
        if obj is NSNull || obj == nil { return nil }
        if let dict = obj as? [String: Any], dict.isEmpty { return nil }
        return try JSONDecoder().decode(AIMGroupCall.self, from: data)
    }

    public func incoming() async throws -> [AIMGroupCall] {
        try await core.call("rtc.group.incoming", as: [AIMGroupCall].self)
    }

    public func mediaState() async throws -> String {
        struct R: Decodable { let state: String }
        return try await core.call("rtc.group.mediaState", as: R.self).state
    }

    private func simple(_ method: String, _ callID: String) async throws -> AIMGroupCall {
        try await core.call(method, args: ["callID": callID], as: AIMGroupCall.self)
    }
}

/// 端上各写一遍、规则又必须跨端一致的纯函数：Token 声明解析与服务地址自愈。
/// 对应 Go 侧 bindings/unified/util.go。
public struct UtilNamespace: Sendable {
    let core: AIMCore

    /// 解析 Access Token 声明（不验签）：userID / platformID / expiresAtMS / expiresInSeconds。
    public func parseToken(_ token: String, nowMS: Int64 = 0) async throws -> AIMTokenClaims {
        try await core.call("util.parseToken", args: ["token": token, "nowMS": nowMS], as: AIMTokenClaims.self)
    }

    /// 服务地址自愈判定：可达性由端上 TCP 探测后传入，
    /// 什么算官方域名、哪些内部端口不许直连由 SDK 统一判定。
    public func healEndpoint(
        current: String,
        official: String,
        currentReachable: Bool,
        officialReachable: Bool
    ) async throws -> AIMHealResult {
        try await core.call(
            "util.healEndpoint",
            args: [
                "current": current,
                "official": official,
                "currentReachable": currentReachable,
                "officialReachable": officialReachable,
            ],
            as: AIMHealResult.self
        )
    }
}

public struct AIMTokenClaims: Decodable, Sendable {
    public let valid: Bool
    public let userID: String
    public let platformID: Int
    public let expiresAtMS: Int64
    public let expiresInSeconds: Int64
    public let issuedAtMS: Int64
    public let error: String?
}

public struct AIMHealResult: Decodable, Sendable {
    public let url: String
    public let changed: Bool
    public let action: String
    public let reason: String
}

public struct AIMSearchMessage: Decodable, Sendable {
    public let clientMsgID: String
    public let conversationID: String
    public let sendID: String
    public let senderNickname: String
    public let contentType: Int32
    public let content: String
    public let sendTime: Int64
}

public struct AIMSearchBucket: Decodable, Sendable {
    public let conversationID: String
    public let conversationType: Int32
    public let showName: String
    public let messageCount: Int
    public let messageList: [AIMSearchMessage]
}

public struct AIMSearchPage: Decodable, Sendable {
    public let totalCount: Int
    public let searchResultItems: [AIMSearchBucket]

    static func decode(_ data: Data) throws -> AIMSearchPage {
        let decoder = JSONDecoder()
        if let page = try? decoder.decode(AIMSearchPage.self, from: data) {
            return page
        }
        // 容忍服务端/旧版本缺字段：以空结果兜底，避免把"没搜到"当成错误。
        return AIMSearchPage(totalCount: 0, searchResultItems: [])
    }
}

public struct AIMSearchConversation: Decodable, Sendable {
    public let conversationID: String
    public let showName: String?
    public let unreadCount: Int32?
    public let isPinned: Bool?
}

public struct AIMUnreadConversation: Decodable, Sendable {
    public let conversationID: String
    public let unread: Int32
    public let recvMsgOpt: Int32
    public let isPinned: Bool
    public let groupAtType: Int32
}

public struct AIMUnreadSummary: Decodable, Sendable {
    public let total: Int32
    public let mutedTotal: Int32
    public let remindTotal: Int32
    public let atMeTotal: Int32
    public let conversations: [AIMUnreadConversation]
}

public struct AIMNotificationDecision: Decodable, Sendable {
    public let notify: Bool
    public let sound: Bool
    public let vibrate: Bool
    public let badgeMode: String
    public let reason: String

    static func decode(_ data: Data) throws -> AIMNotificationDecision {
        try JSONDecoder().decode(AIMNotificationDecision.self, from: data)
    }
}

/// 单个 emoji 的回应聚合。
public struct AIMReactionSummary: Sendable, Hashable {
    public let emoji: String
    public let count: Int
    public let userIDs: [String]

    public init(emoji: String, count: Int, userIDs: [String]) {
        self.emoji = emoji
        self.count = count
        self.userIDs = userIDs
    }

    static func decode(_ raw: Any?) -> [AIMReactionSummary] {
        guard let list = raw as? [[String: Any]] else { return [] }
        return list.map {
            AIMReactionSummary(
                emoji: $0["emoji"] as? String ?? "",
                count: $0["count"] as? Int ?? 0,
                userIDs: $0["userIDs"] as? [String] ?? []
            )
        }
    }
}

/// add / remove 的返回：该消息最新的完整汇总。
public struct AIMReactionResult: Sendable, Hashable {
    public let messageID: String
    public let reactions: [AIMReactionSummary]

    public init(messageID: String, reactions: [AIMReactionSummary]) {
        self.messageID = messageID
        self.reactions = reactions
    }

    static func decode(_ data: Data) throws -> AIMReactionResult {
        let obj = try JSONSerialization.jsonObject(with: data) as? [String: Any] ?? [:]
        return AIMReactionResult(
            messageID: obj["messageID"] as? String ?? "",
            reactions: AIMReactionSummary.decode(obj["reactions"])
        )
    }
}

/// 批量查询里单条消息的汇总。
public struct AIMReactionEntry: Sendable, Hashable {
    public let messageID: String
    public let reactions: [AIMReactionSummary]

    public init(messageID: String, reactions: [AIMReactionSummary]) {
        self.messageID = messageID
        self.reactions = reactions
    }
}

struct AIMReactionPage {
    let items: [AIMReactionEntry]

    static func decode(_ data: Data) throws -> AIMReactionPage {
        let obj = try JSONSerialization.jsonObject(with: data) as? [String: Any] ?? [:]
        let raw = obj["items"] as? [[String: Any]] ?? []
        return AIMReactionPage(items: raw.map {
            AIMReactionEntry(
                messageID: $0["messageID"] as? String ?? "",
                reactions: AIMReactionSummary.decode($0["reactions"])
            )
        })
    }
}
