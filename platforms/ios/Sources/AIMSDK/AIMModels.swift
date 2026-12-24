import Foundation

/// 1:1 通话快照，字段与 Go `unified.CallDTO` 完全一致。
public struct AIMCall: Decodable, Sendable {
    public let callID: String
    public let roomName: String
    public let callType: Int
    public let callerID: String
    public let calleeID: String
    public let state: Int
    public let stateName: String
    public let terminal: Bool
    public let endReason: String?
    public let createTime: Int64
    public let answeredTime: Int64
    public let endTime: Int64
    public let participants: [AIMParticipant]

    public var isVideo: Bool { callType == 2 }
}

public struct AIMParticipant: Decodable, Sendable {
    public let userID: String
    public let identity: String
    public let deviceID: String
}

/// 群通话快照，字段与 Go `unified.GroupCallDTO` 完全一致（四类状态分开）。
public struct AIMGroupCall: Decodable, Sendable {
    public let callID: String
    public let groupID: String
    public let roomName: String
    public let callType: Int
    public let initiatorID: String
    public let businessState: Int
    public let businessStateName: String
    public let endReason: String?
    public let maxParticipants: Int
    public let occupiedParticipants: Int
    public let createdAt: Int64
    public let startedAt: Int64
    public let endedAt: Int64
    public let selfState: Int
    public let selfStateName: String
    public let selfDeviceID: String
    public let selfIdentity: String
    public let mediaState: String
    public let localAudioEnabled: Bool
    public let localVideoEnabled: Bool
    public let localSpeakerEnabled: Bool
    public let participants: [AIMGroupParticipant]
}

public struct AIMGroupParticipant: Decodable, Sendable {
    public let userID: String
    public let deviceID: String
    public let identity: String
    public let state: Int
    public let stateName: String
    public let joinedAt: Int64
    public let leftAt: Int64
    public let isLocal: Bool
}

/// 发送/接收的消息（旧 SDK 的 MsgStruct JSON 子集，其余字段保留在 raw 里）。
public struct AIMMessage: Decodable, Sendable {
    public let clientMsgID: String
    public let serverMsgID: String?
    public let sendID: String?
    public let recvID: String?
    public let sessionType: Int?
    public let contentType: Int?
    public let seq: Int64?
    public let status: Int?
    public let createTime: Int64?
    public let text: String?

    private enum CodingKeys: String, CodingKey {
        case clientMsgID, serverMsgID, sendID, recvID, sessionType, contentType, seq, status, createTime, textElem
    }

    private struct TextElem: Decodable { let content: String }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        clientMsgID = try c.decodeIfPresent(String.self, forKey: .clientMsgID) ?? ""
        serverMsgID = try c.decodeIfPresent(String.self, forKey: .serverMsgID)
        sendID = try c.decodeIfPresent(String.self, forKey: .sendID)
        recvID = try c.decodeIfPresent(String.self, forKey: .recvID)
        sessionType = try c.decodeIfPresent(Int.self, forKey: .sessionType)
        contentType = try c.decodeIfPresent(Int.self, forKey: .contentType)
        seq = try c.decodeIfPresent(Int64.self, forKey: .seq)
        status = try c.decodeIfPresent(Int.self, forKey: .status)
        createTime = try c.decodeIfPresent(Int64.self, forKey: .createTime)
        text = (try? c.decode(TextElem.self, forKey: .textElem))?.content
    }
}

/// client.status 结果。
public struct AIMStatus: Decodable, Sendable {
    public let protocolVersion: String
    public let handle: String
    public let initialized: Bool
    public let state: String
    public let login: Int
    public let userID: String
    public let deviceID: String

    private enum CodingKeys: String, CodingKey {
        case protocolVersion = "protocol"
        case handle, initialized, state, login, userID, deviceID
    }
}

/// user.self 结果：只反映 Core 自己的身份视图，不含昵称/头像等资料。
public struct AIMIdentity: Decodable, Sendable {
    public let userID: String
    public let deviceID: String
    public let login: Int
    public let state: String
}

// MARK: - QR / Invite 模型

/// 邀请凭证（不包含明文 Token；Token 只在创建/刷新结果中返回）。
public struct AIMInvite: Decodable, Sendable {
    public let id: Int64
    public let inviteType: Int
    public let inviteTypeName: String?
    public let creatorUserID: String?
    public let targetID: String?
    public let expireAt: Int64
    public let usageLimit: Int
    public let usageCount: Int
    public let approvalRequired: Bool
    public let status: Int
    public let statusName: String?
    public let createdAt: Int64
    public let updatedAt: Int64
}

public struct AIMInviteCreateResult: Decodable, Sendable {
    public let token: String
    public let uri: String
    public let invite: AIMInvite?
    public let reused: Bool
    public let revokedOld: Int
}

public struct AIMInviteUserProfile: Decodable, Sendable {
    public let userID: String
    public let nickname: String
    public let faceURL: String
}

public struct AIMInviteGroupProfile: Decodable, Sendable {
    public let groupID: String
    public let groupName: String
    public let faceURL: String
    public let notification: String
    public let introduction: String
    public let ownerUserID: String
    public let memberCount: Int
    public let status: Int
    public let needVerification: Int
}

public struct AIMInviteResolveResult: Decodable, Sendable {
    public let inviteType: Int
    public let inviteTypeName: String?
    public let inviteStatus: Int
    public let targetID: String?
    public let user: AIMInviteUserProfile?
    public let group: AIMInviteGroupProfile?
    public let approvalRequired: Bool
    public let expireAt: Int64
    public let usageLimit: Int
    public let remainingUses: Int
}

public struct AIMInviteAcceptFriendResult: Decodable, Sendable {
    public let status: String
    public let targetUserID: String
    public let needApproval: Bool
}

public struct AIMInviteAcceptGroupResult: Decodable, Sendable {
    public let status: String
    public let groupID: String
    public let needApproval: Bool
}

public struct AIMInviteListResult: Decodable, Sendable {
    public let total: Int64
    public let list: [AIMInvite]
}

public struct AIMInviteRevokeResult: Decodable, Sendable {
    public let revoked: Bool
}

// MARK: - 公开用户名（user_name）

/// 当前用户的用户名状态；`set == false` 或空串表示未设置。
public struct AIMUserNameState: Decodable, Sendable {
    public let userName: String
    public let set: Bool
    public let normalized: String?

    private enum CodingKeys: String, CodingKey { case userName, set, normalized }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        let name = try c.decodeIfPresent(String.self, forKey: .userName) ?? ""
        self.userName = name
        self.set = (try c.decodeIfPresent(Bool.self, forKey: .set)) ?? !name.isEmpty
        self.normalized = try c.decodeIfPresent(String.self, forKey: .normalized)
    }
}

/// 用户名可用性检查结果；`reason` 取值 invalid_format / taken / reserved / empty。
public struct AIMUserNameCheck: Decodable, Sendable {
    public let available: Bool
    public let reason: String
    public let normalized: String?
}

/// 用户名精确搜索到的用户公开资料（不含 account_id、手机号、邮箱）。
public struct AIMPublicUser: Decodable, Sendable {
    public let userID: String
    public let nickname: String?
    public let faceURL: String?
    public let ex: String?
    public let userName: String?
}

public struct AIMUserNameSearchResult: Decodable, Sendable {
    public let found: Bool
    public let user: AIMPublicUser?
}
