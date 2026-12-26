package api

import (
	"encoding/json"
	"testing"
)

// 这些断言是 SDK 与服务端之间的契约护栏：服务端改了字段名/路径，这里必须先红。
func TestEphemeralApiPaths(t *testing.T) {
	cases := []struct {
		name string
		got  string
		want string
	}{
		{"get_policy", GetEphemeralPolicy.api, "/msg/ephemeral/get_policy"},
		{"set_policy", SetEphemeralPolicy.api, "/msg/ephemeral/set_policy"},
		{"read", ReadEphemeralMessages.api, "/msg/ephemeral/read"},
		{"get_status", GetEphemeralStatus.api, "/msg/ephemeral/get_status"},
		{"open_view_once", OpenEphemeralViewOnce.api, "/msg/ephemeral/open_view_once"},
		{"view_once_status", EphemeralViewOnceStat.api, "/msg/ephemeral/view_once_status"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Fatalf("%s path = %q, want %q", c.name, c.got, c.want)
		}
		// 项目 REST 风格：不带尾斜杠（gin RedirectTrailingSlash 会 301，浏览器会永久缓存）
		if len(c.got) > 0 && c.got[len(c.got)-1] == '/' {
			t.Fatalf("%s path must not end with '/'", c.name)
		}
	}
}

func TestEphemeralPolicyReqJSON(t *testing.T) {
	b, err := json.Marshal(EphemeralPolicyReq{ConversationID: "si_a_b", Mode: "after_read", DurationSeconds: 30})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"conversation_id":"si_a_b","mode":"after_read","duration_seconds":30}`
	if string(b) != want {
		t.Fatalf("got %s, want %s", b, want)
	}

	// get_policy 只需要 conversation_id，其余字段必须被 omitempty 掉
	b, _ = json.Marshal(EphemeralPolicyReq{ConversationID: "si_a_b"})
	if string(b) != `{"conversation_id":"si_a_b"}` {
		t.Fatalf("get_policy body = %s", b)
	}
}

func TestEphemeralMessagesReqJSON(t *testing.T) {
	b, err := json.Marshal(EphemeralMessagesReq{ConversationID: "si_a_b", MessageIDs: []string{"m1", "m2"}})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"conversation_id":"si_a_b","message_ids":["m1","m2"]}`
	if string(b) != want {
		t.Fatalf("got %s, want %s", b, want)
	}
}

func TestEphemeralLifecyclesRespDecode(t *testing.T) {
	raw := `{
		"lifecycles":{
			"m1":{"mode":"after_read","duration_seconds":30,"policy_version":2,"view_once":false,
			      "status":"active","expire_at":"2026-12-26T12:00:30.123456789Z","read_at":"2026-12-26T12:00:00Z"},
			"m2":{"mode":"after_send","duration_seconds":86400,"status":"active","expire_at":null}
		},
		"server_time":1766740800000}`
	var resp EphemeralLifecyclesResp
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.ServerTime != 1766740800000 {
		t.Fatalf("server_time = %d", resp.ServerTime)
	}
	if len(resp.Lifecycles) != 2 {
		t.Fatalf("lifecycles = %d", len(resp.Lifecycles))
	}
	m1 := resp.Lifecycles["m1"]
	if m1["mode"] != "after_read" || m1["status"] != "active" {
		t.Fatalf("m1 = %+v", m1)
	}
	if _, ok := m1["expire_at"]; !ok {
		t.Fatal("expire_at dropped")
	}
	// expire_at 为 null 必须能解出来（未开始计时的 after_send/after_read）
	m2 := resp.Lifecycles["m2"]
	if v, ok := m2["expire_at"]; !ok || v != nil {
		t.Fatalf("m2 expire_at = %#v, ok=%v", m2["expire_at"], ok)
	}
	// 未知字段（服务端后续新增）不能导致解码失败
	raw2 := `{"lifecycles":{"m3":{"mode":"after_read","future_field":123}},"server_time":1}`
	var resp2 EphemeralLifecyclesResp
	if err := json.Unmarshal([]byte(raw2), &resp2); err != nil {
		t.Fatalf("unknown field must be tolerated: %v", err)
	}
	if resp2.Lifecycles["m3"]["future_field"].(float64) != 123 {
		t.Fatal("unknown field lost")
	}
}

func TestRawJSONKeepsContentVerbatim(t *testing.T) {
	// 服务端 content 可能是对象，也可能是被二次转义的字符串 —— 两种都不能弄丢
	for _, body := range []string{
		`{"content":{"sourcePicture":{"url":"https://f/x.jpg"}},"opened_at":1,"expires_at":2,"sender_view":false,"server_time":3}`,
		`{"content":"{\"sourcePicture\":{\"url\":\"https://f/x.jpg\"}}","opened_at":1,"expires_at":2,"sender_view":true,"server_time":3}`,
	} {
		var resp EphemeralViewOnceResp
		if err := json.Unmarshal([]byte(body), &resp); err != nil {
			t.Fatalf("decode %s: %v", body, err)
		}
		if len(resp.Content) == 0 || string(resp.Content) == "null" {
			t.Fatalf("content lost: %s", resp.Content)
		}
		if !json.Valid(resp.Content) {
			t.Fatalf("content is not valid json: %s", resp.Content)
		}
	}

	var empty EphemeralViewOnceResp
	if err := json.Unmarshal([]byte(`{"content":null}`), &empty); err != nil {
		t.Fatal(err)
	}
	if len(empty.Content) != 0 && string(empty.Content) != "null" {
		t.Fatalf("null content handling = %s", empty.Content)
	}
}

func TestEphemeralViewOnceStatusDecode(t *testing.T) {
	raw := `{"views":[
		{"message_id":"m1","conversation_id":"si_a_b","user_id":"u1","opened_at":"2026-12-26T12:00:00Z",
		 "expires_at":"2026-12-26T12:01:00Z","access_status":"opened"},
		{"message_id":"m1","conversation_id":"si_a_b","user_id":"u2","access_status":"revoked","revoked_at":"2026-12-26T12:02:00Z"}
	],"server_time":1766740800000}`
	var resp EphemeralViewOnceStatusResp
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Views) != 2 {
		t.Fatalf("views = %d", len(resp.Views))
	}
	if resp.Views[0].AccessStatus != "opened" || resp.Views[1].AccessStatus != "revoked" {
		t.Fatalf("views = %+v", resp.Views)
	}
	if resp.Views[1].RevokedAt == "" {
		t.Fatal("revoked_at lost")
	}
}

func TestEphemeralPolicyRespDecode(t *testing.T) {
	raw := `{"policy":{"conversation_id":"sg_1","mode":"after_send",
		"duration_seconds":604800,"policy_version":3,"updated_by":"u9","updated_at":"2026-12-26T12:00:00Z"},
		"server_time":1766740800000}`
	var resp EphemeralPolicyResp
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Policy == nil || resp.Policy.Mode != "after_send" || resp.Policy.DurationSeconds != 604800 {
		t.Fatalf("policy = %+v", resp.Policy)
	}
}
