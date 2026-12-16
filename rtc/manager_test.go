package rtc

import (
	"context"
	"sync"
	"testing"
	"time"
)

type fakeSignaling struct {
	mu      sync.Mutex
	call    *ServerCall
	acceptN int
	endN    int
	join    *JoinToken
}

func newFakeSignaling() *fakeSignaling {
	return &fakeSignaling{
		call: &ServerCall{
			CallID: "call-1", RoomName: "aim-call-1", CallType: int16(CallTypeAudio),
			CallerID: "alice", CalleeID: "bob", State: serverStateRinging,
		},
		join: &JoinToken{RoomName: "aim-call-1", Identity: "alice_dev1", URL: "ws://lk", Token: "jwt"},
	}
}

func (f *fakeSignaling) StartCall(_ context.Context, calleeID string, callType CallType, _ string) (*ServerCall, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call.State = serverStateRinging
	f.call.CalleeID = calleeID
	f.call.CallType = int16(callType)
	return f.call, nil
}

func (f *fakeSignaling) AcceptCall(_ context.Context, _ string, _ string) (*ServerCall, *JoinToken, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.acceptN++
	if f.call.State != serverStateRinging {
		return nil, nil, ErrIllegalTransition
	}
	f.call.State = serverStateConnected
	f.call.AnsweredTime = time.Now().UnixMilli()
	return f.call, f.join, nil
}

func (f *fakeSignaling) RejectCall(_ context.Context, _ string, _ string) (*ServerCall, error) {
	f.call.State = serverStateRejected
	return f.call, nil
}

func (f *fakeSignaling) CancelCall(_ context.Context, _ string) (*ServerCall, error) {
	f.call.State = serverStateCancelled
	return f.call, nil
}

func (f *fakeSignaling) EndCall(_ context.Context, _ string, _ string) (*ServerCall, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.endN++
	f.call.State = serverStateEnded
	return f.call, nil
}

func (f *fakeSignaling) GetCall(_ context.Context, _ string) (*ServerCall, error) { return f.call, nil }

func (f *fakeSignaling) ListIncoming(_ context.Context) ([]*ServerCall, error) {
	return []*ServerCall{f.call}, nil
}

func (f *fakeSignaling) GetToken(_ context.Context, _ string, _ string) (*JoinToken, error) {
	return f.join, nil
}

type fakeEngine struct {
	mu        sync.Mutex
	state     MediaConnectionState
	connects  int
	disconnet int
	handler   func(EngineEvent)
	mic       bool
	cam       bool
}

func (f *fakeEngine) Connect(_ context.Context, join *JoinToken) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if join == nil || join.Token == "" {
		return ErrEngineNotReady
	}
	f.connects++
	f.state = MediaConnecting
	if f.handler != nil {
		go f.handler(EngineEvent{Kind: "connected"})
	}
	return nil
}

func (f *fakeEngine) Disconnect(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disconnet++
	f.state = MediaDisconnected
	return nil
}

func (f *fakeEngine) ConnectionState() MediaConnectionState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state
}

func (f *fakeEngine) PublishAudio(context.Context, bool) error               { return nil }
func (f *fakeEngine) PublishVideo(context.Context, bool) error               { return nil }
func (f *fakeEngine) SubscribeTrack(context.Context, string, string) error   { return nil }
func (f *fakeEngine) UnsubscribeTrack(context.Context, string, string) error { return nil }

func (f *fakeEngine) SetMicrophoneEnabled(_ context.Context, enabled bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mic = enabled
	return nil
}

func (f *fakeEngine) SetCameraEnabled(_ context.Context, enabled bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cam = enabled
	return nil
}

func (f *fakeEngine) SetSpeakerEnabled(context.Context, bool) error       { return nil }
func (f *fakeEngine) SwitchCamera(context.Context) error                  { return nil }
func (f *fakeEngine) SetAudioOutputDevice(context.Context, string) error  { return nil }
func (f *fakeEngine) SetVideoQuality(context.Context, VideoQuality) error { return nil }

func (f *fakeEngine) Devices(context.Context) ([]MediaDeviceInfo, error) {
	return []MediaDeviceInfo{{DeviceID: "mic-1", Kind: "audioinput"}}, nil
}

func (f *fakeEngine) SetEventHandler(h func(EngineEvent)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handler = h
}

// syncConnectedEngine 在 Connect 内部同步回调 connected，模拟真实 LiveKit 客户端
// 在 join 成功后立刻触发 RoomEvent 的行为（这会让业务状态机先一步走到 Connected）。
type syncConnectedEngine struct{ fakeEngine }

func (f *syncConnectedEngine) Connect(_ context.Context, join *JoinToken) error {
	if join == nil || join.Token == "" {
		return ErrEngineNotReady
	}
	f.mu.Lock()
	f.connects++
	f.state = MediaConnecting
	handler := f.handler
	f.mu.Unlock()
	if handler != nil {
		handler(EngineEvent{Kind: "connected"})
	}
	return nil
}

// 接听时引擎同步回调 connected，不得产生假的 call.failed，也不得重复 call.connected。
func TestAcceptWithSyncEngineDoesNotEmitFalseFailure(t *testing.T) {
	sig := newFakeSignaling()
	eng := &syncConnectedEngine{fakeEngine{state: MediaDisconnected}}
	m := NewManager(sig, eng, "dev2")

	var mu sync.Mutex
	failed, connected := 0, 0
	unsub := m.Events().OnAny(func(e Event) {
		mu.Lock()
		defer mu.Unlock()
		switch e.Type {
		case EventCallFailed:
			failed++
		case EventCallConnected:
			connected++
		}
	})
	defer unsub()

	if _, err := m.AcceptCall(context.Background(), "call-1"); err != nil {
		t.Fatalf("accept: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if failed != 0 {
		t.Fatalf("call.failed emitted %d times, want 0", failed)
	}
	if connected != 1 {
		t.Fatalf("call.connected emitted %d times, want exactly 1", connected)
	}
}

// 对端挂断不会总是推送：已连接通话也必须能通过对账回到终态并发 ended。
func TestReconcileEndsConnectedCall(t *testing.T) {
	sig := newFakeSignaling()
	eng := &fakeEngine{state: MediaDisconnected}
	m := NewManager(sig, eng, "dev2")

	var mu sync.Mutex
	ended := 0
	unsub := m.Events().OnAny(func(e Event) {
		if e.Type == EventCallEnded {
			mu.Lock()
			ended++
			mu.Unlock()
		}
	})
	defer unsub()

	if _, err := m.AcceptCall(context.Background(), "call-1"); err != nil {
		t.Fatalf("accept: %v", err)
	}
	sig.mu.Lock()
	sig.call.State = serverStateEnded
	sig.call.EndReason = "remote-hangup"
	sig.call.EndTime = time.Now().UnixMilli()
	sig.mu.Unlock()

	snap, err := m.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if snap.State != StateEnded || !snap.State.IsTerminalState() {
		t.Fatalf("state = %v, want ended", snap.State)
	}
	mu.Lock()
	defer mu.Unlock()
	if ended != 1 {
		t.Fatalf("call.ended emitted %d times, want 1", ended)
	}
}

func TestStartCallReachesRingingAndConnectsMedia(t *testing.T) {
	sig := newFakeSignaling()
	eng := &fakeEngine{state: MediaDisconnected}
	m := NewManager(sig, eng, "dev1")

	ctx := context.Background()
	snap, err := m.StartCall(ctx, "bob", CallTypeAudio)
	if err != nil {
		t.Fatalf("start call: %v", err)
	}
	if snap.CallID != "call-1" || snap.State != StateConnecting {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if eng.connects != 1 {
		t.Fatalf("engine connect calls = %d, want 1", eng.connects)
	}
}

func TestAcceptTwiceIsRejected(t *testing.T) {
	sig := newFakeSignaling()
	eng := &fakeEngine{state: MediaDisconnected}
	m := NewManager(sig, eng, "dev1")
	ctx := context.Background()

	if _, err := m.StartCall(ctx, "alice", CallTypeVideo); err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := m.StartCall(ctx, "bob", CallTypeVideo); err == nil {
		t.Fatal("second concurrent call should be rejected locally")
	}

	// 被叫侧是另一个 Manager：本地没有通话记录，接听时按服务端快照补登记。
	callee := NewManager(sig, &fakeEngine{state: MediaDisconnected}, "dev2")
	if _, err := callee.AcceptCall(ctx, "call-1"); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if _, err := callee.AcceptCall(ctx, "call-1"); err == nil {
		t.Fatal("second accept should fail")
	}
}

func TestEndCallConcurrentIdempotent(t *testing.T) {
	sig := newFakeSignaling()
	eng := &fakeEngine{state: MediaDisconnected}
	m := NewManager(sig, eng, "dev1")
	ctx := context.Background()
	if _, err := m.StartCall(ctx, "bob", CallTypeAudio); err != nil {
		t.Fatalf("start: %v", err)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	success, failed := 0, 0
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := m.EndCall(ctx, "call-1", "test")
			mu.Lock()
			if err == nil {
				success++
			} else {
				failed++
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	// 重复挂断幂等：并发 32 次都必须返回成功，且只有一次真正打到服务端。
	if success != 32 || failed != 0 {
		t.Fatalf("success=%d failed=%d, want 32/0 (idempotent end)", success, failed)
	}
	sig.mu.Lock()
	endN := sig.endN
	sig.mu.Unlock()
	if endN != 1 {
		t.Fatalf("signaling EndCall called %d times, want exactly 1", endN)
	}
	if snap := m.GetActiveCall(); snap == nil || snap.State != StateEnded {
		t.Fatalf("active snapshot=%v, want state %v", snap, StateEnded)
	}
}

func TestStateTransitionsTable(t *testing.T) {
	cases := []struct {
		from, to State
		ok       bool
	}{
		{StateIdle, StateInitiating, true},
		{StateRinging, StateAccepting, true},
		{StateConnected, StateEnded, true},
		{StateEnded, StateInitiating, false},
		{StateRejected, StateConnected, false},
		{StateIdle, StateConnected, false},
	}
	for _, c := range cases {
		if got := CanTransition(c.from, c.to); got != c.ok {
			t.Fatalf("CanTransition(%s,%s)=%v want %v", c.from, c.to, got, c.ok)
		}
	}
}

func TestMediaControlsForward(t *testing.T) {
	sig := newFakeSignaling()
	eng := &fakeEngine{state: MediaDisconnected}
	m := NewManager(sig, eng, "dev1")
	ctx := context.Background()
	if err := m.SetMicrophoneEnabled(ctx, true); err != nil {
		t.Fatalf("mic: %v", err)
	}
	if err := m.SetCameraEnabled(ctx, false); err != nil {
		t.Fatalf("cam: %v", err)
	}
	if err := m.SetVideoQuality(ctx, VideoQualityHigh); err != nil {
		t.Fatalf("quality: %v", err)
	}
	if err := m.SetVideoQuality(ctx, "8k"); err == nil {
		t.Fatal("invalid quality should fail")
	}
	if !eng.mic || eng.cam {
		t.Fatalf("engine state mic=%v cam=%v", eng.mic, eng.cam)
	}
	if m.GetMediaConnectionState() != MediaDisconnected {
		t.Fatal("media state should be disconnected")
	}
}
