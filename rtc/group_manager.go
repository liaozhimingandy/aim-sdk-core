package rtc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// 本文件实现群组语音/视频通话的 SDK 侧能力：
//   - 复用 AIM Server /rtc/group/* HTTP 接口（GroupSignaling，具体实现见 group_http.go）
//   - 复用平台 MediaEngine 抽象（Web: livekit-client / iOS / Android / Flutter / RN 各自实现）
//   - 复用现有事件体系：服务端事件经 IM WebSocket BusinessNotification(detail.key="rtc.group_call")
//     送达，由平台适配层交给 HandleBusinessNotification；本地事件用 GroupEmitter 分发
//
// 状态分层（GroupCallSnapshot）：
//   1. 群通话业务状态 BusinessState：服务端权威（rtc_group_calls.state），只由服务端状态/事件改变
//   2. 当前用户参与状态 SelfState：initerested/joined/left/...（rtc_group_call_members.join_state）
//   3. LiveKit 媒体连接状态 MediaState：本机 MediaEngine 的连接状态
//   4. 本地音视频设备状态 LocalAudioEnabled / LocalVideoEnabled / LocalSpeakerEnabled
// 这四类状态互不覆盖：媒体断线不会把业务状态置为 ended；某个 participant 离开也不会结束整场通话。

const groupEventDedupeLimit = 1024

// groupCallLocal 是一通群通话在本机的缓存视图，所有字段读写都经过 gc.mu。
type groupCallLocal struct {
	mu           sync.RWMutex
	call         ServerGroupCall
	members      map[string]*ServerGroupMember // userID -> 最新成员状态
	join         *JoinToken                    // 服务端签发的本人加入凭证（最近一次）
	selfState    GroupMemberState              // 本人参与状态（0 表示尚未参与）
	mediaState   MediaConnectionState
	localAudio   bool
	localVideo   bool
	localSpeaker bool

	// tokenWatchCancel 用于在重建 Token / 离开 / 重置时取消「Token 即将过期」监听。
	tokenWatchCancel chan struct{}
}

func newGroupCallLocal(sc *ServerGroupCall) *groupCallLocal {
	return &groupCallLocal{
		call:       *sc,
		members:    map[string]*ServerGroupMember{},
		mediaState: MediaDisconnected,
	}
}

func (gc *groupCallLocal) setMedia(state MediaConnectionState) {
	gc.mu.Lock()
	gc.mediaState = state
	switch state {
	case MediaDisconnected, MediaFailed:
		gc.localAudio = false
		gc.localVideo = false
	}
	gc.mu.Unlock()
}

func (gc *groupCallLocal) mergeMembers(members []*ServerGroupMember) {
	gc.mu.Lock()
	defer gc.mu.Unlock()
	for _, mem := range members {
		if mem == nil || mem.UserID == "" {
			continue
		}
		cp := *mem
		gc.members[mem.UserID] = &cp
	}
}

// GroupManager 管理当前设备上的群通话。一个 GroupManager 可以同时持有多场群通话的本地视图
// （不同群），但本机同一时刻只有一场通话的媒体处于连接状态（由平台 MediaEngine 决定）。
type GroupManager struct {
	mu sync.Mutex
	// tokenLead 为 Token 过期提醒提前量（0 使用默认 60s；测试可调小）。
	tokenLead  time.Duration
	deviceID   string
	userID     string
	signaling  GroupSignaling
	engine     MediaEngine
	events     *GroupEmitter
	calls      map[string]*groupCallLocal
	seenEvents map[string]struct{}
	seenOrder  []string
}

// NewGroupManager 创建群通话管理器。deviceID 必须与单人 RTC 使用同一份稳定的设备身份。
// engine 可以为 nil（只做业务信令/状态管理，不连媒体）；登录后可通过 SetEngine 注入。
func NewGroupManager(signaling GroupSignaling, engine MediaEngine, deviceID string) *GroupManager {
	m := &GroupManager{
		deviceID:   deviceID,
		signaling:  signaling,
		engine:     engine,
		events:     newGroupEmitter(),
		calls:      map[string]*groupCallLocal{},
		seenEvents: map[string]struct{}{},
	}
	if engine != nil {
		engine.SetEventHandler(m.onEngineEvent)
	}
	return m
}

// Events 返回群通话事件订阅入口。
func (m *GroupManager) Events() *GroupEmitter { return m.events }

// SetUserID 绑定当前登录用户 ID（用于区分本人与其他成员的状态）。
func (m *GroupManager) SetUserID(userID string) {
	m.mu.Lock()
	m.userID = userID
	m.mu.Unlock()
}

// SetEngine 注入或替换平台媒体引擎。
func (m *GroupManager) SetEngine(engine MediaEngine) {
	m.mu.Lock()
	m.engine = engine
	m.mu.Unlock()
	if engine != nil {
		engine.SetEventHandler(m.onEngineEvent)
	}
}

// Reset 清空本地群通话视图（登出/关闭时调用）；不影响服务端状态，但会释放本机媒体连接。
func (m *GroupManager) Reset() {
	m.mu.Lock()
	needsDisconnect := false
	for _, gc := range m.calls {
		gc.mu.Lock()
		if gc.tokenWatchCancel != nil {
			close(gc.tokenWatchCancel)
			gc.tokenWatchCancel = nil
		}
		if gc.mediaState == MediaConnected || gc.mediaState == MediaConnecting || gc.mediaState == MediaReconnecting {
			needsDisconnect = true
		}
		gc.mediaState = MediaDisconnected
		gc.mu.Unlock()
	}
	engine := m.engine
	m.calls = map[string]*groupCallLocal{}
	m.seenEvents = map[string]struct{}{}
	m.seenOrder = nil
	m.mu.Unlock()
	if needsDisconnect && engine != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := engine.Disconnect(ctx); err != nil {
			m.events.emit(GroupEvent{Type: EventGroupMediaDisconnected, MediaState: MediaDisconnected, Reason: err.Error()})
		}
		cancel()
	}
}

// HandleEngineEvent 把平台媒体事件转交给群通话管理器（供多管理器共享同一个 MediaEngine 时使用）。
func (m *GroupManager) HandleEngineEvent(e EngineEvent) { m.onEngineEvent(e) }

func (m *GroupManager) user() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.userID
}

func (m *GroupManager) localOf(callID string) *groupCallLocal {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls[callID]
}

func (m *GroupManager) putLocal(gc *groupCallLocal) {
	m.mu.Lock()
	m.calls[gc.call.CallID] = gc
	m.mu.Unlock()
}

// ensureLocal 找到 callID 的本地视图；不存在时用服务端快照创建一条。
func (m *GroupManager) ensureLocal(sc *ServerGroupCall) *groupCallLocal {
	m.mu.Lock()
	defer m.mu.Unlock()
	if gc, ok := m.calls[sc.CallID]; ok {
		gc.mu.Lock()
		gc.call = *sc
		if gc.members == nil {
			gc.members = map[string]*ServerGroupMember{}
		}
		gc.mu.Unlock()
		return gc
	}
	gc := newGroupCallLocal(sc)
	m.calls[sc.CallID] = gc
	return gc
}

func (m *GroupManager) snapshot(gc *groupCallLocal) *GroupCallSnapshot {
	gc.mu.RLock()
	call := gc.call
	members := make([]*ServerGroupMember, 0, len(gc.members))
	for _, mem := range gc.members {
		cp := *mem
		members = append(members, &cp)
	}
	join := gc.join
	snap := &GroupCallSnapshot{
		CallID: call.CallID, GroupID: call.GroupID, RoomName: call.RoomName,
		CallType: CallType(call.CallType), InitiatorID: call.InitiatorID,
		BusinessState:       GroupCallState(call.State),
		EndReason:           call.EndReason,
		MaxParticipants:     call.MaxParticipants,
		CreatedAt:           millisToTime(call.CreatedTime),
		StartedAt:           millisToTime(call.StartedTime),
		EndedAt:             millisToTime(call.EndTime),
		SelfState:           gc.selfState,
		SelfDeviceID:        m.deviceID,
		MediaState:          gc.mediaState,
		LocalAudioEnabled:   gc.localAudio,
		LocalVideoEnabled:   gc.localVideo,
		LocalSpeakerEnabled: gc.localSpeaker,
	}
	if join != nil {
		cp := *join
		snap.Join = &cp
		snap.SelfIdentity = join.Identity
	}
	// 占名额成员（joined / disconnected）即当前实际参与者。
	for _, mem := range members {
		if GroupMemberState(mem.JoinState).OccupiesSlot() {
			p := m.toParticipantLocked(mem)
			p.JoinedAt = millisToTime(mem.JoinedAt)
			p.LeftAt = millisToTime(mem.LeftAt)
			snap.Participants = append(snap.Participants, p)
		}
	}
	snap.OccupiedParticipants = len(snap.Participants)
	// 本人参与状态以本地记录（由服务端响应/事件/状态查询更新）为准；本地尚无记录时（0）
	// 用成员表里的本人条目兜底，避免缓存里过期的成员条目覆盖刚拿到的服务端响应。
	if gc.selfState != 0 {
		snap.SelfState = gc.selfState
	} else if self := m.findSelfMemberLocked(members); self != nil {
		snap.SelfState = GroupMemberState(self.JoinState)
	}
	if self := m.findSelfMemberLocked(members); self != nil {
		if self.DeviceID != "" {
			snap.SelfDeviceID = self.DeviceID
		}
		if snap.SelfIdentity == "" && self.ParticipantIdentity != "" {
			snap.SelfIdentity = self.ParticipantIdentity
		}
	}
	gc.mu.RUnlock()
	return snap
}

func (m *GroupManager) toParticipantLocked(mem *ServerGroupMember) GroupParticipant {
	isLocal := mem.DeviceID != "" && mem.DeviceID == m.deviceID
	if m.userID != "" {
		isLocal = isLocal && mem.UserID == m.userID
	}
	return GroupParticipant{
		UserID: mem.UserID, DeviceID: mem.DeviceID, Identity: mem.ParticipantIdentity,
		State: GroupMemberState(mem.JoinState), IsLocal: isLocal,
	}
}

func (m *GroupManager) findSelfMemberLocked(members []*ServerGroupMember) *ServerGroupMember {
	if m.userID != "" {
		for _, mem := range members {
			if mem.UserID == m.userID {
				return mem
			}
		}
		return nil
	}
	// 未绑定 userID 时按设备身份兜底：同一设备只属于一个用户。
	var fallback *ServerGroupMember
	for _, mem := range members {
		if mem.DeviceID == m.deviceID {
			if GroupMemberState(mem.JoinState).OccupiesSlot() {
				return mem
			}
			if mem.JoinState == int16(GroupMemberAccepted) {
				fallback = mem
			}
		}
	}
	return fallback
}

func joinIdentity(join *JoinToken) string {
	if join == nil {
		return ""
	}
	return join.Identity
}

func millisToTime(ms int64) time.Time {
	if ms <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

// ---- 发起与邀请 ----

// StartGroupAudioCall 在指定群聊中发起群语音通话，可同时邀请若干群成员。
func (m *GroupManager) StartGroupAudioCall(ctx context.Context, groupID string, inviteUserIDs ...string) (*GroupCallSnapshot, error) {
	return m.startGroupCall(ctx, groupID, CallTypeAudio, inviteUserIDs)
}

// StartGroupVideoCall 在指定群聊中发起群视频通话，可同时邀请若干群成员。
func (m *GroupManager) StartGroupVideoCall(ctx context.Context, groupID string, inviteUserIDs ...string) (*GroupCallSnapshot, error) {
	return m.startGroupCall(ctx, groupID, CallTypeVideo, inviteUserIDs)
}

func (m *GroupManager) startGroupCall(ctx context.Context, groupID string, callType CallType, inviteUserIDs []string) (*GroupCallSnapshot, error) {
	if groupID == "" {
		return nil, fmt.Errorf("%w: groupID required", ErrInvalidArgs)
	}
	if callType != CallTypeAudio && callType != CallTypeVideo {
		return nil, fmt.Errorf("%w: unknown call type %d", ErrInvalidArgs, callType)
	}
	if m.signaling == nil {
		return nil, fmt.Errorf("%w: group signaling not configured", ErrNotConnected)
	}
	sc, join, err := m.signaling.StartGroupCall(ctx, groupID, callType, m.deviceID, inviteUserIDs)
	if err != nil {
		if errors.Is(err, ErrGroupCallFull) {
			m.events.emit(GroupEvent{Type: EventGroupCallFull, GroupID: groupID, Reason: err.Error()})
		}
		return nil, err
	}
	gc := m.ensureLocal(sc)
	gc.mu.Lock()
	gc.join = join
	gc.selfState = GroupMemberJoined
	if m.userID != "" {
		gc.members[m.userID] = &ServerGroupMember{
			UserID: m.userID, DeviceID: m.deviceID, ParticipantIdentity: joinIdentity(join),
			JoinState: int16(GroupMemberJoined), JoinedAt: time.Now().UnixMilli(),
		}
	}
	gc.mu.Unlock()

	m.events.emit(GroupEvent{
		Type: EventGroupCallStarted, CallID: sc.CallID, GroupID: sc.GroupID,
		UserID: m.userID, DeviceID: m.deviceID,
		BusinessState: GroupCallStateActive, SelfState: GroupMemberJoined,
		Participants: sc.Participants, MaxParticipants: sc.MaxParticipants,
	})
	m.connectMedia(ctx, gc, join)
	return m.snapshot(gc), nil
}

// InviteGroupParticipants 邀请指定群成员加入进行中的群通话。
func (m *GroupManager) InviteGroupParticipants(ctx context.Context, callID string, userIDs ...string) ([]*ServerGroupMember, error) {
	if callID == "" || len(userIDs) == 0 {
		return nil, fmt.Errorf("%w: callID and userIDs required", ErrInvalidArgs)
	}
	if m.signaling == nil {
		return nil, fmt.Errorf("%w: group signaling not configured", ErrNotConnected)
	}
	members, err := m.signaling.InviteGroupParticipants(ctx, callID, userIDs)
	if err != nil {
		return nil, err
	}
	gc := m.localOf(callID)
	if gc != nil {
		gc.mergeMembers(members)
	}
	for _, mem := range members {
		if mem == nil {
			continue
		}
		var groupID string
		if gc != nil {
			groupID = gc.call.GroupID
		}
		m.events.emit(GroupEvent{
			Type: EventGroupCallInvited, CallID: callID, GroupID: groupID,
			UserID: mem.UserID, DeviceID: mem.DeviceID,
			ParticipantState: GroupMemberState(mem.JoinState), SelfState: GroupMemberInvited,
		})
	}
	return members, nil
}

// ---- 接受 / 拒绝 / 加入 / 离开 ----

// AcceptGroupCall 接受群通话邀请（不占用人数名额；真正加入房间由 JoinGroupCall 原子占位）。
func (m *GroupManager) AcceptGroupCall(ctx context.Context, callID string) (*GroupCallSnapshot, error) {
	if callID == "" {
		return nil, fmt.Errorf("%w: callID required", ErrInvalidArgs)
	}
	if m.signaling == nil {
		return nil, fmt.Errorf("%w: group signaling not configured", ErrNotConnected)
	}
	sc, mem, err := m.signaling.AcceptGroupCall(ctx, callID, m.deviceID)
	if err != nil {
		return nil, err
	}
	gc := m.ensureLocal(sc)
	gc.mergeMembers([]*ServerGroupMember{mem})
	gc.mu.Lock()
	gc.selfState = GroupMemberState(mem.JoinState)
	gc.mu.Unlock()
	m.events.emit(GroupEvent{
		Type: EventGroupCallAccepted, CallID: sc.CallID, GroupID: sc.GroupID,
		UserID: mem.UserID, DeviceID: mem.DeviceID,
		BusinessState: GroupCallState(sc.State), SelfState: GroupMemberState(mem.JoinState),
		ParticipantState: GroupMemberState(mem.JoinState),
		Participants:     sc.Participants, MaxParticipants: sc.MaxParticipants,
	})
	return m.snapshot(gc), nil
}

// RejectGroupCall 拒绝群通话邀请。
func (m *GroupManager) RejectGroupCall(ctx context.Context, callID, reason string) (*GroupCallSnapshot, error) {
	if callID == "" {
		return nil, fmt.Errorf("%w: callID required", ErrInvalidArgs)
	}
	if m.signaling == nil {
		return nil, fmt.Errorf("%w: group signaling not configured", ErrNotConnected)
	}
	sc, mem, err := m.signaling.RejectGroupCall(ctx, callID, m.deviceID, reason)
	if err != nil {
		return nil, err
	}
	gc := m.ensureLocal(sc)
	gc.mergeMembers([]*ServerGroupMember{mem})
	gc.mu.Lock()
	gc.selfState = GroupMemberState(mem.JoinState)
	gc.mu.Unlock()
	m.events.emit(GroupEvent{
		Type: EventGroupCallRejected, CallID: sc.CallID, GroupID: sc.GroupID,
		UserID: mem.UserID, DeviceID: mem.DeviceID,
		BusinessState: GroupCallState(sc.State), SelfState: GroupMemberState(mem.JoinState),
		ParticipantState: GroupMemberState(mem.JoinState), Reason: reason,
		Participants: sc.Participants, MaxParticipants: sc.MaxParticipants,
	})
	return m.snapshot(gc), nil
}

// JoinGroupCall 加入群通话媒体房间：服务端原子占用名额并签发 LiveKit Token，随后连接媒体。
// 服务端会校验 9 人上限（超限返回 ErrGroupCallFull）、群成员身份与设备绑定。
func (m *GroupManager) JoinGroupCall(ctx context.Context, callID string) (*GroupCallSnapshot, error) {
	if callID == "" {
		return nil, fmt.Errorf("%w: callID required", ErrInvalidArgs)
	}
	if m.signaling == nil {
		return nil, fmt.Errorf("%w: group signaling not configured", ErrNotConnected)
	}
	sc, join, err := m.signaling.JoinGroupCall(ctx, callID, m.deviceID)
	if err != nil {
		var groupID string
		if gc := m.localOf(callID); gc != nil {
			groupID = gc.call.GroupID
		}
		if errors.Is(err, ErrGroupCallFull) {
			m.events.emit(GroupEvent{
				Type: EventGroupCallFull, CallID: callID, GroupID: groupID,
				UserID: m.userID, DeviceID: m.deviceID, BusinessState: GroupCallStateActive, Reason: err.Error(),
			})
		}
		return nil, err
	}
	gc := m.ensureLocal(sc)
	gc.mu.Lock()
	gc.join = join
	gc.selfState = GroupMemberJoined
	if self := m.userID; self != "" {
		// 服务端 JoinGroupCall 只返回 call + join，不返回成员表；这里同步本人条目，
		// 避免紧接着 snapshot() 时被缓存里过期的成员状态（如 accepted）覆盖。
		gc.members[self] = &ServerGroupMember{
			UserID: self, DeviceID: m.deviceID, ParticipantIdentity: joinIdentity(join),
			JoinState: int16(GroupMemberJoined), JoinedAt: time.Now().UnixMilli(),
		}
	}
	gc.mu.Unlock()
	m.events.emit(GroupEvent{
		Type: EventGroupCallJoined, CallID: sc.CallID, GroupID: sc.GroupID,
		UserID: m.userID, DeviceID: m.deviceID,
		BusinessState: GroupCallState(sc.State), SelfState: GroupMemberJoined,
		Participants: sc.Participants, MaxParticipants: sc.MaxParticipants,
	})
	m.connectMedia(ctx, gc, join)
	return m.snapshot(gc), nil
}

// LeaveGroupCall 主动离开群通话，释放本人名额；若已无人在通话内，服务端会结束整场通话。
func (m *GroupManager) LeaveGroupCall(ctx context.Context, callID, reason string) (*GroupCallSnapshot, error) {
	if callID == "" {
		return nil, fmt.Errorf("%w: callID required", ErrInvalidArgs)
	}
	if m.signaling == nil {
		return nil, fmt.Errorf("%w: group signaling not configured", ErrNotConnected)
	}
	sc, err := m.signaling.LeaveGroupCall(ctx, callID, m.deviceID, reason)
	if err != nil {
		return nil, err
	}
	gc := m.ensureLocal(sc)
	m.disconnectMedia(ctx, gc)
	gc.mu.Lock()
	if GroupCallState(sc.State) != GroupCallStateEnded {
		gc.selfState = GroupMemberLeft
	}
	gc.mu.Unlock()
	if GroupCallState(sc.State) == GroupCallStateEnded {
		m.events.emit(GroupEvent{
			Type: EventGroupCallEnded, CallID: sc.CallID, GroupID: sc.GroupID,
			UserID: m.userID, DeviceID: m.deviceID,
			BusinessState: GroupCallStateEnded, SelfState: gc.selfState,
			Reason: sc.EndReason, Participants: sc.Participants, MaxParticipants: sc.MaxParticipants,
		})
	} else {
		m.events.emit(GroupEvent{
			Type: EventGroupCallLeft, CallID: sc.CallID, GroupID: sc.GroupID,
			UserID: m.userID, DeviceID: m.deviceID,
			BusinessState: GroupCallState(sc.State), SelfState: GroupMemberLeft,
			Reason: reason, Participants: sc.Participants, MaxParticipants: sc.MaxParticipants,
		})
	}
	return m.snapshot(gc), nil
}

// ---- 通话管理 ----

// EndGroupCall 结束整场群通话（发起者 / 群主 / 群管理员有权限）。
func (m *GroupManager) EndGroupCall(ctx context.Context, callID, reason string) (*GroupCallSnapshot, error) {
	if callID == "" {
		return nil, fmt.Errorf("%w: callID required", ErrInvalidArgs)
	}
	if m.signaling == nil {
		return nil, fmt.Errorf("%w: group signaling not configured", ErrNotConnected)
	}
	sc, err := m.signaling.EndGroupCall(ctx, callID, reason)
	if err != nil {
		return nil, err
	}
	gc := m.ensureLocal(sc)
	m.disconnectMedia(ctx, gc)
	gc.mu.Lock()
	if gc.selfState.OccupiesSlot() {
		gc.selfState = GroupMemberLeft
	}
	gc.mu.Unlock()
	m.events.emit(GroupEvent{
		Type: EventGroupCallEnded, CallID: sc.CallID, GroupID: sc.GroupID,
		UserID: m.userID, DeviceID: m.deviceID,
		BusinessState: GroupCallStateEnded, SelfState: gc.selfState,
		Reason: sc.EndReason, Participants: 0, MaxParticipants: sc.MaxParticipants,
	})
	return m.snapshot(gc), nil
}

// RemoveGroupCallMember 由发起者/群主/管理员把某个用户移出群通话。
func (m *GroupManager) RemoveGroupCallMember(ctx context.Context, callID, targetUserID, reason string) (*GroupCallSnapshot, error) {
	if callID == "" || targetUserID == "" {
		return nil, fmt.Errorf("%w: callID and targetUserID required", ErrInvalidArgs)
	}
	if m.signaling == nil {
		return nil, fmt.Errorf("%w: group signaling not configured", ErrNotConnected)
	}
	sc, err := m.signaling.RemoveGroupCallMember(ctx, callID, targetUserID, reason)
	if err != nil {
		return nil, err
	}
	gc := m.ensureLocal(sc)
	removedSelf := m.userID != "" && targetUserID == m.userID
	if removedSelf {
		m.disconnectMedia(ctx, gc)
		gc.mu.Lock()
		gc.selfState = GroupMemberRemoved
		gc.mu.Unlock()
	}
	gc.mu.Lock()
	if mem, ok := gc.members[targetUserID]; ok {
		mem.JoinState = int16(GroupMemberRemoved)
	}
	gc.mu.Unlock()
	m.events.emit(GroupEvent{
		Type: EventGroupParticipantRemoved, CallID: sc.CallID, GroupID: sc.GroupID,
		UserID: targetUserID, BusinessState: GroupCallState(sc.State),
		ParticipantState: GroupMemberRemoved, Reason: reason,
		Participants: sc.Participants, MaxParticipants: sc.MaxParticipants,
	})
	if GroupCallState(sc.State) == GroupCallStateEnded {
		m.events.emit(GroupEvent{
			Type: EventGroupCallEnded, CallID: sc.CallID, GroupID: sc.GroupID,
			BusinessState: GroupCallStateEnded, SelfState: gc.selfState,
			Reason: sc.EndReason, MaxParticipants: sc.MaxParticipants,
		})
	}
	return m.snapshot(gc), nil
}

// GetGroupCallState 从服务端拉取权威的群通话状态与成员状态，并刷新本地视图。
// WebSocket 事件丢失或重连后，调用本方法即可恢复当前通话状态（事件补偿通道）。
func (m *GroupManager) GetGroupCallState(ctx context.Context, callID string) (*GroupCallSnapshot, error) {
	if callID == "" {
		return nil, fmt.Errorf("%w: callID required", ErrInvalidArgs)
	}
	if m.signaling == nil {
		return nil, fmt.Errorf("%w: group signaling not configured", ErrNotConnected)
	}
	sc, members, err := m.signaling.GetGroupCallState(ctx, callID)
	if err != nil {
		return nil, err
	}
	gc := m.ensureLocal(sc)
	gc.mergeMembers(members)

	prevSelf := m.localSelfState(gc)
	if self := m.findSelfMemberLocked(members); self != nil {
		gc.mu.Lock()
		gc.selfState = GroupMemberState(self.JoinState)
		gc.mu.Unlock()
	}
	ended := GroupCallState(sc.State) == GroupCallStateEnded
	if ended {
		if gc.isMediaActive() {
			m.disconnectMedia(ctx, gc)
		}
		gc.mu.Lock()
		if gc.selfState.OccupiesSlot() {
			gc.selfState = GroupMemberLeft
		}
		gc.mu.Unlock()
	}
	if ended || m.localSelfState(gc) != prevSelf {
		m.events.emit(GroupEvent{
			Type: EventGroupCallStateChanged, CallID: sc.CallID, GroupID: sc.GroupID,
			UserID: m.userID, DeviceID: m.deviceID,
			BusinessState: GroupCallState(sc.State), SelfState: m.localSelfState(gc),
			Reason: sc.EndReason, Participants: sc.Participants, MaxParticipants: sc.MaxParticipants,
		})
	}
	return m.snapshot(gc), nil
}

// GetGroupCallParticipants 查询群通话成员列表与加入状态（服务端权威数据，并刷新本地缓存）。
func (m *GroupManager) GetGroupCallParticipants(ctx context.Context, callID string) ([]GroupParticipant, error) {
	if callID == "" {
		return nil, fmt.Errorf("%w: callID required", ErrInvalidArgs)
	}
	if m.signaling == nil {
		return nil, fmt.Errorf("%w: group signaling not configured", ErrNotConnected)
	}
	members, err := m.signaling.GetGroupCallParticipants(ctx, callID)
	if err != nil {
		return nil, err
	}
	if gc := m.localOf(callID); gc != nil {
		gc.mergeMembers(members)
	}
	out := make([]GroupParticipant, 0, len(members))
	for _, mem := range members {
		if mem == nil {
			continue
		}
		p := GroupParticipant{
			UserID: mem.UserID, DeviceID: mem.DeviceID, Identity: mem.ParticipantIdentity,
			State:    GroupMemberState(mem.JoinState),
			JoinedAt: millisToTime(mem.JoinedAt), LeftAt: millisToTime(mem.LeftAt),
		}
		p.IsLocal = mem.DeviceID != "" && mem.DeviceID == m.deviceID
		if m.userID != "" {
			p.IsLocal = p.IsLocal && mem.UserID == m.userID
		}
		out = append(out, p)
	}
	return out, nil
}

// ListIncomingGroupCalls 拉取当前用户被邀请且仍在进行的群通话（轮询补偿用）。
func (m *GroupManager) ListIncomingGroupCalls(ctx context.Context) ([]*ServerGroupCall, error) {
	if m.signaling == nil {
		return nil, fmt.Errorf("%w: group signaling not configured", ErrNotConnected)
	}
	return m.signaling.ListIncomingGroupCalls(ctx)
}

// GetGroupCall 返回本地已缓存的群通话快照；未缓存时返回 nil。
func (m *GroupManager) GetGroupCall(callID string) *GroupCallSnapshot {
	gc := m.localOf(callID)
	if gc == nil {
		return nil
	}
	return m.snapshot(gc)
}

// GetActiveGroupCall 返回当前本机参与中的（未结束且本人占名额）群通话快照；没有则返回 nil。
func (m *GroupManager) GetActiveGroupCall() *GroupCallSnapshot {
	m.mu.Lock()
	list := make([]*groupCallLocal, 0, len(m.calls))
	for _, gc := range m.calls {
		list = append(list, gc)
	}
	m.mu.Unlock()
	for _, gc := range list {
		gc.mu.RLock()
		active := GroupCallState(gc.call.State) == GroupCallStateActive && gc.selfState.OccupiesSlot()
		gc.mu.RUnlock()
		if active {
			return m.snapshot(gc)
		}
	}
	return nil
}

func (m *GroupManager) localSelfState(gc *groupCallLocal) GroupMemberState {
	gc.mu.RLock()
	defer gc.mu.RUnlock()
	return gc.selfState
}

func (gc *groupCallLocal) isMediaActive() bool {
	gc.mu.RLock()
	defer gc.mu.RUnlock()
	return gc.mediaState == MediaConnected || gc.mediaState == MediaConnecting || gc.mediaState == MediaReconnecting
}

// ---- 媒体连接 ----

func (m *GroupManager) connectMedia(ctx context.Context, gc *groupCallLocal, join *JoinToken) {
	gc.setMedia(MediaConnecting)
	if m.engine == nil || join == nil {
		gc.setMedia(MediaDisconnected)
		m.events.emit(GroupEvent{
			Type: EventGroupMediaDisconnected, CallID: gc.call.CallID, GroupID: gc.call.GroupID,
			BusinessState: GroupCallState(gc.call.State), SelfState: m.localSelfState(gc),
			MediaState: MediaDisconnected, Reason: "media engine not ready",
		})
		return
	}
	if err := m.engine.Connect(ctx, join); err != nil {
		gc.setMedia(MediaDisconnected)
		m.events.emit(GroupEvent{
			Type: EventGroupMediaDisconnected, CallID: gc.call.CallID, GroupID: gc.call.GroupID,
			BusinessState: GroupCallState(gc.call.State), SelfState: m.localSelfState(gc),
			MediaState: MediaDisconnected, Reason: err.Error(),
		})
		return
	}
	gc.setMedia(MediaConnected)
	gc.mu.Lock()
	gc.join = join
	gc.mu.Unlock()
	m.events.emit(GroupEvent{
		Type: EventGroupMediaConnected, CallID: gc.call.CallID, GroupID: gc.call.GroupID,
		BusinessState: GroupCallState(gc.call.State), SelfState: m.localSelfState(gc),
		MediaState: MediaConnected,
	})
	m.watchTokenExpiry(gc, join)
}

// watchTokenExpiry 在媒体 Token 接近过期时发出 EventGroupTokenExpiring（不改变业务/媒体状态），
// 上层可据此调用 JoinGroupCall 重新签发 Token 或重建媒体连接。
func (m *GroupManager) watchTokenExpiry(gc *groupCallLocal, join *JoinToken) {
	if join == nil || join.ExpiresAt <= 0 {
		return
	}
	m.mu.Lock()
	lead := m.tokenLead
	m.mu.Unlock()
	delay, ok := tokenExpiringDelay(time.Unix(join.ExpiresAt, 0), time.Now(), lead)
	if !ok {
		return
	}
	cancel := make(chan struct{})
	gc.mu.Lock()
	if gc.tokenWatchCancel != nil {
		close(gc.tokenWatchCancel)
	}
	gc.tokenWatchCancel = cancel
	gc.mu.Unlock()
	go func() {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-cancel:
			return
		case <-timer.C:
			gc.mu.RLock()
			same := gc.join != nil && gc.join.ExpiresAt == join.ExpiresAt && gc.join.Token == join.Token &&
				gc.selfState.OccupiesSlot() && GroupCallState(gc.call.State) == GroupCallStateActive
			call := gc.call
			gc.mu.RUnlock()
			if !same {
				return
			}
			m.events.emit(GroupEvent{
				Type: EventGroupTokenExpiring, CallID: call.CallID, GroupID: call.GroupID,
				BusinessState: GroupCallState(call.State), SelfState: m.localSelfState(gc),
				MediaState: gc.mediaStateNow(), TokenExpiresAt: join.ExpiresAt, Reason: "token_expiring",
			})
		}
	}()
}

func (m *GroupManager) disconnectMedia(ctx context.Context, gc *groupCallLocal) {
	m.mu.Lock()
	engine := m.engine
	m.mu.Unlock()
	if engine != nil {
		if err := engine.Disconnect(ctx); err != nil {
			m.events.emit(GroupEvent{
				Type: EventGroupMediaDisconnected, CallID: gc.call.CallID, GroupID: gc.call.GroupID,
				MediaState: MediaDisconnected, Reason: err.Error(),
			})
		}
	}
	gc.setMedia(MediaDisconnected)
}

// onEngineEvent 把平台媒体事件翻译成群通话本地事件。
// 媒体断线/重连不会改变群通话业务状态（仍为 active），只更新 MediaState 并上报服务端进入宽限期或恢复；
// participant_left 也不会结束整场群通话，成员进出以服务端状态与事件为准。
func (m *GroupManager) onEngineEvent(e EngineEvent) {
	gc := m.activeMediaCall()
	if gc == nil {
		return
	}
	gc.mu.RLock()
	call := gc.call
	gc.mu.RUnlock()
	switch e.Kind {
	case "connected":
		gc.setMedia(MediaConnected)
		m.events.emit(GroupEvent{
			Type: EventGroupMediaConnected, CallID: call.CallID, GroupID: call.GroupID,
			BusinessState: GroupCallState(call.State), SelfState: m.localSelfState(gc),
			MediaState: MediaConnected,
		})
	case "disconnected":
		gc.setMedia(MediaDisconnected)
		m.events.emit(GroupEvent{
			Type: EventGroupMediaDisconnected, CallID: call.CallID, GroupID: call.GroupID,
			BusinessState: GroupCallState(call.State), SelfState: m.localSelfState(gc),
			MediaState: MediaDisconnected, Reason: e.Reason,
		})
		go m.reportConnection(call.CallID, ConnectionStateDisconnected)
	case "reconnecting":
		gc.setMedia(MediaReconnecting)
		m.events.emit(GroupEvent{
			Type: EventGroupMediaReconnecting, CallID: call.CallID, GroupID: call.GroupID,
			BusinessState: GroupCallState(call.State), SelfState: m.localSelfState(gc),
			MediaState: MediaReconnecting,
		})
	case "reconnected":
		gc.setMedia(MediaConnected)
		m.events.emit(GroupEvent{
			Type: EventGroupMediaReconnected, CallID: call.CallID, GroupID: call.GroupID,
			BusinessState: GroupCallState(call.State), SelfState: m.localSelfState(gc),
			MediaState: MediaConnected,
		})
		go m.reportConnection(call.CallID, ConnectionStateReconnected)
	case "failed":
		// 媒体重连失败：只更新媒体状态并通知上层，业务状态仍为 active；
		// 上报 disconnected 让服务端进入断线宽限期（占名额），由上层决定重新 JoinGroupCall 恢复。
		gc.setMedia(MediaFailed)
		m.events.emit(GroupEvent{
			Type: EventGroupMediaFailed, CallID: call.CallID, GroupID: call.GroupID,
			BusinessState: GroupCallState(call.State), SelfState: m.localSelfState(gc),
			MediaState: MediaFailed, Reason: e.Reason,
		})
		go m.reportConnection(call.CallID, ConnectionStateDisconnected)
	case "participant_joined":
		if e.Participant != nil {
			uid := m.userOfIdentity(gc, e.Participant.Identity)
			m.events.emit(GroupEvent{
				Type: EventGroupCallPeerParticipantAdd, CallID: call.CallID, GroupID: call.GroupID,
				UserID: uid, DeviceID: e.Participant.DeviceID, BusinessState: GroupCallState(call.State),
				MediaState: gc.mediaStateNow(),
			})
		}
	case "participant_left":
		if e.Participant != nil {
			uid := m.userOfIdentity(gc, e.Participant.Identity)
			m.events.emit(GroupEvent{
				Type: EventGroupCallPeerParticipantDel, CallID: call.CallID, GroupID: call.GroupID,
				UserID: uid, DeviceID: e.Participant.DeviceID, BusinessState: GroupCallState(call.State),
				MediaState: gc.mediaStateNow(),
			})
		}
	case "track_subscribed":
		m.events.emit(GroupEvent{
			Type: EventGroupParticipantTrackSub, CallID: call.CallID, GroupID: call.GroupID,
			MediaState: gc.mediaStateNow(),
		})
	}
}

func (gc *groupCallLocal) mediaStateNow() MediaConnectionState {
	gc.mu.RLock()
	defer gc.mu.RUnlock()
	return gc.mediaState
}

func (m *GroupManager) activeMediaCall() *groupCallLocal {
	m.mu.Lock()
	list := make([]*groupCallLocal, 0, len(m.calls))
	for _, gc := range m.calls {
		list = append(list, gc)
	}
	m.mu.Unlock()
	var fallback *groupCallLocal
	for _, gc := range list {
		gc.mu.RLock()
		st := gc.mediaState
		// 本人仍占名额且业务状态 active 的通话就是当前通话——即使媒体此刻处于 disconnected
		// （断线宽限期内需要继续接收引擎的 reconnected 事件并上报恢复）。
		active := gc.selfState.OccupiesSlot() && GroupCallState(gc.call.State) == GroupCallStateActive
		gc.mu.RUnlock()
		if active {
			return gc
		}
		if (st == MediaConnected || st == MediaConnecting || st == MediaReconnecting) && fallback == nil {
			fallback = gc
		}
	}
	return fallback
}

func (m *GroupManager) userOfIdentity(gc *groupCallLocal, identity string) string {
	gc.mu.RLock()
	defer gc.mu.RUnlock()
	for _, mem := range gc.members {
		if mem.ParticipantIdentity == identity {
			return mem.UserID
		}
	}
	return ""
}

// reportConnection 异步上报媒体断线/重连，让服务端进入宽限期（断线仍占名额）或恢复 joined。
// 宽限期已过时服务端返回 ErrStateConflict/ErrCallTerminated，此时应由上层重新调用 JoinGroupCall。
func (m *GroupManager) reportConnection(callID, state string) {
	if m.signaling == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	sc, _, err := m.signaling.ReportGroupConnection(ctx, callID, m.deviceID, state)
	gc := m.localOf(callID)
	if err != nil {
		reason := err.Error()
		m.events.emit(GroupEvent{
			Type: EventGroupCallStateChanged, CallID: callID,
			DeviceID: m.deviceID, MediaState: nilSafeMedia(gc), Reason: reason,
		})
		return
	}
	if gc != nil {
		gc.mu.Lock()
		gc.call = *sc
		gc.mu.Unlock()
		m.events.emit(GroupEvent{
			Type: EventGroupCallStateChanged, CallID: sc.CallID, GroupID: sc.GroupID,
			BusinessState: GroupCallState(sc.State), SelfState: m.localSelfState(gc),
			MediaState: gc.mediaStateNow(),
		})
	}
}

func nilSafeMedia(gc *groupCallLocal) MediaConnectionState {
	if gc == nil {
		return MediaDisconnected
	}
	return gc.mediaStateNow()
}

// ---- 服务端事件（复用 IM WebSocket BusinessNotification） ----

// HandleBusinessNotification 处理 IM WebSocket 收到的业务通知 detail JSON。
// detail 形如 {"key":"rtc.group_call","data":"<GroupCallEventMessage JSON>"}；
// 不属于群通话的通知返回 false，由调用方继续走原业务通知流程。
func (m *GroupManager) HandleBusinessNotification(detail string) bool {
	var envelope struct {
		Key  string `json:"key"`
		Data string `json:"data"`
	}
	if err := json.Unmarshal([]byte(detail), &envelope); err != nil {
		return false
	}
	if envelope.Key != "rtc.group_call" {
		return false
	}
	var ev GroupCallEventMessage
	if err := json.Unmarshal([]byte(envelope.Data), &ev); err != nil {
		return true
	}
	m.HandleGroupCallEvent(ev)
	return true
}

// HandleGroupCallEvent 应用一条服务端群通话事件：
//   - 按 event_id 去重（重复投递只处理一次）
//   - 更新本地群通话视图（业务状态 / 本人参与状态 / 成员状态）
//   - 映射为 SDK 本地事件并通过 GroupEmitter 分发
//
// 事件丢失时由 GetGroupCallState 从服务端恢复，不依赖事件必达。
func (m *GroupManager) HandleGroupCallEvent(ev GroupCallEventMessage) {
	if ev.EventID != "" && !m.markEventSeen(ev.EventID) {
		return
	}
	localType := mapServerGroupEvent(ev.EventType)
	gc := m.localOf(ev.CallID)
	self := m.user()

	if gc != nil {
		gc.mu.Lock()
		if ev.State != 0 {
			gc.call.State = ev.State
			if GroupCallState(ev.State) == GroupCallStateEnded {
				if ev.Reason != "" {
					gc.call.EndReason = ev.Reason
				}
				// 整场通话结束：本人若仍占名额，参与状态收敛为已离开。
				if gc.selfState.OccupiesSlot() {
					gc.selfState = GroupMemberLeft
				}
			}
		}
		if ev.Participants > 0 {
			gc.call.Participants = ev.Participants
		}
		if ev.MaxParticipants > 0 {
			gc.call.MaxParticipants = ev.MaxParticipants
		}
		if ev.UserID != "" && ev.ParticipantState != 0 && ev.EventType != GroupEventTypeFull {
			mem, ok := gc.members[ev.UserID]
			if !ok {
				mem = &ServerGroupMember{UserID: ev.UserID}
				gc.members[ev.UserID] = mem
			}
			mem.JoinState = int16(ev.ParticipantState)
			if ev.DeviceID != "" {
				mem.DeviceID = ev.DeviceID
			}
			if self != "" && ev.UserID == self {
				gc.selfState = GroupMemberState(ev.ParticipantState)
			}
		}
		gc.mu.Unlock()
	}

	// 通话结束或本人被移除：断开本机仍在连接的媒体；只影响本机，不结束其他成员的业务状态。
	if gc != nil && (localType == EventGroupCallEnded || (localType == EventGroupParticipantRemoved && self != "" && ev.UserID == self)) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		m.disconnectMedia(ctx, gc)
		cancel()
	}

	ge := GroupEvent{
		Type: localType, EventID: ev.EventID, CallID: ev.CallID, GroupID: ev.GroupID,
		UserID: ev.UserID, DeviceID: ev.DeviceID,
		BusinessState: GroupCallState(ev.State), ParticipantState: GroupMemberState(ev.ParticipantState),
		Participants: ev.Participants, MaxParticipants: ev.MaxParticipants, Reason: ev.Reason,
		At: millisToTime(ev.Timestamp),
	}
	if gc != nil {
		gc.mu.RLock()
		ge.BusinessState = GroupCallState(gc.call.State)
		ge.SelfState = gc.selfState
		ge.MediaState = gc.mediaState
		ge.LocalAudio = gc.localAudio
		ge.LocalVideo = gc.localVideo
		if ge.GroupID == "" {
			ge.GroupID = gc.call.GroupID
		}
		gc.mu.RUnlock()
	}
	m.events.emit(ge)
}

func (m *GroupManager) markEventSeen(eventID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.seenEvents[eventID]; ok {
		return false
	}
	m.seenEvents[eventID] = struct{}{}
	m.seenOrder = append(m.seenOrder, eventID)
	if len(m.seenOrder) > groupEventDedupeLimit {
		oldest := m.seenOrder[0]
		m.seenOrder = m.seenOrder[1:]
		delete(m.seenEvents, oldest)
	}
	return true
}

func mapServerGroupEvent(eventType string) EventType {
	switch eventType {
	case GroupEventTypeIncoming:
		return EventGroupCallIncoming
	case GroupEventTypeInvited:
		return EventGroupCallInvited
	case GroupEventTypeAccepted:
		return EventGroupCallAccepted
	case GroupEventTypeRejected:
		return EventGroupCallRejected
	case GroupEventTypeParticipantJoined:
		return EventGroupParticipantJoined
	case GroupEventTypeParticipantLeft:
		return EventGroupParticipantLeft
	case GroupEventTypeParticipantRemove:
		return EventGroupParticipantRemoved
	case GroupEventTypeFull:
		return EventGroupCallFull
	case GroupEventTypeEnded:
		return EventGroupCallEnded
	case GroupEventTypeStateChanged:
		return EventGroupCallStateChanged
	default:
		return EventGroupCallStateChanged
	}
}

// ---- 媒体设备控制（本地设备状态单独记录，不影响业务状态） ----

// LocalDeviceState 是本地音视频设备状态，与业务状态/媒体连接状态分开。
type LocalDeviceState struct {
	MicrophoneEnabled bool
	CameraEnabled     bool
	SpeakerEnabled    bool
	VideoQuality      VideoQuality
}

// LocalDeviceState 返回本地设备状态快照。
func (m *GroupManager) LocalDeviceState() LocalDeviceState {
	m.mu.Lock()
	defer m.mu.Unlock()
	// 优先返回当前活跃群通话缓存的设备状态
	for _, gc := range m.calls {
		gc.mu.RLock()
		st := gc.mediaState
		a, v, s := gc.localAudio, gc.localVideo, gc.localSpeaker
		gc.mu.RUnlock()
		if st == MediaConnected || st == MediaConnecting || st == MediaReconnecting {
			return LocalDeviceState{MicrophoneEnabled: a, CameraEnabled: v, SpeakerEnabled: s}
		}
	}
	return LocalDeviceState{}
}

func (m *GroupManager) mediaEngine() (MediaEngine, error) {
	m.mu.Lock()
	e := m.engine
	m.mu.Unlock()
	if err := ValidateEngine(e); err != nil {
		return nil, err
	}
	return e, nil
}

// SetMicrophoneEnabled 开关本地麦克风，并记录到当前活跃群通话的本地设备状态。
func (m *GroupManager) SetMicrophoneEnabled(ctx context.Context, enabled bool) error {
	e, err := m.mediaEngine()
	if err != nil {
		return err
	}
	if err := e.SetMicrophoneEnabled(ctx, enabled); err != nil {
		return err
	}
	if gc := m.activeMediaCall(); gc != nil {
		gc.mu.Lock()
		gc.localAudio = enabled
		gc.mu.Unlock()
	}
	return nil
}

// SetCameraEnabled 开关本地摄像头，并记录到当前活跃群通话的本地设备状态。
func (m *GroupManager) SetCameraEnabled(ctx context.Context, enabled bool) error {
	e, err := m.mediaEngine()
	if err != nil {
		return err
	}
	if err := e.SetCameraEnabled(ctx, enabled); err != nil {
		return err
	}
	if gc := m.activeMediaCall(); gc != nil {
		gc.mu.Lock()
		gc.localVideo = enabled
		gc.mu.Unlock()
	}
	return nil
}

// SetSpeakerEnabled 开关扬声器。
func (m *GroupManager) SetSpeakerEnabled(ctx context.Context, enabled bool) error {
	e, err := m.mediaEngine()
	if err != nil {
		return err
	}
	if err := e.SetSpeakerEnabled(ctx, enabled); err != nil {
		return err
	}
	if gc := m.activeMediaCall(); gc != nil {
		gc.mu.Lock()
		gc.localSpeaker = enabled
		gc.mu.Unlock()
	}
	return nil
}

// SwitchCamera 切换前后摄像头。
func (m *GroupManager) SwitchCamera(ctx context.Context) error {
	e, err := m.mediaEngine()
	if err != nil {
		return err
	}
	return e.SwitchCamera(ctx)
}

// SetAudioOutputDevice 选择音频输出设备。
func (m *GroupManager) SetAudioOutputDevice(ctx context.Context, deviceID string) error {
	e, err := m.mediaEngine()
	if err != nil {
		return err
	}
	return e.SetAudioOutputDevice(ctx, deviceID)
}

// SetVideoQuality 调整发送视频质量。
func (m *GroupManager) SetVideoQuality(ctx context.Context, quality VideoQuality) error {
	switch quality {
	case VideoQualityLow, VideoQualityMedium, VideoQualityHigh:
	default:
		return fmt.Errorf("%w: unknown video quality %q", ErrIllegalTransition, quality)
	}
	e, err := m.mediaEngine()
	if err != nil {
		return err
	}
	return e.SetVideoQuality(ctx, quality)
}

// MediaDevices 列出可用媒体设备。
func (m *GroupManager) MediaDevices(ctx context.Context) ([]MediaDeviceInfo, error) {
	e, err := m.mediaEngine()
	if err != nil {
		return nil, err
	}
	return e.Devices(ctx)
}

// MediaState 返回 LiveKit 媒体连接状态（独立于群通话业务状态）。
func (m *GroupManager) MediaState() MediaConnectionState {
	if gc := m.activeMediaCall(); gc != nil {
		return gc.mediaStateNow()
	}
	if gc := m.lastTouchedCall(); gc != nil {
		return gc.mediaStateNow()
	}
	return MediaDisconnected
}

func (m *GroupManager) lastTouchedCall() *groupCallLocal {
	m.mu.Lock()
	defer m.mu.Unlock()
	var last *groupCallLocal
	var lastTime int64
	for _, gc := range m.calls {
		gc.mu.RLock()
		t := gc.call.CreatedTime
		gc.mu.RUnlock()
		if t >= lastTime {
			lastTime = t
			last = gc
		}
	}
	return last
}
