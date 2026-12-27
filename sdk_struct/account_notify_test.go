package sdk_struct

import (
	"encoding/json"
	"testing"
)

func sampleEx(t *testing.T) string {
	t.Helper()
	buf, err := json.Marshal(map[string]any{
		"notification_id":  "account.new_device_login:u_1:dev-9",
		"event_type":       NotifyEventNewDeviceLogin,
		"title":            "新设备登录",
		"body":             "你的 AIM 账号刚刚在一台新设备上登录成功。设备：Android",
		"severity":         NotifySeverityWarning,
		"action":           NotifyActionDevices,
		"metadata_version": 1,
		"occurred_at":      int64(1_800_000_000_000),
		"source":           "auth.login",
		"device":           map[string]string{"type": "android", "name": "Pixel 8"},
		"unknown_future":   "ignored",
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(buf)
}

func TestParseAccountNotification(t *testing.T) {
	n, ok := ParseAccountNotification(sampleEx(t))
	if !ok {
		t.Fatal("want parse ok")
	}
	if n.EventType != NotifyEventNewDeviceLogin || n.Severity != NotifySeverityWarning {
		t.Fatalf("unexpected: %+v", n)
	}
	if n.Device == nil || n.Device.Type != "android" || n.Device.Name != "Pixel 8" {
		t.Fatalf("device = %+v", n.Device)
	}
	if !n.IsHighRisk() || n.IsCritical() {
		t.Fatalf("risk classification wrong: %+v", n)
	}
	if !n.KnownAction() {
		t.Fatal("action should be known")
	}
}

func TestParseAccountNotificationRejects(t *testing.T) {
	cases := []string{
		"", "null", "[]", "not json",
		`{"event_type":"account.first_login"}`,                 // 缺 notification_id / title
		`{"notification_id":"x"}`,                              // 缺 title
		`{"notification_id":"x","title":"t","device":{"type":`, // 截断
	}
	for _, ex := range cases {
		if _, ok := ParseAccountNotification(ex); ok {
			t.Fatalf("want reject: %q", ex)
		}
	}
}

func TestMsgStructIsAimTeam(t *testing.T) {
	m := &MsgStruct{SendID: AimTeamUserID, Ex: sampleEx(t)}
	if !m.IsAimTeam() {
		t.Fatal("want aim team")
	}
	if n, ok := m.AccountNotification(); !ok || n.Title == "" {
		t.Fatal("want notification")
	}
	// 普通用户发来的同构 Ex 不能被当成官方通知：身份只看 SendID。
	other := &MsgStruct{SendID: "u_attacker", Ex: sampleEx(t)}
	if other.IsAimTeam() {
		t.Fatal("must not treat normal user as aim team")
	}
	if _, ok := other.AccountNotification(); ok {
		t.Fatal("normal user message must not parse as official notification")
	}
	// 官方账号的普通文本（Ex 为空）仍然可读，只是不是结构化通知。
	plain := &MsgStruct{SendID: AimTeamUserID, ContentType: 101, Content: `{"content":"hi"}`}
	if _, ok := plain.AccountNotification(); ok {
		t.Fatal("plain text should not parse as notification")
	}
}

func TestAccountNotificationDefaultSeverity(t *testing.T) {
	n, ok := ParseAccountNotification(`{"notification_id":"e1","title":"欢迎加入 AIM"}`)
	if !ok {
		t.Fatal("want ok")
	}
	if n.Severity != NotifySeverityInfo {
		t.Fatalf("severity default = %q", n.Severity)
	}
	if n.IsHighRisk() {
		t.Fatal("info must not be high risk")
	}
	// 未实现的动作不应让客户端渲染按钮
	n.Action = "account.unknown_page"
	if n.KnownAction() {
		t.Fatal("unknown action must be rejected")
	}
}
