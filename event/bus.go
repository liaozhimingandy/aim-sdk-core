// Package event provides the unified, bounded, asynchronous event bus.
//
// Design:
//   - A single dispatcher reads a bounded ingress queue and fans out to per-subscriber
//     bounded queues. Each subscriber has one worker goroutine, preserving FIFO order
//     for that subscriber while isolating slow/blocked/panicking subscribers.
//   - Backpressure is explicit: DropNewest (default), DropOldest or Block with timeout.
//   - Emit never writes to a closed queue: Close takes the write lock, marks closed and
//     closes the ingress channel while Emit holds the read lock around its send.
//   - Close drains events already accepted by the bus (until the supplied context ends),
//     then closes subscriber queues and waits for workers.
package event

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

type Category string

const (
	CategoryIM  Category = "im"
	CategoryRTC Category = "rtc"
	CategorySDK Category = "sdk"
)

type Event struct {
	Category Category
	Type     string
	Key      string
	Payload  any
	At       time.Time
}

type Handler func(Event)

// BackpressureMode defines what Emit does when the bounded ingress queue is full.
type BackpressureMode int

const (
	// DropNewest drops the newly emitted event and reports ErrQueueFull.
	DropNewest BackpressureMode = iota
	// DropOldest evicts one queued event, then enqueues the new event.
	DropOldest
	// Block waits up to EnqueueTimeout for queue capacity (or context cancellation).
	Block
)

var (
	ErrBusClosed  = errors.New("event: bus closed")
	ErrQueueFull  = errors.New("event: queue full")
	ErrNilHandler = errors.New("event: nil handler")
)

var DefaultCloseTimeout = 2 * time.Second

type Options struct {
	QueueSize        int
	SubscriberBuffer int
	Backpressure     BackpressureMode
	EnqueueTimeout   time.Duration
	PanicHandler     func(evt Event, recovered any)
}

type subscription struct {
	prefix  string
	handler Handler
	ch      chan Event
	stop    chan struct{}
	stopped sync.Once
	removed atomic.Bool
}

type Stats struct {
	Enqueued          uint64
	Dispatched        uint64
	Delivered         uint64
	DroppedQueue      uint64
	DroppedSubscriber uint64
	Panics            uint64
}

type Bus struct {
	mu      sync.RWMutex
	nextID  uint64
	subs    map[uint64]*subscription
	closed  bool
	ingress chan Event

	opts         Options
	dispatchWG   sync.WaitGroup
	workersWG    sync.WaitGroup
	dispatchDone chan struct{}
	closeOnce    sync.Once
	closeErr     error

	enqueued          atomic.Uint64
	dispatched        atomic.Uint64
	delivered         atomic.Uint64
	droppedQueue      atomic.Uint64
	droppedSubscriber atomic.Uint64
	panics            atomic.Uint64
	panicOnce         sync.Mutex

	// PanicHandler is kept exported for compatibility; it is read under mu.
	PanicHandler func(evt Event, recovered any)
}

func New() *Bus {
	return NewWithOptions(Options{})
}

func NewWithOptions(opts Options) *Bus {
	if opts.QueueSize <= 0 {
		opts.QueueSize = 1024
	}
	if opts.SubscriberBuffer <= 0 {
		opts.SubscriberBuffer = 256
	}
	if opts.EnqueueTimeout <= 0 {
		opts.EnqueueTimeout = 100 * time.Millisecond
	}
	b := &Bus{
		subs:         make(map[uint64]*subscription),
		ingress:      make(chan Event, opts.QueueSize),
		opts:         opts,
		PanicHandler: opts.PanicHandler,
		dispatchDone: make(chan struct{}),
	}
	b.dispatchWG.Add(1)
	go b.dispatch()
	return b
}

func (b *Bus) QueueCap() int { return cap(b.ingress) }
func (b *Bus) QueueLen() int { return len(b.ingress) }

func (b *Bus) Stats() Stats {
	return Stats{
		Enqueued:          b.enqueued.Load(),
		Dispatched:        b.dispatched.Load(),
		Delivered:         b.delivered.Load(),
		DroppedQueue:      b.droppedQueue.Load(),
		DroppedSubscriber: b.droppedSubscriber.Load(),
		Panics:            b.panics.Load(),
	}
}

// Dropped returns the total number of dropped events (queue or subscriber queues).
func (b *Bus) Dropped() uint64 {
	return b.droppedQueue.Load() + b.droppedSubscriber.Load()
}

// Subscribe registers a prefix subscription. The returned cancel function is idempotent.
func (b *Bus) Subscribe(prefix string, h Handler) func() {
	if h == nil {
		return func() {}
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return func() {}
	}
	b.nextID++
	id := b.nextID
	sub := &subscription{
		prefix:  prefix,
		handler: h,
		ch:      make(chan Event, b.opts.SubscriberBuffer),
		stop:    make(chan struct{}),
	}
	b.subs[id] = sub
	b.workersWG.Add(1)
	go b.worker(sub)
	b.mu.Unlock()

	return func() { b.unsubscribe(id) }
}

func (b *Bus) SubscribeAll(h Handler) func() { return b.Subscribe("", h) }

// SubscribeContext subscribes and auto-cancels when ctx is done, or when cancel is called.
func (b *Bus) SubscribeContext(ctx context.Context, prefix string, h Handler) func() {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return func() {}
	}
	off := b.Subscribe(prefix, h)
	stop := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			off()
		case <-stop:
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(stop)
			off()
		})
	}
}

func (b *Bus) unsubscribe(id uint64) {
	b.mu.Lock()
	sub, ok := b.subs[id]
	if ok {
		delete(b.subs, id)
		sub.removed.Store(true)
		sub.stopped.Do(func() { close(sub.stop) })
	}
	b.mu.Unlock()
}

// Emit asynchronously enqueues an event using the configured backpressure policy.
// Errors are informational; emit-after-close and full-queue drops are intentionally not fatal.
func (b *Bus) Emit(evt Event) {
	_ = b.EmitContext(context.Background(), evt)
}

// EmitContext enqueues an event. It never blocks indefinitely and returns ctx errors,
// ErrBusClosed or ErrQueueFull when the event was not accepted.
func (b *Bus) EmitContext(ctx context.Context, evt Event) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if evt.At.IsZero() {
		evt.At = time.Now()
	}
	b.mu.RLock()
	if b.closed {
		b.mu.RUnlock()
		return ErrBusClosed
	}
	switch b.opts.Backpressure {
	case DropNewest:
		select {
		case b.ingress <- evt:
			b.enqueued.Add(1)
			b.mu.RUnlock()
			return nil
		default:
			b.droppedQueue.Add(1)
			b.mu.RUnlock()
			return ErrQueueFull
		}
	case DropOldest:
		for {
			select {
			case b.ingress <- evt:
				b.enqueued.Add(1)
				b.mu.RUnlock()
				return nil
			default:
				select {
				case <-b.ingress:
					b.droppedQueue.Add(1)
				default:
				}
				if err := ctx.Err(); err != nil {
					b.mu.RUnlock()
					return err
				}
			}
		}
	case Block:
		timer := time.NewTimer(b.opts.EnqueueTimeout)
		defer timer.Stop()
		select {
		case b.ingress <- evt:
			b.enqueued.Add(1)
			b.mu.RUnlock()
			return nil
		case <-ctx.Done():
			b.mu.RUnlock()
			return ctx.Err()
		case <-timer.C:
			b.droppedQueue.Add(1)
			b.mu.RUnlock()
			return ErrQueueFull
		}
	default:
		b.mu.RUnlock()
		return errors.New("event: unknown backpressure mode")
	}
}

func (b *Bus) dispatch() {
	defer b.dispatchWG.Done()
	defer close(b.dispatchDone)
	for evt := range b.ingress {
		b.dispatched.Add(1)
		b.fanout(evt)
	}
}

func matches(prefix, typ string) bool {
	if prefix == "" {
		return true
	}
	// Local strings.HasPrefix avoids importing strings only for one call.
	return len(typ) >= len(prefix) && typ[:len(prefix)] == prefix
}

func (b *Bus) fanout(evt Event) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.closed && len(b.subs) == 0 {
		return
	}
	for _, sub := range b.subs {
		if sub.removed.Load() || !matches(sub.prefix, evt.Type) {
			continue
		}
		select {
		case sub.ch <- evt:
		default:
			b.droppedSubscriber.Add(1)
		}
	}
}

func (b *Bus) worker(sub *subscription) {
	defer b.workersWG.Done()
	for {
		select {
		case <-sub.stop:
			return
		case evt, ok := <-sub.ch:
			if !ok {
				return
			}
			// Unsubscribe wins over an already-queued event.
			select {
			case <-sub.stop:
				return
			default:
			}
			b.invoke(sub.handler, evt)
			b.delivered.Add(1)
		}
	}
}

func (b *Bus) invoke(h Handler, evt Event) {
	defer func() {
		if r := recover(); r != nil {
			b.panics.Add(1)
			b.mu.RLock()
			ph := b.PanicHandler
			b.mu.RUnlock()
			if ph != nil {
				func() {
					defer func() { _ = recover() }()
					ph(evt, r)
				}()
			}
		}
	}()
	h(evt)
}

// Close stops accepting events and drains accepted events with a bounded default timeout.
func (b *Bus) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), DefaultCloseTimeout)
	defer cancel()
	_ = b.CloseContext(ctx)
}

// CloseContext stops accepting events, drains the ingress and subscriber queues, and
// waits for dispatcher/worker goroutines until ctx is done. It is idempotent.
func (b *Bus) CloseContext(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	b.closeOnce.Do(func() {
		b.mu.Lock()
		if !b.closed {
			b.closed = true
			close(b.ingress)
		}
		b.mu.Unlock()

		select {
		case <-b.dispatchDone:
		case <-ctx.Done():
			b.closeErr = ctx.Err()
			b.stopWorkers(true)
			return
		}

		// Dispatcher has finished; close subscriber queues so workers drain and exit.
		b.mu.Lock()
		for id, sub := range b.subs {
			close(sub.ch)
			delete(b.subs, id)
		}
		b.mu.Unlock()

		done := make(chan struct{})
		go func() {
			b.workersWG.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-ctx.Done():
			b.closeErr = ctx.Err()
			b.stopWorkers(true)
		}
	})
	return b.closeErr
}

func (b *Bus) stopWorkers(force bool) {
	if !force {
		return
	}
	b.mu.Lock()
	for id, sub := range b.subs {
		sub.stopped.Do(func() { close(sub.stop) })
		delete(b.subs, id)
	}
	b.mu.Unlock()
}

// SubscriberCount returns the current active subscription count.
func (b *Bus) SubscriberCount() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subs)
}

// Closed reports whether Close has started.
func (b *Bus) Closed() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.closed
}
