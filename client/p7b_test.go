package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aim/aim-sdk-core/aim_sdk_callback"
	"aim/aim-sdk-core/core"
	"aim/aim-sdk-core/event"
	"aim/aim-sdk-core/storage"
)

type fakeIMRuntime struct {
	mu          sync.Mutex
	initCalls   int
	loginCalls  int
	logoutCalls int
	closeCalls  int
	initialized bool
	closed      bool
	userID      string
	token       string
	status      int
	initHook    func(ctx context.Context) error
	loginHook   func(ctx context.Context, userID, token string) error
	logoutHook  func(ctx context.Context) error
	textCalls   int
	lastRecvID  string
	lastGroupID string
}

func (f *fakeIMRuntime) Initialize(ctx context.Context, cfg Config, opID string, conn aim_sdk_callback.OnConnListener) error {
	f.mu.Lock()
	f.initCalls++
	hook := f.initHook
	f.mu.Unlock()
	if hook != nil {
		if err := hook(ctx); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	f.initialized = true
	f.status = 1
	f.mu.Unlock()
	return nil
}

func (f *fakeIMRuntime) Login(ctx context.Context, userID, token string) error {
	f.mu.Lock()
	f.loginCalls++
	hook := f.loginHook
	f.mu.Unlock()
	if hook != nil {
		if err := hook(ctx, userID, token); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	f.userID = userID
	f.token = token
	f.status = 3
	f.mu.Unlock()
	return nil
}

func (f *fakeIMRuntime) Logout(ctx context.Context) error {
	f.mu.Lock()
	f.logoutCalls++
	hook := f.logoutHook
	f.mu.Unlock()
	if hook != nil {
		if err := hook(ctx); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	f.userID = ""
	f.token = ""
	f.status = 1
	f.mu.Unlock()
	return nil
}

func (f *fakeIMRuntime) Close(ctx context.Context) error {
	f.mu.Lock()
	f.closeCalls++
	f.closed = true
	f.status = 0
	f.mu.Unlock()
	return nil
}

func (f *fakeIMRuntime) LoginStatus(ctx context.Context) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status
}

func (f *fakeIMRuntime) CreateTextMessage(ctx context.Context, text string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return fmt.Sprintf(`{"clientMsgID":"m-%d","content":%q}`, time.Now().UnixNano(), text), nil
}

func (f *fakeIMRuntime) SendMessage(ctx context.Context, message, recvID, groupID, offlinePushInfo string, isOnlineOnly bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	f.mu.Lock()
	f.textCalls++
	f.lastRecvID = recvID
	f.lastGroupID = groupID
	f.mu.Unlock()
	var msg map[string]any
	if err := json.Unmarshal([]byte(message), &msg); err != nil {
		return "", err
	}
	return `{"status":1}`, nil
}

func (f *fakeIMRuntime) HistoryMessages(ctx context.Context, conversationID, startClientMsgID string, count int) (string, error) {
	return `{"list":[]}`, ctx.Err()
}
func (f *fakeIMRuntime) SearchMessages(ctx context.Context, argsJSON string) (string, error) {
	return `{"totalCount":0,"searchResultItems":[]}`, ctx.Err()
}
func (f *fakeIMRuntime) SearchConversations(ctx context.Context, keyword string) (string, error) {
	return `[]`, ctx.Err()
}
func (f *fakeIMRuntime) UnreadSummary(ctx context.Context) (string, error) {
	return `{"total":0,"mutedTotal":0,"remindTotal":0,"atMeTotal":0,"conversations":[]}`, ctx.Err()
}
func (f *fakeIMRuntime) Conversations(ctx context.Context) (string, error) {
	return `{"conversations":[]}`, ctx.Err()
}
func (f *fakeIMRuntime) Friends(ctx context.Context) (string, error)               { return `[]`, ctx.Err() }
func (f *fakeIMRuntime) JoinedGroups(ctx context.Context) (string, error)          { return `[]`, ctx.Err() }
func (f *fakeIMRuntime) SetMessageListener(aim_sdk_callback.OnAdvancedMsgListener) {}
func (f *fakeIMRuntime) SetConversationListener(aim_sdk_callback.OnConversationListener) {
}

func (f *fakeIMRuntime) snapshot() (initCalls, loginCalls, logoutCalls, closeCalls int, user, token string, closed bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.initCalls, f.loginCalls, f.logoutCalls, f.closeCalls, f.userID, f.token, f.closed
}

func testConfig(rt IMRuntime) Config {
	return Config{
		APIURL:      "http://127.0.0.1:10002",
		WSURL:       "ws://127.0.0.1:10001",
		PlatformID:  5,
		DeviceStore: core.NewMemoryDeviceStore(),
		Storage:     storage.NewMemory(),
		IMRuntime:   rt,
		RTC:         RTCSettings{Disabled: true},
	}
}

func TestClientIndependenceAndParallelLifecycle(t *testing.T) {
	ctx := context.Background()
	rtA, rtB := &fakeIMRuntime{}, &fakeIMRuntime{}
	cfgA, cfgB := testConfig(rtA), testConfig(rtB)
	cA, err := NewClient(cfgA)
	if err != nil {
		t.Fatal(err)
	}
	cB, err := NewClient(cfgB)
	if err != nil {
		t.Fatal(err)
	}
	if cA.DeviceID() == cB.DeviceID() {
		t.Fatalf("different clients with independent device stores share device id: %s", cA.DeviceID())
	}
	if cA.Auth() == cB.Auth() {
		t.Fatal("clients share TokenProvider")
	}

	// Concurrent Start and Login on independent accounts.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if err := cA.Start(ctx); err != nil {
			t.Errorf("A start: %v", err)
		}
	}()
	go func() {
		defer wg.Done()
		if err := cB.Start(ctx); err != nil {
			t.Errorf("B start: %v", err)
		}
	}()
	wg.Wait()
	wg.Add(2)
	go func() {
		defer wg.Done()
		if err := cA.Login(ctx, "user-a", "token-a"); err != nil {
			t.Errorf("A login: %v", err)
		}
	}()
	go func() {
		defer wg.Done()
		if err := cB.Login(ctx, "user-b", "token-b"); err != nil {
			t.Errorf("B login: %v", err)
		}
	}()
	wg.Wait()

	if cA.UserID() != "user-a" || cB.UserID() != "user-b" {
		t.Fatalf("user ids crossed: A=%q B=%q", cA.UserID(), cB.UserID())
	}
	if cA.Token() != "token-a" || cB.Token() != "token-b" {
		t.Fatalf("tokens crossed: A=%q B=%q", cA.Token(), cB.Token())
	}
	_, _, _, _, ua, ta, closedA := rtA.snapshot()
	_, _, _, _, ub, tb, closedB := rtB.snapshot()
	if ua != "user-a" || ta != "token-a" || ub != "user-b" || tb != "token-b" || closedA || closedB {
		t.Fatalf("runtime state crossed: A=%s/%s B=%s/%s", ua, ta, ub, tb)
	}
	if cA.State() != core.StateLoggedIn || cB.State() != core.StateLoggedIn {
		t.Fatalf("states: A=%s B=%s", cA.State(), cB.State())
	}

	// Event isolation: events on A must not reach B.
	evA := make(chan string, 8)
	evB := make(chan string, 8)
	cA.Events().Subscribe("sdk.", func(e event.Event) { evA <- e.Type })
	cB.Events().Subscribe("sdk.", func(e event.Event) { evB <- e.Type })
	if err := cA.Events().EmitContext(ctx, event.Event{Type: "sdk.custom", Key: "a"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-evA:
	case <-time.After(2 * time.Second):
		t.Fatal("A did not receive own event")
	}
	select {
	case e := <-evB:
		t.Fatalf("B received A event: %s", e)
	case <-time.After(50 * time.Millisecond):
	}

	// Close A must not affect B's runtime, storage, token, event bus or login state.
	if err := cA.Close(ctx); err != nil {
		t.Fatalf("close A: %v", err)
	}
	if err := cA.Close(ctx); err != nil {
		t.Fatalf("repeated close A: %v", err)
	}
	if cA.State() != core.StateClosed {
		t.Fatalf("A state=%s", cA.State())
	}
	if cB.State() != core.StateLoggedIn || cB.UserID() != "user-b" || cB.Token() != "token-b" {
		t.Fatalf("B state affected: %s %s %s", cB.State(), cB.UserID(), cB.Token())
	}
	if err := cB.Storage().Ping(ctx); err != nil {
		t.Fatalf("B storage closed with A: %v", err)
	}
	if _, err := cB.IM().SendTextMessage(ctx, "peer-b", "hello"); err != nil {
		t.Fatalf("B IM broken after A close: %v", err)
	}
	if err := cB.Events().EmitContext(ctx, event.Event{Type: "sdk.b", Key: "b"}); err != nil {
		t.Fatalf("B events closed with A: %v", err)
	}
	_, _, _, closeB, _, _, closedB := rtB.snapshot()
	if closeB != 0 || closedB {
		t.Fatal("B runtime closed with A")
	}
	_, _, _, closeA, _, _, closedA := rtA.snapshot()
	if closeA != 1 || !closedA {
		t.Fatalf("A runtime close calls=%d closed=%v", closeA, closedA)
	}
	if err := cB.Close(ctx); err != nil {
		t.Fatalf("close B: %v", err)
	}
}

func TestClientLifecycleIdempotencyAndErrors(t *testing.T) {
	ctx := context.Background()
	rt := &fakeIMRuntime{}
	c, err := NewClient(testConfig(rt))
	if err != nil {
		t.Fatal(err)
	}
	// Repeated Start is idempotent.
	if err := c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	initCalls, _, _, _, _, _, _ := rt.snapshot()
	if initCalls != 1 {
		t.Fatalf("initCalls=%d", initCalls)
	}
	if err := c.Login(ctx, "u", "t"); err != nil {
		t.Fatal(err)
	}
	err = c.Login(ctx, "u", "t")
	if err == nil {
		t.Fatal("duplicate login should error")
	}
	if e, ok := core.AsError(err); !ok || e.Kind != core.KindAlreadyLoggedIn {
		t.Fatalf("duplicate login error=%v", err)
	}
	if err := c.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.Logout(ctx); err != nil {
		t.Fatalf("repeated logout should be no-op: %v", err)
	}
	if err := c.Logout(ctx); err != nil {
		t.Fatalf("third logout: %v", err)
	}
	if err := c.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(ctx); err != nil {
		t.Fatalf("repeated close: %v", err)
	}
	_, _, _, closeCalls, _, _, _ := rt.snapshot()
	if closeCalls != 1 {
		t.Fatalf("closeCalls=%d", closeCalls)
	}
	if err := c.Storage().Ping(ctx); !errors.Is(err, storage.ErrClosed) {
		t.Fatalf("storage after close: %v", err)
	}
	if err := c.Events().EmitContext(ctx, event.Event{Type: "x"}); !errors.Is(err, event.ErrBusClosed) {
		t.Fatalf("events after close: %v", err)
	}
	if c.LoginStatus() != -1001 {
		t.Fatalf("login status after close=%d", c.LoginStatus())
	}
}

func TestClientContextCancellationAndRollback(t *testing.T) {
	ctx := context.Background()
	rt := &fakeIMRuntime{}
	c, err := NewClient(testConfig(rt))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)

	// Cancel during Start rolls back to Created.
	rt.mu.Lock()
	rt.initHook = func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	rt.mu.Unlock()
	cctx, cancel := context.WithCancel(ctx)
	go func() { time.Sleep(10 * time.Millisecond); cancel() }()
	if err := c.Start(cctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled start: %v", err)
	}
	if c.State() != core.StateCreated {
		t.Fatalf("state after canceled start=%s", c.State())
	}
	rt.mu.Lock()
	rt.initHook = nil
	rt.mu.Unlock()
	if err := c.Start(ctx); err != nil {
		t.Fatalf("start retry: %v", err)
	}

	// Cancel during Login rolls back token and state.
	rt.mu.Lock()
	rt.loginHook = func(ctx context.Context, _, _ string) error { <-ctx.Done(); return ctx.Err() }
	rt.mu.Unlock()
	lcctx, lcancel := context.WithCancel(ctx)
	go func() { time.Sleep(10 * time.Millisecond); lcancel() }()
	if err := c.Login(lcctx, "u1", "t1"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled login: %v", err)
	}
	if c.State() != core.StateReady || c.Token() != "" || c.UserID() != "" {
		t.Fatalf("login rollback failed: state=%s token=%q user=%q", c.State(), c.Token(), c.UserID())
	}
	rt.mu.Lock()
	rt.loginHook = nil
	rt.mu.Unlock()
	if err := c.Login(ctx, "u1", "t1"); err != nil {
		t.Fatal(err)
	}

	// Logout error keeps LoggedIn state and token; retry succeeds.
	logoutErr := errors.New("logout failed")
	rt.mu.Lock()
	rt.logoutHook = func(context.Context) error { return logoutErr }
	rt.mu.Unlock()
	if err := c.Logout(ctx); !errors.Is(err, logoutErr) {
		t.Fatalf("expected logout error, got %v", err)
	}
	if c.State() != core.StateLoggedIn || c.Token() != "t1" || c.UserID() != "u1" {
		t.Fatalf("logout rollback failed: state=%s token=%q user=%q", c.State(), c.Token(), c.UserID())
	}

	// Cancel during Logout also rolls back to LoggedIn and terminates the call.
	rt.mu.Lock()
	rt.logoutHook = func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	rt.mu.Unlock()
	occtx, ocancel := context.WithCancel(ctx)
	go func() { time.Sleep(10 * time.Millisecond); ocancel() }()
	if err := c.Logout(occtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled logout: %v", err)
	}
	if c.State() != core.StateLoggedIn {
		t.Fatalf("state after canceled logout=%s", c.State())
	}
	rt.mu.Lock()
	rt.logoutHook = nil
	rt.mu.Unlock()
	if err := c.Logout(ctx); err != nil {
		t.Fatalf("logout retry: %v", err)
	}
	if c.State() != core.StateReady {
		t.Fatalf("state=%s", c.State())
	}
}

func TestClientUnifiedTokenProvider(t *testing.T) {
	ctx := context.Background()
	tp := core.NewTokenProvider()
	rt := &fakeIMRuntime{}
	cfg := testConfig(rt)
	cfg.TokenProvider = tp
	c, err := NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	if c.Auth() != tp {
		t.Fatal("client did not use injected TokenProvider")
	}
	if err := c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.Login(ctx, "u", "initial"); err != nil {
		t.Fatal(err)
	}
	if c.Token() != "initial" || tp.UserID() != "u" {
		t.Fatalf("token provider not synced: %q %q", c.Token(), tp.UserID())
	}
	var refreshCount int32
	gate := make(chan struct{})
	tp.SetRefreshFunc(func(ctx context.Context, cur string) (core.TokenUpdate, error) {
		atomic.AddInt32(&refreshCount, 1)
		<-gate
		if cur != "initial" {
			return core.TokenUpdate{}, fmt.Errorf("unexpected current token")
		}
		return core.TokenUpdate{Token: "refreshed", ExpiresAt: time.Now().Add(time.Hour)}, nil
	})
	var wg sync.WaitGroup
	results := make(chan string, 10)
	errs := make(chan error, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tok, err := c.RefreshToken(ctx)
			if err != nil {
				errs <- err
				return
			}
			results <- tok
		}()
	}
	time.Sleep(20 * time.Millisecond)
	close(gate)
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatalf("refresh: %v", err)
	}
	for tok := range results {
		if tok != "refreshed" {
			t.Fatalf("token=%q", tok)
		}
	}
	if atomic.LoadInt32(&refreshCount) != 1 {
		t.Fatalf("refresh count=%d", refreshCount)
	}
	if c.Token() != "refreshed" {
		t.Fatalf("client token=%q", c.Token())
	}
	if err := c.SetToken(ctx, "", time.Time{}); err == nil {
		t.Fatal("empty token accepted")
	}
}

func TestClientDevicePersistence(t *testing.T) {
	dir := t.TempDir()
	rt1, rt2 := &fakeIMRuntime{}, &fakeIMRuntime{}
	cfg1 := testConfig(rt1)
	cfg1.DataDir = dir
	cfg1.DeviceStore = nil // force file-backed store in DataDir
	c1, err := NewClient(cfg1)
	if err != nil {
		t.Fatal(err)
	}
	cfg2 := testConfig(rt2)
	cfg2.DataDir = dir
	cfg2.DeviceStore = nil
	c2, err := NewClient(cfg2)
	if err != nil {
		t.Fatal(err)
	}
	if c1.DeviceID() == "" || c1.DeviceID() != c2.DeviceID() {
		t.Fatalf("same install dir changed device id: %q vs %q", c1.DeviceID(), c2.DeviceID())
	}
	cfg3 := testConfig(&fakeIMRuntime{})
	cfg3.DataDir = t.TempDir()
	cfg3.DeviceStore = nil
	c3, err := NewClient(cfg3)
	if err != nil {
		t.Fatal(err)
	}
	if c3.DeviceID() == c1.DeviceID() {
		t.Fatal("different install dir produced same device id")
	}
	_ = c1.Close(context.Background())
	_ = c2.Close(context.Background())
	_ = c3.Close(context.Background())
}

func TestClientIMFacadeUsesPerClientRuntime(t *testing.T) {
	ctx := context.Background()
	rt := &fakeIMRuntime{}
	c, err := NewClient(testConfig(rt))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	if err := c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.Login(ctx, "u", "t"); err != nil {
		t.Fatal(err)
	}
	out, err := c.IM().SendTextMessage(ctx, "peer", "hi")
	if err != nil || out == "" {
		t.Fatalf("send: %q %v", out, err)
	}
	if out2, err := c.IM().Conversations(ctx); err != nil || out2 == "" {
		t.Fatalf("conversations: %q %v", out2, err)
	}
	if out3, err := c.IM().Friends(ctx); err != nil || out3 == "" {
		t.Fatalf("friends: %q %v", out3, err)
	}
	if out4, err := c.IM().JoinedGroups(ctx); err != nil || out4 == "" {
		t.Fatalf("groups: %q %v", out4, err)
	}
	if out5, err := c.IM().HistoryMessages(ctx, "conv", "", 20); err != nil || out5 == "" {
		t.Fatalf("history: %q %v", out5, err)
	}
	rt.mu.Lock()
	calls, recv := rt.textCalls, rt.lastRecvID
	rt.mu.Unlock()
	if calls != 1 || recv != "peer" {
		t.Fatalf("runtime calls=%d recv=%q", calls, recv)
	}
	// Context cancellation is checked before calling runtime.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := c.IM().SendTextMessage(cctx, "peer", "x"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled, got %v", err)
	}
}
