package utils

import "testing"

const (
	cidUA = "u_0192f3a4b5c607d8e9f0011223344556"
	cidUB = "u_0192f3a4b5c607d8e9f0011223344600"
)

// 固定向量：服务端 pkg/common/convid 必须产出完全相同的字符串，
// 任何一端改了分隔符或排序规则，这里会先炸。
func TestConversationIDFormat(t *testing.T) {
	if got, want := SingleConversationID(cidUB, cidUA), "si_"+cidUA+"$"+cidUB; got != want {
		t.Fatalf("single = %q, want %q", got, want)
	}
	if got, want := SingleConversationID("u_aim_team", cidUA), "si_"+cidUA+"$u_aim_team"; got != want {
		t.Fatalf("single(team) = %q, want %q", got, want)
	}
	if got, want := GroupConversationID("g_123"), "sg_g_123"; got != want {
		t.Fatalf("group = %q, want %q", got, want)
	}
	if got, want := SingleNotificationConversationID(cidUA, cidUB), "sn_"+cidUA+"$"+cidUB; got != want {
		t.Fatalf("sn = %q, want %q", got, want)
	}
	if got, want := NotificationConversationID(cidUA, cidUB), "n_"+cidUA+"$"+cidUB; got != want {
		t.Fatalf("n = %q, want %q", got, want)
	}
	if got, want := GroupIDOfConversationID("sg_g_123"), "g_123"; got != want {
		t.Fatalf("groupIDOf = %q, want %q", got, want)
	}
}

func TestSplitSingleConversationID(t *testing.T) {
	id := SingleConversationID(cidUA, cidUB)
	a, b, ok := SplitSingleConversationID(id)
	if !ok || a != cidUA || b != cidUB {
		t.Fatalf("split %q = %q,%q,%v", id, a, b, ok)
	}
	if _, _, ok := SplitSingleConversationID("si_u_a_u_b"); ok {
		t.Fatal("1.0 旧格式不应被解析")
	}
	if _, _, ok := SplitSingleConversationID("sg_g_123"); ok {
		t.Fatal("群会话不应被解析成单聊")
	}
}
