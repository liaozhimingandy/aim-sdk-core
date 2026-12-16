package im.aim.sdk

import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.withTimeout
import org.json.JSONArray
import org.json.JSONObject

/**
 * 统一 Client：一个实例同时提供 IM 与 RTC，共享登录身份、Token、设备标识。
 *
 * 所有方法都是 suspend，调用方在自己的生命周期作用域里执行；
 * 关闭请用 [close]，会释放 Core、媒体与音频焦点。
 */
class AIMClient private constructor(val core: AIMCore) {

    val auth = AuthApi(core)
    val user = UserApi(core)
    val im = ImApi(core)
    val rtc = RtcApi(core)
    val group = GroupApi(core)
    val media = MediaApi(core)

    private var mediaEngine: AIMMediaEngine? = null

    /** 挂载 LiveKit 媒体引擎；null 表示卸载。 */
    fun setMediaEngine(engine: AIMMediaEngine?) {
        engine?.attach(core.handle)
        mediaEngine = engine
        AimRuntime.mediaEngine = engine
    }

    internal fun mediaEngineOrNull(): AIMMediaEngine? = mediaEngine

    /** 安装前台服务/音频焦点/前后台生命周期。 */
    fun installLifecycle(lifecycle: AIMLifecycle) = lifecycle.install(this)

    suspend fun login(userID: String, token: String): AIMIdentity {
        val obj = core.callRaw("auth.login", JSONObject().put("userID", userID).put("token", token))
        return AIMIdentity(obj.optString("userID"), "", obj.optInt("login"), "")
    }

    suspend fun setToken(token: String, expiresAt: Long = 0) {
        core.callRaw("auth.setToken", JSONObject().put("token", token).put("expiresAt", expiresAt))
    }

    suspend fun logout() {
        core.callRaw("auth.logout")
    }

    suspend fun status(): AIMStatus {
        val obj = core.callRaw("client.status")
        return AIMStatus(
            protocol = obj.optString("protocol"),
            handle = obj.optString("handle"),
            initialized = obj.optBoolean("initialized"),
            state = obj.optString("state"),
            login = obj.optInt("login"),
            userID = obj.optString("userID"),
            deviceID = obj.optString("deviceID"),
        )
    }

    fun events(): Flow<AIMEvent> = core.events()

    /** 关闭：先停 Core，再释放媒体与音频焦点。 */
    suspend fun close() {
        runCatching { core.callRaw("client.close") }
        setMediaEngine(null)
        core.close()
    }

    companion object {
        /** 创建 Client（open 内部包含 Go 侧 Start，最长 30s）。 */
        suspend fun create(config: AIMConfig): AIMClient =
            withTimeout(60_000) { AIMClient(AIMCore.open(config)) }
    }
}

class AuthApi internal constructor(private val core: AIMCore) {
    suspend fun setToken(token: String, expiresAt: Long = 0) {
        core.callRaw("auth.setToken", JSONObject().put("token", token).put("expiresAt", expiresAt))
    }
}

class UserApi internal constructor(private val core: AIMCore) {
    /** 当前登录身份视图（userID/deviceID/login/state），不含昵称头像。 */
    suspend fun self(): AIMIdentity {
        val obj = core.callRaw("user.self")
        return AIMIdentity(
            obj.optString("userID"), obj.optString("deviceID"), obj.optInt("login"), obj.optString("state"),
        )
    }
}

class ImApi internal constructor(private val core: AIMCore) {
    suspend fun sendText(recvID: String, text: String): AIMMessage {
        val obj = core.callRaw("im.sendText", JSONObject().put("recvID", recvID).put("text", text))
        return AIMMessage.from(obj)
    }

    suspend fun history(conversationID: String, startClientMsgID: String = "", count: Int = 20): AIMMessagePage =
        AIMMessagePage.from(
            core.callRaw(
                "im.history",
                JSONObject()
                    .put("conversationID", conversationID)
                    .put("startClientMsgID", startClientMsgID)
                    .put("count", count),
            ),
        )

    suspend fun conversations(): List<AIMConversation> =
        AIMConversation.list(core.callArray("im.conversations"))

    suspend fun friends(): List<AIMConversation> = AIMConversation.list(core.callArray("im.friends"))

    suspend fun groups(): List<AIMConversation> = AIMConversation.list(core.callArray("im.groups"))

    /** 调用旧注册表同步方法；argsJson 是 JSON 数组字符串。 */
    suspend fun invoke(method: String, argsJson: String = "[]"): JSONObject =
        core.callRaw("im.invoke", JSONObject().put("method", method).put("args", argsJson))
}

class RtcApi internal constructor(private val core: AIMCore) {
    suspend fun startCall(calleeID: String, callType: Int = 2): AIMCall =
        AIMCall.from(core.callRaw("rtc.startCall", JSONObject().put("calleeID", calleeID).put("callType", callType)))

    suspend fun acceptCall(callID: String): AIMCall = call("rtc.acceptCall", callID)
    suspend fun rejectCall(callID: String, reason: String = ""): AIMCall =
        AIMCall.from(core.callRaw("rtc.rejectCall", JSONObject().put("callID", callID).put("reason", reason)))
    suspend fun cancelCall(callID: String): AIMCall = call("rtc.cancelCall", callID)
    suspend fun endCall(callID: String, reason: String = ""): AIMCall =
        AIMCall.from(core.callRaw("rtc.endCall", JSONObject().put("callID", callID).put("reason", reason)))
    suspend fun getState(callID: String): AIMCall = call("rtc.getState", callID)

    /** 无活跃通话返回 null。 */
    suspend fun activeCall(): AIMCall? = emptyToNull(core.callRaw("rtc.activeCall"))?.let(AIMCall::from)

    suspend fun participants(): List<AIMParticipant> =
        AIMParticipant.list(core.callArray("rtc.participants"))

    suspend fun incomingCalls(): List<AIMCall> = objects(core.callArray("rtc.incomingCalls")).map(AIMCall::from)

    private suspend fun call(method: String, callID: String): AIMCall =
        AIMCall.from(core.callRaw(method, JSONObject().put("callID", callID)))
}

class GroupApi internal constructor(private val core: AIMCore) {
    suspend fun start(groupID: String, invite: List<String> = emptyList(), callType: Int = 2): AIMGroupCall =
        AIMGroupCall.from(
            core.callRaw(
                "rtc.group.start",
                JSONObject()
                    .put("groupID", groupID)
                    .put("inviteUserIDs", JSONArray(invite))
                    .put("callType", callType),
            ),
        )

    suspend fun invite(callID: String, users: List<String>): List<String> {
        val arr = core.callArray("rtc.group.invite", JSONObject().put("callID", callID).put("userIDs", JSONArray(users)))
        return (0 until arr.length()).map { arr.optString(it) }
    }

    suspend fun accept(callID: String): AIMGroupCall = simple("rtc.group.accept", callID)
    suspend fun reject(callID: String, reason: String = ""): AIMGroupCall =
        AIMGroupCall.from(core.callRaw("rtc.group.reject", JSONObject().put("callID", callID).put("reason", reason)))
    suspend fun join(callID: String): AIMGroupCall = simple("rtc.group.join", callID)
    suspend fun leave(callID: String, reason: String = ""): AIMGroupCall =
        AIMGroupCall.from(core.callRaw("rtc.group.leave", JSONObject().put("callID", callID).put("reason", reason)))
    suspend fun end(callID: String, reason: String = ""): AIMGroupCall =
        AIMGroupCall.from(core.callRaw("rtc.group.end", JSONObject().put("callID", callID).put("reason", reason)))
    suspend fun remove(callID: String, userID: String, reason: String = ""): AIMGroupCall =
        AIMGroupCall.from(
            core.callRaw("rtc.group.remove", JSONObject().put("callID", callID).put("userID", userID).put("reason", reason)),
        )
    suspend fun state(callID: String): AIMGroupCall = simple("rtc.group.state", callID)

    suspend fun participants(callID: String): List<AIMGroupParticipant> =
        AIMGroupParticipant.list(core.callArray("rtc.group.participants", JSONObject().put("callID", callID)))

    suspend fun active(): AIMGroupCall? = emptyToNull(core.callRaw("rtc.group.active"))?.let(AIMGroupCall::from)

    suspend fun incoming(): List<AIMGroupCall> = objects(core.callArray("rtc.group.incoming")).map(AIMGroupCall::from)

    suspend fun mediaState(): String = core.callRaw("rtc.group.mediaState").optString("state")

    private suspend fun simple(method: String, callID: String): AIMGroupCall =
        AIMGroupCall.from(core.callRaw(method, JSONObject().put("callID", callID)))
}

class MediaApi internal constructor(private val core: AIMCore) {
    suspend fun microphone(enabled: Boolean) = toggle("rtc.media.microphone", enabled)
    suspend fun camera(enabled: Boolean) = toggle("rtc.media.camera", enabled)
    suspend fun speaker(enabled: Boolean) = toggle("rtc.media.speaker", enabled)

    suspend fun switchCamera() {
        core.callRaw("rtc.media.switchCamera")
    }

    suspend fun videoQuality(quality: String) {
        core.callRaw("rtc.media.videoQuality", JSONObject().put("quality", quality))
    }

    suspend fun devices(): List<AIMDevice> = AIMDevice.list(core.callRaw("rtc.media.devices"))

    suspend fun state(): String = core.callRaw("rtc.media.state").optString("state")

    private suspend fun toggle(method: String, enabled: Boolean) {
        core.callRaw(method, JSONObject().put("enabled", enabled))
    }
}

private fun emptyToNull(obj: JSONObject): JSONObject? {
    if (obj.length() == 0) return null
    if (obj.has("callID") && obj.optString("callID").isEmpty()) return null
    return obj
}

private fun objects(arr: JSONArray): List<JSONObject> =
    (0 until arr.length()).mapNotNull { arr.optJSONObject(it) }
