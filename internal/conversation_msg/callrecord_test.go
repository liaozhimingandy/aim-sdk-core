package conversation_msg

import (
	"testing"

	"aim/aim-sdk-core/pkg/constant"
	"aim/aim-sdk-core/sdk_struct"
)

// 实时推送与离线同步走的是本包的 msgHandleByContentType / MsgStructToLocalChatLog，
// 与 pkg/converter 是两条独立路径，必须各自覆盖通话记录类型。
func TestMsgHandleByContentTypeCallRecord(t *testing.T) {
	msg := &sdk_struct.MsgStruct{
		ContentType: constant.VoiceCall,
		Content: `{"callID":"callid01","callType":"audio","status":"completed","initiatorID":"probe_a",` +
			`"receiverID":"probe_b","duration":30,"endReason":"hangup","extraUnknown":"ignored"}`,
	}
	if err := msgHandleByContentType(msg); err != nil {
		t.Fatalf("msgHandleByContentType: %v", err)
	}
	if msg.CallRecordElem == nil {
		t.Fatal("CallRecordElem is nil")
	}
	if msg.CallRecordElem.CallID != "callid01" || msg.CallRecordElem.Status != sdk_struct.CallRecordStatusCompleted {
		t.Fatalf("unexpected elem: %+v", msg.CallRecordElem)
	}
	if msg.CallRecordElem.Duration != 30 {
		t.Fatalf("duration = %d, want 30", msg.CallRecordElem.Duration)
	}
	if msg.NotificationElem != nil {
		t.Fatal("call record must not be parsed as NotificationElem")
	}
}

func TestMsgStructToLocalChatLogCallRecord(t *testing.T) {
	msg := &sdk_struct.MsgStruct{
		ClientMsgID: "rtc_call_record_callid02",
		SendID:      "probe_a",
		RecvID:      "probe_b",
		SessionType: constant.SingleChatType,
		ContentType: constant.VideoCall,
		CallRecordElem: &sdk_struct.CallRecordElem{
			CallID: "callid02", CallType: sdk_struct.CallRecordTypeVideo,
			Status: sdk_struct.CallRecordStatusMissed, InitiatorID: "probe_a", ReceiverID: "probe_b",
		},
	}
	local := MsgStructToLocalChatLog(msg)
	if local == nil || local.Content == "" || local.Content == "null" {
		t.Fatalf("call record content not persisted: %+v", local)
	}
	// 写回本地的 content 必须能被再次解析出来（离线/历史消息可读）。
	roundTrip := &sdk_struct.MsgStruct{ContentType: constant.VideoCall, Content: local.Content}
	if err := msgHandleByContentType(roundTrip); err != nil {
		t.Fatalf("re-parse: %v", err)
	}
	if roundTrip.CallRecordElem == nil || roundTrip.CallRecordElem.CallID != "callid02" {
		t.Fatalf("round trip lost call record: %+v", roundTrip.CallRecordElem)
	}
}

// 普通文本在改造后仍走原分支。
func TestMsgHandleByContentTypeTextUnaffected(t *testing.T) {
	msg := &sdk_struct.MsgStruct{ContentType: constant.Text, Content: `{"content":"hi"}`}
	if err := msgHandleByContentType(msg); err != nil {
		t.Fatalf("msgHandleByContentType: %v", err)
	}
	if msg.TextElem == nil || msg.TextElem.Content != "hi" {
		t.Fatalf("text parse broken: %+v", msg.TextElem)
	}
	if msg.CallRecordElem != nil {
		t.Fatal("text must not populate CallRecordElem")
	}
}
