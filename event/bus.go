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
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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

	// 统一事件信封字段：不适用时允许为空。旧调用方只设置上面的字段仍然兼容，
	// Bus 会在 EmitContext 中补齐 ID/At 并从 payload 安全提取常用关联字段。
	ID             string
	AccountID      string
	ConversationID string
	ClientMsgID    string
	ServerMsgID    string
	CorrelationID  string
	Error          *ErrorInfo
}

// ErrorInfo 是事件级错误信息；请求级错误仍通过请求回调返回。
type ErrorInfo struct {
	Code    int32  `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
	Source  string `json:"source,omitempty"`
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
	eventSeq          atomic.Uint64
	accountProvider   func() string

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

// SetAccountProvider 设置账号上下文提供者。Client 在登录/登出时更新自身账号，
// 事件发出时由 Bus 自动写入 AccountID，保证旧调用方无需逐个传参也能获得账号隔离字段。
func (b *Bus) SetAccountProvider(fn func() string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.accountProvider = fn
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
	b.enrichLocked(&evt)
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

// enrichLocked 补齐稳定信封字段，并从 payload 中安全提取关联 ID 与错误。
// 解析失败不影响事件发送：字段留空，原始 payload 仍原样透传。
func (b *Bus) enrichLocked(evt *Event) {
	if evt.ID == "" {
		evt.ID = fmt.Sprintf("evt-%d-%d", evt.At.UnixNano(), b.eventSeq.Add(1))
	}
	if evt.AccountID == "" && b.accountProvider != nil {
		evt.AccountID = b.accountProvider()
	}
	if evt.Payload == nil {
		return
	}
	var raw []byte
	switch p := evt.Payload.(type) {
	case json.RawMessage:
		raw = p
	case []byte:
		raw = p
	default:
		b, err := json.Marshal(evt.Payload)
		if err != nil {
			return
		}
		raw = b
	}
	trimmed := strings.TrimSpace(string(raw))
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return
	}
	lower := make(map[string]json.RawMessage, len(obj))
	for k, v := range obj {
		lower[strings.ToLower(k)] = v
	}
	get := func(names ...string) string {
		for _, n := range names {
			if v, ok := lower[strings.ToLower(n)]; ok {
				var s string
				if json.Unmarshal(v, &s) == nil {
					return s
				}
				t := strings.TrimSpace(string(v))
				if t != "" && t != "null" && t != "{}" && t != "[]" {
					return strings.Trim(t, `"`)
				}
			}
		}
		return ""
	}
	if evt.ConversationID == "" {
		evt.ConversationID = get("conversationID", "conversation_id")
	}
	if evt.ClientMsgID == "" {
		evt.ClientMsgID = get("clientMsgID", "client_msg_id")
	}
	if evt.ServerMsgID == "" {
		evt.ServerMsgID = get("serverMsgID", "server_msg_id")
	}
	if evt.CorrelationID == "" {
		evt.CorrelationID = get("correlationId", "correlation_id")
		if evt.CorrelationID == "" {
			evt.CorrelationID = evt.ClientMsgID
		}
	}
	if evt.Error == nil {
		if v, ok := lower["errcode"]; ok || hasKey(lower, "err_code") {
			_ = v
			var code int32
			rawCode := lower["errcode"]
			if len(rawCode) == 0 {
				rawCode = lower["err_code"]
			}
			_ = json.Unmarshal(rawCode, &code)
			msg := get("errMsg", "err_msg", "message")
			if msg != "" || code != 0 {
				evt.Error = &ErrorInfo{Code: code, Message: msg, Source: "event"}
			}
		} else if codeRaw, ok := lower["code"]; ok {
			var code int32
			_ = json.Unmarshal(codeRaw, &code)
			msg := get("errMsg", "err_msg", "message", "msg")
			if msg != "" || code != 0 {
				evt.Error = &ErrorInfo{Code: code, Message: msg, Source: "event"}
			}
		} else if msg := get("errMsg", "err_msg"); msg != "" {
			evt.Error = &ErrorInfo{Code: -1, Message: msg, Source: "event"}
		}
	}
}

func hasKey(m map[string]json.RawMessage, key string) bool {
	_, ok := m[key]
	return ok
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
