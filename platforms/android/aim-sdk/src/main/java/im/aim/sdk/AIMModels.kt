package im.aim.sdk

import org.json.JSONArray
import org.json.JSONObject

/** 1:1 通话快照，字段与 Go `unified.CallDTO` 完全一致。 */
data class AIMCall(
    val callID: String,
    val roomName: String,
    val callType: Int,
    val callerID: String,
    val calleeID: String,
    val state: Int,
    val stateName: String,
    val terminal: Boolean,
    val endReason: String,
    val createTime: Long,
    val answeredTime: Long,
    val endTime: Long,
    val participants: List<AIMParticipant>,
) {
    val isVideo: Boolean get() = callType == 2

    companion object {
        fun from(obj: JSONObject): AIMCall = AIMCall(
            callID = obj.optString("callID"),
            roomName = obj.optString("roomName"),
            callType = obj.optInt("callType"),
            callerID = obj.optString("callerID"),
            calleeID = obj.optString("calleeID"),
            state = obj.optInt("state"),
            stateName = obj.optString("stateName"),
            terminal = obj.optBoolean("terminal"),
            endReason = obj.optString("endReason"),
            createTime = obj.optLong("createTime"),
            answeredTime = obj.optLong("answeredTime"),
            endTime = obj.optLong("endTime"),
            participants = AIMParticipant.list(obj.optJSONArray("participants")),
        )
    }
}

data class AIMParticipant(val userID: String, val identity: String, val deviceID: String) {
    companion object {
        fun list(arr: JSONArray?): List<AIMParticipant> {
            if (arr == null) return emptyList()
            return (0 until arr.length()).map { i ->
                val o = arr.optJSONObject(i) ?: JSONObject()
                AIMParticipant(o.optString("userID"), o.optString("identity"), o.optString("deviceID"))
            }
        }
    }
}

/** 群通话快照，四类状态分开存放，与 Go `unified.GroupCallDTO` 一致。 */
data class AIMGroupCall(
    val callID: String,
    val groupID: String,
    val roomName: String,
    val callType: Int,
    val initiatorID: String,
    val businessState: Int,
    val businessStateName: String,
    val endReason: String,
    val maxParticipants: Int,
    val occupiedParticipants: Int,
    val createdAt: Long,
    val startedAt: Long,
    val endedAt: Long,
    val selfState: Int,
    val selfStateName: String,
    val selfDeviceID: String,
    val selfIdentity: String,
    val mediaState: String,
    val localAudioEnabled: Boolean,
    val localVideoEnabled: Boolean,
    val localSpeakerEnabled: Boolean,
    val participants: List<AIMGroupParticipant>,
) {
    companion object {
        fun from(obj: JSONObject): AIMGroupCall = AIMGroupCall(
            callID = obj.optString("callID"),
            groupID = obj.optString("groupID"),
            roomName = obj.optString("roomName"),
            callType = obj.optInt("callType"),
            initiatorID = obj.optString("initiatorID"),
            businessState = obj.optInt("businessState"),
            businessStateName = obj.optString("businessStateName"),
            endReason = obj.optString("endReason"),
            maxParticipants = obj.optInt("maxParticipants"),
            occupiedParticipants = obj.optInt("occupiedParticipants"),
            createdAt = obj.optLong("createdAt"),
            startedAt = obj.optLong("startedAt"),
            endedAt = obj.optLong("endedAt"),
            selfState = obj.optInt("selfState"),
            selfStateName = obj.optString("selfStateName"),
            selfDeviceID = obj.optString("selfDeviceID"),
            selfIdentity = obj.optString("selfIdentity"),
            mediaState = obj.optString("mediaState"),
            localAudioEnabled = obj.optBoolean("localAudioEnabled"),
            localVideoEnabled = obj.optBoolean("localVideoEnabled"),
            localSpeakerEnabled = obj.optBoolean("localSpeakerEnabled"),
            participants = AIMGroupParticipant.list(obj.optJSONArray("participants")),
        )

        fun list(arr: JSONArray?): List<AIMGroupCall> {
            if (arr == null) return emptyList()
            return (0 until arr.length()).mapNotNull { i -> arr.optJSONObject(i)?.let(::from) }
        }
    }
}

data class AIMGroupParticipant(
    val userID: String,
    val deviceID: String,
    val identity: String,
    val state: Int,
    val stateName: String,
    val joinedAt: Long,
    val leftAt: Long,
    val isLocal: Boolean,
) {
    companion object {
        fun list(arr: JSONArray?): List<AIMGroupParticipant> {
            if (arr == null) return emptyList()
            return (0 until arr.length()).map { i ->
                val o = arr.optJSONObject(i) ?: JSONObject()
                AIMGroupParticipant(
                    userID = o.optString("userID"),
                    deviceID = o.optString("deviceID"),
                    identity = o.optString("identity"),
                    state = o.optInt("state"),
                    stateName = o.optString("stateName"),
                    joinedAt = o.optLong("joinedAt"),
                    leftAt = o.optLong("leftAt"),
                    isLocal = o.optBoolean("isLocal"),
                )
            }
        }
    }
}

/** 消息（旧 SDK MsgStruct JSON 的稳定子集）。 */
data class AIMMessage(
    val clientMsgID: String,
    val serverMsgID: String,
    val sendID: String,
    val recvID: String,
    val sessionType: Int,
    val contentType: Int,
    val seq: Long,
    val status: Int,
    val createTime: Long,
    val text: String,
) {
    companion object {
        fun from(obj: JSONObject): AIMMessage = AIMMessage(
            clientMsgID = obj.optString("clientMsgID"),
            serverMsgID = obj.optString("serverMsgID"),
            sendID = obj.optString("sendID"),
            recvID = obj.optString("recvID"),
            sessionType = obj.optInt("sessionType"),
            contentType = obj.optInt("contentType"),
            seq = obj.optLong("seq"),
            status = obj.optInt("status"),
            createTime = obj.optLong("createTime"),
            text = obj.optJSONObject("textElem")?.optString("content") ?: "",
        )
    }
}

data class AIMMessagePage(
    val messageList: List<AIMMessage>,
    val isEnd: Boolean,
) {
    companion object {
        fun from(obj: JSONObject): AIMMessagePage {
            val arr = obj.optJSONArray("messageList")
            val list = if (arr == null) emptyList() else (0 until arr.length()).mapNotNull { i ->
                arr.optJSONObject(i)?.let(AIMMessage::from)
            }
            return AIMMessagePage(list, obj.optBoolean("isEnd", true))
        }
    }
}

/** 会话条目：来自 SDK Core LocalConversation 的稳定字段。 */
data class AIMConversation(
    val conversationID: String,
    val conversationType: Int,
    val showName: String,
    val unreadCount: Int,
    val faceURL: String = "",
    val userID: String = "",
    val groupID: String = "",
    val recvMsgOpt: Int = 0,
    val isPinned: Boolean = false,
    val draftText: String = "",
    val latestMsg: String = "",
    val latestMsgSendTime: Long = 0,
) {
    companion object {
        fun list(arr: JSONArray?): List<AIMConversation> {
            if (arr == null) return emptyList()
            return (0 until arr.length()).map { i ->
                val o = arr.optJSONObject(i) ?: JSONObject()
                from(o)
            }
        }

        fun from(o: JSONObject): AIMConversation = AIMConversation(
            conversationID = o.optString("conversationID"),
            conversationType = o.optInt("conversationType"),
            showName = o.optString("showName"),
            unreadCount = o.optInt("unreadCount"),
            faceURL = o.optString("faceURL"),
            userID = o.optString("userID"),
            groupID = o.optString("groupID"),
            recvMsgOpt = o.optInt("recvMsgOpt"),
            isPinned = o.optBoolean("isPinned"),
            draftText = o.optString("draftText"),
            latestMsg = o.optString("latestMsg"),
            latestMsgSendTime = o.optLong("latestMsgSendTime"),
        )
    }
}

data class AIMUserProfile(
    val userID: String,
    val nickname: String = "",
    val faceURL: String = "",
    val createTime: Long = 0,
    val ex: String = "",
) {
    companion object {
        fun from(o: JSONObject): AIMUserProfile = AIMUserProfile(
            userID = o.optString("userID"),
            nickname = o.optString("nickname"),
            faceURL = o.optString("faceURL"),
            createTime = o.optLong("createTime"),
            ex = o.optString("ex"),
        )

        fun list(arr: JSONArray?): List<AIMUserProfile> {
            if (arr == null) return emptyList()
            return (0 until arr.length()).mapNotNull { i -> arr.optJSONObject(i)?.let(::from) }
        }
    }
}

data class AIMFriend(
    val friendUserID: String,
    val nickname: String = "",
    val faceURL: String = "",
    val remark: String = "",
    val isPinned: Boolean = false,
    val ex: String = "",
    val createTime: Long = 0,
) {
    companion object {
        fun from(o: JSONObject): AIMFriend = AIMFriend(
            friendUserID = o.optString("friendUserID").ifBlank { o.optString("userID") },
            nickname = o.optString("nickname"),
            faceURL = o.optString("faceURL"),
            remark = o.optString("remark"),
            isPinned = o.optBoolean("isPinned"),
            ex = o.optString("ex"),
            createTime = o.optLong("createTime"),
        )

        fun list(arr: JSONArray?): List<AIMFriend> {
            if (arr == null) return emptyList()
            return (0 until arr.length()).mapNotNull { i -> arr.optJSONObject(i)?.let(::from) }
        }
    }
}

data class AIMFriendRequest(
    val fromUserID: String,
    val toUserID: String = "",
    val nickname: String = "",
    val faceURL: String = "",
    val reqMsg: String = "",
    val handleResult: Int = 0,
    val createTime: Long = 0,
) {
    companion object {
        fun list(arr: JSONArray?): List<AIMFriendRequest> {
            if (arr == null) return emptyList()
            return (0 until arr.length()).mapNotNull { i ->
                val o = arr.optJSONObject(i) ?: return@mapNotNull null
                AIMFriendRequest(
                    fromUserID = o.optString("fromUserID"),
                    toUserID = o.optString("toUserID"),
                    nickname = o.optString("fromNickname").ifBlank { o.optString("nickname") },
                    faceURL = o.optString("fromFaceURL").ifBlank { o.optString("faceURL") },
                    reqMsg = o.optString("reqMsg"),
                    handleResult = o.optInt("handleResult"),
                    createTime = o.optLong("createTime"),
                )
            }
        }
    }
}

data class AIMBlacklistEntry(
    val userID: String,
    val nickname: String = "",
    val faceURL: String = "",
    val createTime: Long = 0,
) {
    companion object {
        fun list(arr: JSONArray?): List<AIMBlacklistEntry> {
            if (arr == null) return emptyList()
            return (0 until arr.length()).mapNotNull { i ->
                val o = arr.optJSONObject(i) ?: return@mapNotNull null
                AIMBlacklistEntry(
                    userID = o.optString("userID"),
                    nickname = o.optString("nickname"),
                    faceURL = o.optString("faceURL"),
                    createTime = o.optLong("createTime"),
                )
            }
        }
    }
}

data class AIMGroupInfo(
    val groupID: String,
    val groupName: String = "",
    val faceURL: String = "",
    val ownerUserID: String = "",
    val memberCount: Int = 0,
    val introduction: String = "",
    val notification: String = "",
    val createTime: Long = 0,
    val groupType: Int = 0,
    val status: Int = 0,
) {
    companion object {
        fun from(o: JSONObject): AIMGroupInfo = AIMGroupInfo(
            groupID = o.optString("groupID"),
            groupName = o.optString("groupName"),
            faceURL = o.optString("faceURL"),
            ownerUserID = o.optString("ownerUserID"),
            memberCount = o.optInt("memberCount"),
            introduction = o.optString("introduction"),
            notification = o.optString("notification"),
            createTime = o.optLong("createTime"),
            groupType = o.optInt("groupType"),
            status = o.optInt("status"),
        )

        fun list(arr: JSONArray?): List<AIMGroupInfo> {
            if (arr == null) return emptyList()
            return (0 until arr.length()).mapNotNull { i ->
                arr.optJSONObject(i)?.let(::from)?.takeIf { it.groupID.isNotBlank() }
            }
        }
    }
}

data class AIMGroupMember(
    val groupID: String,
    val userID: String,
    val nickname: String = "",
    val faceURL: String = "",
    val roleLevel: Int = 20,
    val joinTime: Long = 0,
    val muteEndTime: Long = 0,
) {
    companion object {
        fun list(arr: JSONArray?): List<AIMGroupMember> {
            if (arr == null) return emptyList()
            return (0 until arr.length()).mapNotNull { i ->
                val o = arr.optJSONObject(i) ?: return@mapNotNull null
                AIMGroupMember(
                    groupID = o.optString("groupID"),
                    userID = o.optString("userID"),
                    nickname = o.optString("nickname"),
                    faceURL = o.optString("faceURL"),
                    roleLevel = o.optInt("roleLevel", 20),
                    joinTime = o.optLong("joinTime"),
                    muteEndTime = o.optLong("muteEndTime"),
                )
            }
        }
    }
}

data class AIMUploadResult(
    val url: String,
    val name: String = "",
    val size: Long = 0,
    val contentType: String = "application/octet-stream",
)

data class AIMDevice(val deviceID: String, val label: String, val kind: String) {
    companion object {
        fun list(obj: JSONObject): List<AIMDevice> {
            val arr = obj.optJSONArray("devices") ?: return emptyList()
            return (0 until arr.length()).map { i ->
                val o = arr.optJSONObject(i) ?: JSONObject()
                AIMDevice(o.optString("deviceID"), o.optString("label"), o.optString("kind"))
            }
        }
    }
}

data class AIMStatus(
    val protocol: String,
    val handle: String,
    val initialized: Boolean,
    val state: String,
    val login: Int,
    val userID: String,
    val deviceID: String,
)

/** user.self：Core 自身身份视图，不含昵称/头像等资料。 */
data class AIMIdentity(val userID: String, val deviceID: String, val login: Int, val state: String)
