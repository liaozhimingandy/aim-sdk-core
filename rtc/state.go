package rtc

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// State 是 AIM 业务通话状态。它与 LiveKit 的媒体连接状态是两套状态：
// 业务状态可用于 UI 与权限判断，媒体状态只描述当前房间/轨道是否通。
type State int16

const (
	StateIdle         State = 0
	StateInitiating   State = 1
	StateRinging      State = 2
	StateAccepting    State = 3
	StateConnecting   State = 4
	StateConnected    State = 5
	StateReconnecting State = 6
	StateEnded        State = 7
	StateRejected     State = 8
	StateCancelled    State = 9
	StateFailed       State = 10
)

func (s State) String() string {
	switch s {
	case StateIdle:
		return "idle"
	case StateInitiating:
		return "initiating"
	case StateRinging:
		return "ringing"
	case StateAccepting:
		return "accepting"
	case StateConnecting:
		return "connecting"
	case StateConnected:
		return "connected"
	case StateReconnecting:
		return "reconnecting"
	case StateEnded:
		return "ended"
	case StateRejected:
		return "rejected"
	case StateCancelled:
		return "cancelled"
	case StateFailed:
		return "failed"
	default:
		return fmt.Sprintf("unknown(%d)", int16(s))
	}
}

// CallType 是通话媒体类型，数值与服务端保持一致。
type CallType int16

const (
	CallTypeAudio CallType = 1
	CallTypeVideo CallType = 2
)

// 服务端的通话状态数值（rtc_calls.state）。
const (
	serverStateInitiating int16 = 1
	serverStateRinging    int16 = 2
	serverStateConnected  int16 = 3
	serverStateEnded      int16 = 4
	serverStateRejected   int16 = 5
	serverStateCancelled  int16 = 6
	serverStateFailed     int16 = 7
)

var (
	ErrIllegalTransition = errors.New("illegal call state transition")
	ErrNoActiveCall      = errors.New("no active call")
	ErrCallNotFound      = errors.New("call not found")
	ErrNoPermission      = errors.New("no permission for this call action")
	ErrCallBusy          = errors.New("already in an active call")
	ErrCallTerminated    = errors.New("call already terminated")
	ErrEngineNotReady    = errors.New("media engine not ready")
	ErrNotConnected      = errors.New("media not connected")
	ErrInvalidArgs       = errors.New("invalid call arguments")
	ErrRTCDisabled       = errors.New("rtc disabled by server")
	// ErrDeviceUnauthorized：当前设备不是服务端为该用户绑定的通话设备。
	// 同一账号的其它设备不能凭 userID 换到可用的 LiveKit Token。
	ErrDeviceUnauthorized = errors.New("device is not authorized for this call")
)

// transitions 描述本包允许的本地状态迁移。服务端仍然会做二次校验，这里只是
// 让非法操作在本地就被拦下，避免重复接听、重复挂断。
var transitions = map[State][]State{
	StateIdle:         {StateInitiating, StateRinging, StateFailed},
	StateInitiating:   {StateRinging, StateConnecting, StateFailed, StateCancelled, StateRejected, StateEnded},
	StateRinging:      {StateAccepting, StateConnecting, StateCancelled, StateRejected, StateFailed, StateEnded},
	StateAccepting:    {StateConnecting, StateConnected, StateFailed, StateEnded},
	StateConnecting:   {StateConnected, StateReconnecting, StateFailed, StateEnded},
	StateConnected:    {StateReconnecting, StateEnded, StateFailed},
	StateReconnecting: {StateConnected, StateFailed, StateEnded},
	StateEnded:        {StateIdle},
	StateRejected:     {StateIdle},
	StateCancelled:    {StateIdle},
	StateFailed:       {StateIdle},
}

// CanTransition 判断状态迁移是否合法。
func CanTransition(from, to State) bool {
	for _, candidate := range transitions[from] {
		if candidate == to {
			return true
		}
	}
	return false
}

// Participant 是一名通话参与者。identity 由服务端签发，等于 userID + "_" + deviceID。
type Participant struct {
	UserID   string
	DeviceID string
	Identity string
	IsLocal  bool
	Audio    bool
	Video    bool
	JoinedAt time.Time
}

// Call 是一次通话的本地视图，所有字段读写都必须经过锁。
type Call struct {
	mu sync.RWMutex

	CallID       string
	RoomName     string
	Type         CallType
	CallerID     string
	CalleeID     string
	CallerDevice string
	CalleeDevice string
	State        State
	EndReason    string
	CreateTime   time.Time
	AnsweredTime time.Time
	EndTime      time.Time

	// Join 是服务端签发的 LiveKit 接入信息，客户端不得自行改写 room/identity。
	Join *JoinToken

	Participants map[string]*Participant
}

// Snapshot 是 Call 的只读快照，供 UI 与事件使用。
type Snapshot struct {
	CallID       string
	RoomName     string
	Type         CallType
	CallerID     string
	CalleeID     string
	State        State
	EndReason    string
	CreateTime   time.Time
	AnsweredTime time.Time
	EndTime      time.Time
	Participants []Participant
}

func (c *Call) Snapshot() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	participants := make([]Participant, 0, len(c.Participants))
	for _, p := range c.Participants {
		participants = append(participants, *p)
	}
	return Snapshot{
		CallID: c.CallID, RoomName: c.RoomName, Type: c.Type,
		CallerID: c.CallerID, CalleeID: c.CalleeID, State: c.State,
		EndReason: c.EndReason, CreateTime: c.CreateTime,
		AnsweredTime: c.AnsweredTime, EndTime: c.EndTime,
		Participants: participants,
	}
}

func (c *Call) setStateLocked(next State) error {
	// 重复置同一状态视为幂等成功：重复接听/重复挂断不能让状态机报错，
	// 否则上层会看到一次假的失败（真实终态重复请求由服务端幂等保证）。
	if c.State == next {
		return nil
	}
	if !CanTransition(c.State, next) {
		return fmt.Errorf("%w: %s -> %s", ErrIllegalTransition, c.State, next)
	}
	c.State = next
	return nil
}

// IsTerminalState 判断是否为终态（终态之间不再迁移，只允许 Reset 回 Idle）。
func (s State) IsTerminalState() bool {
	switch s {
	case StateEnded, StateRejected, StateCancelled, StateFailed:
		return true
	}
	return false
}
