package rtc

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// GroupCallState 是群通话业务状态（rtc_group_calls.state）。
// 它是服务端权威状态，不随某个成员或本机媒体断线而改变。
type GroupCallState int16

const (
	GroupCallStateActive GroupCallState = 1
	GroupCallStateEnded  GroupCallState = 4
)

func (s GroupCallState) String() string {
	switch s {
	case GroupCallStateActive:
		return "active"
	case GroupCallStateEnded:
		return "ended"
	default:
		return fmt.Sprintf("unknown(%d)", int16(s))
	}
}

// GroupMemberState 是群通话中单个用户的参与状态（rtc_group_call_members.join_state）。
// 只有 GroupMemberJoined / GroupMemberDisconnected 占用 9 人名额。
type GroupMemberState int16

const (
	GroupMemberInvited      GroupMemberState = 1
	GroupMemberRinging      GroupMemberState = 2
	GroupMemberAccepted     GroupMemberState = 3
	GroupMemberJoined       GroupMemberState = 4
	GroupMemberLeft         GroupMemberState = 5
	GroupMemberRejected     GroupMemberState = 6
	GroupMemberTimeout      GroupMemberState = 7
	GroupMemberRemoved      GroupMemberState = 8
	GroupMemberDisconnected GroupMemberState = 9
)

// OccupiesSlot 表示该状态是否占用群通话人数名额（与服务端 OccupiesSlot 一致）。
func (s GroupMemberState) OccupiesSlot() bool {
	return s == GroupMemberJoined || s == GroupMemberDisconnected
}

func (s GroupMemberState) String() string {
	switch s {
	case GroupMemberInvited:
		return "invited"
	case GroupMemberRinging:
		return "ringing"
	case GroupMemberAccepted:
		return "accepted"
	case GroupMemberJoined:
		return "joined"
	case GroupMemberLeft:
		return "left"
	case GroupMemberRejected:
		return "rejected"
	case GroupMemberTimeout:
		return "timeout"
	case GroupMemberRemoved:
		return "removed"
	case GroupMemberDisconnected:
		return "disconnected"
	default:
		return fmt.Sprintf("unknown(%d)", int16(s))
	}
}

// 群通话新增错误。与服务端错误码 1809-1813 一一对应，客户端可 errors.Is 判定。
var (
	// ErrGroupCallNotFound：群通话不存在（对应 1809）。
	ErrGroupCallNotFound = errors.New("group call not found")
	// ErrGroupCallFull：群通话人数已达上限（对应 1810）。10 人上限由服务端强制。
	ErrGroupCallFull = errors.New("group call is full")
	// ErrGroupCallActive：该群已有一场进行中的群通话（对应 1811）。
	ErrGroupCallActive = errors.New("group already has an active group call")
	// ErrNotGroupMember：当前用户不是该群成员（对应 1812）。
	ErrNotGroupMember = errors.New("not a member of the group")
	// ErrGroupCallForbidden：无权限执行该群通话操作（被禁言、非发起者/管理员等，对应 1813）。
	ErrGroupCallForbidden = errors.New("no permission for this group call action")
)

// ServerGroupCall 是服务端群通话主记录快照。
type ServerGroupCall struct {
	CallID          string `json:"callID"`
	GroupID         string `json:"groupID"`
	RoomName        string `json:"roomName"`
	CallType        int16  `json:"callType"`
	InitiatorID     string `json:"initiatorID"`
	State           int16  `json:"state"`
	MaxParticipants int    `json:"maxParticipants"`
	Participants    int    `json:"participants"`
	CreatedTime     int64  `json:"createdTime"`
	StartedTime     int64  `json:"startedTime"`
	EndTime         int64  `json:"endTime"`
	EndReason       string `json:"endReason"`
}

// ServerGroupMember 是服务端群通话成员参与状态。
type ServerGroupMember struct {
	UserID              string `json:"userID"`
	DeviceID            string `json:"deviceID"`
	ParticipantIdentity string `json:"participantIdentity"`
	JoinState           int16  `json:"joinState"`
	JoinedAt            int64  `json:"joinedAt"`
	LeftAt              int64  `json:"leftAt"`
	UpdateTime          int64  `json:"updateTime"`
}

// GroupCallEventMessage 是复用 IM WebSocket BusinessNotification 下发的群通话事件载荷。
// detail.key = "rtc.group_call"，detail.data 为该结构的 JSON。
type GroupCallEventMessage struct {
	EventID          string `json:"eventID"`
	CallID           string `json:"callID"`
	GroupID          string `json:"groupID"`
	EventType        string `json:"eventType"`
	CallType         int16  `json:"callType"`
	InitiatorID      string `json:"initiatorID"`
	UserID           string `json:"userID"`
	DeviceID         string `json:"deviceID"`
	State            int16  `json:"state"`
	ParticipantState int16  `json:"participantState"`
	Participants     int    `json:"participants"`
	MaxParticipants  int    `json:"maxParticipants"`
	Reason           string `json:"reason"`
	Timestamp        int64  `json:"timestamp"`
}

// 服务端群通话事件类型（与 internal/rtc/group_notify.go 一致）。
const (
	GroupEventTypeIncoming          = "rtc.group.incoming"
	GroupEventTypeInvited           = "rtc.group.invited"
	GroupEventTypeAccepted          = "rtc.group.accepted"
	GroupEventTypeRejected          = "rtc.group.rejected"
	GroupEventTypeParticipantJoined = "rtc.group.participant_joined"
	GroupEventTypeParticipantLeft   = "rtc.group.participant_left"
	GroupEventTypeParticipantRemove = "rtc.group.participant_removed"
	GroupEventTypeFull              = "rtc.group.full"
	GroupEventTypeEnded             = "rtc.group.ended"
	GroupEventTypeStateChanged      = "rtc.group.state_changed"
)

// ReportConnectionState 是客户端向服务端上报的媒体连接状态值。
const (
	ConnectionStateDisconnected = "disconnected"
	ConnectionStateReconnected  = "reconnected"
)

// GroupSignaling 是群通话信令层抽象。生产实现是 HTTPClient，测试可替换为内存实现。
type GroupSignaling interface {
	StartGroupCall(ctx context.Context, groupID string, callType CallType, deviceID string, inviteUserIDs []string) (*ServerGroupCall, *JoinToken, error)
	InviteGroupParticipants(ctx context.Context, callID string, userIDs []string) ([]*ServerGroupMember, error)
	AcceptGroupCall(ctx context.Context, callID, deviceID string) (*ServerGroupCall, *ServerGroupMember, error)
	RejectGroupCall(ctx context.Context, callID, deviceID, reason string) (*ServerGroupCall, *ServerGroupMember, error)
	JoinGroupCall(ctx context.Context, callID, deviceID string) (*ServerGroupCall, *JoinToken, error)
	LeaveGroupCall(ctx context.Context, callID, deviceID, reason string) (*ServerGroupCall, error)
	EndGroupCall(ctx context.Context, callID, reason string) (*ServerGroupCall, error)
	RemoveGroupCallMember(ctx context.Context, callID, targetUserID, reason string) (*ServerGroupCall, error)
	GetGroupCallState(ctx context.Context, callID string) (*ServerGroupCall, []*ServerGroupMember, error)
	GetGroupCallParticipants(ctx context.Context, callID string) ([]*ServerGroupMember, error)
	ListIncomingGroupCalls(ctx context.Context) ([]*ServerGroupCall, error)
	ReportGroupConnection(ctx context.Context, callID, deviceID, state string) (*ServerGroupCall, *ServerGroupMember, error)
}

// ---- SDK 本地事件（区别于服务端事件） ----

const (
	EventGroupCallStarted        EventType = "group.call.started"
	EventGroupCallIncoming       EventType = "group.call.incoming"
	EventGroupCallInvited        EventType = "group.call.invited"
	EventGroupCallAccepted       EventType = "group.call.accepted"
	EventGroupCallRejected       EventType = "group.call.rejected"
	EventGroupCallJoined         EventType = "group.call.joined"
	EventGroupCallLeft           EventType = "group.call.left"
	EventGroupCallEnded          EventType = "group.call.ended"
	EventGroupParticipantJoined  EventType = "group.call.participant_joined"
	EventGroupParticipantLeft    EventType = "group.call.participant_left"
	EventGroupParticipantRemoved EventType = "group.call.participant_removed"
	EventGroupCallFull           EventType = "group.call.full"
	EventGroupCallStateChanged   EventType = "group.call.state_changed"
	EventGroupMediaConnected     EventType = "group.media.connected"
	EventGroupMediaDisconnected  EventType = "group.media.disconnected"
	EventGroupMediaReconnecting  EventType = "group.media.reconnecting"
	EventGroupMediaReconnected   EventType = "group.media.reconnected"
	// 第五阶段：媒体重连失败（MediaFailed）与 Token 即将过期事件。
	EventGroupMediaFailed            EventType = "group.media.failed"
	EventGroupTokenExpiring          EventType = "group.token.expiring"
	EventGroupParticipantTrackSub    EventType = "group.call.participant_track_subscribed"
	EventGroupCallPeerParticipantAdd EventType = "group.call.peer_joined"
	EventGroupCallPeerParticipantDel EventType = "group.call.peer_left"
)

// GroupEvent 是群通话本地事件载荷。
// BusinessState 是群通话业务状态，SelfState 是当前用户参与状态，
// MediaState 是 LiveKit 媒体连接状态，LocalAudio/LocalVideo 是本地设备状态，四者互不覆盖。
type GroupEvent struct {
	Type             EventType
	EventID          string
	CallID           string
	GroupID          string
	UserID           string
	DeviceID         string
	BusinessState    GroupCallState
	SelfState        GroupMemberState
	ParticipantState GroupMemberState
	MediaState       MediaConnectionState
	LocalAudio       bool
	LocalVideo       bool
	Participants     int
	MaxParticipants  int
	Reason           string
	// TokenExpiresAt 仅在 EventGroupTokenExpiring 事件中有效：当前媒体 Token 过期时间（Unix 秒）。
	TokenExpiresAt int64
	At             time.Time
}

// GroupEventHandler 是群通话事件回调。
type GroupEventHandler func(GroupEvent)

// GroupEmitter 是群通话事件分发器。
type GroupEmitter struct {
	mu       sync.RWMutex
	nextID   uint64
	handlers map[EventType]map[uint64]GroupEventHandler
	all      map[uint64]GroupEventHandler
}

func newGroupEmitter() *GroupEmitter {
	return &GroupEmitter{handlers: map[EventType]map[uint64]GroupEventHandler{}, all: map[uint64]GroupEventHandler{}}
}

// On 订阅指定群通话事件，返回取消函数。
func (e *GroupEmitter) On(name EventType, h GroupEventHandler) func() {
	if h == nil {
		return func() {}
	}
	e.mu.Lock()
	e.nextID++
	id := e.nextID
	if e.handlers[name] == nil {
		e.handlers[name] = map[uint64]GroupEventHandler{}
	}
	e.handlers[name][id] = h
	e.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			e.mu.Lock()
			delete(e.handlers[name], id)
			e.mu.Unlock()
		})
	}
}

// OnAny 订阅全部群通话事件，返回取消函数。
func (e *GroupEmitter) OnAny(h GroupEventHandler) func() {
	if h == nil {
		return func() {}
	}
	e.mu.Lock()
	e.nextID++
	id := e.nextID
	e.all[id] = h
	e.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			e.mu.Lock()
			delete(e.all, id)
			e.mu.Unlock()
		})
	}
}

func (e *GroupEmitter) emit(evt GroupEvent) {
	if evt.At.IsZero() {
		evt.At = time.Now()
	}
	e.mu.RLock()
	handlers := make([]GroupEventHandler, 0, len(e.handlers[evt.Type]))
	for _, h := range e.handlers[evt.Type] {
		handlers = append(handlers, h)
	}
	all := make([]GroupEventHandler, 0, len(e.all))
	for _, h := range e.all {
		all = append(all, h)
	}
	e.mu.RUnlock()
	for _, h := range handlers {
		h(evt)
	}
	for _, h := range all {
		h(evt)
	}
}

// GroupParticipant 是群通话中的一名已占名额成员（joined / disconnected）。
type GroupParticipant struct {
	UserID   string
	DeviceID string
	Identity string
	State    GroupMemberState
	JoinedAt time.Time
	LeftAt   time.Time
	IsLocal  bool
}

// GroupCallSnapshot 是一次群通话的本地只读快照。四类状态分开存放，互不覆盖：
//   - 群通话业务状态：BusinessState / EndReason / MaxParticipants / OccupiedParticipants
//   - 当前用户参与状态：SelfState / SelfDeviceID / SelfIdentity / Join
//   - LiveKit 媒体连接状态：MediaState
//   - 本地音视频设备状态：LocalAudioEnabled / LocalVideoEnabled / LocalSpeakerEnabled
type GroupCallSnapshot struct {
	CallID      string
	GroupID     string
	RoomName    string
	CallType    CallType
	InitiatorID string

	BusinessState        GroupCallState
	EndReason            string
	MaxParticipants      int
	OccupiedParticipants int
	CreatedAt            time.Time
	StartedAt            time.Time
	EndedAt              time.Time

	SelfState    GroupMemberState
	SelfDeviceID string
	SelfIdentity string
	Join         *JoinToken

	MediaState          MediaConnectionState
	LocalAudioEnabled   bool
	LocalVideoEnabled   bool
	LocalSpeakerEnabled bool

	Participants []GroupParticipant
}
