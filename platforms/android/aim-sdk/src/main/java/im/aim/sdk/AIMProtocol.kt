package im.aim.sdk

/** AIM 跨语言协议常量，唯一真源是 Go 的 bindings/unified/protocol.go。 */
object AIMProtocol {
    const val VERSION = "aim.v1"
    const val SDK_VERSION = "27.1.2-beta"

    val METHODS: List<String> = listOf(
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
    )
}

object AIMErrorCode {
    const val OK = 0
    const val INVALID_ARGUMENT = 4001
    const val NOT_INITIALIZED = 4002
    const val NOT_LOGGED_IN = 4003
    const val ALREADY_INITIALIZED = 4004
    const val UNKNOWN_METHOD = 4005
    const val INTERNAL = 4099

    const val CALL_NOT_FOUND = 1801
    const val ILLEGAL_TRANSITION = 1802
    const val NO_PERMISSION = 1803
    const val CALL_BUSY = 1804
    const val CALL_TERMINATED = 1805
    const val RTC_DISABLED = 1806
    const val RTC_INVALID_ARGS = 1807
    const val DEVICE_UNAUTHORIZED = 1808
    const val GROUP_CALL_NOT_FOUND = 1809
    const val GROUP_CALL_FULL = 1810
    const val GROUP_CALL_ACTIVE = 1811
    const val NOT_GROUP_MEMBER = 1812
    const val GROUP_FORBIDDEN = 1813
    const val ENGINE_NOT_READY = 1820
    const val MEDIA_NOT_CONNECTED = 1821
    const val INVITE_NOT_FOUND = 1901
    const val INVITE_EXPIRED = 1902
    const val INVITE_REVOKED = 1903
    const val INVITE_EXHAUSTED = 1904
    const val INVITE_NO_PERMISSION = 1905
    const val INVITE_TARGET_NOT_FOUND = 1906
    const val INVITE_FRIEND_REQUEST_EXISTS = 1907
    const val INVITE_GROUP_MEMBER_EXISTS = 1908
    const val INVITE_GROUP_FULL = 1909
    const val INVITE_GROUP_MEMBER_BANNED = 1910
}

/** 统一错误对象：code 稳定，kind 供程序分支，message 面向人，retryable 表示可重试。 */
class AIMException(
    val code: Int,
    val kind: String,
    override val message: String,
    val retryable: Boolean = false,
) : Exception("AIMError(code=$code, kind=$kind, message=$message)") {

    val isNotLoggedIn: Boolean get() = code == AIMErrorCode.NOT_LOGGED_IN
    val isNotInitialized: Boolean get() = code == AIMErrorCode.NOT_INITIALIZED

    companion object {
        fun parse(json: String?): AIMException {
            if (json.isNullOrBlank()) {
                return AIMException(AIMErrorCode.INTERNAL, "internal", "unknown error")
            }
            return try {
                val obj = org.json.JSONObject(json)
                val code = obj.optInt("code", AIMErrorCode.INTERNAL)
                AIMException(
                    code = code,
                    kind = obj.optString("kind", "internal"),
                    message = obj.optString("message", ""),
                    retryable = obj.optBoolean("retryable", false),
                )
            } catch (t: Throwable) {
                AIMException(AIMErrorCode.INTERNAL, "internal", json)
            }
        }
    }
}

/** 统一事件信封。payload 保留对象视图以兼容旧调用；payloadJson 保留数组/字符串/原始值。 */
data class AIMEvent(
    val protocol: String,
    val handle: String,
    val seq: Long,
    val category: String,
    val type: String,
    val key: String,
    val at: Long,
    val payload: org.json.JSONObject?,
    val payloadJson: String? = null,
    val eventId: String = "",
    val accountId: String = "",
    val conversationId: String = "",
    val clientMsgId: String = "",
    val serverMsgId: String = "",
    val correlationId: String = "",
    val error: AIMEventError? = null,
)

data class AIMEventError(
    val code: Int = 0,
    val message: String = "",
    val source: String = "",
)

/** 稳定事件类型（与 Go EventNames() 一致，平台按前缀订阅）。 */
object AIMEventTypes {
    val ALL: List<String> = listOf(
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
    )
}

