package rtc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

// ---- 测试替身 ----

type groupFakeEngine struct {
	mu         sync.Mutex
	state      MediaConnectionState
	handler    func(EngineEvent)
	connects   int
	connects2  int
	disc       int
	mic        bool
	cam        bool
	connectErr error
}

func (f *groupFakeEngine) Connect(_ context.Context, join *JoinToken) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.connectErr != nil {
		return f.connectErr
	}
	if join == nil || join.Token == "" {
		return ErrEngineNotReady
	}
	f.connects++
	f.state = MediaConnected
	return nil
}
func (f *groupFakeEngine) Disconnect(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disc++
	f.state = MediaDisconnected
	return nil
}
func (f *groupFakeEngine) ConnectionState() MediaConnectionState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state
}
func (f *groupFakeEngine) PublishAudio(context.Context, bool) error               { return nil }
func (f *groupFakeEngine) PublishVideo(context.Context, bool) error               { return nil }
func (f *groupFakeEngine) SubscribeTrack(context.Context, string, string) error   { return nil }
func (f *groupFakeEngine) UnsubscribeTrack(context.Context, string, string) error { return nil }
func (f *groupFakeEngine) SetMicrophoneEnabled(_ context.Context, enabled bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mic = enabled
	return nil
}
func (f *groupFakeEngine) SetCameraEnabled(_ context.Context, enabled bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cam = enabled
	return nil
}
func (f *groupFakeEngine) SetSpeakerEnabled(context.Context, bool) error       { return nil }
func (f *groupFakeEngine) SwitchCamera(context.Context) error                  { return nil }
func (f *groupFakeEngine) SetAudioOutputDevice(context.Context, string) error  { return nil }
func (f *groupFakeEngine) SetVideoQuality(context.Context, VideoQuality) error { return nil }
func (f *groupFakeEngine) Devices(context.Context) ([]MediaDeviceInfo, error) {
	return []MediaDeviceInfo{{DeviceID: "mic-1", Kind: "audioinput"}}, nil
}
func (f *groupFakeEngine) SetEventHandler(h func(EngineEvent)) {
	f.mu.Lock()
	f.handler = h
	f.mu.Unlock()
}
func (f *groupFakeEngine) fire(e EngineEvent) {
	f.mu.Lock()
	h := f.handler
	f.mu.Unlock()
	if h != nil {
		h(e)
	}
}

// groupFakeSignaling 是内存版群通话信令，模拟服务端的 9 人上限与成员状态机。
type groupFakeSignaling struct {
	mu           sync.Mutex
	calls        map[string]*ServerGroupCall
	members      map[string]map[string]*ServerGroupMember // callID -> userID -> member
	reports      []string
	reportErr    error
	leaveErr     error
	joinErr      error
	stateMembers []*ServerGroupMember
	reportMember *ServerGroupMember
}

func newGroupFakeSignaling() *groupFakeSignaling {
	return &groupFakeSignaling{
		calls:   map[string]*ServerGroupCall{},
		members: map[string]map[string]*ServerGroupMember{},
	}
}

func (f *groupFakeSignaling) occupiedLocked(callID string) int {
	n := 0
	for _, m := range f.members[callID] {
		if GroupMemberState(m.JoinState).OccupiesSlot() {
			n++
		}
	}
	return n
}

func (f *groupFakeSignaling) viewLocked(c *ServerGroupCall) *ServerGroupCall {
	cp := *c
	cp.Participants = f.occupiedLocked(c.CallID)
	return &cp
}

func (f *groupFakeSignaling) StartGroupCall(_ context.Context, groupID string, callType CallType, deviceID string, inviteUserIDs []string) (*ServerGroupCall, *JoinToken, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c.GroupID == groupID && c.State == int16(GroupCallStateActive) {
			return nil, nil, ErrGroupCallActive
		}
	}
	callID := fmt.Sprintf("call-%d", len(f.calls)+1)
	sc := &ServerGroupCall{
		CallID: callID, GroupID: groupID, RoomName: "aim-g-" + callID,
		CallType: int16(callType), InitiatorID: "initiator", State: int16(GroupCallStateActive),
		MaxParticipants: 9, CreatedTime: time.Now().UnixMilli(),
	}
	f.calls[callID] = sc
	f.members[callID] = map[string]*ServerGroupMember{}
	f.members[callID]["initiator"] = &ServerGroupMember{
		UserID: "initiator", DeviceID: deviceID, ParticipantIdentity: "gc_init",
		JoinState: int16(GroupMemberJoined), JoinedAt: time.Now().UnixMilli(),
	}
	for _, u := range inviteUserIDs {
		f.members[callID][u] = &ServerGroupMember{UserID: u, JoinState: int16(GroupMemberInvited)}
	}
	join := &JoinToken{CallID: callID, RoomName: sc.RoomName, Identity: "gc_init", URL: "ws://lk", Token: "jwt-init", ExpiresAt: time.Now().Add(time.Hour).Unix()}
	return f.viewLocked(sc), join, nil
}

func (f *groupFakeSignaling) InviteGroupParticipants(_ context.Context, callID string, userIDs []string) ([]*ServerGroupMember, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.calls[callID]
	if !ok {
		return nil, ErrGroupCallNotFound
	}
	for _, u := range userIDs {
		f.members[callID][u] = &ServerGroupMember{UserID: u, JoinState: int16(GroupMemberRinging)}
	}
	_ = c
	return []*ServerGroupMember{{UserID: userIDs[0], JoinState: int16(GroupMemberRinging)}}, nil
}

func (f *groupFakeSignaling) AcceptGroupCall(_ context.Context, callID, deviceID string) (*ServerGroupCall, *ServerGroupMember, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.calls[callID]
	m := f.members[callID]["member"]
	m.JoinState = int16(GroupMemberAccepted)
	m.DeviceID = deviceID
	return f.viewLocked(c), m, nil
}

func (f *groupFakeSignaling) RejectGroupCall(_ context.Context, callID, deviceID, _ string) (*ServerGroupCall, *ServerGroupMember, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.calls[callID]
	m := f.members[callID]["member"]
	m.JoinState = int16(GroupMemberRejected)
	m.DeviceID = deviceID
	return f.viewLocked(c), m, nil
}

func (f *groupFakeSignaling) JoinGroupCall(_ context.Context, callID, deviceID string) (*ServerGroupCall, *JoinToken, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.joinErr != nil {
		return nil, nil, f.joinErr
	}
	c, ok := f.calls[callID]
	if !ok {
		return nil, nil, ErrGroupCallNotFound
	}
	m := f.members[callID]["member"]
	m.DeviceID = deviceID
	if !GroupMemberState(m.JoinState).OccupiesSlot() {
		if f.occupiedLocked(callID) >= c.MaxParticipants {
			return nil, nil, ErrGroupCallFull
		}
	} else if m.DeviceID != deviceID {
		return nil, nil, ErrDeviceUnauthorized
	}
	m.JoinState = int16(GroupMemberJoined)
	m.ParticipantIdentity = "gc_" + deviceID
	if m.JoinedAt == 0 {
		m.JoinedAt = time.Now().UnixMilli()
	}
	if c.StartedTime == 0 {
		c.StartedTime = time.Now().UnixMilli()
	}
	join := &JoinToken{CallID: callID, RoomName: c.RoomName, Identity: m.ParticipantIdentity, URL: "ws://lk", Token: "jwt-member", ExpiresAt: time.Now().Add(time.Hour).Unix()}
	return f.viewLocked(c), join, nil
}

func (f *groupFakeSignaling) LeaveGroupCall(_ context.Context, callID, deviceID, _ string) (*ServerGroupCall, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.leaveErr != nil {
		return nil, f.leaveErr
	}
	c := f.calls[callID]
	var m *ServerGroupMember
	for _, cand := range f.members[callID] {
		if cand.DeviceID == deviceID {
			m = cand
			break
		}
	}
	if m == nil {
		return nil, ErrDeviceUnauthorized
	}
	m.JoinState = int16(GroupMemberLeft)
	m.LeftAt = time.Now().UnixMilli()
	if f.occupiedLocked(callID) == 0 {
		c.State = int16(GroupCallStateEnded)
		c.EndReason = "all_left"
		c.EndTime = time.Now().UnixMilli()
	}
	return f.viewLocked(c), nil
}

func (f *groupFakeSignaling) EndGroupCall(_ context.Context, callID, reason string) (*ServerGroupCall, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.calls[callID]
	c.State = int16(GroupCallStateEnded)
	c.EndReason = reason
	c.EndTime = time.Now().UnixMilli()
	for _, m := range f.members[callID] {
		if GroupMemberState(m.JoinState).OccupiesSlot() {
			m.JoinState = int16(GroupMemberLeft)
		}
	}
	return f.viewLocked(c), nil
}

func (f *groupFakeSignaling) RemoveGroupCallMember(_ context.Context, callID, targetUserID, reason string) (*ServerGroupCall, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.calls[callID]
	if m, ok := f.members[callID][targetUserID]; ok {
		m.JoinState = int16(GroupMemberRemoved)
		m.LeftAt = time.Now().UnixMilli()
	}
	if f.occupiedLocked(callID) == 0 {
		c.State = int16(GroupCallStateEnded)
		c.EndReason = reason
		c.EndTime = time.Now().UnixMilli()
	}
	return f.viewLocked(c), nil
}

func (f *groupFakeSignaling) GetGroupCallState(_ context.Context, callID string) (*ServerGroupCall, []*ServerGroupMember, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.calls[callID]
	if !ok {
		return nil, nil, ErrGroupCallNotFound
	}
	var list []*ServerGroupMember
	if f.stateMembers != nil {
		list = f.stateMembers
	} else {
		for _, m := range f.members[callID] {
			cp := *m
			list = append(list, &cp)
		}
	}
	return f.viewLocked(c), list, nil
}

func (f *groupFakeSignaling) GetGroupCallParticipants(_ context.Context, callID string) ([]*ServerGroupMember, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var list []*ServerGroupMember
	for _, m := range f.members[callID] {
		cp := *m
		list = append(list, &cp)
	}
	return list, nil
}

func (f *groupFakeSignaling) ListIncomingGroupCalls(context.Context) ([]*ServerGroupCall, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*ServerGroupCall
	for _, c := range f.calls {
		if c.State == int16(GroupCallStateActive) {
			out = append(out, f.viewLocked(c))
		}
	}
	return out, nil
}

func (f *groupFakeSignaling) ReportGroupConnection(_ context.Context, callID, deviceID, state string) (*ServerGroupCall, *ServerGroupMember, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reports = append(f.reports, state)
	if f.reportErr != nil {
		return nil, nil, f.reportErr
	}
	c := f.calls[callID]
	m := f.members[callID]["member"]
	if m == nil {
		m = f.members[callID]["initiator"]
	}
	if state == ConnectionStateDisconnected {
		m.JoinState = int16(GroupMemberDisconnected)
	} else if state == ConnectionStateReconnected {
		m.JoinState = int16(GroupMemberJoined)
	}
	return f.viewLocked(c), m, nil
}

// ---- 测试 ----

func newTestGroupManager(t *testing.T, sig *groupFakeSignaling, eng *groupFakeEngine, deviceID, userID string) (*GroupManager, *[]GroupEvent, *sync.Mutex) {
	t.Helper()
	m := NewGroupManager(sig, eng, deviceID)
	m.SetUserID(userID)
	var mu sync.Mutex
	var got []GroupEvent
	m.Events().OnAny(func(e GroupEvent) {
		mu.Lock()
		got = append(got, e)
		mu.Unlock()
	})
	return m, &got, &mu
}

func hasGroupEvent(got *[]GroupEvent, mu *sync.Mutex, typ EventType) bool {
	mu.Lock()
	defer mu.Unlock()
	for _, e := range *got {
		if e.Type == typ {
			return true
		}
	}
	return false
}

func TestGroupStartAudioCall(t *testing.T) {
	sig := newGroupFakeSignaling()
	eng := &groupFakeEngine{}
	m, got, mu := newTestGroupManager(t, sig, eng, "devA1", "initiator")
	ctx := context.Background()
	snap, err := m.StartGroupAudioCall(ctx, "group-1", "member")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if snap.BusinessState != GroupCallStateActive || snap.SelfState != GroupMemberJoined {
		t.Fatalf("unexpected states: business=%v self=%v", snap.BusinessState, snap.SelfState)
	}
	if snap.MaxParticipants != 9 || snap.CallType != CallTypeAudio {
		t.Fatalf("unexpected call meta: %+v", snap)
	}
	if snap.MediaState != MediaConnected || eng.connects != 1 {
		t.Fatalf("media should be connected after start: %v connects=%d", snap.MediaState, eng.connects)
	}
	if !hasGroupEvent(got, mu, EventGroupCallStarted) || !hasGroupEvent(got, mu, EventGroupMediaConnected) {
		t.Fatalf("expected started + media.connected events")
	}
	// 同群重复发起返回 ErrGroupCallActive
	if _, err := m.StartGroupAudioCall(ctx, "group-1"); !errors.Is(err, ErrGroupCallActive) {
		t.Fatalf("want ErrGroupCallActive, got %v", err)
	}
}

func TestGroupStartVideoCallAndDeviceState(t *testing.T) {
	sig := newGroupFakeSignaling()
	eng := &groupFakeEngine{}
	m, _, _ := newTestGroupManager(t, sig, eng, "devA1", "initiator")
	ctx := context.Background()
	snap, err := m.StartGroupVideoCall(ctx, "group-1")
	if err != nil {
		t.Fatalf("start video: %v", err)
	}
	if snap.CallType != CallTypeVideo || eng.connects != 1 {
		t.Fatalf("video call should connect media: %+v connects=%d", snap, eng.connects)
	}
	if err := m.SetMicrophoneEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := m.SetCameraEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	st := m.LocalDeviceState()
	if !st.MicrophoneEnabled || !st.CameraEnabled {
		t.Fatalf("local device state not tracked: %+v", st)
	}
	if snap := m.GetGroupCall("call-1"); !snap.LocalAudioEnabled || !snap.LocalVideoEnabled {
		t.Fatalf("snapshot device flags not updated: %+v", snap)
	}
	// 关麦不影响业务状态与媒体连接状态
	if err := m.SetMicrophoneEnabled(ctx, false); err != nil {
		t.Fatal(err)
	}
	snap = m.GetGroupCall("call-1")
	if snap.BusinessState != GroupCallStateActive || snap.MediaState != MediaConnected || snap.LocalAudioEnabled {
		t.Fatalf("device toggle must not change business/media state: %+v", snap)
	}
}

func TestGroupAcceptRejectInviteJoinLeave(t *testing.T) {
	sig := newGroupFakeSignaling()
	eng := &groupFakeEngine{}
	// initiator 发起并邀请 member
	owner, _, _ := newTestGroupManager(t, sig, eng, "devA1", "initiator")
	ctx := context.Background()
	call, err := owner.StartGroupAudioCall(ctx, "group-1", "member")
	if err != nil {
		t.Fatal(err)
	}
	// member 端
	mem, got, mu := newTestGroupManager(t, sig, &groupFakeEngine{}, "devB1", "member")
	accepted, err := mem.AcceptGroupCall(ctx, call.CallID)
	if err != nil {
		t.Fatal(err)
	}
	if accepted.SelfState != GroupMemberAccepted {
		t.Fatalf("accept state=%v", accepted.SelfState)
	}
	// accepted 不计入占名额参与者
	if accepted.OccupiedParticipants != 0 {
		t.Fatalf("accepted must not occupy slot: %d", accepted.OccupiedParticipants)
	}
	if !hasGroupEvent(got, mu, EventGroupCallAccepted) {
		t.Fatal("missing accepted event")
	}
	joined, err := mem.JoinGroupCall(ctx, call.CallID)
	if err != nil {
		t.Fatal(err)
	}
	if joined.SelfState != GroupMemberJoined || joined.MediaState != MediaConnected {
		t.Fatalf("join snapshot: %+v", joined)
	}
	// 本地缓存只包含本人 + 已知成员；完整参与者列表以服务端权威状态为准。
	full, err := mem.GetGroupCallState(ctx, call.CallID)
	if err != nil {
		t.Fatal(err)
	}
	if len(full.Participants) != 2 {
		t.Fatalf("expected 2 participants after refresh, got %d", len(full.Participants))
	}
	// 非最后一人离开：整场通话不结束
	left, err := mem.LeaveGroupCall(ctx, call.CallID, "bye")
	if err != nil {
		t.Fatal(err)
	}
	if left.BusinessState != GroupCallStateActive || left.SelfState != GroupMemberLeft {
		t.Fatalf("leave snapshot: %+v", left)
	}
	if !hasGroupEvent(got, mu, EventGroupCallLeft) || hasGroupEvent(got, mu, EventGroupCallEnded) {
		t.Fatal("member leave must not end the call")
	}
	// 发起者是最后一人：离开后整场结束
	ended, err := owner.LeaveGroupCall(ctx, call.CallID, "bye")
	if err != nil {
		t.Fatal(err)
	}
	if ended.BusinessState != GroupCallStateEnded || ended.EndReason != "all_left" {
		t.Fatalf("last leave should end call: %+v", ended)
	}
	// 拒绝邀请路径
	sig2 := newGroupFakeSignaling()
	o2, _, _ := newTestGroupManager(t, sig2, &groupFakeEngine{}, "devA1", "initiator")
	c2, _ := o2.StartGroupAudioCall(ctx, "group-2", "member")
	r2, got2, mu2 := newTestGroupManager(t, sig2, &groupFakeEngine{}, "devB1", "member")
	rej, err := r2.RejectGroupCall(ctx, c2.CallID, "busy")
	if err != nil {
		t.Fatal(err)
	}
	if rej.SelfState != GroupMemberRejected || !hasGroupEvent(got2, mu2, EventGroupCallRejected) {
		t.Fatalf("reject snapshot: %+v", rej)
	}
}

func TestGroupJoinFullReturnsError(t *testing.T) {
	sig := newGroupFakeSignaling()
	sig.joinErr = ErrGroupCallFull
	eng := &groupFakeEngine{}
	m, got, mu := newTestGroupManager(t, sig, eng, "devX", "member")
	_, err := m.JoinGroupCall(context.Background(), "call-1")
	if !errors.Is(err, ErrGroupCallFull) {
		t.Fatalf("want ErrGroupCallFull, got %v", err)
	}
	if eng.connects != 0 {
		t.Fatalf("full join must not connect media")
	}
	if !hasGroupEvent(got, mu, EventGroupCallFull) {
		t.Fatal("missing group.call.full event")
	}
}

func TestGroupInviteAndEndAndRemove(t *testing.T) {
	sig := newGroupFakeSignaling()
	eng := &groupFakeEngine{}
	owner, got, mu := newTestGroupManager(t, sig, eng, "devA1", "initiator")
	ctx := context.Background()
	snap, err := owner.StartGroupAudioCall(ctx, "group-1", "member")
	if err != nil {
		t.Fatal(err)
	}
	members, err := owner.InviteGroupParticipants(ctx, snap.CallID, "member2")
	if err != nil || len(members) != 1 || members[0].UserID != "member2" {
		t.Fatalf("invite: %v %+v", err, members)
	}
	if !hasGroupEvent(got, mu, EventGroupCallInvited) {
		t.Fatal("missing invited event")
	}
	// 移除成员（不结束整场，因为发起者还在）
	afterRemove, err := owner.RemoveGroupCallMember(ctx, snap.CallID, "member", "removed_by_admin")
	if err != nil {
		t.Fatal(err)
	}
	if afterRemove.BusinessState != GroupCallStateActive || !hasGroupEvent(got, mu, EventGroupParticipantRemoved) {
		t.Fatalf("remove snapshot: %+v", afterRemove)
	}
	// 结束整场
	ended, err := owner.EndGroupCall(ctx, snap.CallID, "host_end")
	if err != nil {
		t.Fatal(err)
	}
	if ended.BusinessState != GroupCallStateEnded || ended.EndReason != "host_end" {
		t.Fatalf("end snapshot: %+v", ended)
	}
	if eng.disc != 1 {
		t.Fatalf("end should disconnect media once, got %d", eng.disc)
	}
	if !hasGroupEvent(got, mu, EventGroupCallEnded) {
		t.Fatal("missing ended event")
	}
}

func TestGroupMemberEventDoesNotEndCallAndDedupe(t *testing.T) {
	sig := newGroupFakeSignaling()
	eng := &groupFakeEngine{}
	owner, got, mu := newTestGroupManager(t, sig, eng, "devA1", "initiator")
	ctx := context.Background()
	snap, err := owner.StartGroupAudioCall(ctx, "group-1", "member")
	if err != nil {
		t.Fatal(err)
	}
	// 成员加入 / 离开事件
	owner.HandleGroupCallEvent(GroupCallEventMessage{
		EventID: "e1", CallID: snap.CallID, GroupID: "group-1", EventType: GroupEventTypeParticipantJoined,
		UserID: "member", DeviceID: "devB1", State: int16(GroupCallStateActive), ParticipantState: int16(GroupMemberJoined),
		Participants: 2,
	})
	owner.HandleGroupCallEvent(GroupCallEventMessage{
		EventID: "e2", CallID: snap.CallID, GroupID: "group-1", EventType: GroupEventTypeParticipantLeft,
		UserID: "member", DeviceID: "devB1", State: int16(GroupCallStateActive), ParticipantState: int16(GroupMemberLeft),
		Participants: 1, Reason: "left",
	})
	after := owner.GetGroupCall(snap.CallID)
	if after.BusinessState != GroupCallStateActive {
		t.Fatalf("participant_left must not end group call: %+v", after)
	}
	if !hasGroupEvent(got, mu, EventGroupParticipantLeft) {
		t.Fatal("missing participant_left event")
	}
	// 重复投递同一个 event_id 只处理一次
	mu.Lock()
	before := len(*got)
	mu.Unlock()
	owner.HandleGroupCallEvent(GroupCallEventMessage{
		EventID: "e2", CallID: snap.CallID, EventType: GroupEventTypeParticipantLeft,
		UserID: "member", ParticipantState: int16(GroupMemberLeft),
	})
	mu.Lock()
	afterN := len(*got)
	mu.Unlock()
	if afterN != before {
		t.Fatalf("duplicate event must be ignored: before=%d after=%d", before, afterN)
	}
	// 整场结束事件：业务状态结束并断开媒体
	owner.HandleGroupCallEvent(GroupCallEventMessage{
		EventID: "e3", CallID: snap.CallID, EventType: GroupEventTypeEnded,
		State: int16(GroupCallStateEnded), Reason: "host_end",
	})
	endedSnap := owner.GetGroupCall(snap.CallID)
	if endedSnap.BusinessState != GroupCallStateEnded || endedSnap.MediaState != MediaDisconnected {
		t.Fatalf("ended event should update business state and disconnect media: %+v", endedSnap)
	}
	if eng.disc != 1 {
		t.Fatalf("media should be disconnected once, got %d", eng.disc)
	}
}

func TestGroupMediaDisconnectKeepsBusinessState(t *testing.T) {
	sig := newGroupFakeSignaling()
	eng := &groupFakeEngine{}
	owner, got, mu := newTestGroupManager(t, sig, eng, "devA1", "initiator")
	ctx := context.Background()
	snap, err := owner.StartGroupAudioCall(ctx, "group-1")
	if err != nil {
		t.Fatal(err)
	}
	// 媒体断线：业务状态仍为 active，本人参与状态仍为 joined，媒体状态变为 disconnected
	eng.fire(EngineEvent{Kind: "disconnected", Reason: "network lost"})
	after := owner.GetGroupCall(snap.CallID)
	if after.BusinessState != GroupCallStateActive {
		t.Fatalf("media disconnect changed business state: %+v", after)
	}
	if after.SelfState != GroupMemberJoined {
		t.Fatalf("media disconnect changed self state: %+v", after)
	}
	if after.MediaState != MediaDisconnected {
		t.Fatalf("media state should be disconnected: %+v", after)
	}
	if !hasGroupEvent(got, mu, EventGroupMediaDisconnected) {
		t.Fatal("missing group.media.disconnected event")
	}
	// 等待异步上报 disconnected 到服务端（进入宽限期）
	waitFor(t, func() bool {
		sig.mu.Lock()
		defer sig.mu.Unlock()
		return len(sig.reports) == 1 && sig.reports[0] == ConnectionStateDisconnected
	})
	// 重连成功：媒体状态恢复 connected，并上报 reconnected
	eng.fire(EngineEvent{Kind: "reconnected"})
	waitFor(t, func() bool {
		sig.mu.Lock()
		defer sig.mu.Unlock()
		return len(sig.reports) == 2 && sig.reports[1] == ConnectionStateReconnected
	})
	restored := owner.GetGroupCall(snap.CallID)
	if restored.BusinessState != GroupCallStateActive || restored.MediaState != MediaConnected || restored.SelfState != GroupMemberJoined {
		t.Fatalf("reconnect snapshot: %+v", restored)
	}
}

func TestGroupStateRecoveryAfterLostEvents(t *testing.T) {
	sig := newGroupFakeSignaling()
	eng := &groupFakeEngine{}
	owner, got, mu := newTestGroupManager(t, sig, eng, "devA1", "initiator")
	ctx := context.Background()
	snap, err := owner.StartGroupAudioCall(ctx, "group-1", "member")
	if err != nil {
		t.Fatal(err)
	}
	// 服务端通话被结束，但事件全部丢失（没有 HandleGroupCallEvent）
	sig.mu.Lock()
	sig.calls[snap.CallID].State = int16(GroupCallStateEnded)
	sig.calls[snap.CallID].EndReason = "host_end"
	sig.members[snap.CallID]["initiator"].JoinState = int16(GroupMemberLeft)
	sig.mu.Unlock()
	// 调用 GetGroupCallState 从服务端恢复
	recovered, err := owner.GetGroupCallState(ctx, snap.CallID)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.BusinessState != GroupCallStateEnded || recovered.EndReason != "host_end" {
		t.Fatalf("recovery snapshot: %+v", recovered)
	}
	if recovered.MediaState != MediaDisconnected || eng.disc != 1 {
		t.Fatalf("recovery should disconnect stale media: state=%v disc=%d", recovered.MediaState, eng.disc)
	}
	if !hasGroupEvent(got, mu, EventGroupCallStateChanged) {
		t.Fatal("missing state_changed after recovery")
	}
}

func TestGroupBusinessNotificationRouting(t *testing.T) {
	sig := newGroupFakeSignaling()
	m, got, mu := newTestGroupManager(t, sig, &groupFakeEngine{}, "devA1", "initiator")
	// 非群通话通知不处理
	if m.HandleBusinessNotification(`{"key":"rtc.call","data":"{}"}`) {
		t.Fatal("rtc.call notification must not be consumed by group manager")
	}
	ev := GroupCallEventMessage{
		EventID: "ev-100", CallID: "call-x", GroupID: "group-1", EventType: GroupEventTypeIncoming,
		CallType: int16(CallTypeVideo), InitiatorID: "initiator", State: int16(GroupCallStateActive),
		MaxParticipants: 9, Timestamp: time.Now().UnixMilli(),
	}
	payload, _ := json.Marshal(ev)
	detail, _ := json.Marshal(map[string]string{"key": "rtc.group_call", "data": string(payload)})
	if !m.HandleBusinessNotification(string(detail)) {
		t.Fatal("rtc.group_call notification should be consumed")
	}
	if !hasGroupEvent(got, mu, EventGroupCallIncoming) {
		t.Fatal("missing incoming event")
	}
	mu.Lock()
	n := len(*got)
	mu.Unlock()
	// 重复投递同一 event_id 被去重
	m.HandleBusinessNotification(string(detail))
	mu.Lock()
	n2 := len(*got)
	mu.Unlock()
	if n2 != n {
		t.Fatalf("duplicate notification not deduped: %d -> %d", n, n2)
	}
}

func TestGroupMapServerErrorCodes(t *testing.T) {
	cases := []struct {
		code int
		want error
	}{
		{1809, ErrGroupCallNotFound},
		{1810, ErrGroupCallFull},
		{1811, ErrGroupCallActive},
		{1812, ErrNotGroupMember},
		{1813, ErrGroupCallForbidden},
	}
	for _, tc := range cases {
		err := mapServerError(tc.code, "msg")
		if !errors.Is(err, tc.want) {
			t.Fatalf("code %d: want %v, got %v", tc.code, tc.want, err)
		}
	}
	// 既有单人/设备绑定错误码保持不变
	if !errors.Is(mapServerError(1808, "x"), ErrDeviceUnauthorized) {
		t.Fatal("1808 must stay ErrDeviceUnauthorized")
	}
}

func TestGroupParticipantQuery(t *testing.T) {
	sig := newGroupFakeSignaling()
	m, _, _ := newTestGroupManager(t, sig, &groupFakeEngine{}, "devA1", "initiator")
	ctx := context.Background()
	snap, err := m.StartGroupAudioCall(ctx, "group-1", "member")
	if err != nil {
		t.Fatal(err)
	}
	list, err := m.GetGroupCallParticipants(ctx, snap.CallID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 members (initiator joined + member invited), got %d", len(list))
	}
	var selfFound bool
	for _, p := range list {
		if p.UserID == "initiator" && p.IsLocal && p.State == GroupMemberJoined {
			selfFound = true
		}
		if p.UserID == "member" && p.State != GroupMemberInvited {
			t.Fatalf("invited member state wrong: %+v", p)
		}
	}
	if !selfFound {
		t.Fatalf("local participant not marked correctly: %+v", list)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}
