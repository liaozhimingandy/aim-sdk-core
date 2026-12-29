package unified

import (
	"encoding/base64"
	"encoding/json"
	"testing"
)

func buildToken(payload map[string]any) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	body, _ := json.Marshal(payload)
	return header + "." + base64.RawURLEncoding.EncodeToString(body) + ".sig"
}

func TestParseTokenAimClaims(t *testing.T) {
	token := buildToken(map[string]any{
		"UserID":            "u_daoii8jmpxym",
		"PlatformID":        1,
		"exp":               int64(1_800_000_000),
		"iat":               int64(1_799_000_000),
		"expireTimeSeconds": int64(7_776_000),
	})
	claims := ParseToken("Bearer "+token, 1_799_500_000_000)
	if !claims.Valid || claims.Error != "" {
		t.Fatalf("expected valid claims, got %+v", claims)
	}
	if claims.UserID != "u_daoii8jmpxym" {
		t.Fatalf("userID = %q", claims.UserID)
	}
	if claims.PlatformID != 1 {
		t.Fatalf("platformID = %d", claims.PlatformID)
	}
	if claims.ExpiresAtMS != 1_800_000_000_000 {
		t.Fatalf("expiresAtMS = %d", claims.ExpiresAtMS)
	}
	if claims.ExpiresInSeconds != 500_000 {
		t.Fatalf("expiresInSeconds = %d", claims.ExpiresInSeconds)
	}
	if claims.IssuedAtMS != 1_799_000_000_000 {
		t.Fatalf("issuedAtMS = %d", claims.IssuedAtMS)
	}
}

func TestParseTokenLowercaseAndMillisExpiry(t *testing.T) {
	token := buildToken(map[string]any{
		"userID":     "u_lower",
		"platformID": float64(2),
		"ExpiresAt":  1_900_000_000_000, // 毫秒
	})
	claims := ParseToken(token, 1_899_999_000_000)
	if !claims.Valid || claims.UserID != "u_lower" || claims.PlatformID != 2 {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	if claims.ExpiresAtMS != 1_900_000_000_000 {
		t.Fatalf("expiresAtMS = %d", claims.ExpiresAtMS)
	}
	if claims.ExpiresInSeconds != 1000 {
		t.Fatalf("expiresInSeconds = %d", claims.ExpiresInSeconds)
	}
}

func TestParseTokenExpiredAndMalformed(t *testing.T) {
	token := buildToken(map[string]any{"userID": "u1", "exp": int64(1_700_000_000)})
	claims := ParseToken(token, 1_700_100_000_000)
	if !claims.Valid {
		t.Fatalf("token should still parse: %+v", claims)
	}
	if claims.ExpiresInSeconds != 0 {
		t.Fatalf("expired token should clamp to 0, got %d", claims.ExpiresInSeconds)
	}

	bad := ParseToken("not-a-jwt", 0)
	if bad.Valid || bad.Error == "" {
		t.Fatalf("expected invalid claims, got %+v", bad)
	}
}

func TestHealEndpointRules(t *testing.T) {
	official := "https://api.aim.alsoapp.com"
	cases := []struct {
		name string
		req  HealRequest
		want string
		url  string
	}{
		{
			name: "official host keeps",
			req:  HealRequest{Current: "https://api.aim.alsoapp.com", Official: official},
			want: "official_host",
			url:  "https://api.aim.alsoapp.com",
		},
		{
			name: "subdomain of official keeps",
			req:  HealRequest{Current: "https://file.aim.alsoapp.com", Official: official},
			want: "official_host",
			url:  "https://file.aim.alsoapp.com",
		},
		{
			name: "backend port falls back even when reachable",
			req:  HealRequest{Current: "http://192.168.1.5:10002", Official: official, CurrentReachable: true, OfficialReachable: true},
			want: "direct_backend_port",
			url:  official,
		},
		{
			name: "custom reachable keeps",
			req:  HealRequest{Current: "http://192.168.1.5:8080", Official: official, CurrentReachable: true, OfficialReachable: true},
			want: "reachable",
			url:  "http://192.168.1.5:8080",
		},
		{
			name: "custom unreachable falls back",
			req:  HealRequest{Current: "http://192.168.1.5:8080", Official: official, CurrentReachable: false, OfficialReachable: true},
			want: "custom_unreachable",
			url:  official,
		},
		{
			name: "offline keeps user value",
			req:  HealRequest{Current: "http://192.168.1.5:8080", Official: official},
			want: "offline",
			url:  "http://192.168.1.5:8080",
		},
	}
	for _, tc := range cases {
		got := HealEndpoint(tc.req)
		if got.Reason != tc.want {
			t.Fatalf("%s: reason = %q want %q", tc.name, got.Reason, tc.want)
		}
		if got.URL != tc.url {
			t.Fatalf("%s: url = %q want %q", tc.name, got.URL, tc.url)
		}
	}
}

func TestDecideNotificationRules(t *testing.T) {
	// 固定时刻：2026-12-25 10:30 UTC 附近的毫秒时间戳
	now := int64(1_797_000_000_000)
	const atMe = 1
	cases := []struct {
		name   string
		req    NotificationRequest
		notify bool
		badge  string
		reason string
	}{
		{
			name:   "default foreground app",
			req:    NotificationRequest{ConversationID: "c1", AppInForeground: true, NowMS: now},
			notify: true, badge: "number", reason: "default",
		},
		{
			name:   "same conversation suppressed",
			req:    NotificationRequest{ConversationID: "c1", ForegroundConversation: "c1", AppInForeground: true, NowMS: now},
			notify: false, badge: "number", reason: "foreground_conversation",
		},
		{
			name:   "background with stale foreground conversation still notifies",
			req:    NotificationRequest{ConversationID: "c1", ForegroundConversation: "c1", AppInForeground: false, NowMS: now},
			notify: true, badge: "number", reason: "background",
		},
		{
			name:   "muted shows dot only",
			req:    NotificationRequest{ConversationID: "c1", RecvMsgOpt: 2, AppInForeground: true, NowMS: now},
			notify: false, badge: "dot", reason: "muted",
		},
		{
			name:   "muted but mentioned still notifies",
			req:    NotificationRequest{ConversationID: "c1", RecvMsgOpt: 2, GroupAtType: atMe, AppInForeground: true, NowMS: now},
			notify: true, badge: "number", reason: "muted_but_mentioned",
		},
		{
			name:   "rejected conversation never notifies",
			req:    NotificationRequest{ConversationID: "c1", RecvMsgOpt: 1, GroupAtType: atMe, AppInForeground: true, NowMS: now},
			notify: false, badge: "none", reason: "receive_opt_rejected",
		},
		{
			name: "dnd window outside keeps default",
			req: NotificationRequest{
				ConversationID: "c1", AppInForeground: true, NowMS: now,
				DND: DNDWindow{Enabled: true, StartMinute: 22*60 + 30, EndMinute: 8 * 60},
			},
			notify: true, badge: "number", reason: "default",
		},
	}
	for _, tc := range cases {
		got := DecideNotification(tc.req)
		if got.Notify != tc.notify || got.BadgeMode != tc.badge || got.Reason != tc.reason {
			t.Fatalf("%s: got %+v want notify=%v badge=%s reason=%s", tc.name, got, tc.notify, tc.badge, tc.reason)
		}
	}
}

func TestDNDAllDayWhenStartEqualsEnd(t *testing.T) {
	w := DNDWindow{Enabled: true, StartMinute: 0, EndMinute: 0}
	for _, hm := range []int{0, 9*60 + 15, 13 * 60, 23*60 + 45} {
		if !dndActive(int64(hm)*60_000, w) {
			t.Fatalf("全天免打扰在 %02d:%02d 应生效", hm/60, hm%60)
		}
	}
	off := DNDWindow{Enabled: false, StartMinute: 0, EndMinute: 0}
	if dndActive(9*60*60_000, off) {
		t.Fatal("未开启免打扰时不应生效")
	}
}

func TestDNDActiveCrossMidnight(t *testing.T) {
	w := DNDWindow{Enabled: true, StartMinute: 23 * 60, EndMinute: 7*60 + 30}
	inWindow := func(hour, minute int) bool {
		base := int64(1_797_000_000_000)
		day := base - (base % 86_400_000)
		return dndActive(day+int64((hour*60+minute))*60_000, w)
	}
	if !inWindow(23, 30) || !inWindow(2, 0) || !inWindow(7, 29) {
		t.Fatalf("expected inside window")
	}
	if inWindow(7, 30) || inWindow(12, 0) || inWindow(22, 59) {
		t.Fatalf("expected outside window")
	}
}
