package sdk_struct

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateMentionsUTF16(t *testing.T) {
	// "你好 @张三 😀 @所有人" -> 你好=2, " @张三"=4, " "=1, 😀=2, " "=1, "@所有人"=4
	text := "你好 @张三 😀 @所有人"
	idx := MentionUTF16Length("你好 @张三 😀 ")
	allIdx := MentionUTF16Length("你好 @张三 😀 @所有人") - 4
	mentions := []*MentionElem{
		{Type: MentionTypeUser, UserID: "u1", DisplayName: "张三", Start: 3, Length: 3, Order: 0},
		{Type: MentionTypeAll, Start: int32(allIdx), Length: 4, Order: 1},
	}
	if err := ValidateMentions(text, mentions); err != nil {
		t.Fatalf("valid mentions rejected: %v", err)
	}
	if mentions[1].DisplayName != MentionAllName {
		t.Fatalf("expected all displayName default, got %q", mentions[1].DisplayName)
	}
	if idx != allIdx {
		t.Fatalf("unexpected offsets idx=%d allIdx=%d", idx, allIdx)
	}
	atUser, infos := BuildAtFields(mentions)
	if len(atUser) != 2 || atUser[0] != "u1" || atUser[1] != "AtAllTag" {
		t.Fatalf("unexpected atUserList: %#v", atUser)
	}
	if len(infos) != 2 || infos[0].GroupNickname != "张三" || infos[1].AtUserID != "AtAllTag" {
		t.Fatalf("unexpected atUsersInfo: %#v", infos)
	}
	b, _ := json.Marshal(mentions)
	if !strings.Contains(string(b), `"displayName":"所有人"`) || !strings.Contains(string(b), `"start":`) {
		t.Fatalf("unexpected json: %s", b)
	}
}

func TestValidateMentionsRejectsInvalid(t *testing.T) {
	text := "hi @Bob @Bob2 @所有人"
	cases := map[string][]*MentionElem{
		"empty":      nil,
		"too many":   make([]*MentionElem, 11),
		"wrong text": {{Type: MentionTypeUser, UserID: "u1", DisplayName: "Bob", Start: 0, Length: 3, Order: 0}},
		"order":      {{Type: MentionTypeUser, UserID: "u1", DisplayName: "Bob", Start: 3, Length: 4, Order: 1}},
		"overlap":    {{Type: MentionTypeUser, UserID: "u1", DisplayName: "Bob", Start: 3, Length: 4, Order: 0}, {Type: MentionTypeUser, UserID: "u2", DisplayName: "Bob2", Start: 7, Length: 5, Order: 1}},
		"duplicate":  {{Type: MentionTypeUser, UserID: "u1", DisplayName: "Bob", Start: 3, Length: 4, Order: 0}, {Type: MentionTypeUser, UserID: "u1", DisplayName: "Bob2", Start: 8, Length: 5, Order: 1}},
		"dup all":    {{Type: MentionTypeAll, DisplayName: MentionAllName, Start: 8, Length: 4, Order: 0}, {Type: MentionTypeAll, DisplayName: MentionAllName, Start: 14, Length: 4, Order: 1}},
		"bad type":   {{Type: "role", UserID: "u1", DisplayName: "Bob", Start: 3, Length: 4, Order: 0}},
		"empty name": {{Type: MentionTypeUser, UserID: "u1", Start: 3, Length: 4, Order: 0}},
	}
	for name, ms := range cases {
		if err := ValidateMentions(text, ms); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	// Emoji surrogate midpoint must fail.
	emojiText := "@😀 hello"
	if err := ValidateMentions(emojiText, []*MentionElem{{Type: MentionTypeUser, UserID: "u", DisplayName: "😀", Start: 1, Length: 1, Order: 0}}); err == nil {
		t.Error("expected split surrogate to fail")
	}
	// Valid emoji mention.
	if err := ValidateMentions(emojiText, []*MentionElem{{Type: MentionTypeUser, UserID: "u", DisplayName: "😀", Start: 0, Length: 3, Order: 0}}); err != nil {
		t.Errorf("valid emoji mention rejected: %v", err)
	}
}
