package client

import (
	"encoding/json"
	"testing"
)

func TestOutgoingAtTextDraftJSON(t *testing.T) {
	raw := `{"type":"atText","text":"hi @张三 @所有人","mentions":[{"type":"user","userID":"u1","displayName":"张三","start":3,"length":3,"order":0},{"type":"all","displayName":"所有人","start":7,"length":4,"order":1}]}`
	var draft OutgoingMessageDraft
	if err := json.Unmarshal([]byte(raw), &draft); err != nil {
		t.Fatal(err)
	}
	if draft.Type != OutgoingAtText || len(draft.Mentions) != 2 {
		t.Fatalf("unexpected draft: %#v", draft)
	}
	if draft.Mentions[0].UserID != "u1" || draft.Mentions[0].Start != 3 || draft.Mentions[0].Length != 3 {
		t.Fatalf("unexpected mention: %#v", draft.Mentions[0])
	}
	if draft.Mentions[1].Type != "all" || draft.Mentions[1].Order != 1 {
		t.Fatalf("unexpected all mention: %#v", draft.Mentions[1])
	}
}

func TestOutgoingLegacyDraftStillDecodes(t *testing.T) {
	var draft OutgoingMessageDraft
	if err := json.Unmarshal([]byte(`{"type":"text","text":"plain"}`), &draft); err != nil {
		t.Fatal(err)
	}
	if draft.Type != OutgoingText || draft.Text != "plain" || len(draft.Mentions) != 0 {
		t.Fatalf("unexpected legacy draft: %#v", draft)
	}
}
