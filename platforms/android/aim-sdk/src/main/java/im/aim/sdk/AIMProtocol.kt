package im.aim.sdk

/** AIM 跨语言协议常量，唯一真源是 Go 的 bindings/unified/protocol.go。 */
object AIMProtocol {
    const val VERSION = "aim.v1"

    val METHODS: List<String> = listOf(
        "client.status",
        "auth.login",
        "auth.logout",
        "auth.setToken",
        "client.close",
        "user.self",
        "im.sendText",
        "im.history",
        "im.conversations",
        "im.friends",
        "im.groups",
        "im.invoke",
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

/** 统一事件信封。 */
data class AIMEvent(
    val protocol: String,
    val handle: String,
    val seq: Long,
    val category: String,
    val type: String,
    val key: String,
    val at: Long,
    val payload: org.json.JSONObject?,
)

/** 稳定事件类型（与 Go EventNames() 一致，平台按前缀订阅）。 */
object AIMEventTypes {
    val ALL: List<String> = listOf(
        "sdk.initialized",
        "sdk.login",
        "sdk.logout",
        "sdk.closed",
        "sdk.rtc_ready",
        "im.conn.connecting",
        "im.conn.connected",
        "im.conn.failed",
        "im.conn.kicked_offline",
        "im.message.new",
        "im.message.offline",
        "rtc.call.started",
        "rtc.call.incoming",
        "rtc.call.accepted",
        "rtc.call.connected",
        "rtc.call.ended",
        "rtc.call.failed",
        "rtc.call.participant_joined",
        "rtc.call.participant_left",
        "rtc.group.call.incoming",
        "rtc.group.call.invited",
        "rtc.group.call.accepted",
        "rtc.group.call.rejected",
        "rtc.group.call.ended",
        "rtc.group.call.participant_joined",
        "rtc.group.call.participant_left",
        "rtc.group.call.full",
        "rtc.media.connected",
        "rtc.media.disconnected",
        "rtc.media.failed",
        "rtc.token.expiring",
    )
}
