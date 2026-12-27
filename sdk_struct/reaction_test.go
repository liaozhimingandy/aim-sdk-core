package sdk_struct

import "testing"

func TestReactionWhitelist(t *testing.T) {
	if len(AllowedReactions) != 6 {
		t.Fatalf("expect 6 allowed reactions, got %d", len(AllowedReactions))
	}
	for _, emoji := range AllowedReactions {
		if !IsAllowedReaction(emoji) {
			t.Fatalf("emoji %q should be allowed", emoji)
		}
	}
	if IsAllowedReaction("🔥") {
		t.Fatal("fire emoji is not in the product whitelist")
	}
	if IsAllowedReaction("") {
		t.Fatal("empty emoji must not be allowed")
	}
}

func TestNormalizeReactionAction(t *testing.T) {
	cases := map[string]string{
		"":        ReactionActionAdd,
		"add":     ReactionActionAdd,
		" remove": ReactionActionRemove,
		"toggle":  "toggle",
	}
	for in, want := range cases {
		if got := NormalizeReactionAction(in); got != want {
			t.Fatalf("NormalizeReactionAction(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestReactionSummaryMine(t *testing.T) {
	s := ReactionSummary{Emoji: "👍", Count: 2, UserIDs: []string{"u1", "u2"}}
	if !s.Mine("u1") {
		t.Fatal("u1 should be mine")
	}
	if s.Mine("u3") {
		t.Fatal("u3 is not in the list")
	}
	if s.Mine("") {
		t.Fatal("empty uid can never be mine")
	}
}

func TestToggleTarget(t *testing.T) {
	current := []ReactionSummary{{Emoji: "👍", Count: 1, UserIDs: []string{"me"}}}
	if got := ToggleTarget(current, "👍", "me"); got != ReactionActionRemove {
		t.Fatalf("clicking my own reaction should remove, got %q", got)
	}
	if got := ToggleTarget(current, "❤️", "me"); got != ReactionActionAdd {
		t.Fatalf("clicking a new reaction should add, got %q", got)
	}
	if got := ToggleTarget(current, "👍", "other"); got != ReactionActionAdd {
		t.Fatalf("other user clicking the same emoji should add, got %q", got)
	}
}

func TestReactionJSONTags(t *testing.T) {
	r := Reaction{MessageID: "srv-1", ConversationID: "si_a_b", Emoji: "👍", Action: ReactionActionAdd}
	if r.MessageID != "srv-1" || r.Emoji != "👍" || r.Action != ReactionActionAdd {
		t.Fatalf("unexpected struct: %+v", r)
	}
	if MaxReactionMessageIDLen != 128 || MaxReactionEmojiLen != 32 {
		t.Fatal("column length constants must match server im_message_reaction definition")
	}
}
