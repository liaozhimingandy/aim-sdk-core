package unified

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"aim/aim-sdk-core/event"
)

func TestEventNamesCompleteUniqueAndIncludeNewAuditEvents(t *testing.T) {
	names := EventNames()
	seen := map[string]bool{}
	for _, n := range names {
		if n == "" || seen[n] {
			t.Fatalf("empty or duplicate event name %q", n)
		}
		seen[n] = true
	}
	required := []string{
		"sdk.init_failed", "sdk.login_failed",
		"im.conn.disconnected", "im.conn.reconnecting", "im.conn.reconnect_success", "im.conn.reconnect_failed",
		"im.message.send_start", "im.business.message_received",
		"rtc.call.reconnecting", "rtc.call.reconnected", "rtc.call.track_subscribed",
		"rtc.group.call.started", "rtc.group.call.joined", "rtc.group.call.left",
		"rtc.group.call.participant_removed", "rtc.group.call.state_changed",
		"rtc.group.call.participant_track_subscribed", "rtc.group.call.peer_joined", "rtc.group.call.peer_left",
		"rtc.group.media.connected", "rtc.group.media.disconnected", "rtc.group.media.reconnecting",
		"rtc.group.media.reconnected", "rtc.group.media.failed", "rtc.group.token.expiring",
	}
	for _, want := range required {
		if !seen[want] {
			t.Fatalf("EventNames missing %q", want)
		}
	}
}

func TestForwardEnvelopePayloadJsonTypesAndMetadata(t *testing.T) {
	c := NewCore()
	var mu sync.Mutex
	var got []EventEnvelope
	c.SetEventSink(func(e EventEnvelope) {
		mu.Lock()
		got = append(got, e)
		mu.Unlock()
	})
	inst := &instance{handle: "c1"}
	now := time.Now()
	c.forward(inst, event.Event{
		Category:       event.CategoryIM,
		Type:           "im.message_received",
		Key:            "k1",
		ID:             "evt-1",
		AccountID:      "u1",
		ConversationID: "si_a_b",
		ClientMsgID:    "cm1",
		ServerMsgID:    "sm1",
		CorrelationID:  "cm1",
		At:             now,
		Error:          &event.ErrorInfo{Code: 1405, Message: "not friend", Source: "event"},
		Payload:        json.RawMessage(`{"conversationID":"si_a_b","text":"中文😀"}`),
	})
	c.forward(inst, event.Event{Category: event.CategoryIM, Type: "im.message.new", At: now, Payload: json.RawMessage(`[{"clientMsgID":"c1"}]`)})
	c.forward(inst, event.Event{Category: event.CategoryIM, Type: "im.message_received", At: now, Payload: `plain 中文😀`})
	c.forward(inst, event.Event{Category: event.CategoryIM, Type: "x.nil", At: now, Payload: nil})

	mu.Lock()
	defer mu.Unlock()
	if len(got) != 4 {
		t.Fatalf("got %d envelopes", len(got))
	}
	e0 := got[0]
	if e0.EventID != "evt-1" || e0.AccountID != "u1" || e0.ConversationID != "si_a_b" ||
		e0.ClientMsgID != "cm1" || e0.ServerMsgID != "sm1" || e0.CorrelationID != "cm1" ||
		e0.Error == nil || e0.Error.Code != 1405 {
		t.Fatalf("metadata lost: %+v", e0)
	}
	// JSON 序列化后 payload 仍保持对象/数组/字符串/空值原始语义，不能被二次编码成字符串。
	raw, err := json.Marshal(e0)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(decoded["payload"]), "{") || !strings.Contains(string(decoded["payload"]), "中文😀") {
		t.Fatalf("object payload became %s", decoded["payload"])
	}
	if !strings.HasPrefix(string(got[1].Payload), "[") {
		t.Fatalf("array payload became %s", got[1].Payload)
	}
	if string(got[2].Payload) != `"plain 中文😀"` {
		t.Fatalf("string payload should be a JSON string, got %s", got[2].Payload)
	}
	if len(got[3].Payload) != 0 {
		t.Fatalf("nil payload should be empty, got %s", got[3].Payload)
	}
}
