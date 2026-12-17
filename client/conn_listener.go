package client

import (
	"context"
	"sync"

	"aim/aim-sdk-core/aim_sdk_callback"
	"aim/aim-sdk-core/core"
	"aim/aim-sdk-core/event"
)

var nilCtx = context.Background()

type syncMutex = sync.RWMutex

// listenerHolder 用来判断业务方是否已注册监听器；nil 接口也能安全存放。
type listenerHolder struct{ v interface{} }

// connListener 把 IM 连接回调翻译成统一事件。
// 它只做转发，不改变原有 IM 连接语义。
type connListener struct {
	bus  *event.Bus
	log  core.Logger
	mu   syncMutex
	user aim_sdk_callback.OnConnListener

	everConnected bool
	reconnecting  bool
	attempts      int
}

func newConnListener(bus *event.Bus, logger ...core.Logger) *connListener {
	var log core.Logger = core.NopLogger()
	if len(logger) > 0 && logger[0] != nil {
		log = logger[0]
	}
	return &connListener{bus: bus, log: log}
}

// setUser 记录业务方自带的连接监听器，便于先派发事件再通知业务。
func (l *connListener) setUser(u aim_sdk_callback.OnConnListener) {
	l.mu.Lock()
	l.user = u
	l.mu.Unlock()
}

func (l *connListener) userListener() aim_sdk_callback.OnConnListener {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.user
}

func (l *connListener) emit(t string, key string, payload interface{}) {
	if l.bus == nil {
		return
	}
	l.bus.Emit(event.Event{Category: event.CategoryIM, Type: "im.conn." + t, Key: key, Payload: payload})
}

func (l *connListener) notify(name string, fn func(aim_sdk_callback.OnConnListener)) {
	u := l.userListener()
	if u == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			l.log.Error(nilCtx, "conn listener panic", nil, core.Field{Key: "callback", Value: name}, core.Field{Key: "panic", Value: r})
		}
	}()
	fn(u)
}

func (l *connListener) OnConnecting() {
	l.mu.Lock()
	l.attempts++
	attempt := l.attempts
	reconnect := l.everConnected || l.reconnecting
	if reconnect {
		l.reconnecting = true
	}
	l.mu.Unlock()
	l.emit("connecting", "", map[string]interface{}{"attempt": attempt})
	if reconnect {
		l.emit("reconnecting", "", map[string]interface{}{"attempt": attempt})
	}
	l.notify("OnConnecting", func(u aim_sdk_callback.OnConnListener) { u.OnConnecting() })
}

func (l *connListener) OnConnectSuccess() {
	l.mu.Lock()
	wasReconnect := l.reconnecting || (l.everConnected && l.attempts > 1)
	l.everConnected = true
	l.reconnecting = false
	l.attempts = 0
	l.mu.Unlock()
	l.emit("connected", "", nil)
	if wasReconnect {
		l.emit("reconnect_success", "", nil)
	}
	l.notify("OnConnectSuccess", func(u aim_sdk_callback.OnConnListener) { u.OnConnectSuccess() })
}

func (l *connListener) OnConnectFailed(errCode int32, errMsg string) {
	l.mu.Lock()
	ever := l.everConnected
	wasReconnect := l.reconnecting || l.everConnected
	l.mu.Unlock()
	payload := map[string]interface{}{"errCode": errCode, "errMsg": errMsg}
	l.emit("failed", "", payload)
	if wasReconnect && ever {
		l.emit("reconnect_failed", "", payload)
	}
	l.notify("OnConnectFailed", func(u aim_sdk_callback.OnConnListener) { u.OnConnectFailed(errCode, errMsg) })
}

// OnDisconnected 由长连接管理器在连接意外断开（读错误/服务端关闭）时调用。
func (l *connListener) OnDisconnected(errCode int32, errMsg string) {
	l.mu.Lock()
	ever := l.everConnected
	l.mu.Unlock()
	if !ever {
		return
	}
	l.emit("disconnected", "", map[string]interface{}{"errCode": errCode, "errMsg": errMsg})
}

func (l *connListener) OnKickedOffline() {
	l.emit("kicked_offline", "", nil)
	l.notify("OnKickedOffline", func(u aim_sdk_callback.OnConnListener) { u.OnKickedOffline() })
}

func (l *connListener) OnUserTokenExpired() {
	l.emit("token_expired", "", nil)
	l.notify("OnUserTokenExpired", func(u aim_sdk_callback.OnConnListener) { u.OnUserTokenExpired() })
}

func (l *connListener) OnUserTokenInvalid(errMsg string) {
	l.emit("token_invalid", "", map[string]interface{}{"errMsg": errMsg})
	l.notify("OnUserTokenInvalid", func(u aim_sdk_callback.OnConnListener) { u.OnUserTokenInvalid(errMsg) })
}

// ---- 消息 / 会话监听器桥接：先上总线，再回调业务监听器，保证两种用法同时可用 ----

type messageBridge struct {
	bus  *event.Bus
	user aim_sdk_callback.OnAdvancedMsgListener
}

func newMessageBridge(bus *event.Bus, user aim_sdk_callback.OnAdvancedMsgListener) *messageBridge {
	return &messageBridge{bus: bus, user: user}
}

func (b *messageBridge) emit(t string, payload string) {
	if b.bus == nil {
		return
	}
	b.bus.Emit(event.Event{Category: event.CategoryIM, Type: "im." + t, Payload: rawOrString(payload)})
}

func (b *messageBridge) OnRecvNewMessage(message string) {
	b.emit("message_received", message)
	if b.user != nil {
		b.user.OnRecvNewMessage(message)
	}
}

func (b *messageBridge) OnRecvC2CReadReceipt(list string) {
	b.emit("read_receipt", list)
	if b.user != nil {
		b.user.OnRecvC2CReadReceipt(list)
	}
}

func (b *messageBridge) OnNewRecvMessageRevoked(revoked string) {
	b.emit("message_revoked", revoked)
	if b.user != nil {
		b.user.OnNewRecvMessageRevoked(revoked)
	}
}

func (b *messageBridge) OnRecvOfflineNewMessage(message string) {
	b.emit("offline_message", message)
	if b.user != nil {
		b.user.OnRecvOfflineNewMessage(message)
	}
}

func (b *messageBridge) OnMsgDeleted(message string) {
	b.emit("message_deleted", message)
	if b.user != nil {
		b.user.OnMsgDeleted(message)
	}
}

func (b *messageBridge) OnRecvOnlineOnlyMessage(message string) {
	b.emit("online_only_message", message)
	if b.user != nil {
		b.user.OnRecvOnlineOnlyMessage(message)
	}
}

type conversationBridge struct {
	bus  *event.Bus
	user aim_sdk_callback.OnConversationListener
}

func newConversationBridge(bus *event.Bus, user aim_sdk_callback.OnConversationListener) *conversationBridge {
	return &conversationBridge{bus: bus, user: user}
}

func (b *conversationBridge) emit(t string, payload interface{}) {
	if b.bus == nil {
		return
	}
	value := payload
	if s, ok := payload.(string); ok {
		value = rawOrString(s)
	}
	b.bus.Emit(event.Event{Category: event.CategoryIM, Type: "im.conversation." + t, Payload: value})
}

func (b *conversationBridge) OnSyncServerStart(reinstalled bool) {
	b.emit("sync_start", reinstalled)
	if b.user != nil {
		b.user.OnSyncServerStart(reinstalled)
	}
}

func (b *conversationBridge) OnSyncServerFinish(reinstalled bool) {
	b.emit("sync_finish", reinstalled)
	if b.user != nil {
		b.user.OnSyncServerFinish(reinstalled)
	}
}

func (b *conversationBridge) OnSyncServerProgress(progress int) {
	b.emit("sync_progress", progress)
	if b.user != nil {
		b.user.OnSyncServerProgress(progress)
	}
}

func (b *conversationBridge) OnSyncServerFailed(reinstalled bool) {
	b.emit("sync_failed", reinstalled)
	if b.user != nil {
		b.user.OnSyncServerFailed(reinstalled)
	}
}

func (b *conversationBridge) OnNewConversation(list string) {
	b.emit("new", list)
	if b.user != nil {
		b.user.OnNewConversation(list)
	}
}

func (b *conversationBridge) OnConversationChanged(list string) {
	b.emit("changed", list)
	if b.user != nil {
		b.user.OnConversationChanged(list)
	}
}

func (b *conversationBridge) OnTotalUnreadMessageCountChanged(n int32) {
	b.emit("unread_changed", n)
	if b.user != nil {
		b.user.OnTotalUnreadMessageCountChanged(n)
	}
}

func (b *conversationBridge) OnConversationUserInputStatusChanged(change string) {
	b.emit("typing_changed", change)
	if b.user != nil {
		b.user.OnConversationUserInputStatusChanged(change)
	}
}
