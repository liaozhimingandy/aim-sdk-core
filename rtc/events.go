package rtc

import (
	"sync"
	"time"
)

// EventType 是通话事件类型。业务状态与媒体状态分别上报，避免 UI 把
// “WebSocket 已连接”误当成“通话已接通”。
type EventType string

const (
	EventCallStarted       EventType = "call.started"
	EventCallIncoming      EventType = "call.incoming"
	EventCallAccepted      EventType = "call.accepted"
	EventCallConnected     EventType = "call.connected"
	EventCallReconnecting  EventType = "call.reconnecting"
	EventCallReconnected   EventType = "call.reconnected"
	EventCallEnded         EventType = "call.ended"
	EventCallFailed        EventType = "call.failed"
	EventParticipantJoin   EventType = "call.participant_joined"
	EventParticipantLeave  EventType = "call.participant_left"
	EventTrackSubscribed   EventType = "call.track_subscribed"
	EventMediaConnected    EventType = "media.connected"
	EventMediaDisconnected EventType = "media.disconnected"
	// 第五阶段：媒体重连失败与 Token 即将过期事件（不改变通话业务状态，由上层决定重连/刷新）。
	EventMediaFailed   EventType = "media.failed"
	EventTokenExpiring EventType = "token.expiring"
)

// Event 是一次回调载荷。
type Event struct {
	Type        EventType
	CallID      string
	State       State
	Reason      string
	Participant *Participant
	MediaState  MediaConnectionState
	// TokenExpiresAt 仅在 EventTokenExpiring 事件中有效：当前媒体 Token 的过期时间（Unix 秒）。
	TokenExpiresAt int64
	At             time.Time
}

// EventHandler 是事件回调。回调可能来自网络/媒体线程，实现方需要自行保证线程安全。
type EventHandler func(Event)

// Emitter 是简单的事件分发器，支持多个订阅者。
// On / OnAny 返回取消函数（可忽略），避免订阅方无法注销造成事件泄漏。
type Emitter struct {
	mu       sync.RWMutex
	nextID   uint64
	handlers map[EventType]map[uint64]EventHandler
	all      map[uint64]EventHandler
}

func newEmitter() *Emitter {
	return &Emitter{handlers: map[EventType]map[uint64]EventHandler{}, all: map[uint64]EventHandler{}}
}

// On 订阅指定事件，返回取消函数。
func (e *Emitter) On(name EventType, h EventHandler) func() {
	if h == nil {
		return func() {}
	}
	e.mu.Lock()
	e.nextID++
	id := e.nextID
	if e.handlers[name] == nil {
		e.handlers[name] = map[uint64]EventHandler{}
	}
	e.handlers[name][id] = h
	e.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			e.mu.Lock()
			delete(e.handlers[name], id)
			e.mu.Unlock()
		})
	}
}

// OnAny 订阅全部事件，返回取消函数。
func (e *Emitter) OnAny(h EventHandler) func() {
	if h == nil {
		return func() {}
	}
	e.mu.Lock()
	e.nextID++
	id := e.nextID
	e.all[id] = h
	e.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			e.mu.Lock()
			delete(e.all, id)
			e.mu.Unlock()
		})
	}
}

func (e *Emitter) emit(evt Event) {
	if evt.At.IsZero() {
		evt.At = time.Now()
	}
	e.mu.RLock()
	handlers := make([]EventHandler, 0, len(e.handlers[evt.Type]))
	for _, h := range e.handlers[evt.Type] {
		handlers = append(handlers, h)
	}
	all := make([]EventHandler, 0, len(e.all))
	for _, h := range e.all {
		all = append(all, h)
	}
	e.mu.RUnlock()
	for _, h := range handlers {
		h(evt)
	}
	for _, h := range all {
		h(evt)
	}
}
