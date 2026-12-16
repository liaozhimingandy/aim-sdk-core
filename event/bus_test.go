package event

import (
	"sync"
	"testing"
	"time"
)

func waitFor(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", msg)
}

func TestSubscribePrefixAndCancel(t *testing.T) {
	b := New()
	defer b.Close()
	got := make([]string, 0, 4)
	var mu sync.Mutex
	off := b.Subscribe("rtc.", func(e Event) {
		mu.Lock()
		got = append(got, e.Type)
		mu.Unlock()
	})
	if err := b.EmitContext(t.Context(), Event{Category: CategoryRTC, Type: "rtc.call.incoming"}); err != nil {
		t.Fatal(err)
	}
	if err := b.EmitContext(t.Context(), Event{Category: CategoryIM, Type: "im.message_received"}); err != nil {
		t.Fatal(err)
	}
	if err := b.EmitContext(t.Context(), Event{Category: CategoryRTC, Type: "rtc.call.ended"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) == 2
	}, "prefix events")
	off()
	if err := b.EmitContext(t.Context(), Event{Category: CategoryRTC, Type: "rtc.call.ended"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return b.Stats().Dispatched == 4 }, "dispatched after cancel")

	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || got[0] != "rtc.call.incoming" || got[1] != "rtc.call.ended" {
		t.Fatalf("unexpected events: %v", got)
	}
	if b.SubscriberCount() != 0 {
		t.Fatalf("subscriber not removed: %d", b.SubscriberCount())
	}
	off()
	off()
}

func TestSubscribeAllAndUnsubscribe(t *testing.T) {
	b := New()
	defer b.Close()
	var n int
	var mu sync.Mutex
	offAll := b.SubscribeAll(func(Event) { mu.Lock(); n++; mu.Unlock() })
	_ = b.EmitContext(t.Context(), Event{Type: "im.message_received"})
	_ = b.EmitContext(t.Context(), Event{Type: "rtc.call.started"})
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return n == 2 }, "two events")
	offAll()
	_ = b.EmitContext(t.Context(), Event{Type: "rtc.call.started"})
	waitFor(t, func() bool { return b.Stats().Dispatched == 3 }, "third dispatched")
	mu.Lock()
	got := n
	mu.Unlock()
	if got != 2 {
		t.Fatalf("expect 2 events, got %d", got)
	}
}

func TestEmitIsolatesPanics(t *testing.T) {
	b := New()
	defer b.Close()
	var called, panicked int
	var mu sync.Mutex
	b.PanicHandler = func(Event, interface{}) { mu.Lock(); panicked++; mu.Unlock() }
	b.Subscribe("", func(Event) { panic("boom") })
	b.Subscribe("", func(Event) { mu.Lock(); called++; mu.Unlock() })
	_ = b.EmitContext(t.Context(), Event{Type: "im.message_received"})
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return called == 1 && panicked == 1 }, "panic isolation")
}

func TestCloseStopsDelivery(t *testing.T) {
	b := New()
	b.Subscribe("", func(Event) { t.Error("handler must not run after close") })
	_ = b.CloseContext(t.Context())
	_ = b.EmitContext(t.Context(), Event{Type: "im.message_received"})
	time.Sleep(30 * time.Millisecond)
}
