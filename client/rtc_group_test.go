package client

import (
	"context"
	"sync"
	"testing"

	"aim/aim-sdk-core/aim_sdk_callback"
	"aim/aim-sdk-core/rtc"
)

// fakeMediaEngine 记录平台侧处理器槽位被设置的次数，用于验证路由器不覆盖。
type fakeMediaEngine struct {
	mu       sync.Mutex
	handler  func(rtc.EngineEvent)
	setCalls int
}

func (f *fakeMediaEngine) Connect(context.Context, *rtc.JoinToken) error { return nil }
func (f *fakeMediaEngine) Disconnect(context.Context) error              { return nil }
func (f *fakeMediaEngine) ConnectionState() rtc.MediaConnectionState     { return rtc.MediaDisconnected }
func (f *fakeMediaEngine) PublishAudio(context.Context, bool) error      { return nil }
func (f *fakeMediaEngine) PublishVideo(context.Context, bool) error      { return nil }
func (f *fakeMediaEngine) SubscribeTrack(context.Context, string, string) error {
	return nil
}
func (f *fakeMediaEngine) UnsubscribeTrack(context.Context, string, string) error { return nil }
func (f *fakeMediaEngine) SetMicrophoneEnabled(context.Context, bool) error       { return nil }
func (f *fakeMediaEngine) SetCameraEnabled(context.Context, bool) error           { return nil }
func (f *fakeMediaEngine) SetSpeakerEnabled(context.Context, bool) error          { return nil }
func (f *fakeMediaEngine) SwitchCamera(context.Context) error                     { return nil }
func (f *fakeMediaEngine) SetAudioOutputDevice(context.Context, string) error     { return nil }
func (f *fakeMediaEngine) SetVideoQuality(context.Context, rtc.VideoQuality) error {
	return nil
}
func (f *fakeMediaEngine) Devices(context.Context) ([]rtc.MediaDeviceInfo, error) { return nil, nil }

func (f *fakeMediaEngine) SetEventHandler(h func(rtc.EngineEvent)) {
	f.mu.Lock()
	f.handler = h
	f.setCalls++
	f.mu.Unlock()
}

func (f *fakeMediaEngine) emit(e rtc.EngineEvent) {
	f.mu.Lock()
	h := f.handler
	f.mu.Unlock()
	if h != nil {
		h(e)
	}
}

// 一个平台引擎被两个 Manager 共用时，两个处理器都必须收到事件。
func TestEngineRouterDispatchesToBothManagers(t *testing.T) {
	eng := &fakeMediaEngine{}
	r := newEngineRouter(eng)
	if r == nil {
		t.Fatal("router should wrap a non-nil engine")
	}

	var mu sync.Mutex
	hits := map[string]int{}
	r.SetEventHandler(func(e rtc.EngineEvent) {
		mu.Lock()
		hits["one-to-one"]++
		mu.Unlock()
	})
	r.SetEventHandler(func(e rtc.EngineEvent) {
		mu.Lock()
		hits["group"]++
		mu.Unlock()
	})

	// 平台槽位必须仍指向路由器：第二次 SetEventHandler 不能覆盖成只通知群管理器。
	eng.mu.Lock()
	setCalls := eng.setCalls
	eng.mu.Unlock()
	if setCalls < 2 {
		t.Fatalf("platform SetEventHandler called %d times, want >=2 (router re-installs itself)", setCalls)
	}

	eng.emit(rtc.EngineEvent{Kind: "disconnected"})
	mu.Lock()
	defer mu.Unlock()
	if hits["one-to-one"] != 1 || hits["group"] != 1 {
		t.Fatalf("hits=%v, want each handler exactly once", hits)
	}
}

// 群通话没有消费的通知必须继续交给宿主监听器，不能吞掉。
func TestGroupBusinessBridgeForwardsUnconsumed(t *testing.T) {
	var mu sync.Mutex
	var userGot []string
	user := &fakeBusinessListener{onRecv: func(detail string) {
		mu.Lock()
		defer mu.Unlock()
		userGot = append(userGot, detail)
	}}

	b := &groupBusinessBridge{}
	b.setUser(user)
	b.OnRecvCustomBusinessMessage(`{"key":"im.other_business","detail":"x"}`)
	b.OnRecvCustomBusinessMessage("")

	mu.Lock()
	defer mu.Unlock()
	if len(userGot) != 1 || userGot[0] != `{"key":"im.other_business","detail":"x"}` {
		t.Fatalf("user listener got %v, want the non-empty unconsumed notification", userGot)
	}
}

// 群通话管理器未初始化时，桥接不能 panic，也不能丢通知。
func TestGroupBusinessBridgeNilGroup(t *testing.T) {
	var got []string
	user := &fakeBusinessListener{onRecv: func(detail string) { got = append(got, detail) }}
	b := &groupBusinessBridge{}
	b.setGroup(nil)
	b.setUser(user)
	b.OnRecvCustomBusinessMessage(`{"detail":"{}"}`)
	if len(got) != 1 {
		t.Fatalf("got %d forwarded notifications, want 1", len(got))
	}
}

type fakeBusinessListener struct {
	onRecv func(string)
}

func (f *fakeBusinessListener) OnRecvCustomBusinessMessage(detail string) {
	if f.onRecv != nil {
		f.onRecv(detail)
	}
}

var _ aim_sdk_callback.OnCustomBusinessListener = (*fakeBusinessListener)(nil)

// 未登录/未挂载群管理器时，群门面必须返回明确错误，而不是 nil 解引用。
func TestGroupFacadeRequiresInitializedClient(t *testing.T) {
	c, err := NewClient(testConfig(&fakeIMRuntime{}))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(context.Background())
	r := c.RTC()
	c.mu.RLock()
	st := c.rtc
	c.mu.RUnlock()
	if st != nil {
		t.Fatal("rtc state should not exist before login")
	}
	if g := r.groupActive(); g != nil {
		t.Fatal("groupActive should be nil before login")
	}
	if _, err := r.GetGroupCallState(context.Background(), "call-x"); err == nil {
		t.Fatal("group facade should return error before login")
	}
}
