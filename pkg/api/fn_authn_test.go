package api

import "testing"

func TestEncodeQuerySkipsZeroValues(t *testing.T) {
	got := encodeQuery(&DeviceEventsReq{})
	if got != "" {
		t.Fatalf("empty req should produce no query, got %q", got)
	}
	got = encodeQuery(&DeviceEventsReq{SinceMs: 1700000000000})
	if want := "since_ms=1700000000000"; got != want {
		t.Fatalf("query = %q, want %q", got, want)
	}
}

func TestEncodeQueryHonoursJSONTag(t *testing.T) {
	type req struct {
		QRCode string `json:"qr_code,omitempty"`
		Empty  string `json:"-"`
		Flag   bool   `json:"flag"`
	}
	got := encodeQuery(&req{QRCode: "a b", Flag: true})
	if want := "qr_code=a+b&flag=true"; got != want {
		t.Fatalf("query = %q, want %q", got, want)
	}
}

func TestRevokeDevicePathFormat(t *testing.T) {
	// 路径模板只有一处占位符，避免拼错导致 404 被当成业务失败。
	if got := RevokeDevicePathFor("dev-1"); got != "/auth/devices/dev-1/revoke" {
		t.Fatalf("path = %q", got)
	}
}
