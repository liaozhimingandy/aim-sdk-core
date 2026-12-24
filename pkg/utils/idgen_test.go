package utils

import (
	"strings"
	"testing"
)

// AIM ID Standard 1.0：SDK 侧的 client_msg_id 与 Server 侧 server_msg_id 同格式（UUIDv7）。
func TestNewUUIDv7Shape(t *testing.T) {
	id := NewUUIDv7()
	if len(id) != 32 {
		t.Fatalf("uuidv7 length=%d want 32: %s", len(id), id)
	}
	for _, r := range id {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			t.Fatalf("uuidv7 has non-hex char %q: %s", r, id)
		}
	}
	if id[12] != '7' {
		t.Fatalf("version nibble=%c want 7: %s", id[12], id)
	}
	switch id[16] {
	case '8', '9', 'a', 'b':
	default:
		t.Fatalf("variant nibble=%c want 8..b: %s", id[16], id)
	}
}

func TestNewUUIDv7MonotonicUnique(t *testing.T) {
	const n = 3000
	ids := make([]string, n)
	for i := range ids {
		ids[i] = NewUUIDv7()
	}
	for i := 1; i < n; i++ {
		if ids[i] <= ids[i-1] {
			t.Fatalf("not increasing at %d: %s <= %s", i, ids[i], ids[i-1])
		}
	}
}

func TestGetMsgIDUsesUUIDv7(t *testing.T) {
	id := GetMsgID("u_test")
	if len(id) != 32 || !strings.Contains("0123456789abcdef", string(id[0])) {
		t.Fatalf("GetMsgID=%q, want 32 hex chars", id)
	}
	if id[12] != '7' {
		t.Fatalf("GetMsgID=%q is not UUIDv7", id)
	}
}

func TestNewLocalPendingMsgID(t *testing.T) {
	id := NewLocalPendingMsgID()
	if !strings.HasPrefix(id, "local_") || len(id) != len("local_")+32 {
		t.Fatalf("local pending id=%q", id)
	}
}
