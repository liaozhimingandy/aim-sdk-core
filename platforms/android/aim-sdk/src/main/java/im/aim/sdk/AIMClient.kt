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
    val util = UtilApi(core)

    private var mediaEngine: AIMMediaEngine? = null

    /** 挂载 LiveKit 媒体引擎；null 表示卸载。 */
    fun setMediaEngine(engine: AIMMediaEngine?) {
        synchronized(mediaEngineLock) {
            if (engine != null) {
                engine.attach(core.handle)
                mediaEngine = engine
                AimRuntime.mediaEngine = engine
            } else {
                val owned = mediaEngine
                mediaEngine = null
                // 只卸载本客户端挂载的引擎，不能误清新客户端已挂载的全局引擎。
                if (owned != null && AimRuntime.mediaEngine === owned) {
                    AimRuntime.mediaEngine = null
                }
            }
        }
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

    /**
     * 通知 SDK 应用前后台状态：
     * 前台固定 120s 心跳；后台保持 10 分钟 120s 后按 120→180→240→300s 自适应探测。
     */
    suspend fun setBackgroundStatus(isBackground: Boolean) {
        core.callRaw("client.setBackgroundStatus", JSONObject().put("isBackground", isBackground))
    }

    fun events(): Flow<AIMEvent> = core.events()

    /** 关闭：先停 Core，再释放媒体与音频焦点。 */
    suspend fun close() {
        runCatching { core.callRaw("client.close") }
        synchronized(mediaEngineLock) {
            val owned = mediaEngine
            mediaEngine = null
            // 旧客户端在后台异步关闭时可能晚于新客户端创建；仅当全局引擎仍属于本客户端时才清空。
            if (owned != null && AimRuntime.mediaEngine === owned) {
                AimRuntime.mediaEngine = null
            }
        }
        core.close()
    }

    companion object {
        /** 串行化全局媒体引擎挂载/卸载，避免旧客户端关闭与重建客户端并发时互相覆盖。 */
        private val mediaEngineLock = Any()
        /**
         * SDK Core 版本号（例如 `v27.1.0-beta`），直接读取当前链接的 native 库，
         * 不依赖客户端初始化、登录或网络，可在集成启动时或关于页直接调用。
         */
        @JvmStatic
        fun version(): String {
            val native = runCatching { AimNative.nativeVersion().trim() }.getOrNull().orEmpty()
            return native.ifEmpty { "v${AIMProtocol.SDK_VERSION}" }
        }

        /** 创建 Client（open 内部包含 Go 侧 Start，最长 30s）。 */
        suspend fun create(config: AIMConfig): AIMClient =
            withTimeout(60_000) { AIMClient(AIMCore.open(config)) }
    }
}

class AuthApi internal constructor(private val core: AIMCore) {
    suspend fun setToken(token: String, expiresAt: Long = 0) {
        core.callRaw("auth.setToken", JSONObject().put("token", token).put("expiresAt", expiresAt))
    }

    /** 当前账号登录过的设备（含 isCurrent 标记）。 */
    suspend fun devices(): List<AIMDeviceInfo> {
        val obj = core.callRaw("auth.devices")
        return AIMDeviceInfo.list(obj.optJSONArray("devices"))
    }

    /** 设备登录事件的补偿查询；sinceMs 为 0 表示不设下界。 */
    suspend fun deviceEvents(sinceMs: Long = 0): AIMDeviceEventsPage {
        val obj = core.callRaw("auth.deviceEvents", JSONObject().put("sinceMs", sinceMs))
        return AIMDeviceEventsPage(
            events = AIMDeviceEvent.list(obj.optJSONArray("events")),
            serverTime = obj.optLong("serverTime"),
        )
    }

    /** 剔除指定设备，该设备会话与 Token 立即失效。 */
    suspend fun revokeDevice(deviceID: String) {
        core.callRaw("auth.revokeDevice", JSONObject().put("deviceID", deviceID))
    }

    /** 下线除当前设备外的其它设备，返回被撤销的设备数。 */
    suspend fun revokeOtherDevices(): Int =
        core.callRaw("auth.revokeOtherDevices").optInt("revokedDevices")

    /** 撤销当前账号全部设备（含本机）。 */
    suspend fun logoutAll(): Int =
        core.callRaw("auth.logoutAll").optInt("revokedSessions")

    /** 读取多端同步设置 {version, updatedAt, values}。 */
    suspend fun settings(): AIMUserSettings {
        val obj = core.callRaw("auth.getSettings")
        return AIMUserSettings(
            version = obj.optInt("version"),
            updatedAt = obj.optLong("updated_at"),
            values = obj.optJSONObject("values") ?: JSONObject(),
        )
    }

    /** 上传多端同步设置，返回服务端文档（含统一 updated_at）。 */
    suspend fun saveSettings(values: JSONObject): AIMUserSettings {
        val obj = core.callRaw("auth.saveSettings", JSONObject().put("values", values))
        return AIMUserSettings(
            version = obj.optInt("version"),
            updatedAt = obj.optLong("updated_at"),
            values = obj.optJSONObject("values") ?: JSONObject(),
        )
    }

    /** 扫码：校验二维码票据，返回待授权设备信息（不自动登录）。 */
    suspend fun qrScan(ticket: String): AIMQRScanResult {
        val obj = core.callRaw(
            "auth.qrScan",
            JSONObject().put("ticket", ticket).put("qrCode", ticket),
        )
        return AIMQRScanResult(
            qrLoginID = obj.optString("qr_login_id"),
            status = obj.optString("status"),
            deviceType = obj.optString("device_type"),
            deviceName = obj.optString("device_name"),
            platform = obj.optString("platform"),
            ip = obj.optString("ip"),
            createdAt = obj.optString("created_at"),
            expiresAt = obj.optString("expires_at"),
        )
    }

    /** 确认或拒绝扫码登录，返回服务端最新状态。 */
    suspend fun qrConfirm(qrLoginID: String, approve: Boolean): String =
        core.callRaw(
            "auth.qrConfirm",
            JSONObject().put("qrLoginID", qrLoginID).put("approve", approve),
        ).optString("status")
}

data class AIMDeviceInfo(
    val deviceID: String,
    val deviceType: String,
    val deviceName: String,
    val platform: String,
    val osVersion: String,
    val appVersion: String,
    val status: String,
    val isCurrent: Boolean,
    val firstLoginAt: String,
    val lastLoginAt: String,
    val lastActiveAt: String,
) {
    companion object {
        fun list(arr: JSONArray?): List<AIMDeviceInfo> {
            if (arr == null) return emptyList()
            return (0 until arr.length()).mapNotNull { i ->
                val o = arr.optJSONObject(i) ?: return@mapNotNull null
                AIMDeviceInfo(
                    deviceID = o.optString("device_id"),
                    deviceType = o.optString("device_type"),
                    deviceName = o.optString("device_name"),
                    platform = o.optString("platform"),
                    osVersion = o.optString("os_version"),
                    appVersion = o.optString("app_version"),
                    status = o.optString("status"),
                    isCurrent = o.optBoolean("is_current"),
                    firstLoginAt = o.optString("first_login_at"),
                    lastLoginAt = o.optString("last_login_at"),
                    lastActiveAt = o.optString("last_active_at"),
                )
            }
        }
    }
}

data class AIMDeviceEvent(
    val eventID: String,
    val action: String,
    val deviceID: String,
    val deviceType: String,
    val deviceName: String,
    val platform: String,
    val osVersion: String,
    val appVersion: String,
    val timestamp: Long,
) {
    companion object {
        fun list(arr: JSONArray?): List<AIMDeviceEvent> {
            if (arr == null) return emptyList()
            return (0 until arr.length()).mapNotNull { i ->
                val o = arr.optJSONObject(i) ?: return@mapNotNull null
                AIMDeviceEvent(
                    eventID = o.optString("eventID"),
                    action = o.optString("action"),
                    deviceID = o.optString("device_id"),
                    deviceType = o.optString("device_type"),
                    deviceName = o.optString("device_name"),
                    platform = o.optString("platform"),
                    osVersion = o.optString("os_version"),
                    appVersion = o.optString("app_version"),
                    timestamp = o.optLong("timestamp"),
                )
            }
        }
    }
}

data class AIMDeviceEventsPage(
    val events: List<AIMDeviceEvent>,
    val serverTime: Long,
)

data class AIMUserSettings(
    val version: Int,
    val updatedAt: Long,
    val values: JSONObject,
)

data class AIMQRScanResult(
    val qrLoginID: String,
    val status: String,
    val deviceType: String,
    val deviceName: String,
    val platform: String,
    val ip: String,
    val createdAt: String,
    val expiresAt: String,
)

class UserApi internal constructor(private val core: AIMCore) {
    /** 当前登录身份视图（userID/deviceID/login/state），不含昵称头像。 */
    suspend fun self(): AIMIdentity {
        val obj = core.callRaw("user.self")
        return AIMIdentity(
            obj.optString("userID"), obj.optString("deviceID"), obj.optInt("login"), obj.optString("state"),
        )
    }

    /** 通过 SDK Core 查询用户公开资料。 */
    suspend fun usersInfo(userIDs: List<String>): List<AIMUserProfile> {
        if (userIDs.isEmpty()) return emptyList()
        val obj = core.callRaw("user.getUsersInfo", JSONObject().put("userIDs", JSONArray(userIDs)))
        return AIMUserProfile.list(obj.optJSONArray("usersInfo"))
    }

    /** 通过 SDK Core 更新当前登录用户资料。 */
    suspend fun updateSelfInfo(nickname: String, faceURL: String, ex: String? = null) {
        val args = JSONObject().put("nickname", nickname).put("faceURL", faceURL)
        if (ex != null) args.put("ex", ex)
        core.callRaw("user.updateSelfInfo", args)
    }

    /**
     * 读取当前登录用户自己的公开用户名。
     * [AIMUserNameState.userName] 为空串表示未设置（平台展示"未设置"），不是错误。
     */
    suspend fun userName(): AIMUserNameState {
        val obj = core.callRaw("user.getUserName")
        return AIMUserNameState(
            userName = obj.optString("userName"),
            set = obj.optBoolean("set") || obj.optString("userName").isNotEmpty(),
            normalized = obj.optString("normalized"),
        )
    }

    /**
     * 设置或修改当前登录用户的用户名；[userName] 传空串表示清除（释放用户名）。
     * 唯一性、格式与保留字由服务端校验，失败时原用户名保持不变。
     */
    suspend fun setUserName(userName: String): AIMUserNameState {
        val obj = core.callRaw("user.setUserName", JSONObject().put("userName", userName))
        return AIMUserNameState(
            userName = obj.optString("userName"),
            set = obj.optString("userName").isNotEmpty(),
            normalized = obj.optString("normalized"),
        )
    }

    /** 用户名可用性检查（交互辅助）；[AIMUserNameCheck.reason] 为 invalid_format/taken/reserved/empty。 */
    suspend fun checkUserName(userName: String): AIMUserNameCheck {
        val obj = core.callRaw("user.checkUserName", JSONObject().put("userName", userName))
        return AIMUserNameCheck(
            available = obj.optBoolean("available"),
            reason = obj.optString("reason"),
            normalized = obj.optString("normalized"),
        )
    }

    /** 按用户名精确搜索用户；未命中返回 null（服务端不做模糊扫描）。 */
    suspend fun findByUserName(userName: String): AIMUserProfile? {
        val obj = core.callRaw("user.searchByUserName", JSONObject().put("userName", userName))
        if (!obj.optBoolean("found")) return null
        val user = obj.optJSONObject("user") ?: return null
        return AIMUserProfile.from(user)
    }
}

/** 当前用户的用户名状态；[set] 为 false 表示未设置。 */
data class AIMUserNameState(
    val userName: String,
    val set: Boolean,
    val normalized: String = "",
)

/** 用户名可用性检查结果；[available] 为 false 时 [reason] 说明原因。 */
data class AIMUserNameCheck(
    val available: Boolean,
    val reason: String,
    val normalized: String,
)

class ImApi internal constructor(private val core: AIMCore) {
    suspend fun sendText(recvID: String, text: String): AIMMessage {
        val obj = core.callRaw("im.sendText", JSONObject().put("recvID", recvID).put("text", text))
        return AIMMessage.from(obj)
    }

    /** 发送 SDK Core 支持的消息草稿（文本/图片/视频/语音/文件/位置/引用）。 */
    suspend fun sendMessage(draft: JSONObject, recvID: String = "", groupID: String = ""): JSONObject {
        val args = JSONObject().put("message", draft)
        if (recvID.isNotBlank()) args.put("recvID", recvID)
        if (groupID.isNotBlank()) args.put("groupID", groupID)
        return core.callRaw("im.sendMessage", args)
    }

    /** 撤回本人发送成功且仍在 2 分钟窗口内的消息；Core 负责更新本地缓存并发出撤回事件。 */
    suspend fun revokeMessage(conversationID: String, clientMsgID: String) {
        core.callRaw(
            "im.revokeMessage",
            JSONObject().put("conversationID", conversationID).put("clientMsgID", clientMsgID),
        )
    }

    suspend fun historyRaw(conversationID: String, startClientMsgID: String = "", count: Int = 20): JSONObject =
        core.callRaw(
            "im.history",
            JSONObject()
                .put("conversationID", conversationID)
                .put("startClientMsgID", startClientMsgID)
                .put("count", count),
        )

    suspend fun history(conversationID: String, startClientMsgID: String = "", count: Int = 20): AIMMessagePage =
        AIMMessagePage.from(historyRaw(conversationID, startClientMsgID, count))

    /** 为消息添加回应；返回该消息最新的汇总（服务端为准，幂等由服务端保证）。 */
    suspend fun addReaction(conversationID: String, messageID: String, emoji: String): AIMReactionResult =
        AIMReactionResult.from(
            core.callRaw(
                "im.addReaction",
                JSONObject()
                    .put("conversationID", conversationID)
                    .put("messageID", messageID)
                    .put("emoji", emoji),
            ),
        )

    /** 取消回应；同一用户同一 emoji 只有一行，重复取消不会报错。 */
    suspend fun removeReaction(conversationID: String, messageID: String, emoji: String): AIMReactionResult =
        AIMReactionResult.from(
            core.callRaw(
                "im.removeReaction",
                JSONObject()
                    .put("conversationID", conversationID)
                    .put("messageID", messageID)
                    .put("emoji", emoji),
            ),
        )

    /** 批量拉取回应汇总：一次最多 100 条消息，返回顺序与入参一致的消息条目。 */
    suspend fun listReactions(conversationID: String, messageIDs: List<String> = emptyList()): List<AIMReactionEntry> {
        val args = JSONObject().put("conversationID", conversationID)
        if (messageIDs.isNotEmpty()) args.put("messageIDs", JSONArray(messageIDs))
        val obj = core.callRaw("im.reactionList", args)
        return AIMReactionEntry.list(obj.optJSONArray("items"))
    }

    suspend fun conversations(): List<AIMConversation> =
        AIMConversation.list(core.callArray("im.conversations"))

    suspend fun friends(): List<AIMFriend> =
        AIMFriend.list(core.callArray("im.friends"))

    suspend fun groups(): List<AIMGroupInfo> =
        AIMGroupInfo.list(core.callArray("im.groups"))

    suspend fun friendApplications(): List<AIMFriendRequest> {
        val obj = core.callRaw("im.friendApplications")
        return AIMFriendRequest.list(obj.optJSONArray("friendRequests"))
    }

    suspend fun addFriend(toUserID: String, reqMsg: String) {
        core.callRaw("im.addFriend", JSONObject().put("toUserID", toUserID).put("reqMsg", reqMsg))
    }

    suspend fun respondFriendApplication(fromUserID: String, accept: Boolean, handleMsg: String = "") {
        core.callRaw(
            "im.respondFriendApplication",
            JSONObject().put("fromUserID", fromUserID).put("accept", accept).put("handleMsg", handleMsg),
        )
    }

    suspend fun deleteFriend(friendUserID: String) {
        core.callRaw("im.deleteFriend", JSONObject().put("friendUserID", friendUserID))
    }

    suspend fun updateFriend(friendUserID: String, remark: String? = null, isPinned: Boolean? = null, ex: String? = null) {
        val args = JSONObject().put("friendUserID", friendUserID)
        if (remark != null) args.put("remark", remark.trim())
        if (isPinned != null) args.put("isPinned", isPinned)
        if (ex != null) args.put("ex", ex)
        core.callRaw("im.updateFriend", args)
    }

    suspend fun blacklist(): List<AIMBlacklistEntry> {
        val obj = core.callRaw("im.blacklist")
        return AIMBlacklistEntry.list(obj.optJSONArray("blacks"))
    }

    suspend fun addBlack(blackUserID: String, ex: String = "") {
        core.callRaw("im.addBlack", JSONObject().put("blackUserID", blackUserID).put("ex", ex))
    }

    suspend fun removeBlack(blackUserID: String) {
        core.callRaw("im.removeBlack", JSONObject().put("blackUserID", blackUserID))
    }

    suspend fun groupsInfo(groupIDs: List<String>): List<AIMGroupInfo> {
        if (groupIDs.isEmpty()) return emptyList()
        val obj = core.callRaw("im.groupsInfo", JSONObject().put("groupIDs", JSONArray(groupIDs)))
        return AIMGroupInfo.list(obj.optJSONArray("groupInfos"))
    }

    suspend fun groupMembers(groupID: String, filter: Int = 0, offset: Int = 0, count: Int = 500): List<AIMGroupMember> {
        val obj = core.callRaw(
            "im.groupMembers",
            JSONObject().put("groupID", groupID).put("filter", filter).put("offset", offset).put("count", count),
        )
        return AIMGroupMember.list(obj.optJSONArray("members"))
    }

    suspend fun createGroup(groupName: String, memberUserIDs: List<String>): AIMGroupInfo {
        val obj = core.callRaw(
            "im.createGroup",
            JSONObject().put("groupName", groupName).put("memberUserIDs", JSONArray(memberUserIDs)),
        )
        return AIMGroupInfo.from(obj.optJSONObject("groupInfo") ?: JSONObject())
    }

    suspend fun updateGroup(
        groupID: String,
        groupName: String? = null,
        faceURL: String? = null,
        introduction: String? = null,
        notification: String? = null,
    ) {
        val args = JSONObject().put("groupID", groupID)
        if (groupName != null) args.put("groupName", groupName)
        if (faceURL != null) args.put("faceURL", faceURL)
        if (introduction != null) args.put("introduction", introduction)
        if (notification != null) args.put("notification", notification)
        core.callRaw("im.updateGroup", args)
    }

    suspend fun inviteGroupMembers(groupID: String, userIDs: List<String>, reason: String = "") {
        core.callRaw(
            "im.inviteGroupMembers",
            JSONObject().put("groupID", groupID).put("userIDs", JSONArray(userIDs)).put("reason", reason),
        )
    }

    suspend fun kickGroupMember(groupID: String, userID: String, reason: String = "") {
        core.callRaw(
            "im.kickGroupMember",
            JSONObject().put("groupID", groupID).put("userID", userID).put("reason", reason),
        )
    }

    suspend fun quitGroup(groupID: String) {
        core.callRaw("im.quitGroup", JSONObject().put("groupID", groupID))
    }

    suspend fun dismissGroup(groupID: String) {
        core.callRaw("im.dismissGroup", JSONObject().put("groupID", groupID))
    }

    suspend fun setGroupMemberRole(groupID: String, userID: String, roleLevel: Int) {
        core.callRaw(
            "im.setGroupMemberRole",
            JSONObject().put("groupID", groupID).put("userID", userID).put("roleLevel", roleLevel),
        )
    }

    suspend fun transferGroupOwner(groupID: String, newOwnerUserID: String) {
        core.callRaw(
            "im.transferGroupOwner",
            JSONObject().put("groupID", groupID).put("newOwnerUserID", newOwnerUserID),
        )
    }

    suspend fun markConversationRead(conversationID: String) {
        core.callRaw("im.markConversationRead", JSONObject().put("conversationID", conversationID))
    }

    suspend fun setConversation(conversationID: String, isPinned: Boolean? = null, recvMsgOpt: Int? = null) {
        val args = JSONObject().put("conversationID", conversationID)
        if (isPinned != null) args.put("isPinned", isPinned)
        if (recvMsgOpt != null) args.put("recvMsgOpt", recvMsgOpt)
        core.callRaw("im.setConversation", args)
    }

    suspend fun setConversationDraft(conversationID: String, draftText: String) {
        core.callRaw(
            "im.setConversationDraft",
            JSONObject().put("conversationID", conversationID).put("draftText", draftText),
        )
    }

    suspend fun clearConversation(conversationID: String) {
        core.callRaw("im.clearConversation", JSONObject().put("conversationID", conversationID))
    }

    suspend fun uploadFile(path: String, name: String, contentType: String = ""): AIMUploadResult {
        val obj = core.callRaw(
            "im.uploadFile",
            JSONObject().put("path", path).put("name", name).put("contentType", contentType),
        )
        return AIMUploadResult(
            url = obj.optString("url"),
            name = obj.optString("name").ifBlank { name },
            size = obj.optLong("size"),
            contentType = obj.optString("contentType").ifBlank { contentType.ifBlank { "application/octet-stream" } },
        )
    }

    /** 创建或复用当前用户个人邀请二维码；有效邀请复用，不会在每次调用时生成新 Token。 */
    suspend fun createFriendInvite(): AIMInviteCreateResult =
        AIMInviteCreateResult.from(core.callRaw("im.createFriendInvite"))

    /** 刷新个人邀请：撤销旧邀请并生成新凭证，旧二维码立即失效。 */
    suspend fun refreshFriendInvite(): AIMInviteCreateResult =
        AIMInviteCreateResult.from(core.callRaw("im.refreshFriendInvite"))

    /** 创建或复用群邀请二维码。groupID 必填，有效期与次数由服务端校验。 */
    suspend fun createGroupInvite(
        groupID: String,
        expireAt: Long = 0,
        expireSeconds: Long = 0,
        usageLimit: Int = 0,
        approvalRequired: Boolean = false,
    ): AIMInviteCreateResult {
        val args = JSONObject().put("groupID", groupID)
        if (expireAt > 0) args.put("expireAt", expireAt)
        if (expireSeconds > 0) args.put("expireSeconds", expireSeconds)
        if (usageLimit > 0) args.put("usageLimit", usageLimit)
        if (approvalRequired) args.put("approvalRequired", true)
        return AIMInviteCreateResult.from(core.callRaw("im.createGroupInvite", args))
    }

    /** 解析 Token 或统一邀请链接；先做本地链接校验，再通过 Core 调用 Server /qr/resolve。 */
    suspend fun resolveInvite(tokenOrUri: String): AIMInviteResolveResult =
        AIMInviteResolveResult.from(core.callRaw("im.resolveInvite", JSONObject().put("token", tokenOrUri)))

    /** 接受好友邀请；不自动调用，必须由用户在资料预览页确认后触发。 */
    suspend fun acceptFriendInvite(
        tokenOrUri: String,
        reqMsg: String = "",
        ex: String = "",
    ): AIMInviteAcceptFriendResult =
        AIMInviteAcceptFriendResult.from(
            core.callRaw(
                "im.acceptFriendInvite",
                JSONObject().put("token", tokenOrUri).put("reqMsg", reqMsg).put("ex", ex),
            ),
        )

    /** 接受群邀请；不自动调用，必须由用户确认后触发。 */
    suspend fun acceptGroupInvite(
        tokenOrUri: String,
        reqMsg: String = "",
        ex: String = "",
    ): AIMInviteAcceptGroupResult =
        AIMInviteAcceptGroupResult.from(
            core.callRaw(
                "im.acceptGroupInvite",
                JSONObject().put("token", tokenOrUri).put("reqMsg", reqMsg).put("ex", ex),
            ),
        )

    /** 撤销本人创建的邀请。 */
    suspend fun revokeInvite(inviteID: Long): AIMInviteRevokeResult =
        AIMInviteRevokeResult.from(core.callRaw("im.revokeInvite", JSONObject().put("inviteID", inviteID)))

    /** 分页查询本人创建的邀请；inviteType/status 传 0 表示不筛选。 */
    suspend fun getInviteList(
        page: Int = 1,
        pageSize: Int = 20,
        inviteType: Int = 0,
        status: Int = 0,
    ): AIMInviteListResult {
        val args = JSONObject().put("page", page).put("pageSize", pageSize)
        if (inviteType > 0) args.put("inviteType", inviteType)
        if (status > 0) args.put("status", status)
        return AIMInviteListResult.from(core.callRaw("im.getInviteList", args))
    }

    /**
     * 本地消息检索（会话内或全局）。args 为 SearchLocalMessagesParams 的 JSON：
     * conversationID（留空=全局）、keywordList、messageTypeList、pageIndex、count 等。
     *
     * 检索实现只在 SDK 内（本地 SQLite），端上不要再自己扫消息表。
     */
    suspend fun searchMessages(args: JSONObject): AIMSearchPage =
        AIMSearchPage.from(core.callRaw("im.searchMessages", args))

    /** 按会话名检索本地会话。 */
    suspend fun searchConversations(keyword: String): JSONArray =
        core.callArray("im.searchConversations", JSONObject().put("keyword", keyword))

    /** 按 SDK 统一口径聚合的未读统计（total/mutedTotal/remindTotal/atMeTotal）。 */
    suspend fun unreadSummary(): AIMUnreadSummary =
        AIMUnreadSummary.from(core.callRaw("im.unreadSummary"))

    /**
     * 提醒策略判定：把会话接收选项、@ 类型、前台会话与免打扰时段交给 SDK，
     * 返回是否弹通知、是否响铃、角标形态（number/dot/none）。
     */
    suspend fun notificationPolicy(args: JSONObject): AIMNotificationDecision =
        AIMNotificationDecision.from(core.callRaw("im.notificationPolicy", args))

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

/**
 * 端上各写一遍、规则又必须跨端一致的纯函数：Token 声明解析与服务地址自愈。
 * 对应 Go 侧 bindings/unified/util.go。
 */
class UtilApi internal constructor(private val core: AIMCore) {
    /** 解析 Access Token 声明（不验签）：userID/platformID/expiresAtMS/expiresInSeconds。 */
    suspend fun parseToken(token: String, nowMS: Long = 0): AIMTokenClaims =
        AIMTokenClaims.from(core.callRaw("util.parseToken", JSONObject().put("token", token).put("nowMS", nowMS)))

    /**
     * 服务地址自愈判定：可达性由端上 TCP 探测后传入，
     * 什么算官方域名、哪些内部端口不许直连由 SDK 统一判定。
     */
    suspend fun healEndpoint(
        current: String,
        official: String,
        currentReachable: Boolean,
        officialReachable: Boolean,
    ): AIMHealResult = AIMHealResult.from(
        core.callRaw(
            "util.healEndpoint",
            JSONObject()
                .put("current", current)
                .put("official", official)
                .put("currentReachable", currentReachable)
                .put("officialReachable", officialReachable),
        ),
    )
}

data class AIMTokenClaims(
    val valid: Boolean,
    val userID: String,
    val platformID: Int,
    val expiresAtMS: Long,
    val expiresInSeconds: Long,
    val issuedAtMS: Long,
    val error: String,
) {
    companion object {
        fun from(obj: JSONObject): AIMTokenClaims = AIMTokenClaims(
            valid = obj.optBoolean("valid"),
            userID = obj.optString("userID"),
            platformID = obj.optInt("platformID"),
            expiresAtMS = obj.optLong("expiresAtMS"),
            expiresInSeconds = obj.optLong("expiresInSeconds"),
            issuedAtMS = obj.optLong("issuedAtMS"),
            error = obj.optString("error"),
        )
    }
}

data class AIMHealResult(
    val url: String,
    val changed: Boolean,
    val action: String,
    val reason: String,
) {
    companion object {
        fun from(obj: JSONObject): AIMHealResult = AIMHealResult(
            url = obj.optString("url"),
            changed = obj.optBoolean("changed"),
            action = obj.optString("action"),
            reason = obj.optString("reason"),
        )
    }
}

data class AIMSearchBucket(
    val conversationID: String,
    val conversationType: Int,
    val showName: String,
    val messageCount: Int,
    /** 原始消息 JSON：调用方沿用既有 MessageContent.decodeRawJson 解码，避免 SDK 再定义一套消息模型。 */
    val messages: List<JSONObject>,
)

data class AIMSearchPage(
    val totalCount: Int,
    val buckets: List<AIMSearchBucket>,
) {
    companion object {
        fun from(obj: JSONObject): AIMSearchPage {
            val arr = obj.optJSONArray("searchResultItems") ?: JSONArray()
            val buckets = (0 until arr.length()).mapNotNull { i ->
                arr.optJSONObject(i)?.let { b ->
                    val msgs = b.optJSONArray("messageList") ?: JSONArray()
                    AIMSearchBucket(
                        conversationID = b.optString("conversationID"),
                        conversationType = b.optInt("conversationType"),
                        showName = b.optString("showName"),
                        messageCount = b.optInt("messageCount"),
                        messages = (0 until msgs.length()).mapNotNull { j -> msgs.optJSONObject(j) },
                    )
                }
            }
            return AIMSearchPage(obj.optInt("totalCount"), buckets)
        }
    }
}

data class AIMUnreadConversation(
    val conversationID: String,
    val unread: Int,
    val recvMsgOpt: Int,
    val isPinned: Boolean,
    val groupAtType: Int,
)

data class AIMUnreadSummary(
    val total: Int,
    val mutedTotal: Int,
    val remindTotal: Int,
    val atMeTotal: Int,
    val conversations: List<AIMUnreadConversation>,
) {
    companion object {
        fun from(obj: JSONObject): AIMUnreadSummary {
            val arr = obj.optJSONArray("conversations") ?: JSONArray()
            val items = (0 until arr.length()).mapNotNull { i ->
                arr.optJSONObject(i)?.let { c ->
                    AIMUnreadConversation(
                        conversationID = c.optString("conversationID"),
                        unread = c.optInt("unread"),
                        recvMsgOpt = c.optInt("recvMsgOpt"),
                        isPinned = c.optBoolean("isPinned"),
                        groupAtType = c.optInt("groupAtType"),
                    )
                }
            }
            return AIMUnreadSummary(
                total = obj.optInt("total"),
                mutedTotal = obj.optInt("mutedTotal"),
                remindTotal = obj.optInt("remindTotal"),
                atMeTotal = obj.optInt("atMeTotal"),
                conversations = items,
            )
        }
    }
}

data class AIMNotificationDecision(
    val notify: Boolean,
    val sound: Boolean,
    val vibrate: Boolean,
    val badgeMode: String,
    val reason: String,
) {
    companion object {
        fun from(obj: JSONObject): AIMNotificationDecision = AIMNotificationDecision(
            notify = obj.optBoolean("notify"),
            sound = obj.optBoolean("sound"),
            vibrate = obj.optBoolean("vibrate"),
            badgeMode = obj.optString("badgeMode", "number"),
            reason = obj.optString("reason"),
        )
    }
}

/** 单个 emoji 的回应聚合。 */
data class AIMReactionSummary(
    val emoji: String,
    val count: Int,
    val userIDs: List<String>,
) {
    companion object {
        fun list(arr: JSONArray?): List<AIMReactionSummary> {
            if (arr == null) return emptyList()
            return (0 until arr.length()).mapNotNull { i ->
                arr.optJSONObject(i)?.let { obj ->
                    val ids = obj.optJSONArray("userIDs")
                    AIMReactionSummary(
                        emoji = obj.optString("emoji"),
                        count = obj.optInt("count"),
                        userIDs = if (ids == null) emptyList() else (0 until ids.length()).map { ids.optString(it) },
                    )
                }
            }
        }
    }
}

/** add / remove 的返回：该消息最新的完整汇总。 */
data class AIMReactionResult(
    val messageID: String,
    val reactions: List<AIMReactionSummary>,
) {
    companion object {
        fun from(obj: JSONObject): AIMReactionResult = AIMReactionResult(
            messageID = obj.optString("messageID"),
            reactions = AIMReactionSummary.list(obj.optJSONArray("reactions")),
        )
    }
}

/** 批量查询里单条消息的汇总。 */
data class AIMReactionEntry(
    val messageID: String,
    val reactions: List<AIMReactionSummary>,
) {
    companion object {
        fun list(arr: JSONArray?): List<AIMReactionEntry> {
            if (arr == null) return emptyList()
            return (0 until arr.length()).mapNotNull { i ->
                arr.optJSONObject(i)?.let { obj ->
                    AIMReactionEntry(
                        messageID = obj.optString("messageID"),
                        reactions = AIMReactionSummary.list(obj.optJSONArray("reactions")),
                    )
                }
            }
        }
    }
}
