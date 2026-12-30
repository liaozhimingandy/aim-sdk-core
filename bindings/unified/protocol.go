// Package unified 是 AIM SDK 的统一跨语言调用层。
//
// 目标：Web(wasm)、iOS/Android(C ABI)、Flutter/React Native(经各自桥)都调用同一套
// 方法名、参数和返回结构，业务语义、错误码与事件语义在 Go Core 里只定义一次。
//
// 本包只做「JSON 进 / JSON 出」的协议适配，不重写 IM/RTC 业务：
//   - Client 生命周期、登录、Token 全部交给 client.Client；
//   - 媒体由平台实现 engineBridge（命令 + 事件），Core 侧用 platform.NewRemoteEngine
//     把平台媒体接到 rtc.Manager / rtc.GroupManager。
//
// 协议版本固定为 aim.v1，任何破坏性变更都必须升版并在 docs/platform/AIM_SDK_API_REFERENCE.md 记录。
package unified

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"aim/aim-sdk-core/client"
	"aim/aim-sdk-core/core"
	"aim/aim-sdk-core/event"
	"aim/aim-sdk-core/rtc"
)

// ProtocolVersion 是跨语言协议版本。
const ProtocolVersion = "aim.v1"

// 统一错误码。跨平台必须一致，SDK 不得静默改写。
const (
	CodeOK                 = 0
	CodeInvalidArgument    = 4001
	CodeNotInitialized     = 4002
	CodeNotLoggedIn        = 4003
	CodeAlreadyInitialized = 4004
	CodeUnknownMethod      = 4005
	CodeInternal           = 4099

	// RTC 业务错误码（与服务端 1801-1813 对齐）。
	CodeCallNotFound       = 1801
	CodeIllegalTransition  = 1802
	CodeNoPermission       = 1803
	CodeCallBusy           = 1804
	CodeCallTerminated     = 1805
	CodeRTCDisabled        = 1806
	CodeRTCInvalidArgs     = 1807
	CodeDeviceUnauthorized = 1808
	CodeGroupCallNotFound  = 1809
	CodeGroupCallFull      = 1810
	CodeGroupCallActive    = 1811
	CodeNotGroupMember     = 1812
	CodeGroupForbidden     = 1813
	CodeEngineNotReady     = 1820
	CodeMediaNotConnected  = 1821

	// QR / Invite 业务错误码（与服务端 1901-1910 对齐）。
	CodeInviteNotFound            = 1901
	CodeInviteExpired             = 1902
	CodeInviteRevoked             = 1903
	CodeInviteExhausted           = 1904
	CodeInviteNoPermission        = 1905
	CodeInviteTargetNotFound      = 1906
	CodeInviteFriendRequestExists = 1907
	CodeInviteGroupMemberExists   = 1908
	CodeInviteGroupFull           = 1909
	CodeInviteGroupMemberBanned   = 1910
)

// Error 是跨语言错误对象。Code 稳定，Message 面向人，Kind 面向程序分支。
type Error struct {
	Code      int    `json:"code"`
	Kind      string `json:"kind"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("aim: %s code=%d: %s", e.Kind, e.Code, e.Message)
}

func newError(code int, kind, msg string) *Error {
	return &Error{Code: code, Kind: kind, Message: msg}
}

// errCodeTable 把 Core 的 sentinel error 映射成稳定错误码。
// 顺序敏感：先匹配更具体的错误。
var errCodeTable = []struct {
	err  error
	code int
	kind string
}{
	{client.ErrAlreadyInitialized, CodeAlreadyInitialized, "already_initialized"},
	{client.ErrNotInitialized, CodeNotInitialized, "not_initialized"},
	{client.ErrNotLoggedIn, CodeNotLoggedIn, "not_logged_in"},
	{rtc.ErrGroupCallFull, CodeGroupCallFull, "rtc_group_full"},
	{rtc.ErrGroupCallActive, CodeGroupCallActive, "rtc_group_active"},
	{rtc.ErrGroupCallNotFound, CodeGroupCallNotFound, "rtc_group_not_found"},
	{rtc.ErrGroupCallForbidden, CodeGroupForbidden, "rtc_group_forbidden"},
	{rtc.ErrNotGroupMember, CodeNotGroupMember, "rtc_not_group_member"},
	{rtc.ErrDeviceUnauthorized, CodeDeviceUnauthorized, "rtc_device_unauthorized"},
	{rtc.ErrCallBusy, CodeCallBusy, "rtc_call_busy"},
	{rtc.ErrCallTerminated, CodeCallTerminated, "rtc_call_terminated"},
	{rtc.ErrCallNotFound, CodeCallNotFound, "rtc_call_not_found"},
	{rtc.ErrIllegalTransition, CodeIllegalTransition, "rtc_illegal_transition"},
	{rtc.ErrNoPermission, CodeNoPermission, "rtc_no_permission"},
	{rtc.ErrRTCDisabled, CodeRTCDisabled, "rtc_disabled"},
	{rtc.ErrInvalidArgs, CodeRTCInvalidArgs, "rtc_invalid_args"},
	{rtc.ErrEngineNotReady, CodeEngineNotReady, "rtc_engine_not_ready"},
	{rtc.ErrNotConnected, CodeMediaNotConnected, "rtc_media_not_connected"},
}

// AsError 把任意 Go error 归一成跨语言 Error（平台层用它填自己的错误对象）。
func AsError(err error) *Error { return asError(err) }

// asError 把任意 Go error 归一成跨语言 Error，保留原始原因文本。
func asError(err error) *Error {
	if err == nil {
		return nil
	}
	var ue *Error
	if errors.As(err, &ue) {
		return ue
	}
	for _, row := range errCodeTable {
		if errors.Is(err, row.err) {
			return &Error{Code: row.code, Kind: row.kind, Message: err.Error()}
		}
	}
	var ce *core.Error
	if errors.As(err, &ce) {
		code := int(ce.Code)
		if code == 0 {
			// core.Error 只带 Kind 时，按 Kind 归一成协议码，避免平台收到 code=0。
			switch ce.Kind {
			case core.KindInvalidArgument:
				code = CodeInvalidArgument
			case core.KindNotInitialized, core.KindClosed:
				code = CodeNotInitialized
			case core.KindNotLoggedIn:
				code = CodeNotLoggedIn
			case core.KindAlreadyLoggedIn:
				code = CodeAlreadyInitialized
			default:
				code = CodeInternal
			}
		}
		return &Error{
			Code:      code,
			Kind:      string(ce.Kind),
			Message:   ce.Message,
			Retryable: ce.Retryable,
		}
	}
	if errors.Is(err, core.ErrClosed) || errors.Is(err, context.Canceled) {
		return &Error{Code: CodeNotInitialized, Kind: string(core.KindClosed), Message: err.Error()}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Code: CodeInternal, Kind: string(core.KindTimeout), Message: err.Error(), Retryable: true}
	}
	if errors.Is(err, core.ErrNotStarted) {
		return &Error{Code: CodeNotInitialized, Kind: string(core.KindNotInitialized), Message: err.Error()}
	}
	if errors.Is(err, core.ErrNotLoggedIn) {
		return &Error{Code: CodeNotLoggedIn, Kind: string(core.KindNotLoggedIn), Message: err.Error()}
	}
	return &Error{Code: CodeInternal, Kind: "internal", Message: err.Error()}
}

// MethodNames 是协议支持的全部方法名（跨平台门禁按此清单核对）。
//
// 命名约定：`<域>.<动作>`，camelCase 动作，参数与返回一律 JSON 对象。
func MethodNames() []string {
	return []string{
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
	}
}

// EventNames 是跨平台事件类型清单（稳定子集）。
//
// 真实事件名由 Core 拼装：IM 连接类为 `im.conn.<state>`，RTC 单呼为
// `rtc.call.<action>`，群通话为 `rtc.group.call.<action>`，媒体为
// `rtc.media.<state>`，SDK 生命周期为 `sdk.<action>`。平台侧按前缀订阅，
// 但常量清单用于文档与一致性门禁，必须与 Core 实际拼装结果一致。
func EventNames() []string {
	return []string{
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

		// 批量消息（单条或数组）与高级消息监听器事件。
		"im.message.new",
		"im.message.offline",
		"im.message_received",
		"im.offline_message",
		"im.online_only_message",
		"im.read_receipt",
		"im.message_revoked",
		"im.message_deleted",
		// 发送请求状态（与“收到新消息”主动事件分离）。
		"im.message.send_start",
		"im.message.send_progress",
		"im.message.send_success",
		"im.message.send_failed",
		"im.business.message_received",

		// 会话同步与变更。
		"im.conversation.sync_start",
		"im.conversation.sync_finish",
		"im.conversation.sync_progress",
		"im.conversation.sync_failed",
		"im.conversation.new",
		"im.conversation.changed",
		"im.conversation.unread_changed",
		"im.conversation.typing_changed",

		// 好友与黑名单。
		"im.friend.application_added",
		"im.friend.application_deleted",
		"im.friend.application_accepted",
		"im.friend.application_rejected",
		"im.friend.added",
		"im.friend.deleted",
		"im.friend.info_changed",
		"im.friend.black_added",
		"im.friend.black_deleted",

		// 群组与群成员。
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

		// 用户资料与在线状态。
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
	}
}

// EventEnvelope 是 Core 推给平台的统一事件信封。
//
// Type 使用 Core 既有事件名（`rtc.call.started` / `rtc.group.call.invited` /
// `rtc.media.connected` / `im.message.new` 等），Category 区分 im / rtc / system，
// Key 在有通话时是 CallID。
type EventEnvelope struct {
	Protocol       string           `json:"protocol"`
	Handle         string           `json:"handle"`
	Seq            uint64           `json:"seq"`
	EventID        string           `json:"eventId,omitempty"`
	Category       string           `json:"category"`
	Type           string           `json:"type"`
	Key            string           `json:"key"`
	At             int64            `json:"at"`
	AccountID      string           `json:"accountId,omitempty"`
	ConversationID string           `json:"conversationId,omitempty"`
	ClientMsgID    string           `json:"clientMsgID,omitempty"`
	ServerMsgID    string           `json:"serverMsgID,omitempty"`
	CorrelationID  string           `json:"correlationId,omitempty"`
	Error          *event.ErrorInfo `json:"error,omitempty"`
	Payload        json.RawMessage  `json:"payload,omitempty"`
}
