package client

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"aim/aim-sdk-core/event"
)

func collectEvents(t *testing.T, bus *event.Bus, prefix string, n int, fn func()) []event.Event {
	t.Helper()
	got := make(chan event.Event, n+4)
	off := bus.Subscribe(prefix, func(e event.Event) { got <- e })
	defer off()
	fn()
	out := make([]event.Event, 0, n)
	deadline := time.After(2 * time.Second)
	for len(out) < n {
		select {
		case e := <-got:
			out = append(out, e)
		case <-deadline:
			t.Fatalf("timed out waiting for %d events under %q, got %d", n, prefix, len(out))
		}
	}
	return out
}

func TestEventEnvelopeFieldsAndPayloadPreservation(t *testing.T) {
	bus := event.New()
	defer bus.Close()
	bus.SetAccountProvider(func() string { return "u-account" })

	rawObj := `{"conversationID":"sg_9","clientMsgID":"c-1","serverMsgID":"s-1","text":"中文😀"}`
	rawArr := `[{"clientMsgID":"c-2"},{"clientMsgID":"c-3"}]`
	events := collectEvents(t, bus, "audit.", 4, func() {
		bus.Emit(event.Event{Category: event.CategoryIM, Type: "audit.object", Payload: json.RawMessage(rawObj)})
		bus.Emit(event.Event{Category: event.CategoryIM, Type: "audit.array", Payload: json.RawMessage(rawArr)})
		bus.Emit(event.Event{Category: event.CategoryIM, Type: "audit.string", Payload: `plain 中文😀 "quoted"`})
		bus.Emit(event.Event{Category: event.CategoryIM, Type: "audit.null", Payload: nil})
	})

	obj := events[0]
	if obj.ID == "" || obj.At.IsZero() || obj.AccountID != "u-account" {
		t.Fatalf("envelope not enriched: %+v", obj)
	}
	if obj.ConversationID != "sg_9" || obj.ClientMsgID != "c-1" || obj.ServerMsgID != "s-1" || obj.CorrelationID != "c-1" {
		t.Fatalf("payload ids not extracted: %+v", obj)
	}
	if _, ok := obj.Payload.(json.RawMessage); !ok {
		t.Fatalf("object payload type = %T, want json.RawMessage", obj.Payload)
	}
	if arr, ok := events[1].Payload.(json.RawMessage); !ok || string(arr) != rawArr {
		t.Fatalf("array payload changed: %T %v", events[1].Payload, events[1].Payload)
	}
	if s, ok := events[2].Payload.(string); !ok || s != `plain 中文😀 "quoted"` {
		t.Fatalf("plain string payload changed: %T %q", events[2].Payload, events[2].Payload)
	}
	if events[3].Payload != nil {
		t.Fatalf("nil payload changed: %#v", events[3].Payload)
	}
}

func TestBusEnvelopeErrorAndArrayNotDecodedAsObject(t *testing.T) {
	bus := event.New()
	defer bus.Close()
	got := collectEvents(t, bus, "err.", 2, func() {
		bus.Emit(event.Event{Type: "err.one", Payload: json.RawMessage(`{"conversationID":"sg_1","clientMsgID":"c-1","errCode":10003,"errMsg":"timeout 中文😀"}`)})
		bus.Emit(event.Event{Type: "err.arr", Payload: json.RawMessage(`[1,2,3]`)})
	})
	if got[0].Error == nil || got[0].Error.Code != 10003 || got[0].Error.Message != "timeout 中文😀" {
		t.Fatalf("error not extracted: %+v", got[0].Error)
	}
	if got[1].Error != nil {
		t.Fatalf("array payload must not be parsed as error: %+v", got[1].Error)
	}
}

func TestConnListenerReconnectAndDisconnectSequence(t *testing.T) {
	bus := event.New()
	defer bus.Close()
	conn := newConnListener(bus)
	got := collectEvents(t, bus, "im.conn.", 11, func() {
		conn.OnConnecting()
		conn.OnConnectSuccess()
		conn.OnDisconnected(10003, "read closed")
		conn.OnConnecting()
		conn.OnConnectFailed(10003, "dial failed")
		conn.OnConnecting()
		conn.OnConnectSuccess()
	})
	want := []string{
		"im.conn.connecting", "im.conn.connected", "im.conn.disconnected",
		"im.conn.connecting", "im.conn.reconnecting", "im.conn.failed", "im.conn.reconnect_failed",
		"im.conn.connecting", "im.conn.reconnecting", "im.conn.connected", "im.conn.reconnect_success",
	}
	for i, w := range want {
		if got[i].Type != w {
			t.Fatalf("event[%d] = %s, want %s (all=%v)", i, got[i].Type, w, eventTypes(got))
		}
	}
	if got[2].Error == nil || got[2].Error.Code != 10003 {
		t.Fatalf("disconnected missing envelope error: %+v", got[2])
	}
}

type recordingAdvancedMsgListener struct{ msgs []string }

func (r *recordingAdvancedMsgListener) OnRecvNewMessage(v string)         { r.msgs = append(r.msgs, v) }
func (r *recordingAdvancedMsgListener) OnRecvC2CReadReceipt(v string)     {}
func (r *recordingAdvancedMsgListener) OnNewRecvMessageRevoked(v string)  {}
func (r *recordingAdvancedMsgListener) OnRecvOfflineNewMessage(v string)  { r.msgs = append(r.msgs, v) }
func (r *recordingAdvancedMsgListener) OnMsgDeleted(v string)             {}
func (r *recordingAdvancedMsgListener) OnRecvOnlineOnlyMessage(v string)  { r.msgs = append(r.msgs, v) }

type recordingBatchListener struct{ lists []string }

func (r *recordingBatchListener) OnRecvNewMessages(v string)        { r.lists = append(r.lists, v) }
func (r *recordingBatchListener) OnRecvOfflineNewMessages(v string) { r.lists = append(r.lists, v) }

func eventTypes(evts []event.Event) []string {
	out := make([]string, len(evts))
	for i, e := range evts {
		out[i] = e.Type
	}
	return out
}

type auditBusinessUser struct{ got []string }

func (u *auditBusinessUser) OnRecvCustomBusinessMessage(detail string) { u.got = append(u.got, detail) }

func TestMessageBridgePayloadTypesAndUserForwarding(t *testing.T) {
	bus := event.New()
	defer bus.Close()
	user := &recordingAdvancedMsgListener{}
	bridge := newMessageBridge(bus, user)
	got := collectEvents(t, bus, "im.", 3, func() {
		bridge.OnRecvNewMessage(`{"clientMsgID":"c1","contentType":101,"content":"hi 中文😀"}`)
		bridge.OnRecvOfflineNewMessage(`[{"clientMsgID":"c2"},{"clientMsgID":"c3"}]`)
		bridge.OnRecvOnlineOnlyMessage(`plain-string`)
	})
	if _, ok := got[0].Payload.(json.RawMessage); !ok {
		t.Fatalf("object message payload = %T", got[0].Payload)
	}
	if _, ok := got[1].Payload.(json.RawMessage); !ok {
		t.Fatalf("array message payload = %T", got[1].Payload)
	}
	if s, ok := got[2].Payload.(string); !ok || s != "plain-string" {
		t.Fatalf("plain message payload = %T %v", got[2].Payload, got[2].Payload)
	}
	if len(user.msgs) != 3 {
		t.Fatalf("user listener forwarded %d, want 3", len(user.msgs))
	}
}

func TestCustomBusinessBridgeEmitsAndForwards(t *testing.T) {
	bus := event.New()
	defer bus.Close()
	user := &auditBusinessUser{}
	bridge := &groupBusinessBridge{bus: bus}
	bridge.setUser(user)
	got := collectEvents(t, bus, "im.business.", 1, func() {
		bridge.OnRecvCustomBusinessMessage(`{"key":"biz","value":"中文😀"}`)
	})
	if got[0].Type != "im.business.message_received" {
		t.Fatalf("type = %s", got[0].Type)
	}
	if user.got == nil || len(user.got) != 1 {
		t.Fatalf("user did not receive business message: %v", user.got)
	}
}

func TestBatchBridgeEmitsAndForwards(t *testing.T) {
	r := &legacyIMRuntime{}
	var mu sync.Mutex
	var kinds []string
	r.SetMessageSink(func(kind, payload string) {
		mu.Lock()
		kinds = append(kinds, kind+":"+payload)
		mu.Unlock()
	})
	b := &batchMessageBridge{rt: r}
	user := &recordingBatchListener{}
	b.setUser(user)
	b.OnRecvNewMessages(`[{"clientMsgID":"c1"}]`)
	b.OnRecvOfflineNewMessages(`[{"clientMsgID":"c2"}]`)
	mu.Lock()
	defer mu.Unlock()
	if len(kinds) != 2 || len(user.lists) != 2 {
		t.Fatalf("batch bridge kinds=%v user=%v", kinds, user.lists)
	}
}

func TestListenerUnsubscribeAndPanicIsolation(t *testing.T) {
	bus := event.New()
	defer bus.Close()
	got := make(chan string, 4)
	off := bus.Subscribe("iso.", func(event.Event) { panic("boom") })
	// A second listener must still receive despite the first panicking.
	bus.Subscribe("iso.", func(e event.Event) { got <- e.Type })
	bus.Emit(event.Event{Type: "iso.one"})
	select {
	case v := <-got:
		if v != "iso.one" {
			t.Fatalf("got %s", v)
		}
	case <-time.After(time.Second):
		t.Fatal("healthy listener blocked by panicking listener")
	}
	// Wait until the panicking subscriber has processed the first event.
	deadline := time.After(time.Second)
	for bus.Stats().Panics < 1 {
		select {
		case <-deadline:
			t.Fatalf("panicking listener was not invoked")
		case <-time.After(5 * time.Millisecond):
		}
	}
	off()
	bus.Emit(event.Event{Type: "iso.two"})
	select {
	case e := <-got:
		if e != "iso.two" {
			t.Fatalf("got %s", e)
		}
	case <-time.After(time.Second):
		t.Fatal("second emit lost")
	}
	// Removing the panicking listener must not remove the healthy one.
	if stats := bus.Stats(); stats.Panics != 1 {
		t.Fatalf("panics = %d, want 1", stats.Panics)
	}
}

func TestConcurrentEmitsPreservePerPublisherOrder(t *testing.T) {
	bus := event.New()
	defer bus.Close()
	const n = 200
	got := make(chan int, n)
	bus.Subscribe("order.", func(e event.Event) {
		var v struct {
			N int `json:"n"`
		}
		_ = json.Unmarshal(e.Payload.(json.RawMessage), &v)
		got <- v.N
	})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < n; i++ {
			raw, _ := json.Marshal(map[string]int{"n": i})
			bus.Emit(event.Event{Type: "order.tick", Payload: json.RawMessage(raw)})
		}
	}()
	wg.Wait()
	for want := 0; want < n; want++ {
		select {
		case gotN := <-got:
			if gotN != want {
				t.Fatalf("out of order: got %d want %d", gotN, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out at %d", want)
		}
	}
}