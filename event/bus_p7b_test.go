package event

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func waitUntil(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", msg)
}

func TestMultiSubscriberConcurrentSubscribe(t *testing.T) {
	b := NewWithOptions(Options{QueueSize: 4096, SubscriberBuffer: 1024})
	defer b.Close()
	const subs = 20
	var got int32
	var wg sync.WaitGroup
	for i := 0; i < subs; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.Subscribe("im.", func(Event) { atomic.AddInt32(&got, 1) })
		}()
	}
	wg.Wait()
	waitUntil(t, func() bool { return b.SubscriberCount() == subs }, "subscriptions")
	const events = 50
	for i := 0; i < events; i++ {
		if err := b.EmitContext(context.Background(), Event{Type: "im.message_received", Key: "s"}); err != nil {
			t.Fatal(err)
		}
	}
	waitUntil(t, func() bool { return atomic.LoadInt32(&got) == int32(subs*events) }, "all subscribers receive")
}

func TestConcurrentUnsubscribeWithEmit(t *testing.T) {
	b := NewWithOptions(Options{QueueSize: 4096, SubscriberBuffer: 256})
	defer b.Close()
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			off := b.Subscribe("", func(Event) {})
			for j := 0; j < 50; j++ {
				_ = b.EmitContext(context.Background(), Event{Type: "x"})
			}
			off()
			off() // idempotent
		}()
	}
	wg.Wait()
	waitUntil(t, func() bool { return b.SubscriberCount() == 0 }, "all unsubscribed")
}

func TestHighFrequencyEvents(t *testing.T) {
	b := NewWithOptions(Options{QueueSize: 8192, SubscriberBuffer: 8192})
	defer b.Close()
	const total = 3000
	var got int32
	b.Subscribe("hf.", func(Event) { atomic.AddInt32(&got, 1) })
	for i := 0; i < total; i++ {
		if err := b.EmitContext(context.Background(), Event{Type: "hf.event", Key: "s"}); err != nil {
			t.Fatal(err)
		}
	}
	waitUntil(t, func() bool { return atomic.LoadInt32(&got) == total }, "high frequency delivery")
}

func TestBoundedQueueFullBackpressureDropNewest(t *testing.T) {
	// Deterministic queue-full check with a full ingress buffer (no dispatcher drain).
	b := &Bus{
		subs:    make(map[uint64]*subscription),
		ingress: make(chan Event, 1),
		opts:    Options{QueueSize: 1, SubscriberBuffer: 1, Backpressure: DropNewest},
	}
	b.ingress <- Event{Type: "prefill"}
	if err := b.EmitContext(context.Background(), Event{Type: "e", Key: "s"}); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("expected ErrQueueFull, got %v", err)
	}
	if b.Stats().DroppedQueue != 1 {
		t.Fatalf("dropped=%d", b.Stats().DroppedQueue)
	}

	// Real bus: a blocked slow subscriber overflows its own bounded queue without affecting a healthy subscriber.
	rb := NewWithOptions(Options{QueueSize: 1, SubscriberBuffer: 1, Backpressure: DropNewest})
	defer rb.Close()
	block := make(chan struct{})
	started := make(chan struct{})
	var once sync.Once
	rb.Subscribe("", func(Event) {
		once.Do(func() { close(started) })
		<-block
	})
	var fast int32
	rb.Subscribe("", func(Event) { atomic.AddInt32(&fast, 1) })
	if err := rb.EmitContext(context.Background(), Event{Type: "e"}); err != nil {
		t.Fatal(err)
	}
	<-started
	var sawFull bool
	for i := 0; i < 500; i++ {
		if err := rb.EmitContext(context.Background(), Event{Type: "e"}); errors.Is(err, ErrQueueFull) {
			sawFull = true
			break
		}
	}
	if !sawFull && rb.Stats().DroppedSubscriber == 0 {
		t.Fatal("expected queue or subscriber backpressure drop")
	}
	if rb.QueueCap() != 1 {
		t.Fatalf("queue cap=%d", rb.QueueCap())
	}
	close(block)
	waitUntil(t, func() bool { return atomic.LoadInt32(&fast) >= 1 }, "healthy subscriber receives")
}

func TestBackpressureBlockRespectsContextAndTimeout(t *testing.T) {
	// Deterministic pre-filled ingress with no dispatcher.
	b := &Bus{
		subs:    make(map[uint64]*subscription),
		ingress: make(chan Event, 1),
		opts:    Options{QueueSize: 1, SubscriberBuffer: 1, Backpressure: Block, EnqueueTimeout: 30 * time.Millisecond},
	}
	b.ingress <- Event{Type: "prefill"}
	start := time.Now()
	if err := b.EmitContext(context.Background(), Event{Type: "e"}); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("expected timeout ErrQueueFull, got %v", err)
	}
	if time.Since(start) < 20*time.Millisecond {
		t.Fatal("Block mode did not wait for timeout")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := b.EmitContext(ctx, Event{Type: "e"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled, got %v", err)
	}

	// DropOldest evicts an old event and accepts the new one.
	old := &Bus{
		subs:    make(map[uint64]*subscription),
		ingress: make(chan Event, 1),
		opts:    Options{QueueSize: 1, SubscriberBuffer: 1, Backpressure: DropOldest},
	}
	old.ingress <- Event{Type: "old"}
	if err := old.EmitContext(context.Background(), Event{Type: "new"}); err != nil {
		t.Fatalf("drop oldest: %v", err)
	}
	if ev := <-old.ingress; ev.Type != "new" {
		t.Fatalf("expected new event, got %s", ev.Type)
	}
	if old.Stats().DroppedQueue != 1 {
		t.Fatalf("drop oldest counter=%d", old.Stats().DroppedQueue)
	}
}

func TestSlowSubscriberDoesNotBlockOthers(t *testing.T) {
	b := NewWithOptions(Options{QueueSize: 2048, SubscriberBuffer: 4})
	defer b.Close()
	block := make(chan struct{})
	var slowGot, fastGot int32
	b.Subscribe("", func(Event) { <-block; atomic.AddInt32(&slowGot, 1) })
	b.Subscribe("", func(Event) { atomic.AddInt32(&fastGot, 1) })
	const total = 100
	for i := 0; i < total; i++ {
		if err := b.EmitContext(context.Background(), Event{Type: "e", Key: "s"}); err != nil {
			t.Fatal(err)
		}
		// The healthy subscriber must keep making progress while the slow one is blocked.
		waitUntil(t, func() bool { return atomic.LoadInt32(&fastGot) >= int32(i+1) }, "fast subscriber progress")
	}
	if atomic.LoadInt32(&fastGot) != total {
		t.Fatalf("fast got=%d", fastGot)
	}
	if b.Stats().DroppedSubscriber == 0 {
		t.Fatal("expected slow subscriber overflow drop")
	}
	close(block)
	waitUntil(t, func() bool { return b.Stats().DroppedSubscriber > 0 }, "slow queue dropped")
}

func TestFIFOSameSession(t *testing.T) {
	b := NewWithOptions(Options{QueueSize: 2048, SubscriberBuffer: 2048})
	defer b.Close()
	const total = 300
	var mu sync.Mutex
	got := make([]int, 0, total)
	b.Subscribe("", func(e Event) {
		mu.Lock()
		got = append(got, e.Payload.(int))
		mu.Unlock()
	})
	for i := 0; i < total; i++ {
		if err := b.EmitContext(context.Background(), Event{Type: "im.message_received", Key: "session-1", Payload: i}); err != nil {
			t.Fatal(err)
		}
	}
	waitUntil(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(got) == total }, "FIFO events")
	mu.Lock()
	defer mu.Unlock()
	for i := 0; i < total; i++ {
		if got[i] != i {
			t.Fatalf("out of order at %d: got %d", i, got[i])
		}
	}
}

func TestCloseDrainsAndRejectsWrites(t *testing.T) {
	b := NewWithOptions(Options{QueueSize: 64, SubscriberBuffer: 64})
	const total = 5
	var mu sync.Mutex
	var got []int
	b.Subscribe("", func(e Event) {
		time.Sleep(5 * time.Millisecond)
		mu.Lock()
		got = append(got, e.Payload.(int))
		mu.Unlock()
	})
	for i := 0; i < total; i++ {
		if err := b.EmitContext(context.Background(), Event{Type: "e", Payload: i}); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := b.CloseContext(ctx); err != nil {
		t.Fatalf("close: %v", err)
	}
	mu.Lock()
	n := len(got)
	mu.Unlock()
	if n != total {
		t.Fatalf("drained %d/%d events", n, total)
	}
	if err := b.EmitContext(context.Background(), Event{Type: "e"}); !errors.Is(err, ErrBusClosed) {
		t.Fatalf("emit after close: %v", err)
	}
	if err := b.CloseContext(context.Background()); err != nil {
		t.Fatalf("second close: %v", err)
	}
}

func TestSubscribeContextCancellation(t *testing.T) {
	b := NewWithOptions(Options{})
	defer b.Close()
	ctx, cancel := context.WithCancel(context.Background())
	var n int32
	b.SubscribeContext(ctx, "im.", func(Event) { atomic.AddInt32(&n, 1) })
	if err := b.EmitContext(context.Background(), Event{Type: "im.a"}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return atomic.LoadInt32(&n) == 1 }, "first event")
	cancel()
	waitUntil(t, func() bool { return b.SubscriberCount() == 0 }, "auto unsubscribe")
	if err := b.EmitContext(context.Background(), Event{Type: "im.b"}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return b.Stats().Dispatched >= 2 }, "second dispatched")
	time.Sleep(20 * time.Millisecond)
	if atomic.LoadInt32(&n) != 1 {
		t.Fatalf("received after cancel: %d", n)
	}
}

func TestMultipleBusIsolation(t *testing.T) {
	b1 := New()
	b2 := New()
	defer b1.Close()
	defer b2.Close()
	var n1, n2 int32
	b1.Subscribe("", func(Event) { atomic.AddInt32(&n1, 1) })
	b2.Subscribe("", func(Event) { atomic.AddInt32(&n2, 1) })
	if err := b1.EmitContext(context.Background(), Event{Type: "sdk.login", Key: "u1"}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return atomic.LoadInt32(&n1) == 1 }, "b1 delivery")
	time.Sleep(20 * time.Millisecond)
	if atomic.LoadInt32(&n2) != 0 {
		t.Fatalf("b2 received b1 event: %d", n2)
	}
}

func TestCloseDoesNotLeakGoroutines(t *testing.T) {
	before := runtime.NumGoroutine()
	b := NewWithOptions(Options{QueueSize: 16, SubscriberBuffer: 16})
	for i := 0; i < 5; i++ {
		b.Subscribe("", func(Event) {})
	}
	_ = b.EmitContext(context.Background(), Event{Type: "e"})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := b.CloseContext(ctx); err != nil {
		t.Fatal(err)
	}
	// Give close/watchdog goroutines a moment to exit.
	waitUntil(t, func() bool { return runtime.NumGoroutine() <= before+1 }, "goroutines exit")
}
