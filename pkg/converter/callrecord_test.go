package converter

import (
	"encoding/json"
	"testing"

	"aim/aim-sdk-core/pkg/constant"
	"aim/aim-sdk-core/sdk_struct"
	"github.com/aim-im/aim-protocol/sdkws"
)

// callRecordJSON 模拟服务端写入的 content（JSON 对象，字段与落库一致）。
func callRecordJSON(t *testing.T, fields map[string]any) string {
	t.Helper()
	b, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal content: %v", err)
	}
	return string(b)
}

func msgDataWithCallRecord(contentType int32, content string, seq int64) *sdkws.MsgData {
	return &sdkws.MsgData{
		ClientMsgID: "rtc_call_record_callid01",
		ServerMsgID: "servermsgid01",
		SendID:      "probe_a",
		RecvID:      "probe_b",
		SessionType: constant.SingleChatType,
		MsgFrom:     constant.SysMsgType,
		ContentType: contentType,
		Content:     []byte(content),
		Seq:         seq,
		SendTime:    1797300000000,
		CreateTime:  1797300000000,
		Status:      constant.MsgStatusSendSuccess,
	}
}

func parseServerMsg(t *testing.T, data *sdkws.MsgData) *sdk_struct.MsgStruct {
	t.Helper()
	msg := MsgDataToMsgStruct(data)
	if msg == nil {
		t.Fatal("MsgDataToMsgStruct returned nil")
	}
	if err := PopulateMsgStructByContentType(msg); err != nil {
		t.Fatalf("PopulateMsgStructByContentType: %v", err)
	}
	return msg
}

func TestParseVoiceCallRecordCompleted(t *testing.T) {
	content := callRecordJSON(t, map[string]any{
		"callID": "callid01", "callType": sdk_struct.CallRecordTypeAudio, "status": sdk_struct.CallRecordStatusCompleted,
		"initiatorID": "probe_a", "callerDeviceID": "devA1", "receiverID": "probe_b", "receiverDeviceID": "devB1",
		"startedAt": int64(1797300000000), "endedAt": int64(1797300060000), "duration": int64(60), "endReason": "hangup",
	})
	msg := parseServerMsg(t, msgDataWithCallRecord(constant.VoiceCall, content, 42))
	if msg.ContentType != constant.VoiceCall {
		t.Fatalf("contentType = %d, want %d", msg.ContentType, constant.VoiceCall)
	}
	elem := msg.CallRecordElem
	if elem == nil {
		t.Fatal("CallRecordElem is nil")
	}
	if elem.CallID != "callid01" || elem.CallType != sdk_struct.CallRecordTypeAudio {
		t.Fatalf("unexpected elem: %+v", elem)
	}
	if elem.Status != sdk_struct.CallRecordStatusCompleted || elem.Duration != 60 {
		t.Fatalf("unexpected status/duration: %+v", elem)
	}
	if elem.ReceiverDeviceID != "devB1" || elem.StartedAt == 0 || elem.EndedAt == 0 {
		t.Fatalf("unexpected device/time fields: %+v", elem)
	}
}

func TestParseVideoCallRecordCompleted(t *testing.T) {
	content := callRecordJSON(t, map[string]any{
		"callID": "callid02", "callType": sdk_struct.CallRecordTypeVideo, "status": sdk_struct.CallRecordStatusCompleted,
		"initiatorID": "probe_a", "receiverID": "probe_b", "duration": int64(12),
	})
	msg := parseServerMsg(t, msgDataWithCallRecord(constant.VideoCall, content, 43))
	if msg.ContentType != constant.VideoCall || msg.CallRecordElem == nil {
		t.Fatalf("video call record not parsed: %+v", msg)
	}
	if msg.CallRecordElem.CallType != sdk_struct.CallRecordTypeVideo || msg.CallRecordElem.Duration != 12 {
		t.Fatalf("unexpected elem: %+v", msg.CallRecordElem)
	}
}

// 五种终态都必须能被解析，且 status 原样透出（SDK 不做状态重映射）。
func TestParseCallRecordAllStatus(t *testing.T) {
	for _, status := range []string{
		sdk_struct.CallRecordStatusCompleted,
		sdk_struct.CallRecordStatusCancelled,
		sdk_struct.CallRecordStatusRejected,
		sdk_struct.CallRecordStatusMissed,
		sdk_struct.CallRecordStatusFailed,
	} {
		content := callRecordJSON(t, map[string]any{
			"callID": "callid_" + status, "callType": sdk_struct.CallRecordTypeAudio, "status": status,
			"initiatorID": "probe_a", "receiverID": "probe_b", "duration": int64(0),
		})
		msg := parseServerMsg(t, msgDataWithCallRecord(constant.VoiceCall, content, 44))
		if msg.CallRecordElem == nil {
			t.Fatalf("status %s: elem is nil", status)
		}
		if msg.CallRecordElem.Status != status {
			t.Fatalf("status = %q, want %q", msg.CallRecordElem.Status, status)
		}
		if msg.CallRecordElem.Duration != 0 {
			t.Fatalf("status %s: duration should be 0, got %d", status, msg.CallRecordElem.Duration)
		}
	}
}

// 未知字段必须被忽略而不是报错：后续服务端加字段不能把老客户端打挂。
func TestParseCallRecordUnknownFieldCompatible(t *testing.T) {
	content := `{"callID":"callid03","callType":"audio","status":"completed","initiatorID":"probe_a",` +
		`"receiverID":"probe_b","duration":5,"futureField":{"nested":true},"extraList":[1,2,3]}`
	msg := parseServerMsg(t, msgDataWithCallRecord(constant.VoiceCall, content, 45))
	if msg.CallRecordElem == nil || msg.CallRecordElem.CallID != "callid03" {
		t.Fatalf("unknown fields broke parsing: %+v", msg.CallRecordElem)
	}
}

// 未知消息类型仍然走 NotificationElem 兜底，不能被通话记录改造影响。
func TestParseUnknownContentTypeStillFallback(t *testing.T) {
	data := msgDataWithCallRecord(199, `{"detail":"whatever"}`, 46)
	msg := parseServerMsg(t, data)
	if msg.NotificationElem == nil {
		t.Fatal("unknown content type should fall back to NotificationElem")
	}
	if msg.CallRecordElem != nil {
		t.Fatal("unknown content type must not populate CallRecordElem")
	}
}

// 普通文本消息解析不受影响。
func TestParseTextStillWorks(t *testing.T) {
	data := msgDataWithCallRecord(constant.Text, `{"content":"hello"}`, 47)
	msg := parseServerMsg(t, data)
	if msg.TextElem == nil || msg.TextElem.Content != "hello" {
		t.Fatalf("text parse broken: %+v", msg.TextElem)
	}
	if msg.CallRecordElem != nil {
		t.Fatal("text message must not populate CallRecordElem")
	}
}

// 离线/历史消息都经过 LocalChatLog → MsgStruct，必须也能还原通话记录。
func TestLocalChatLogRoundTripKeepsCallRecord(t *testing.T) {
	content := callRecordJSON(t, map[string]any{
		"callID": "callid04", "callType": sdk_struct.CallRecordTypeVideo, "status": sdk_struct.CallRecordStatusMissed,
		"initiatorID": "probe_a", "receiverID": "probe_b", "duration": int64(0),
	})
	local := MsgDataToLocalChatLog(msgDataWithCallRecord(constant.VideoCall, content, 48))
	if local == nil {
		t.Fatal("MsgDataToLocalChatLog returned nil")
	}
	msg := LocalChatLogToMsgStruct(local)
	if msg.CallRecordElem == nil {
		t.Fatalf("call record lost after local round trip, content=%q", local.Content)
	}
	if msg.CallRecordElem.CallID != "callid04" || msg.CallRecordElem.Status != sdk_struct.CallRecordStatusMissed {
		t.Fatalf("unexpected elem after round trip: %+v", msg.CallRecordElem)
	}

	// MsgStruct → LocalChatLog 必须回写成通话记录 JSON，而不是 NotificationElem。
	back := MsgStructToLocalChatLog(msg)
	if back.Content == "" || back.Content == "null" {
		t.Fatalf("content lost on write back: %q", back.Content)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(back.Content), &decoded); err != nil {
		t.Fatalf("write back content is not JSON: %v content=%q", err, back.Content)
	}
	if decoded["callID"] != "callid04" {
		t.Fatalf("write back content lost callID: %s", back.Content)
	}
}
