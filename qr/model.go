// Package qr contains the platform-neutral QR / Invite domain models and
// validation helpers exposed by AIM SDK Core.
//
// Business rules, token generation, expiry and usage accounting live on the
// Server. This package only carries models and client-side link validation.
package qr

const (
	// InviteTypeFriend is a personal friend invite.
	InviteTypeFriend int32 = 1
	// InviteTypeGroup is a group join invite.
	InviteTypeGroup int32 = 2
)

const (
	// InviteStatusActive means the invite is still usable.
	InviteStatusActive int32 = 1
	// InviteStatusRevoked means the invite was revoked by its creator.
	InviteStatusRevoked int32 = 2
	// InviteStatusExpired means the invite passed its expiry time.
	InviteStatusExpired int32 = 3
	// InviteStatusExhausted means the invite reached its usage limit.
	InviteStatusExhausted int32 = 4
)

// QR / Invite business error codes (aligned with Server 1901-1910).
const (
	CodeInviteNotFound            int32 = 1901
	CodeInviteExpired             int32 = 1902
	CodeInviteRevoked             int32 = 1903
	CodeInviteExhausted           int32 = 1904
	CodeInviteNoPermission        int32 = 1905
	CodeInviteTargetNotFound      int32 = 1906
	CodeInviteFriendRequestExists int32 = 1907
	CodeInviteGroupMemberExists   int32 = 1908
	CodeInviteGroupFull           int32 = 1909
	CodeInviteGroupMemberBanned   int32 = 1910

	// CodeInvalidInviteArgument is the SDK-local input validation error code
	// (unified protocol CodeInvalidArgument), used before any Server request.
	CodeInvalidInviteArgument int32 = 4001
)

// InviteErrorKind returns the stable machine-readable error kind for an invite
// error code. Non-invite codes return "server".
func InviteErrorKind(code int32) string {
	switch code {
	case CodeInviteNotFound:
		return "invite_not_found"
	case CodeInviteExpired:
		return "invite_expired"
	case CodeInviteRevoked:
		return "invite_revoked"
	case CodeInviteExhausted:
		return "invite_exhausted"
	case CodeInviteNoPermission:
		return "invite_no_permission"
	case CodeInviteTargetNotFound:
		return "invite_target_not_found"
	case CodeInviteFriendRequestExists:
		return "friend_request_exists"
	case CodeInviteGroupMemberExists:
		return "group_member_exists"
	case CodeInviteGroupFull:
		return "group_full"
	case CodeInviteGroupMemberBanned:
		return "group_member_banned"
	case CodeInvalidInviteArgument:
		return "invalid_argument"
	case 1001: // Server ArgsError
		return "invalid_argument"
	default:
		return "server"
	}
}

// InviteStatusName returns a readable status name.
func InviteStatusName(status int32) string {
	switch status {
	case InviteStatusActive:
		return "active"
	case InviteStatusRevoked:
		return "revoked"
	case InviteStatusExpired:
		return "expired"
	case InviteStatusExhausted:
		return "exhausted"
	default:
		return "unknown"
	}
}

// Invite is the SDK-facing invitation credential model.
//
// The clear-text Token is never stored in Invite; it is returned only by
// CreateFriendInvite / RefreshFriendInvite / CreateGroupInvite.
type Invite struct {
	ID               int64  `json:"id"`
	InviteType       int32  `json:"inviteType"`
	InviteTypeName   string `json:"inviteTypeName"`
	CreatorUserID    string `json:"creatorUserID"`
	TargetID         string `json:"targetID"`
	ExpireAt         int64  `json:"expireAt"`
	UsageLimit       int32  `json:"usageLimit"`
	UsageCount       int32  `json:"usageCount"`
	ApprovalRequired bool   `json:"approvalRequired"`
	Status           int32  `json:"status"`
	StatusName       string `json:"statusName"`
	CreatedAt        int64  `json:"createdAt"`
	UpdatedAt        int64  `json:"updatedAt"`
}

// InviteTypeName returns a readable invite type name.
func InviteTypeName(inviteType int32) string {
	switch inviteType {
	case InviteTypeFriend:
		return "friend"
	case InviteTypeGroup:
		return "group"
	default:
		return "unknown"
	}
}

// CreateInviteResult is returned by all create / refresh operations.
type CreateInviteResult struct {
	Token      string  `json:"token"`
	URI        string  `json:"uri"`
	Invite     *Invite `json:"invite,omitempty"`
	Reused     bool    `json:"reused"`
	RevokedOld int     `json:"revokedOld"`
}

// CreateGroupInviteRequest configures a group invite.
type CreateGroupInviteRequest struct {
	GroupID          string `json:"groupID"`
	ExpireAt         int64  `json:"expireAt,omitempty"`
	ExpireSeconds    int64  `json:"expireSeconds,omitempty"`
	UsageLimit       int32  `json:"usageLimit,omitempty"`
	ApprovalRequired bool   `json:"approvalRequired,omitempty"`
}

// UserProfile is the inviter public profile returned when resolving a friend
// invite. It deliberately excludes private account fields.
type UserProfile struct {
	UserID   string `json:"userID"`
	Nickname string `json:"nickname"`
	FaceURL  string `json:"faceURL"`
}

// GroupProfile is the public group profile returned when resolving a group
// invite. It deliberately excludes the member list.
type GroupProfile struct {
	GroupID          string `json:"groupID"`
	GroupName        string `json:"groupName"`
	FaceURL          string `json:"faceURL"`
	Notification     string `json:"notification"`
	Introduction     string `json:"introduction"`
	OwnerUserID      string `json:"ownerUserID"`
	MemberCount      int32  `json:"memberCount"`
	Status           int32  `json:"status"`
	NeedVerification int32  `json:"needVerification"`
}

// ResolveInviteResult carries only the fields returned by Server
// /qr/resolve. TargetID and InviteStatus are deterministic projections of a
// successful resolve (target profile ID / active state).
type ResolveInviteResult struct {
	InviteType       int32         `json:"inviteType"`
	InviteTypeName   string        `json:"inviteTypeName"`
	InviteStatus     int32         `json:"inviteStatus"`
	TargetID         string        `json:"targetID,omitempty"`
	User             *UserProfile  `json:"user,omitempty"`
	Group            *GroupProfile `json:"group,omitempty"`
	ApprovalRequired bool          `json:"approvalRequired"`
	ExpireAt         int64         `json:"expireAt"`
	UsageLimit       int32         `json:"usageLimit"`
	RemainingUses    int32         `json:"remainingUses"`
}

// AcceptFriendInviteResult is returned by AcceptFriendInvite.
type AcceptFriendInviteResult struct {
	Status       string `json:"status"`
	TargetUserID string `json:"targetUserID"`
	NeedApproval bool   `json:"needApproval"`
}

// AcceptGroupInviteResult is returned by AcceptGroupInvite.
type AcceptGroupInviteResult struct {
	Status       string `json:"status"`
	GroupID      string `json:"groupID"`
	NeedApproval bool   `json:"needApproval"`
}

// GetInviteListRequest matches Server GET /qr/list query parameters.
type GetInviteListRequest struct {
	Page       int   `json:"page"`
	PageSize   int   `json:"pageSize"`
	InviteType int32 `json:"inviteType,omitempty"`
	Status     int32 `json:"status,omitempty"`
}

// InviteListResult is returned by GetInviteList.
type InviteListResult struct {
	Total int64    `json:"total"`
	List  []Invite `json:"list"`
}

// RevokeInviteResult is returned by RevokeInvite.
type RevokeInviteResult struct {
	Revoked bool `json:"revoked"`
}
