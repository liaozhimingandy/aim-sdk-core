package client

import (
	"encoding/json"
	"testing"
	"time"

	"aim/aim-sdk-core/event"
)

type recordingFriendListener struct {
	added string
}

func (r *recordingFriendListener) OnFriendApplicationAdded(v string)   { r.added = v }
func (r *recordingFriendListener) OnFriendApplicationDeleted(string)   {}
func (r *recordingFriendListener) OnFriendApplicationAccepted(string)  {}
func (r *recordingFriendListener) OnFriendApplicationRejected(string)  {}
func (r *recordingFriendListener) OnFriendAdded(string)                {}
func (r *recordingFriendListener) OnFriendDeleted(string)              {}
func (r *recordingFriendListener) OnFriendInfoChanged(string)          {}
func (r *recordingFriendListener) OnBlackAdded(string)                 {}
func (r *recordingFriendListener) OnBlackDeleted(string)               {}

func TestFriendshipBridgeEmitsStructuredPayloadAndForwards(t *testing.T) {
	bus := event.New()
	defer bus.Close()
	got := make(chan event.Event, 1)
	bus.Subscribe("im.friend.", func(e event.Event) { got <- e })
	user := &recordingFriendListener{}
	bridge := newFriendshipBridge(bus, user)
	payload := `{"fromUserID":"u1","toUserID":"u2"}`
	bridge.OnFriendApplicationAdded(payload)
	if user.added != payload {
		t.Fatalf("user listener not forwarded: %q", user.added)
	}
	select {
	case e := <-got:
		if e.Type != "im.friend.application_added" {
			t.Fatalf("unexpected event type: %s", e.Type)
		}
		raw, ok := e.Payload.(json.RawMessage)
		if !ok {
			t.Fatalf("payload should be structured json, got %T", e.Payload)
		}
		var obj map[string]string
		if err := json.Unmarshal(raw, &obj); err != nil || obj["fromUserID"] != "u1" {
			t.Fatalf("unexpected payload: %s (%v)", string(raw), err)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for event")
	}
}

func TestGroupBridgeEmitsEvenWithoutUserListener(t *testing.T) {
	bus := event.New()
	defer bus.Close()
	got := make(chan event.Event, 1)
	bus.Subscribe("im.group.", func(e event.Event) { got <- e })
	bridge := newGroupBridge(bus, nil)
	bridge.OnGroupMemberAdded(`{"groupID":"g1","userID":"u2"}`)
	select {
	case e := <-got:
		if e.Type != "im.group.member_added" {
			t.Fatalf("unexpected type %s", e.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for group event")
	}
}

func TestSendProgressSinkReceivesProgress(t *testing.T) {
	r := &legacyIMRuntime{}
	got := make(chan string, 4)
	r.SetProgressSink(func(kind, payload string) { got <- kind + ":" + payload })
	cb := &sendResultCallback{onProgress: func(p int) { r.emitProgress("im.message.send_progress", map[string]int{"progress": p}) }}
	cb.OnProgress(42)
	select {
	case v := <-got:
		if v != `im.message.send_progress:{"progress":42}` {
			t.Fatalf("unexpected progress event: %s", v)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for progress event")
	}
}