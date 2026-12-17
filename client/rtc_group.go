package client

import (
	"context"
	"sync"

	"aim/aim-sdk-core/aim_sdk_callback"
	"aim/aim-sdk-core/event"
	"aim/aim-sdk-core/rtc"
)

// engineRouter 让一个平台 MediaEngine 同时服务 1:1 与群通话两个 Manager。
//
// 平台引擎只有一个 SetEventHandler 槽位：若两个 Manager 各自调用，后建的那个会把
// 前一个的处理器覆盖掉，表现为「一对一通话收不到媒体事件」。这里把平台引擎的
// 处理器固定成一个路由器，再把事件按构造顺序分发给两个 Manager。
// 每次随身份重建 Manager 时创建新的路由器，旧处理器不会残留。
type engineRouter struct {
	rtc.MediaEngine

	mu       sync.RWMutex
	handlers []func(rtc.EngineEvent)
}

// newEngineRouter 在平台没有注入媒体引擎时返回真正的 nil 接口值，
// 不能返回「包裹 nil 的 router」，否则 rtc.ValidateEngine 会把非空接口当作可用引擎。
func newEngineRouter(engine rtc.MediaEngine) rtc.MediaEngine {
	if engine == nil {
		return nil
	}
	r := &engineRouter{MediaEngine: engine}
	r.MediaEngine.SetEventHandler(r.dispatch)
	return r
}

// SetEventHandler 记录一个 Manager 的处理器，并保证平台引擎的槽位始终是路由器。
func (r *engineRouter) SetEventHandler(h func(rtc.EngineEvent)) {
	if r == nil || h == nil {
		return
	}
	r.mu.Lock()
	r.handlers = append(r.handlers, h)
	r.mu.Unlock()
	r.MediaEngine.SetEventHandler(r.dispatch)
}

func (r *engineRouter) dispatch(e rtc.EngineEvent) {
	if r == nil {
		return
	}
	r.mu.RLock()
	handlers := make([]func(rtc.EngineEvent), len(r.handlers))
	copy(handlers, r.handlers)
	r.mu.RUnlock()
	for _, h := range handlers {
		h(e)
	}
}

// groupBusinessBridge 把 IM WebSocket 的业务通知路由给群通话管理器。
//
// 群通话事件复用 IM 通道下发（BusinessNotification.detail.key = "rtc.group_call"）。
// 只有群通话通知被管理器消费，其余通知继续交给业务方自己的监听器，
// 因此注册本桥接不会吞掉宿主应用的业务通知。
type groupBusinessBridge struct {
	mu    sync.RWMutex
	group *rtc.GroupManager
	user  aim_sdk_callback.OnCustomBusinessListener
	bus   *event.Bus
}

func (b *groupBusinessBridge) setGroup(g *rtc.GroupManager) {
	b.mu.Lock()
	b.group = g
	b.mu.Unlock()
}

func (b *groupBusinessBridge) setUser(u aim_sdk_callback.OnCustomBusinessListener) {
	b.mu.Lock()
	b.user = u
	b.mu.Unlock()
}

func (b *groupBusinessBridge) OnRecvCustomBusinessMessage(detail string) {
	if detail == "" {
		return
	}
	b.mu.RLock()
	g := b.group
	u := b.user
	bus := b.bus
	b.mu.RUnlock()
	if bus != nil {
		bus.Emit(event.Event{
			Category: event.CategoryIM,
			Type:     "im.business.message_received",
			Payload:  rawOrString(detail),
		})
	}
	if g != nil && g.HandleBusinessNotification(detail) {
		return
	}
	if u != nil {
		u.OnRecvCustomBusinessMessage(detail)
	}
}

// bridgeGroupEvents 把群通话事件改名为 rtc.group.* 后发到统一事件总线。
// Key 使用 CallID，便于订阅方按通话过滤，避免多场群通话事件串台。
func (c *Client) bridgeGroupEvents(m *rtc.GroupManager) func() {
	if m == nil {
		return func() {}
	}
	return m.Events().OnAny(func(e rtc.GroupEvent) {
		c.events.Emit(event.Event{
			Category: event.CategoryRTC,
			Type:     "rtc." + string(e.Type),
			Key:      e.CallID,
			Payload:  e,
			At:       e.At,
		})
	})
}

// ---- 群通话门面：全部转发到 rtc.GroupManager，与一对一通话共用同一套身份/设备/Token ----

// GroupManager 返回底层群通话管理器；未登录或未启用 RTC 时为 nil。
func (r *RTC) GroupManager() *rtc.GroupManager {
	r.c.mu.RLock()
	st := r.c.rtc
	r.c.mu.RUnlock()
	if st == nil {
		return nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.group
}

func (r *RTC) requireGroup() (*rtc.GroupManager, error) {
	if !r.c.isInitialized() {
		return nil, ErrNotInitialized
	}
	if g := r.GroupManager(); g != nil {
		return g, nil
	}
	return nil, rtc.ErrNotConnected
}

// groupActive 返回当前有进行中群通话的管理器；没有则返回 nil。
func (r *RTC) groupActive() *rtc.GroupManager {
	g := r.GroupManager()
	if g == nil {
		return nil
	}
	if g.GetActiveGroupCall() == nil {
		return nil
	}
	return g
}

// StartGroupAudioCall 在群聊中发起群语音通话（发起者计入 9 人名额）。
func (r *RTC) StartGroupAudioCall(ctx context.Context, groupID string, inviteUserIDs ...string) (*rtc.GroupCallSnapshot, error) {
	g, err := r.requireGroup()
	if err != nil {
		return nil, err
	}
	if r.oneToOneActive() {
		return nil, rtc.ErrCallBusy
	}
	return g.StartGroupAudioCall(ctx, groupID, inviteUserIDs...)
}

// StartGroupVideoCall 在群聊中发起群视频通话。
func (r *RTC) StartGroupVideoCall(ctx context.Context, groupID string, inviteUserIDs ...string) (*rtc.GroupCallSnapshot, error) {
	g, err := r.requireGroup()
	if err != nil {
		return nil, err
	}
	if r.oneToOneActive() {
		return nil, rtc.ErrCallBusy
	}
	return g.StartGroupVideoCall(ctx, groupID, inviteUserIDs...)
}

// oneToOneActive 表示本机有一通尚未结束的一对一通话。
// 平台媒体引擎同时只能连一个 Room，因此群通话加入媒体前必须先确认它空闲。
func (r *RTC) oneToOneActive() bool {
	m := r.Manager()
	if m == nil {
		return false
	}
	snap := m.GetActiveCall()
	return snap != nil && !snap.State.IsTerminalState()
}

// InviteGroupParticipants 邀请群成员加入进行中的群通话（被邀请但未接听不占名额）。
func (r *RTC) InviteGroupParticipants(ctx context.Context, callID string, userIDs ...string) ([]*rtc.ServerGroupMember, error) {
	g, err := r.requireGroup()
	if err != nil {
		return nil, err
	}
	return g.InviteGroupParticipants(ctx, callID, userIDs...)
}

// AcceptGroupCall 接听群通话邀请（不占名额，真正占位由 JoinGroupCall 原子完成）。
func (r *RTC) AcceptGroupCall(ctx context.Context, callID string) (*rtc.GroupCallSnapshot, error) {
	g, err := r.requireGroup()
	if err != nil {
		return nil, err
	}
	return g.AcceptGroupCall(ctx, callID)
}

// RejectGroupCall 拒绝群通话邀请。
func (r *RTC) RejectGroupCall(ctx context.Context, callID, reason string) (*rtc.GroupCallSnapshot, error) {
	g, err := r.requireGroup()
	if err != nil {
		return nil, err
	}
	return g.RejectGroupCall(ctx, callID, reason)
}

// JoinGroupCall 加入群通话媒体房间。服务端原子占位并强制 9 人上限。
func (r *RTC) JoinGroupCall(ctx context.Context, callID string) (*rtc.GroupCallSnapshot, error) {
	g, err := r.requireGroup()
	if err != nil {
		return nil, err
	}
	if r.oneToOneActive() {
		return nil, rtc.ErrCallBusy
	}
	return g.JoinGroupCall(ctx, callID)
}

// LeaveGroupCall 离开群通话并释放本人名额。
func (r *RTC) LeaveGroupCall(ctx context.Context, callID, reason string) (*rtc.GroupCallSnapshot, error) {
	g, err := r.requireGroup()
	if err != nil {
		return nil, err
	}
	return g.LeaveGroupCall(ctx, callID, reason)
}

// EndGroupCall 结束整场群通话（发起者/群主/管理员）。
func (r *RTC) EndGroupCall(ctx context.Context, callID, reason string) (*rtc.GroupCallSnapshot, error) {
	g, err := r.requireGroup()
	if err != nil {
		return nil, err
	}
	return g.EndGroupCall(ctx, callID, reason)
}

// RemoveGroupCallMember 把指定成员移出群通话。
func (r *RTC) RemoveGroupCallMember(ctx context.Context, callID, targetUserID, reason string) (*rtc.GroupCallSnapshot, error) {
	g, err := r.requireGroup()
	if err != nil {
		return nil, err
	}
	return g.RemoveGroupCallMember(ctx, callID, targetUserID, reason)
}

// GetGroupCallState 从服务端恢复群通话权威状态（事件丢失时的兜底）。
func (r *RTC) GetGroupCallState(ctx context.Context, callID string) (*rtc.GroupCallSnapshot, error) {
	g, err := r.requireGroup()
	if err != nil {
		return nil, err
	}
	return g.GetGroupCallState(ctx, callID)
}

// GroupCallParticipants 返回已占名额的群通话成员。
func (r *RTC) GroupCallParticipants(ctx context.Context, callID string) ([]rtc.GroupParticipant, error) {
	g, err := r.requireGroup()
	if err != nil {
		return nil, err
	}
	return g.GetGroupCallParticipants(ctx, callID)
}

// ActiveGroupCall 返回当前进行中的群通话本地快照；没有则为 nil。
func (r *RTC) ActiveGroupCall() *rtc.GroupCallSnapshot {
	if g := r.GroupManager(); g != nil {
		return g.GetActiveGroupCall()
	}
	return nil
}

// GroupCallSnapshot 返回指定群通话的本地快照（不访问服务端）。
func (r *RTC) GroupCallSnapshot(callID string) *rtc.GroupCallSnapshot {
	if g := r.GroupManager(); g != nil {
		return g.GetGroupCall(callID)
	}
	return nil
}

// IncomingGroupCalls 拉取本机待接听的群通话。
func (r *RTC) IncomingGroupCalls(ctx context.Context) ([]*rtc.ServerGroupCall, error) {
	g, err := r.requireGroup()
	if err != nil {
		return nil, err
	}
	return g.ListIncomingGroupCalls(ctx)
}

// GroupMediaState 返回群通话媒体连接状态（与业务状态分开）。
func (r *RTC) GroupMediaState() rtc.MediaConnectionState {
	if g := r.GroupManager(); g != nil {
		return g.MediaState()
	}
	return rtc.MediaDisconnected
}

// HandleGroupBusinessNotification 把一条 IM 业务通知交给群通话管理器；
// 返回 true 表示该通知已被群通话消费，宿主无需再处理。
func (r *RTC) HandleGroupBusinessNotification(detail string) bool {
	if g := r.GroupManager(); g != nil {
		return g.HandleBusinessNotification(detail)
	}
	return false
}
