package ephemeral

import (
	"encoding/json"
	"testing"
	"time"
)

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t.Fatalf("parse %s: %v", s, err)
	}
	return v.UTC()
}

func TestExtractLifecycleFromExNormalMessages(t *testing.T) {
	cases := map[string]string{
		"empty":            "",
		"blank":            "   ",
		"not object":       "not-json",
		"array":            `[1,2,3]`,
		"no lifecycle key": `{"other":"x"}`,
		"lifecycle null":   `{"lifecycle":null}`,
		"lifecycle empty":  `{"lifecycle":{}}`,
		"lifecycle string": `{"lifecycle":"nope"}`,
	}
	for name, ex := range cases {
		if got := ExtractLifecycleFromEx(ex); got != nil {
			t.Fatalf("%s: expected nil snapshot, got %+v", name, got)
		}
	}
}

func TestExtractLifecycleFromExSupportedShapes(t *testing.T) {
	ex := `{"keep":"v","lifecycle":{"mode":"after_send","duration_seconds":86400,` +
		`"policy_version":3,"view_once":false,"status":"active",` +
		`"expire_at":"2026-12-26T10:00:00.123456Z","read_at":null,"future_field":1}}`
	snap := ExtractLifecycleFromEx(ex)
	if snap == nil {
		t.Fatal("expected snapshot")
	}
	if snap.Mode != ModeAfterSend || snap.DurationSeconds != 86400 || snap.PolicyVersion != 3 {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if snap.Status != StatusActive {
		t.Fatalf("status = %q", snap.Status)
	}
	want := mustTime(t, "2026-12-26T10:00:00.123456Z")
	if !snap.ExpireAt.Time.Equal(want) {
		t.Fatalf("expire_at = %s, want %s", snap.ExpireAt.Time, want)
	}
	if !snap.ReadAt.IsZero() {
		t.Fatalf("read_at should be zero, got %s", snap.ReadAt.Time)
	}
	if !snap.IsEphemeral() {
		t.Fatal("after_send must be ephemeral")
	}
}

func TestExtractLifecycleMissingOptionalFields(t *testing.T) {
	snap := ExtractLifecycleFromEx(`{"lifecycle":{"mode":"after_read","duration_seconds":30}}`)
	if snap == nil {
		t.Fatal("expected snapshot")
	}
	if snap.Status != StatusActive {
		t.Fatalf("missing status should default active, got %q", snap.Status)
	}
	if !snap.ExpireAt.IsZero() {
		t.Fatal("missing expire_at should be zero (pending)")
	}
	if state := snap.State(time.Now(), false); state != StatePending {
		t.Fatalf("state = %s, want PENDING", state)
	}
}

func TestLifecycleTimeAcceptsMillisAndBadValues(t *testing.T) {
	snap := ExtractLifecycleFromEx(`{"lifecycle":{"mode":"after_send","duration_seconds":5,"expire_at":1767000000000}}`)
	if snap == nil || snap.ExpireAt.IsZero() {
		t.Fatal("numeric millis expire_at must be parsed")
	}
	if got := snap.ExpireAt.UnixMilli(); got != 1767000000000 {
		t.Fatalf("expire_at ms = %d", got)
	}

	bad := ExtractLifecycleFromEx(`{"lifecycle":{"mode":"after_send","duration_seconds":5,"expire_at":"not-a-time"}}`)
	if bad == nil {
		t.Fatal("bad time must not drop the snapshot")
	}
	if !bad.ExpireAt.IsZero() {
		t.Fatal("bad time should degrade to zero")
	}

	// 秒级历史数据同样兼容
	sec := ExtractLifecycleFromEx(`{"lifecycle":{"mode":"after_send","duration_seconds":5,"expire_at":1767000000}}`)
	if sec == nil || sec.ExpireAt.Unix() != 1767000000 {
		t.Fatalf("second-precision value not parsed: %+v", sec)
	}
}

func TestUnknownModeIsTreatedAsNormalMessage(t *testing.T) {
	snap := ExtractLifecycleFromEx(`{"lifecycle":{"mode":"burn_after_reading","duration_seconds":10}}`)
	if snap == nil {
		t.Fatal("snapshot should still be parsed for forward compatibility")
	}
	if snap.IsEphemeral() {
		t.Fatal("unknown mode must not be treated as ephemeral")
	}
	if state := snap.State(time.Now(), false); state != StateNormal {
		t.Fatalf("state = %s, want NORMAL", state)
	}
}

func TestStateMachineTransitions(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	future := LifecycleTime{Time: now.Add(30 * time.Second)}
	past := LifecycleTime{Time: now.Add(-time.Second)}

	cases := []struct {
		name     string
		snap     *LifecycleSnapshot
		consumed bool
		want     string
	}{
		{"nil snapshot", nil, false, StateNormal},
		{"mode none", &LifecycleSnapshot{Mode: ModeNone}, false, StateNormal},
		{"after_read pending", &LifecycleSnapshot{Mode: ModeAfterRead, Status: StatusActive}, false, StatePending},
		{"after_read active", &LifecycleSnapshot{Mode: ModeAfterRead, Status: StatusActive, ExpireAt: future}, false, StateActive},
		{"after_read time passed", &LifecycleSnapshot{Mode: ModeAfterRead, Status: StatusActive, ExpireAt: past}, false, StateExpired},
		{"server expired", &LifecycleSnapshot{Mode: ModeAfterSend, Status: StatusExpired, ExpireAt: past}, false, StateExpired},
		{"server purged", &LifecycleSnapshot{Mode: ModeAfterSend, Status: StatusPurged}, false, StateUnavailable},
		{"view once active", &LifecycleSnapshot{Mode: ModeViewOnce, ViewOnce: true, Status: StatusActive}, false, StateActive},
		{"view once consumed", &LifecycleSnapshot{Mode: ModeViewOnce, ViewOnce: true, Status: StatusActive}, true, StateConsumed},
		{"view once purged", &LifecycleSnapshot{Mode: ModeViewOnce, ViewOnce: true, Status: StatusPurged}, true, StateUnavailable},
	}
	for _, c := range cases {
		if got := c.snap.State(now, c.consumed); got != c.want {
			t.Fatalf("%s: state = %s, want %s", c.name, got, c.want)
		}
	}
}

func TestSendRequestNormalizeWhitelist(t *testing.T) {
	ok := []SendRequest{
		{Mode: "after_send", DurationSeconds: 86400},
		{Mode: "after_send", DurationSeconds: 604800},
		{Mode: "after_send", DurationSeconds: 2592000},
		{Mode: "after_read", DurationSeconds: 5},
		{Mode: "after_read", DurationSeconds: 30},
		{Mode: "after_read", DurationSeconds: 60},
		{Mode: "after_read", DurationSeconds: 300},
		{Mode: "none"},
	}
	for _, r := range ok {
		if _, err := r.Normalize(); err != nil {
			t.Fatalf("%+v should be accepted: %v", r, err)
		}
	}
	bad := []SendRequest{
		{Mode: "after_send", DurationSeconds: 60},
		{Mode: "after_read", DurationSeconds: 86400},
		{Mode: "burn"},
		{Mode: ""},
	}
	for _, r := range bad {
		if _, err := r.Normalize(); err == nil {
			t.Fatalf("%+v should be rejected", r)
		}
	}
	vo, err := SendRequest{Mode: "view_once"}.Normalize()
	if err != nil || !vo.ViewOnce || vo.Mode != ModeViewOnce {
		t.Fatalf("view_once normalize = %+v, %v", vo, err)
	}
}

func TestMergeAndStripEx(t *testing.T) {
	out, err := MergeSendRequestIntoEx(`{"other":"v"}`, SendRequest{Mode: ModeAfterRead, DurationSeconds: 30})
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(out), &obj); err != nil {
		t.Fatal(err)
	}
	if _, ok := obj[ExLifecycleRequestKey]; !ok {
		t.Fatalf("lifecycle_request missing: %s", out)
	}
	if obj["other"] != "v" {
		t.Fatalf("existing ex keys must be preserved: %s", out)
	}

	// 非法 ex 重建为对象，不丢失意图
	out2, err := MergeSendRequestIntoEx("{bad-json", SendRequest{Mode: ModeAfterSend, DurationSeconds: 86400})
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid([]byte(out2)) {
		t.Fatalf("ex should be valid json: %s", out2)
	}

	snap := &LifecycleSnapshot{Mode: ModeAfterSend, DurationSeconds: 86400, Status: StatusPurged}
	withSnap, err := AttachSnapshotToEx(out, snap)
	if err != nil {
		t.Fatal(err)
	}
	if obj := decodeExObject(withSnap); obj == nil {
		t.Fatal("attached ex invalid")
	} else if _, ok := obj[ExLifecycleRequestKey]; ok {
		t.Fatal("lifecycle_request must be dropped once the snapshot arrives")
	}

	stripped := StripExKeepLifecycle(`{"secret":"x","lifecycle":{"mode":"after_send","duration_seconds":86400}}`)
	obj = decodeExObject(stripped)
	if len(obj) != 1 {
		t.Fatalf("strip should keep only lifecycle, got %s", stripped)
	}
	if _, ok := obj[ExLifecycleKey]; !ok {
		t.Fatal("lifecycle snapshot must survive stripping")
	}
	if got := StripExKeepLifecycle(`{"secret":"x"}`); got != "" {
		t.Fatalf("no lifecycle -> empty ex, got %q", got)
	}
}
