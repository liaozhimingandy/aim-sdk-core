package unified

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"aim/aim-sdk-core/event"
	"aim/aim-sdk-core/rtc"
)

// TestMethodNamesStable 锁定协议方法名清单：跨平台门禁按同一清单核对。
func TestMethodNamesStable(t *testing.T) {
	names := MethodNames()
	if len(names) < 40 {
		t.Fatalf("method registry too small: %d", len(names))
	}
	seen := map[string]bool{}
	for _, n := range names {
		if n == "" {
			t.Fatal("empty method name")
		}
		if seen[n] {
			t.Fatalf("duplicate method: %s", n)
		}
		seen[n] = true
	}
	required := []string{
		"client.status", "client.setBackgroundStatus", "auth.login", "auth.logout", "client.close",
		"user.getUsersInfo", "user.updateSelfInfo",
		"user.getUserName", "user.setUserName", "user.checkUserName", "user.searchByUserName",
		"im.sendText", "im.history", "im.conversations", "im.friends", "im.groups",
		"im.friendApplications", "im.addFriend", "im.updateFriend", "im.blacklist",
		"im.groupsInfo", "im.groupMembers", "im.createGroup", "im.updateGroup",
		"im.markConversationRead", "im.setConversation", "im.setConversationDraft", "im.clearConversation",
		"im.revokeMessage", "im.uploadFile",
		"im.createFriendInvite", "im.refreshFriendInvite", "im.createGroupInvite",
		"im.resolveInvite", "im.acceptFriendInvite", "im.acceptGroupInvite",
		"im.revokeInvite", "im.getInviteList",
		"rtc.startCall", "rtc.acceptCall", "rtc.endCall", "rtc.media.microphone",
		"rtc.group.start", "rtc.group.join", "rtc.group.accept", "rtc.group.end",
		"rtc.group.participants", "rtc.group.mediaState",
	}
	for _, n := range required {
		if !seen[n] {
			t.Fatalf("required method missing: %s", n)
		}
	}
}

// TestUnknownMethodRejected 保证未知方法不会被静默成功。
func TestUnknownMethodRejected(t *testing.T) {
	core := NewCore(WithEngine(nil))
	handle, err := core.Open(`{"apiUrl":"http://127.0.0.1:1","wsUrl":"ws://127.0.0.1:1","engine":"none","systemType":"test","platformID":1}`)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer core.Close(handle)

	_, err = core.Call(context.Background(), handle, "rtc.group.definitelyMissing", "{}")
	var ue *Error
	if !errors.As(err, &ue) || ue.Code != CodeUnknownMethod {
		t.Fatalf("want CodeUnknownMethod, got %v", err)
	}
}

// TestOpenValidatesConfig 覆盖参数错误码，避免平台层收到 nil/空配置还继续跑。
func TestOpenValidatesConfig(t *testing.T) {
	core := NewCore()
	if _, err := core.Open(`not-json`); err == nil {
		t.Fatal("expected invalid_argument")
	} else if !errors.As(err, new(*Error)) {
		t.Fatalf("want *Error, got %T", err)
	}
	if _, err := core.Open(`{"apiUrl":"","wsUrl":""}`); err == nil {
		t.Fatal("expected apiUrl/wsUrl requirement")
	}
}

// TestMultiClientIsolation 锁定多 Client 并行：关闭一个句柄不影响另一个。
func TestMultiClientIsolation(t *testing.T) {
	core := NewCore()
	cfg := `{"apiUrl":"http://127.0.0.1:1","wsUrl":"ws://127.0.0.1:1","engine":"none","systemType":"test","platformID":1,"deviceID":"p7e-iso"}`
	h1, err := core.Open(cfg)
	if err != nil {
		t.Fatalf("open h1: %v", err)
	}
	h2, err := core.Open(cfg)
	if err != nil {
		t.Fatalf("open h2: %v", err)
	}
	if h1 == h2 {
		t.Fatal("handles must be distinct")
	}
	if err := core.Close(h1); err != nil {
		t.Fatalf("close h1: %v", err)
	}
	if _, err := core.Call(context.Background(), h2, "client.status", "{}"); err != nil {
		t.Fatalf("h2 broken after closing h1: %v", err)
	}
	if _, err := core.Call(context.Background(), h1, "client.status", "{}"); err == nil {
		t.Fatal("closed h1 must reject calls")
	}
	if err := core.Close(h2); err != nil {
		t.Fatalf("close h2: %v", err)
	}
}

// TestStatusAndClose 验证句柄生命周期：打开→查询→关闭→再次关闭幂等。
func TestStatusAndClose(t *testing.T) {
	core := NewCore()
	handle, err := core.Open(`{"apiUrl":"http://127.0.0.1:1","wsUrl":"ws://127.0.0.1:1","engine":"none","systemType":"test","platformID":1,"deviceID":"p7d-dev"}`)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	raw, err := core.Call(context.Background(), handle, "client.status", "{}")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	var st map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		t.Fatalf("status json: %v", err)
	}
	if st["protocol"] != ProtocolVersion {
		t.Fatalf("protocol mismatch: %v", st["protocol"])
	}
	if st["handle"] != handle {
		t.Fatalf("handle mismatch: %v", st["handle"])
	}
	if st["deviceID"] != "p7d-dev" {
		t.Fatalf("device id mismatch: %v", st["deviceID"])
	}
	if err := core.Close(handle); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := core.Close(handle); err == nil {
		t.Fatal("second close should report invalid handle")
	}
	if _, err := core.Call(context.Background(), handle, "client.status", "{}"); err == nil {
		t.Fatal("call on closed handle must fail")
	}
}

// TestErrorMappingStable 锁定错误码映射，跨平台错误语义依赖它。
func TestErrorMappingStable(t *testing.T) {
	cases := []struct {
		err  error
		code int
	}{
		{rtc.ErrGroupCallFull, CodeGroupCallFull},
		{rtc.ErrGroupCallActive, CodeGroupCallActive},
		{rtc.ErrDeviceUnauthorized, CodeDeviceUnauthorized},
		{rtc.ErrCallBusy, CodeCallBusy},
		{rtc.ErrCallTerminated, CodeCallTerminated},
		{rtc.ErrEngineNotReady, CodeEngineNotReady},
		{rtc.ErrNotConnected, CodeMediaNotConnected},
	}
	for _, tc := range cases {
		if got := asError(tc.err); got.Code != tc.code {
			t.Fatalf("%v: want %d, got %d (%s)", tc.err, tc.code, got.Code, got.Message)
		}
	}
	if got := asError(errors.New("plain")); got.Code != CodeInternal {
		t.Fatalf("plain error should be internal, got %d", got.Code)
	}
	if got := asError(nil); got != nil {
		t.Fatal("nil error must map to nil")
	}
}

// TestEngineEventForwarding 验证平台媒体事件能经协议层回灌到 Core。
func TestEngineEventForwarding(t *testing.T) {
	bridge := &recordingBridge{}
	core := NewCore(WithEngine(bridge))
	handle, err := core.Open(`{"apiUrl":"http://127.0.0.1:1","wsUrl":"ws://127.0.0.1:1","systemType":"test","platformID":1,"deviceID":"p7d-eng"}`)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer core.Close(handle)

	if err := core.HandleEngineEvent(handle, `{"kind":"connected"}`); err != nil {
		t.Fatalf("engine event: %v", err)
	}
	if err := core.HandleEngineEvent(handle, `{bad json`); err == nil {
		t.Fatal("bad engine event should fail")
	} else if !strings.Contains(err.Error(), "invalid_argument") {
		t.Fatalf("want invalid_argument, got %v", err)
	}
}

// TestEventEnvelopeShape 验证事件信封字段稳定（平台按此解析）。
func TestEventEnvelopeShape(t *testing.T) {
	core := NewCore()
	var got EventEnvelope
	// 按类型筛选：总线里还有 sdk.initialized 等其它事件，Seq 号不保证从 1 开始。
	core.SetEventSink(func(e EventEnvelope) {
		if e.Type == "call.started" {
			got = e
		}
	})
	handle, err := core.Open(`{"apiUrl":"http://127.0.0.1:1","wsUrl":"ws://127.0.0.1:1","engine":"none","systemType":"test","platformID":1}`)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer core.Close(handle)

	// 直接走内部转发，避免依赖真实网络事件。
	raw := map[string]interface{}{"a": 1}
	b, _ := json.Marshal(raw)
	core.forward(&instance{handle: handle}, event.Event{
		Category: event.Category("rtc"),
		Type:     "call.started",
		Key:      "call-1",
		Payload:  b,
		At:       time.Now(),
	})
	if got.Protocol != ProtocolVersion || got.Handle != handle || got.Type != "call.started" || got.Key != "call-1" {
		t.Fatalf("unexpected envelope: %+v", got)
	}
	if got.Seq == 0 || got.At == 0 {
		t.Fatalf("envelope missing seq/at: %+v", got)
	}
}

type recordingBridge struct{}

func (b *recordingBridge) Send(context.Context, string, map[string]interface{}) (map[string]interface{}, error) {
	return map[string]interface{}{}, nil
}
