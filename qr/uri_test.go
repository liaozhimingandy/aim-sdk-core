package qr

import (
	"strings"
	"testing"
)

const testToken = "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789_-AbCdx" // 43 chars

func TestParseInviteTokenValid(t *testing.T) {
	cases := []string{
		testToken,
		"/invite/" + testToken,
		"/invite/" + testToken + "/",
		"https://www.alsoapp.com/invite/" + testToken,
		"https://www.alsoapp.com/invite/" + testToken + "/",
		"https://www.alsoapp.com/invite/" + testToken + "?from=qr",
		"https://www.alsoapp.com/invite/" + testToken + "#scan",
		"https://aim.alsoapp.com/invite/" + testToken,
		"https://aim.alsoapp.com/invite/" + testToken + "/",
		"https://im.alsoapp.com/invite/" + testToken,
		"https://alsoapp.com/invite/" + testToken,
		"HTTPS://WWW.ALSOAPP.COM/invite/" + testToken,
	}
	for _, input := range cases {
		got, err := ParseInviteToken(input)
		if err != nil {
			t.Fatalf("ParseInviteToken(%q) error: %v", input, err)
		}
		if got != testToken {
			t.Fatalf("ParseInviteToken(%q) = %q, want %q", input, got, testToken)
		}
	}
}

func TestParseInviteTokenInvalid(t *testing.T) {
	cases := []struct {
		name  string
		input string
	}{
		{"empty", ""},
		{"spaces", "   "},
		{"legacy scheme", "aim-qr://v1/user?token=" + testToken},
		{"http scheme", "http://www.alsoapp.com/invite/" + testToken},
		{"untrusted host", "https://evil.example.com/invite/" + testToken},
		{"subdomain spoof", "https://alsoapp.com.evil.com/invite/" + testToken},
		{"port", "https://www.alsoapp.com:8443/invite/" + testToken},
		{"userinfo", "https://user@www.alsoapp.com/invite/" + testToken},
		{"missing path", "https://www.alsoapp.com/qr/" + testToken},
		{"extra segment", "https://www.alsoapp.com/invite/" + testToken + "/extra"},
		{"double slash", "https://www.alsoapp.com/invite//" + testToken},
		{"directory traversal", "https://www.alsoapp.com/invite/../" + testToken},
		{"relative extra segment", "/invite/" + testToken + "/extra"},
		{"relative missing", "/other/" + testToken},
		{"short token", "short"},
		{"long token", testToken + "x"},
		{"bad chars", strings.Repeat("!", 43)},
		{"query on bare token", testToken + "?x=1"},
		{"protocol relative", "//www.alsoapp.com/invite/" + testToken},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseInviteToken(tc.input); err == nil {
				t.Fatalf("ParseInviteToken(%q) expected error", tc.input)
			}
		})
	}
}

func TestInviteErrorKind(t *testing.T) {
	if got := InviteErrorKind(CodeInviteExpired); got != "invite_expired" {
		t.Fatalf("InviteErrorKind(1902) = %q", got)
	}
	if got := InviteErrorKind(1234); got != "server" {
		t.Fatalf("InviteErrorKind(1234) = %q", got)
	}
	if InviteStatusName(InviteStatusActive) != "active" || InviteTypeName(InviteTypeGroup) != "group" {
		t.Fatal("unexpected status/type name")
	}
}
