package rtc

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Manager 管理本机当前通话。一个 Manager 同时只允许一通活跃通话。
// 所有状态修改都在 Manager.mu 下完成，服务端返回的快照优先于本地推测。
type Manager struct {
	mu        sync.RWMutex
	active    *Call
	deviceID  string
	signaling Signaling
	engine    MediaEngine
	events    *Emitter
	// tokenCancel 用于在重置/重建 Token 时取消「Token 即将过期」监听。
	tokenCancel chan struct{}
	// tokenLead 为 Token 过期提醒提前量（0 使用默认 60s；测试可调小）。
	tokenLead time.Duration
}

// NewManager 创建通话管理器。deviceID 用来区分同一账号的不同设备，
// 必须稳定（例如浏览器持久化的一份随机 ID），重连时保持不变。
func NewManager(signaling Signaling, engine MediaEngine, deviceID string) *Manager {
	m := &Manager{
		deviceID:  deviceID,
		signaling: signaling,
		engine:    engine,
		events:    newEmitter(),
	}
	if engine != nil {
		engine.SetEventHandler(m.onEngineEvent)
	}
	return m
}

// Events 返回事件订阅入口。
func (m *Manager) Events() *Emitter { return m.events }

// HandleEngineEvent 把平台媒体事件转交给本管理器（供多管理器共享同一个 MediaEngine 时使用）。
func (m *Manager) HandleEngineEvent(e EngineEvent) { m.onEngineEvent(e) }

func (m *Manager) activeCall() *Call {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.active
}

// GetActiveCall 返回当前通话快照，没有通话时返回 nil。
func (m *Manager) GetActiveCall() *Snapshot {
	call := m.activeCall()
	if call == nil {
		return nil
	}
	s := call.Snapshot()
	return &s
}

// GetCallState 返回指定通话的服务端状态。
func (m *Manager) GetCallState(ctx context.Context, callID string) (*ServerCall, error) {
	return m.signaling.GetCall(ctx, callID)
}

// IncomingCalls 拉取本机待接听的来电。
func (m *Manager) IncomingCalls(ctx context.Context) ([]*ServerCall, error) {
	return m.signaling.ListIncoming(ctx)
}

// StartCall 发起语音/视频通话，并在本地先行加入媒体房间以缩短首帧时间。
func (m *Manager) StartCall(ctx context.Context, calleeID string, callType CallType) (*Snapshot, error) {
	if calleeID == "" {
		return nil, fmt.Errorf("%w: calleeID required", ErrCallNotFound)
	}
	m.mu.RLock()
	busy := m.active != nil && m.active.IsActiveState()
	m.mu.RUnlock()
	if busy {
		return nil, ErrCallBusy
	}
	sc, err := m.signaling.StartCall(ctx, calleeID, callType, m.deviceID)
	if err != nil {
		return nil, err
	}
	call := &Call{
		CallID: sc.CallID, RoomName: sc.RoomName, Type: callType,
		CallerID: sc.CallerID, CalleeID: sc.CalleeID,
		State: StateInitiating, CreateTime: time.Now(),
		Participants: map[string]*Participant{},
	}
	m.mu.Lock()
	m.active = call
	m.mu.Unlock()

	m.events.emit(Event{Type: EventCallStarted, CallID: call.CallID, State: call.State})
	m.setState(call, StateRinging, "")

	if err := m.joinAndConnect(ctx, call); err != nil {
		// 业务通话已建立，媒体暂不可用；保持 ringing，由调用方决定是否重试。
		m.events.emit(Event{Type: EventMediaDisconnected, CallID: call.CallID, Reason: err.Error()})
	} else {
		m.setState(call, StateConnecting, "")
	}
	return m.snapshotOf(call), nil
}

// AcceptCall 被叫接听。
func (m *Manager) AcceptCall(ctx context.Context, callID string) (*Snapshot, error) {
	m.mu.Lock()
	call := m.active
	if call == nil || call.CallID != callID {
		// 来电尚未在本机登记，先用服务端状态补一条本地视图。
		sc, err := m.signaling.GetCall(ctx, callID)
		if err != nil {
			m.mu.Unlock()
			return nil, err
		}
		call = &Call{
			CallID: sc.CallID, RoomName: sc.RoomName, Type: CallType(sc.CallType),
			CallerID: sc.CallerID, CalleeID: sc.CalleeID,
			State: StateRinging, CreateTime: time.Now(),
			Participants: map[string]*Participant{},
		}
		m.active = call
	}
	if err := call.setStateLocked(StateAccepting); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	m.mu.Unlock()

	m.events.emit(Event{Type: EventCallAccepted, CallID: call.CallID, State: StateAccepting})
	sc, join, err := m.signaling.AcceptCall(ctx, callID, m.deviceID)
	if err != nil {
		m.setState(call, StateFailed, err.Error())
		return nil, err
	}
	call.mu.Lock()
	call.State = StateConnecting
	call.Join = join
	call.AnsweredTime = time.UnixMilli(sc.AnsweredTime)
	call.mu.Unlock()

	if err := m.connect(ctx, call, join); err != nil {
		// 业务上已经接听，但媒体没连上：保持 Connecting，不能标记 Connected。
		// 上层可据此重试媒体连接（重新 AcceptCall / 走媒体重连），业务通话仍然有效。
		call.mu.Lock()
		call.State = StateConnecting
		call.mu.Unlock()
		m.events.emit(Event{Type: EventMediaFailed, CallID: callID, State: StateConnecting, Reason: err.Error()})
		m.events.emit(Event{Type: EventMediaDisconnected, CallID: callID, MediaState: MediaDisconnected, Reason: err.Error()})
		// 业务侧已受理接听（服务端 Connected），但媒体没连上：状态保持 Connecting，
		// 同时把失败原因返回给上层，由平台决定是否重试媒体或结束通话。
		return m.snapshotOf(call), err
	}
	// 引擎在 Connect 内同步回调 connected 时，业务状态已由媒体回调推进到 Connected，
	// 而且 call.connected 也已发出；这里只做幂等返回，不重复发事件。
	call.mu.Lock()
	already := call.State == StateConnected
	call.mu.Unlock()
	if already {
		return m.snapshotOf(call), nil
	}
	m.setState(call, StateConnected, "")
	m.events.emit(Event{Type: EventCallConnected, CallID: callID, State: StateConnected})
	return m.snapshotOf(call), nil
}

// RejectCall 被叫拒绝来电。
func (m *Manager) RejectCall(ctx context.Context, callID, reason string) (*Snapshot, error) {
	m.mu.Lock()
	call := m.active
	if call == nil || call.CallID != callID {
		call = &Call{CallID: callID, State: StateRinging, Participants: map[string]*Participant{}}
		m.active = call
	}
	prev := call.State
	if err := call.setStateLocked(StateRejected); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	m.mu.Unlock()
	if _, err := m.signaling.RejectCall(ctx, callID, reason); err != nil {
		// 服务端没接受这次拒绝时，本地不能停在 rejected：回滚并上报失败。
		m.rollback(call, prev, err)
		return nil, err
	}
	m.disconnectMedia(ctx, call)
	m.events.emit(Event{Type: EventCallEnded, CallID: callID, State: StateRejected, Reason: reason})
	return m.snapshotOf(call), nil
}

// CancelCall 主叫取消振铃中的通话。
func (m *Manager) CancelCall(ctx context.Context, callID string) (*Snapshot, error) {
	call := m.activeCall()
	if call == nil || call.CallID != callID {
		return nil, ErrNoActiveCall
	}
	m.mu.Lock()
	prev := call.State
	if err := call.setStateLocked(StateCancelled); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	m.mu.Unlock()
	if _, err := m.signaling.CancelCall(ctx, callID); err != nil {
		m.rollback(call, prev, err)
		return nil, err
	}
	m.disconnectMedia(ctx, call)
	m.events.emit(Event{Type: EventCallEnded, CallID: callID, State: StateCancelled})
	return m.snapshotOf(call), nil
}

// EndCall 任一方挂断。重复挂断幂等：本地已处于终态时直接返回当前快照。
func (m *Manager) EndCall(ctx context.Context, callID, reason string) (*Snapshot, error) {
	call := m.activeCall()
	if call == nil || call.CallID != callID {
		return nil, ErrNoActiveCall
	}
	m.mu.Lock()
	prev := call.State
	alreadyEnded := prev == StateEnded
	if err := call.setStateLocked(StateEnded); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	m.mu.Unlock()
	if alreadyEnded {
		// 本地已结束且已向服务端报过一次；再次挂断不重复发信令，直接幂等返回。
		return m.snapshotOf(call), nil
	}
	if _, err := m.signaling.EndCall(ctx, callID, reason); err != nil {
		m.rollback(call, prev, err)
		return nil, err
	}
	m.disconnectMedia(ctx, call)
	m.events.emit(Event{Type: EventCallEnded, CallID: callID, State: StateEnded, Reason: reason})
	return m.snapshotOf(call), nil
}

// rollback 把本地业务状态退回动作前的状态，并上报一次 call.failed（信令失败不改业务结论）。
func (m *Manager) rollback(call *Call, prev State, err error) {
	if call == nil || err == nil {
		return
	}
	call.mu.Lock()
	call.State = prev
	call.mu.Unlock()
	m.events.emit(Event{Type: EventCallFailed, CallID: call.CallID, State: prev, Reason: err.Error()})
}

// Reconcile 用服务端状态推进本地业务状态，供上层在无推送时兜底轮询。
// 只做「服务端已更靠后」的单向推进：不会把本地更靠后的状态回退成服务端的早期状态。
func (m *Manager) Reconcile(ctx context.Context) (*Snapshot, error) {
	call := m.activeCall()
	if call == nil {
		return nil, ErrNoActiveCall
	}
	sc, err := m.signaling.GetCall(ctx, call.CallID)
	if err != nil {
		return nil, err
	}
	m.ApplyServerState(call, sc)
	return m.snapshotOf(call), nil
}

// ApplyServerState 把服务端通话记录推进到本地状态机，并发出对应事件。
// 服务端终态（结束/拒绝/取消/失败）会释放本地媒体资源。
func (m *Manager) ApplyServerState(call *Call, sc *ServerCall) {
	if call == nil || sc == nil {
		return
	}
	call.mu.Lock()
	prev := call.State
	if sc.AnsweredTime > 0 && call.AnsweredTime.IsZero() {
		call.AnsweredTime = time.UnixMilli(sc.AnsweredTime)
	}
	call.mu.Unlock()

	var next State
	switch sc.State {
	case serverStateConnected:
		next = StateConnected
	case serverStateEnded:
		next = StateEnded
	case serverStateRejected:
		next = StateRejected
	case serverStateCancelled:
		next = StateCancelled
	case serverStateFailed:
		next = StateFailed
	default:
		return
	}
	m.mu.Lock()
	err := call.setStateLocked(next)
	state := call.State
	if err == nil {
		state = next
	}
	m.mu.Unlock()
	if err != nil {
		return
	}
	if prev == state {
		return
	}
	switch state {
	case StateConnected:
		m.events.emit(Event{Type: EventCallConnected, CallID: call.CallID, State: StateConnected})
	case StateEnded, StateRejected, StateCancelled, StateFailed:
		m.disconnectMedia(context.Background(), call)
		call.mu.Lock()
		if sc.EndReason != "" {
			call.EndReason = sc.EndReason
		}
		if sc.EndTime > 0 {
			call.EndTime = time.UnixMilli(sc.EndTime)
		}
		call.mu.Unlock()
		m.events.emit(Event{Type: EventCallEnded, CallID: call.CallID, State: state, Reason: sc.EndReason})
	}
}

// EndCallRemote 结束一个本地没有视图、但服务端仍在进行的通话。
//
// 典型场景：进程重启、多设备/多端登录后，本端只拿到了 call_id。此时不能要求
// 本地状态机存在 active call，否则用户永远挂不掉这通电话。本地有视图时直接
// 转给 EndCall，保证状态机只有一条结束路径。
func (m *Manager) EndCallRemote(ctx context.Context, callID, reason string) (*Snapshot, error) {
	if call := m.activeCall(); call != nil && call.CallID == callID {
		return m.EndCall(ctx, callID, reason)
	}
	if _, err := m.signaling.EndCall(ctx, callID, reason); err != nil {
		return nil, err
	}
	m.events.emit(Event{Type: EventCallEnded, CallID: callID, State: StateEnded, Reason: reason})
	return nil, nil
}

// Reset 在通话彻底结束后清理本地视图。
func (m *Manager) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tokenCancel != nil {
		close(m.tokenCancel)
		m.tokenCancel = nil
	}
	m.active = nil
}

func (m *Manager) joinAndConnect(ctx context.Context, call *Call) error {
	join, err := m.signaling.GetToken(ctx, call.CallID, m.deviceID)
	if err != nil {
		return err
	}
	return m.connect(ctx, call, join)
}

func (m *Manager) connect(ctx context.Context, call *Call, join *JoinToken) error {
	if err := ValidateEngine(m.engine); err != nil {
		return err
	}
	if join == nil {
		return fmt.Errorf("%w: empty join token", ErrEngineNotReady)
	}
	call.mu.Lock()
	call.Join = join
	if call.Participants == nil {
		call.Participants = map[string]*Participant{}
	}
	call.mu.Unlock()
	if err := m.engine.Connect(ctx, join); err != nil {
		return err
	}
	m.watchTokenExpiry(call, join)
	return nil
}

// watchTokenExpiry 在单人通话媒体 Token 接近过期时发出 EventTokenExpiring（不改变业务状态）。
func (m *Manager) watchTokenExpiry(call *Call, join *JoinToken) {
	if call == nil || join == nil || join.ExpiresAt <= 0 {
		return
	}
	m.mu.RLock()
	lead := m.tokenLead
	m.mu.RUnlock()
	delay, ok := tokenExpiringDelay(time.Unix(join.ExpiresAt, 0), time.Now(), lead)
	if !ok {
		return
	}
	cancel := make(chan struct{})
	m.mu.Lock()
	if m.tokenCancel != nil {
		close(m.tokenCancel)
	}
	m.tokenCancel = cancel
	m.mu.Unlock()
	go func() {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-cancel:
			return
		case <-timer.C:
			if m.activeCall() != call {
				return
			}
			call.mu.RLock()
			same := call.Join == join
			call.mu.RUnlock()
			if !same || !call.IsActiveState() {
				return
			}
			m.events.emit(Event{
				Type: EventTokenExpiring, CallID: call.CallID,
				TokenExpiresAt: join.ExpiresAt, Reason: "token_expiring",
			})
		}
	}()
}

func (m *Manager) disconnectMedia(ctx context.Context, call *Call) {
	if m.engine == nil {
		return
	}
	if err := m.engine.Disconnect(ctx); err != nil {
		m.events.emit(Event{Type: EventMediaDisconnected, CallID: call.CallID, Reason: err.Error()})
	}
	call.mu.Lock()
	call.Participants = map[string]*Participant{}
	call.mu.Unlock()
}

func (m *Manager) setState(call *Call, next State, reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if call == nil {
		return
	}
	call.mu.Lock()
	// 重复置位是幂等成功，不是状态机失败：否则会向订阅方发出一次假的 call.failed。
	if call.State == next {
		call.mu.Unlock()
		return
	}
	err := call.setStateLocked(next)
	call.State = stateOrKeep(call.State, next, err)
	call.mu.Unlock()
	if err != nil {
		m.events.emit(Event{Type: EventCallFailed, CallID: call.CallID, State: call.State, Reason: err.Error()})
	}
}

func stateOrKeep(current, next State, err error) State {
	if err != nil {
		return current
	}
	return next
}

func (m *Manager) snapshotOf(call *Call) *Snapshot {
	s := call.Snapshot()
	return &s
}

// onEngineEvent 把平台媒体事件翻译成 RTC 事件，并同步业务状态。
func (m *Manager) onEngineEvent(e EngineEvent) {
	call := m.activeCall()
	if call == nil {
		return
	}
	switch e.Kind {
	case "connected":
		m.events.emit(Event{Type: EventMediaConnected, CallID: call.CallID, MediaState: MediaConnected})
		transitioned := false
		m.mu.Lock()
		if call.State == StateConnecting {
			call.mu.Lock()
			if err := call.setStateLocked(StateConnected); err == nil {
				call.State = StateConnected
				transitioned = true
			}
			call.mu.Unlock()
		}
		m.mu.Unlock()
		// 业务状态真正从 Connecting 走到 Connected 时，由这里统一发出 call.connected，
		// 避免调用方（StartCall/AcceptCall）和媒体回调各发一次。
		if transitioned {
			m.events.emit(Event{Type: EventCallConnected, CallID: call.CallID, State: StateConnected})
		}
	case "disconnected":
		m.events.emit(Event{Type: EventMediaDisconnected, CallID: call.CallID, MediaState: MediaDisconnected})
	case "reconnecting":
		m.events.emit(Event{Type: EventCallReconnecting, CallID: call.CallID, MediaState: MediaReconnecting})
		m.mu.Lock()
		call.mu.Lock()
		if err := call.setStateLocked(StateReconnecting); err == nil {
			call.State = StateReconnecting
		}
		call.mu.Unlock()
		m.mu.Unlock()
	case "reconnected":
		m.events.emit(Event{Type: EventCallReconnected, CallID: call.CallID, MediaState: MediaConnected})
		m.mu.Lock()
		call.mu.Lock()
		if err := call.setStateLocked(StateConnected); err == nil {
			call.State = StateConnected
		}
		call.mu.Unlock()
		m.mu.Unlock()
	case "failed":
		// 媒体重连失败：只上报媒体状态，不自动清空 IM 会话或结束业务流程。
		m.events.emit(Event{Type: EventMediaFailed, CallID: call.CallID, MediaState: MediaFailed, Reason: e.Reason})
	case "participant_joined":
		if e.Participant != nil {
			call.mu.Lock()
			call.Participants[e.Participant.Identity] = e.Participant
			call.mu.Unlock()
			m.events.emit(Event{Type: EventParticipantJoin, CallID: call.CallID, Participant: e.Participant})
		}
	case "participant_left":
		if e.Participant != nil {
			call.mu.Lock()
			delete(call.Participants, e.Participant.Identity)
			call.mu.Unlock()
			m.events.emit(Event{Type: EventParticipantLeave, CallID: call.CallID, Participant: e.Participant})
		}
	case "track_subscribed":
		m.events.emit(Event{Type: EventTrackSubscribed, CallID: call.CallID, Participant: e.Participant})
	}
}

// IsActiveState 判断是否为未结束的状态。
func (c *Call) IsActiveState() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	switch c.State {
	case StateInitiating, StateRinging, StateAccepting, StateConnecting, StateConnected, StateReconnecting:
		return true
	}
	return false
}

// GetParticipants 返回当前参与者列表。
func (m *Manager) GetParticipants() []Participant {
	call := m.activeCall()
	if call == nil {
		return nil
	}
	return call.Snapshot().Participants
}
