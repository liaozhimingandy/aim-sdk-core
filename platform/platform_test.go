package platform

import (
	"context"
	"testing"

	"aim/aim-sdk-core/rtc"
)

type fakeTransport struct {
	methods []string
	params  []map[string]interface{}
}

func (f *fakeTransport) Send(_ context.Context, method string, params map[string]interface{}) (map[string]interface{}, error) {
	f.methods = append(f.methods, method)
	f.params = append(f.params, params)
	if method == "devices" {
		return map[string]interface{}{"devices": []interface{}{
			map[string]interface{}{"deviceID": "mic-1", "label": "Built-in Mic", "kind": "audioinput"},
		}}, nil
	}
	return nil, nil
}

func TestRegisterAndNewEngine(t *testing.T) {
	Unregister(Web)
	if err := Register(Web, func(cfg Config) (rtc.MediaEngine, error) {
		return NewRemoteEngine(&fakeTransport{}), nil
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	defer Unregister(Web)

	if err := Register(Web, func(Config) (rtc.MediaEngine, error) { return nil, nil }); err == nil {
		t.Fatal("duplicate register must fail")
	}
	e, err := NewEngine(Web, Config{DeviceID: "dev-1"})
	if err != nil || e == nil {
		t.Fatalf("new engine: %v", err)
	}
	if _, err := NewEngine(Android, Config{}); err == nil {
		t.Fatal("unregistered platform must fail")
	}
}

func TestRemoteEngineDelegatesJoinToken(t *testing.T) {
	ft := &fakeTransport{}
	e := NewRemoteEngine(ft)
	join := &rtc.JoinToken{
		CallID:    "call-1",
		RoomName:  "aim_room_call-1",
		Identity:  "dev-1",
		URL:       "wss://livekit.example",
		Token:     "issued-by-server",
		ExpiresAt: 1734300000,
	}
	if err := e.Connect(context.Background(), join); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if len(ft.methods) != 1 || ft.methods[0] != "connect" {
		t.Fatalf("unexpected methods: %v", ft.methods)
	}
	// 平台侧只能拿到服务端签发值，不能自行拼装。
	if ft.params[0]["token"] != "issued-by-server" || ft.params[0]["roomName"] != "aim_room_call-1" {
		t.Fatalf("join token not forwarded: %v", ft.params[0])
	}
	if e.ConnectionState() != rtc.MediaConnecting {
		t.Fatalf("state after connect: %s", e.ConnectionState())
	}

	events := make([]rtc.EngineEvent, 0, 1)
	e.SetEventHandler(func(evt rtc.EngineEvent) { events = append(events, evt) })
	e.(*remoteEngine).HandleEvent(rtc.EngineEvent{Kind: "connected"})
	if e.ConnectionState() != rtc.MediaConnected {
		t.Fatalf("state after event: %s", e.ConnectionState())
	}
	if len(events) != 1 {
		t.Fatalf("event not forwarded: %d", len(events))
	}
}

func TestRemoteEngineDevices(t *testing.T) {
	ft := &fakeTransport{}
	e := NewRemoteEngine(ft)
	list, err := e.Devices(context.Background())
	if err != nil {
		t.Fatalf("devices: %v", err)
	}
	if len(list) != 1 || list[0].DeviceID != "mic-1" || list[0].Kind != "audioinput" {
		t.Fatalf("unexpected devices: %+v", list)
	}
}
