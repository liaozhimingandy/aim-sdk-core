import Foundation

/// AIM 跨语言协议常量：方法名、错误码、事件信封。
///
/// 唯一真源在 Go 侧 `bindings/unified/protocol.go`；本文件由
/// `tools/consistency/check.mjs` 核对，不允许单边新增或改名。
public enum AIMProtocol {
    public static let version = "aim.v1"
    /// SDK Core 产品版本兜底常量；集成方应优先调用 `AIMClient.version()` 读取实际链接的静态库版本。
    public static let sdkVersion = "27.1.2-beta"

    /// 全部协议方法，顺序与 Go `MethodNames()` 一致。
    public static let methods: [String] = [
        "client.status",
        "client.setBackgroundStatus",
        "auth.login",
        "auth.logout",
        "auth.setToken",
        "auth.devices",
        "auth.deviceEvents",
        "auth.revokeDevice",
        "auth.revokeOtherDevices",
        "auth.logoutAll",
        "auth.getSettings",
        "auth.saveSettings",
        "auth.qrScan",
        "auth.qrConfirm",
        "client.close",
        "user.self",
        "user.getUsersInfo",
        "user.updateSelfInfo",
        "user.getUserName",
        "user.setUserName",
        "user.checkUserName",
        "user.searchByUserName",
        "util.parseToken",
        "util.healEndpoint",
        "im.sendText",
        "im.sendMessage",
        "im.history",
        "im.searchMessages",
        "im.searchConversations",
        "im.unreadSummary",
        "im.notificationPolicy",
        "im.addReaction",
        "im.removeReaction",
        "im.reactionList",
        "im.conversations",
        "im.friends",
        "im.groups",
        "im.invoke",
        "im.friendApplications",
        "im.addFriend",
        "im.respondFriendApplication",
        "im.deleteFriend",
        "im.updateFriend",
        "im.blacklist",
        "im.addBlack",
        "im.removeBlack",
        "im.groupsInfo",
        "im.groupMembers",
        "im.createGroup",
        "im.updateGroup",
        "im.inviteGroupMembers",
        "im.kickGroupMember",
        "im.quitGroup",
        "im.dismissGroup",
        "im.setGroupMemberRole",
        "im.transferGroupOwner",
        "im.markConversationRead",
        "im.setConversation",
        "im.setConversationDraft",
        "im.clearConversation",
        "im.revokeMessage",
        "im.uploadFile",
        "im.createFriendInvite",
        "im.refreshFriendInvite",
        "im.createGroupInvite",
        "im.resolveInvite",
        "im.acceptFriendInvite",
        "im.acceptGroupInvite",
        "im.revokeInvite",
        "im.getInviteList",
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
    ]
}

/// 统一错误码，跨平台必须完全一致。
public enum AIMErrorCode: Int, Sendable {
    case ok = 0
    case invalidArgument = 4001
    case notInitialized = 4002
    case notLoggedIn = 4003
    case alreadyInitialized = 4004
    case unknownMethod = 4005
    case `internal` = 4099

    case callNotFound = 1801
    case illegalTransition = 1802
    case noPermission = 1803
    case callBusy = 1804
    case callTerminated = 1805
    case rtcDisabled = 1806
    case rtcInvalidArgs = 1807
    case deviceUnauthorized = 1808
    case groupCallNotFound = 1809
    case groupCallFull = 1810
    case groupCallActive = 1811
    case notGroupMember = 1812
    case groupForbidden = 1813
    case engineNotReady = 1820
    case mediaNotConnected = 1821
    case inviteNotFound = 1901
    case inviteExpired = 1902
    case inviteRevoked = 1903
    case inviteExhausted = 1904
    case inviteNoPermission = 1905
    case inviteTargetNotFound = 1906
    case inviteFriendRequestExists = 1907
    case inviteGroupMemberExists = 1908
    case inviteGroupFull = 1909
    case inviteGroupMemberBanned = 1910
}

/// 统一错误对象（Swift 侧不可变，语义与 Go `unified.Error` 一致）。
public struct AIMError: Error, Sendable, CustomStringConvertible {
    public let code: Int
    public let kind: String
    public let message: String
    public let retryable: Bool

    public init(code: Int, kind: String, message: String, retryable: Bool = false) {
        self.code = code
        self.kind = kind
        self.message = message
        self.retryable = retryable
    }

    public var codeValue: AIMErrorCode? { AIMErrorCode(rawValue: code) }

    public var description: String { "AIMError(code: \(code), kind: \(kind), message: \(message))" }

    /// 解析 C ABI 回传的错误 JSON。
    public static func from(json: String?) -> AIMError {
        guard let json, let data = json.data(using: .utf8),
              let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any]
        else {
            return AIMError(code: AIMErrorCode.internal.rawValue, kind: "internal", message: json ?? "unknown error")
        }
        return AIMError(
            code: obj["code"] as? Int ?? AIMErrorCode.internal.rawValue,
            kind: obj["kind"] as? String ?? "internal",
            message: obj["message"] as? String ?? "",
            retryable: obj["retryable"] as? Bool ?? false
        )
    }
}

/// 统一事件信封。
public struct AIMEvent: Sendable {
    public let protocolVersion: String
    public let handle: String
    public let seq: UInt64
    public let category: String
    public let type: String
    public let key: String
    public let at: Int64
    private let payloadData: Data?

    public init(json: [String: Any]) {
        protocolVersion = json["protocol"] as? String ?? ""
        handle = json["handle"] as? String ?? ""
        seq = (json["seq"] as? NSNumber)?.uint64Value ?? 0
        category = json["category"] as? String ?? ""
        type = json["type"] as? String ?? ""
        key = json["key"] as? String ?? ""
        at = (json["at"] as? NSNumber)?.int64Value ?? 0
        if let payload = json["payload"] {
            payloadData = try? JSONSerialization.data(withJSONObject: payload)
        } else {
            payloadData = nil
        }
    }

    public var payloadJSON: Data? { payloadData }
}

/// 稳定事件类型（与 Go EventNames() 一致，平台按前缀订阅）。
public enum AIMEventTypes {
    public static let all: [String] = [
        "sdk.initialized",
        "sdk.init_failed",
        "sdk.login",
        "sdk.login_failed",
        "sdk.logout",
        "sdk.closed",
        "sdk.rtc_ready",
        "im.conn.connecting",
        "im.conn.connected",
        "im.conn.failed",
        "im.conn.disconnected",
        "im.conn.reconnecting",
        "im.conn.reconnect_success",
        "im.conn.reconnect_failed",
        "im.conn.kicked_offline",
        "im.conn.token_expired",
        "im.conn.token_invalid",
        "im.message.new",
        "im.message.offline",
        "im.message_received",
        "im.offline_message",
        "im.online_only_message",
        "im.read_receipt",
        "im.message_revoked",
        "im.message_deleted",
        "im.message.send_start",
        "im.message.send_progress",
        "im.message.send_success",
        "im.message.send_failed",
        "im.business.message_received",
        "im.conversation.sync_start",
        "im.conversation.sync_finish",
        "im.conversation.sync_progress",
        "im.conversation.sync_failed",
        "im.conversation.new",
        "im.conversation.changed",
        "im.conversation.unread_changed",
        "im.conversation.typing_changed",
        "im.friend.application_added",
        "im.friend.application_deleted",
        "im.friend.application_accepted",
        "im.friend.application_rejected",
        "im.friend.added",
        "im.friend.deleted",
        "im.friend.info_changed",
        "im.friend.black_added",
        "im.friend.black_deleted",
        "im.group.joined_added",
        "im.group.joined_deleted",
        "im.group.member_added",
        "im.group.member_deleted",
        "im.group.application_added",
        "im.group.application_deleted",
        "im.group.info_changed",
        "im.group.dismissed",
        "im.group.member_info_changed",
        "im.group.application_accepted",
        "im.group.application_rejected",
        "im.user.self_updated",
        "im.user.status_changed",
        "im.user.command_add",
        "im.user.command_delete",
        "im.user.command_update",
        "rtc.call.started",
        "rtc.call.incoming",
        "rtc.call.accepted",
        "rtc.call.connected",
        "rtc.call.reconnecting",
        "rtc.call.reconnected",
        "rtc.call.ended",
        "rtc.call.failed",
        "rtc.call.participant_joined",
        "rtc.call.participant_left",
        "rtc.call.track_subscribed",
        "rtc.group.call.started",
        "rtc.group.call.incoming",
        "rtc.group.call.invited",
        "rtc.group.call.accepted",
        "rtc.group.call.rejected",
        "rtc.group.call.joined",
        "rtc.group.call.left",
        "rtc.group.call.ended",
        "rtc.group.call.participant_joined",
        "rtc.group.call.participant_left",
        "rtc.group.call.participant_removed",
        "rtc.group.call.full",
        "rtc.group.call.state_changed",
        "rtc.group.call.participant_track_subscribed",
        "rtc.group.call.peer_joined",
        "rtc.group.call.peer_left",
        "rtc.media.connected",
        "rtc.media.disconnected",
        "rtc.media.failed",
        "rtc.token.expiring",
        "rtc.group.media.connected",
        "rtc.group.media.disconnected",
        "rtc.group.media.reconnecting",
        "rtc.group.media.reconnected",
        "rtc.group.media.failed",
        "rtc.group.token.expiring",
    ]
}
