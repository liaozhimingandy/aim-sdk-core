package module

import (
	"strings"
	"testing"
)

func TestRedactJSON(t *testing.T) {
	in := []byte(`{"secret":"openIM123","userID":"imAdmin","data":{"token":"jwt-token"}}`)
	got := redactJSON(in)
	for _, leak := range []string{"openIM123", "jwt-token"} {
		if strings.Contains(got, leak) {
			t.Fatalf("redacted body still contains %q: %s", leak, got)
		}
	}
	if !strings.Contains(got, "imAdmin") {
		t.Fatalf("non-sensitive field should be preserved: %s", got)
	}
	if got := redactJSON([]byte("not-json")); got != "<redacted>" {
		t.Fatalf("invalid json should be fully redacted, got %q", got)
	}
}
