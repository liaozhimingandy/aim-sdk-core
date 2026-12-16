package client

import (
	"context"
	"testing"
	"time"

	"aim/aim-sdk-core/event"
	"aim/aim-sdk-core/platform"
	"aim/aim-sdk-core/rtc"
)

func waitFor(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", msg)
}

func TestNewClientValidation(t *testing.T) {
	if _, err := NewClient(Config{}); err == nil {
		t.Fatal("empty config must fail")
	}
	if _, err := NewClient(Config{APIURL: "http://x", WSURL: "ws://x"}); err == nil {
		t.Fatal("missing platform id must fail")
	}
	c, err := NewClient(Config{APIURL: "http://127.0.0.1:10002", WSURL: "ws://127.0.0.1:10001", PlatformID: 5})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	if c.DeviceID() == "" || c.OperationID() == "" {
		t.Fatalf("device/op id not filled: %q %q", c.DeviceID(), c.OperationID())
	}
	if c.IM() == nil || c.RTC() == nil || c.Events() == nil {
		t.Fatal("modules not wired")
	}
	_ = c.Close(context.Background())
}

func TestFacadeRequiresInitialization(t *testing.T) {
	c, err := NewClient(Config{APIURL: "http://127.0.0.1:10002", WSURL: "ws://127.0.0.1:10001", PlatformID: 5, DeviceID: "dev-test"})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	defer c.Close(context.Background())
	if _, err := c.RTC().StartCall(context.Background(), "peer", rtc.CallTypeAudio); err != ErrNotInitialized {
		t.Fatalf("expect ErrNotInitialized, got %v", err)
	}
	if _, err := c.IM().SendTextMessage(context.Background(), "peer", "hi"); err != ErrNotInitialized {
		t.Fatalf("expect ErrNotInitialized, got %v", err)
	}
	if err := c.Logout(context.Background()); err != ErrNotInitialized {
		t.Fatalf("expect ErrNotInitialized, got %v", err)
	}
}

func TestRTCBindRegistryEngine(t *testing.T) {
	c, err := NewClient(Config{APIURL: "http://127.0.0.1:10002", WSURL: "ws://127.0.0.1:10001", PlatformID: 5, DeviceID: "dev-test"})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	platform.Unregister(platform.Web)
	_ = platform.Register(platform.Web, func(cfg platform.Config) (rtc.MediaEngine, error) {
		return platform.NewRemoteEngine(&noopTransport{}), nil
	})
	defer platform.Unregister(platform.Web)

	eng, err := platform.NewEngine(platform.Web, platform.Config{DeviceID: "dev-test"})
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	if err := c.RTC().Bind(eng); err != nil {
		t.Fatalf("bind: %v", err)
	}
	if err := c.RTC().Bind(nil); err != rtc.ErrEngineNotReady {
		t.Fatalf("nil engine must be rejected, got %v", err)
	}
	// 未登录时媒体状态应保持断开，而不是假装连上。
	if c.RTC().MediaState() != rtc.MediaDisconnected {
		t.Fatalf("unexpected media state: %s", c.RTC().MediaState())
	}
	_ = c.Close(context.Background())
}

type noopTransport struct{}

func (noopTransport) Send(context.Context, string, map[string]interface{}) (map[string]interface{}, error) {
	return nil, nil
}

func TestEventsBusLifecycle(t *testing.T) {
	c, err := NewClient(Config{APIURL: "http://127.0.0.1:10002", WSURL: "ws://127.0.0.1:10001", PlatformID: 5})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	defer c.Close(context.Background())
	got := make(chan struct{}, 4)
	off := c.Events().Subscribe("sdk.", func(e event.Event) { got <- struct{}{} })
	select {
	case <-got:
		t.Fatal("handlers must not run before emit")
	default:
	}
	c.Events().Emit(event.Event{Category: event.CategorySDK, Type: "sdk.initialized"})
	select {
	case <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("event not delivered")
	}
	off()
	c.Events().Emit(event.Event{Category: event.CategorySDK, Type: "sdk.initialized"})
	select {
	case <-got:
		t.Fatal("event delivered after unsubscribe")
	case <-time.After(50 * time.Millisecond):
	}
}
