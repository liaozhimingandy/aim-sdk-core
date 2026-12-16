package rtc

import (
	"context"
	"errors"
	"sync"
	"testing"
)

// p7cSignaling 是一个可注入失败的信令假件，用于验证 P7-C 状态机修复：
// Accept 媒体失败、Reject/Cancel/End 信令失败回滚、Reconcile 服务端推进。
type p7cSignaling struct {
	mu      sync.Mutex
	call    *ServerCall
	join    *JoinToken
	rejectE error
	cancelE error
	endE    error
	acceptN int
	endN    int
}

func newP7CSignaling() *p7cSignaling {
	return &p7cSignaling{
		call: &ServerCall{
			CallID: "call-1", RoomName: "aim-call-1", CallType: int16(CallTypeAudio),
			CallerID: "alice", CalleeID: "bob", State: serverStateRinging,
		},
		join: &JoinToken{RoomName: "aim-call-1", Identity: "alice_dev1", URL: "ws://lk", Token: "jwt"},
	}
}

func (s *p7cSignaling) setServerState(st int16) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.call.State = st
}

func (s *p7cSignaling) StartCall(_ context.Context, calleeID string, callType CallType, _ string) (*ServerCall, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.call.State = serverStateRinging
	s.call.CalleeID = calleeID
	s.call.CallType = int16(callType)
	return s.call, nil
}

func (s *p7cSignaling) AcceptCall(_ context.Context, _ string, _ string) (*ServerCall, *JoinToken, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.acceptN++
	if s.call.State != serverStateRinging {
		return nil, nil, ErrIllegalTransition
	}
	s.call.State = serverStateConnected
	return s.call, s.join, nil
}

func (s *p7cSignaling) RejectCall(_ context.Context, _ string, _ string) (*ServerCall, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rejectE != nil {
		return nil, s.rejectE
	}
	s.call.State = serverStateRejected
	return s.call, nil
}

func (s *p7cSignaling) CancelCall(_ context.Context, _ string) (*ServerCall, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancelE != nil {
		return nil, s.cancelE
	}
	s.call.State = serverStateCancelled
	return s.call, nil
}

func (s *p7cSignaling) EndCall(_ context.Context, _ string, _ string) (*ServerCall, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.endN++
	if s.endE != nil {
		return nil, s.endE
	}
	s.call.State = serverStateEnded
	return s.call, nil
}

func (s *p7cSignaling) GetCall(_ context.Context, _ string) (*ServerCall, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *s.call
	return &cp, nil
}

func (s *p7cSignaling) ListIncoming(_ context.Context) ([]*ServerCall, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.call.State != serverStateRinging {
		return nil, nil
	}
	cp := *s.call
	return []*ServerCall{&cp}, nil
}

func (s *p7cSignaling) GetToken(_ context.Context, _ string, _ string) (*JoinToken, error) {
	return s.join, nil
}

// failConnectEngine 模拟 LiveKit Room 连接失败（Token 拿到但加入 Room 失败）。
type failConnectEngine struct{ fakeEngine }

func (f *failConnectEngine) Connect(context.Context, *JoinToken) error {
	return errors.New("livekit join failed")
}

// Accept 成功但媒体连接失败：不得把业务状态标记为 Connected，也不得发 call.connected。
func TestAcceptMediaFailureStaysConnecting(t *testing.T) {
	sig := newP7CSignaling()
	eng := &failConnectEngine{fakeEngine{state: MediaDisconnected}}
	m := NewManager(sig, eng, "dev2")

	var mu sync.Mutex
	mediaFailed, connected := 0, 0
	var lastState State
	unsub := m.Events().OnAny(func(e Event) {
		mu.Lock()
		defer mu.Unlock()
		switch e.Type {
		case EventMediaFailed:
			mediaFailed++
			lastState = e.State
		case EventCallConnected:
			connected++
		}
	})
	defer unsub()

	if _, err := m.AcceptCall(context.Background(), "call-1"); err == nil {
		t.Fatal("accept should fail when media connect fails")
	}
	if snap := m.GetActiveCall(); snap == nil || snap.State != StateConnecting {
		t.Fatalf("state after media failure = %+v, want %v", snap, StateConnecting)
	}
	mu.Lock()
	defer mu.Unlock()
	if connected != 0 {
		t.Fatalf("call.connected emitted %d times, want 0", connected)
	}
	if mediaFailed != 1 || lastState != StateConnecting {
		t.Fatalf("media.failed=%d state=%v, want 1 & %v", mediaFailed, lastState, StateConnecting)
	}
}

// Reject 信令失败：本地状态必须回滚到动作前的状态，不能停在终态。
func TestRejectSignalingFailureRollsBack(t *testing.T) {
	sig := newP7CSignaling()
	m := NewManager(sig, &fakeEngine{state: MediaDisconnected}, "dev2")
	ctx := context.Background()

	// 本地先有一通通话，再触发拒绝；失败后必须回到动作前的状态。
	if _, err := m.StartCall(ctx, "bob", CallTypeAudio); err != nil {
		t.Fatalf("start: %v", err)
	}
	before := m.GetActiveCall()
	if before == nil {
		t.Fatal("no active call after start")
	}
	sig.mu.Lock()
	sig.rejectE = errors.New("server unavailable")
	sig.mu.Unlock()

	if _, err := m.RejectCall(ctx, "call-1", "decline"); err == nil {
		t.Fatal("reject must fail when signaling fails")
	}
	after := m.GetActiveCall()
	if after == nil || after.State != before.State {
		t.Fatalf("state=%+v, want rollback to %v", after, before.State)
	}
	if after.State.IsTerminalState() {
		t.Fatalf("state=%v must not stay in a terminal state after failed reject", after.State)
	}
}

// Reconcile：主叫侧靠服务端快照推进到 Connected，再推进到 Ended 并释放媒体。
func TestReconcileAdvancesCallerState(t *testing.T) {
	sig := newP7CSignaling()
	eng := &fakeEngine{state: MediaDisconnected}
	m := NewManager(sig, eng, "dev1")
	ctx := context.Background()

	if _, err := m.StartCall(ctx, "bob", CallTypeAudio); err != nil {
		t.Fatalf("start: %v", err)
	}
	if snap := m.GetActiveCall(); snap == nil || snap.State != StateConnecting {
		t.Fatalf("caller state=%+v, want %v", snap, StateConnecting)
	}

	// 被叫接听：服务端推到 Connected，本地通过 Reconcile 跟上。
	sig.setServerState(serverStateConnected)
	if _, err := m.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile connected: %v", err)
	}
	if snap := m.GetActiveCall(); snap == nil || snap.State != StateConnected {
		t.Fatalf("caller state=%+v, want %v", snap, StateConnected)
	}

	// 对端挂断：服务端推到 Ended，本地跟进并断开媒体。
	sig.setServerState(serverStateEnded)
	if _, err := m.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile ended: %v", err)
	}
	snap := m.GetActiveCall()
	if snap == nil || snap.State != StateEnded {
		t.Fatalf("caller state=%+v, want %v", snap, StateEnded)
	}
	if eng.ConnectionState() != MediaDisconnected {
		t.Fatalf("media state=%v, want %v", eng.ConnectionState(), MediaDisconnected)
	}
}

// 同一终态重复设置必须幂等成功；IsTerminalState 覆盖四个终态。
func TestTerminalStatesAreIdempotent(t *testing.T) {
	for _, st := range []State{StateEnded, StateRejected, StateCancelled} {
		c := &Call{State: StateRinging, Participants: map[string]*Participant{}}
		if err := c.setStateLocked(st); err != nil {
			t.Fatalf("set %v: %v", st, err)
		}
		if err := c.setStateLocked(st); err != nil {
			t.Fatalf("same-state set %v should be idempotent, got %v", st, err)
		}
	}
	for _, st := range []State{StateEnded, StateRejected, StateCancelled, StateFailed} {
		if !st.IsTerminalState() {
			t.Fatalf("%v should be terminal", st)
		}
	}
	for _, st := range []State{StateIdle, StateInitiating, StateRinging, StateAccepting, StateConnecting, StateConnected, StateReconnecting} {
		if st.IsTerminalState() {
			t.Fatalf("%v should not be terminal", st)
		}
	}
}
