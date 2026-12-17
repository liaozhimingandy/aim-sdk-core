package client

import (
	"context"
	"errors"
	"sync"
	"time"

	"aim/aim-sdk-core/aim_sdk_callback"
	"aim/aim-sdk-core/event"
	"aim/aim-sdk-core/rtc"
	"aim/aim-sdk-core/transport"
)

// rtcState 持有一个已绑定登录用户与 token 的 RTC 运行时。
// token 随 IM 登录而来，Logout 时整体丢弃，RTC 不单独做一次鉴权。
type rtcState struct {
	mu          sync.Mutex
	manager     *rtc.Manager
	deviceID    string
	userID      string
	unsubscribe func()
	stopWatch   chan struct{}

	// group 是群通话管理器；rtc 信令实现了 GroupSignaling 时才有值。
	group            *rtc.GroupManager
	unsubscribeGroup func()
	// business 是 IM 业务通知到群通话的路由器，登出时摘除。
	business *groupBusinessBridge
}

// newRTCSignaling shares the client's transport TLS trust configuration.
func (c *Client) newRTCSignaling() rtc.Signaling {
	opts := []rtc.HTTPClientOption{rtc.WithTokenSource(c.auth)}
	if c.cfg.HTTPClient != nil {
		opts = append(opts, rtc.WithHTTPClient(c.cfg.HTTPClient))
	} else if c.cfg.TLSCAPem != "" {
		opts = append(opts, rtc.WithHTTPClient(transport.NewStdHTTPClient(transport.StdOptions{
			Timeout:             20 * time.Second,
			MaxIdleConns:        20,
			MaxIdleConnsPerHost: 10,
			IdleConnTimeout:     90 * time.Second,
			TLSHandshakeTimeout: 5 * time.Second,
			TLSCAPem:            c.cfg.TLSCAPem,
		})))
	}
	return rtc.NewHTTPClient(c.cfg.APIURL, "", opts...)
}

// RTC 是统一客户端里的通话模块门面。
// 业务状态以服务端为准，媒体能力由平台 MediaEngine 实现。
type RTC struct{ c *Client }

// Manager 返回底层 rtc.Manager；未登录时为 nil。
func (r *RTC) Manager() *rtc.Manager {
	r.c.mu.RLock()
	st := r.c.rtc
	r.c.mu.RUnlock()
	if st == nil {
		return nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.manager
}

// Bind 注入平台媒体引擎。可在登录前或登录后调用：
// 登录后注入且当前没有进行中的通话时，会用同一身份重建 Manager。
func (r *RTC) Bind(engine rtc.MediaEngine) error {
	if engine == nil {
		return rtc.ErrEngineNotReady
	}
	r.c.mu.Lock()
	defer r.c.mu.Unlock()
	r.c.rtcCfg.Engine = engine
	if r.c.rtc == nil {
		return nil
	}
	sig := r.c.rtcCfg.Signaling
	if sig == nil {
		sig = r.c.newRTCSignaling()
	}
	old := r.c.rtc
	if old != nil && old.manager != nil && !hasActiveCall(old.manager) && !hasActiveGroupCall(old.group) {
		if old.unsubscribe != nil {
			old.unsubscribe()
		}
		if old.unsubscribeGroup != nil {
			old.unsubscribeGroup()
		}
		old.manager.Reset()
		if old.group != nil {
			old.group.Reset()
		}
		eng := newEngineRouter(engine)
		old.manager = r.c.buildManager(sig, eng)
		if gs, ok := sig.(rtc.GroupSignaling); ok {
			old.group = r.c.buildGroupManager(gs, eng, old.userID)
			old.unsubscribeGroup = r.c.bridgeGroupEvents(old.group)
			if old.business != nil {
				old.business.setGroup(old.group)
			}
		}
	}
	return nil
}

func hasActiveGroupCall(g *rtc.GroupManager) bool {
	if g == nil {
		return false
	}
	return g.GetActiveGroupCall() != nil
}

func hasActiveCall(m *rtc.Manager) bool {
	if m == nil {
		return false
	}
	snap := m.GetActiveCall()
	return snap != nil && snap.State != rtc.StateIdle
}

// startRTC 在登录成功后创建运行时并桥接事件；登录前调用无效。
func (c *Client) startRTC(ctx context.Context, userID string) {
	c.mu.Lock()
	if c.rtc != nil {
		c.mu.Unlock()
		return
	}
	st := &rtcState{deviceID: c.device.ID(), userID: userID, stopWatch: make(chan struct{})}
	c.rtc = st
	sig := c.rtcCfg.Signaling
	if sig == nil {
		sig = c.newRTCSignaling()
	}
	eng := newEngineRouter(c.rtcCfg.Engine)
	st.manager = c.buildManager(sig, eng)
	st.unsubscribe = c.bridgeRTCEvents(st.manager)
	if gs, ok := sig.(rtc.GroupSignaling); ok {
		st.group = c.buildGroupManager(gs, eng, userID)
		st.unsubscribeGroup = c.bridgeGroupEvents(st.group)
	}
	c.mu.Unlock()

	c.attachBusinessRouter(st)
	c.events.Emit(event.Event{Category: event.CategorySDK, Type: "sdk.rtc_ready", Key: userID})
	c.watchIncoming(ctx, st)
}

func (c *Client) buildManager(sig rtc.Signaling, engine rtc.MediaEngine) *rtc.Manager {
	return rtc.NewManager(sig, engine, c.device.ID())
}

func (c *Client) buildGroupManager(sig rtc.GroupSignaling, engine rtc.MediaEngine, userID string) *rtc.GroupManager {
	g := rtc.NewGroupManager(sig, engine, c.device.ID())
	g.SetUserID(userID)
	return g
}

// attachBusinessRouter 把群通话业务通知接入该 Client 自己的 IM 运行时。
// IM 运行时若不支持设置业务监听器（自实现），群通话事件仍可通过
// RTC.HandleGroupBusinessNotification 手动投喂，不会静默丢事件。
func (c *Client) attachBusinessRouter(st *rtcState) {
	if st == nil {
		return
	}
	c.mu.Lock()
	b := c.business
	if b == nil {
		b = &groupBusinessBridge{bus: c.events}
		c.business = b
	}
	c.mu.Unlock()
	b.setGroup(st.group)
	st.mu.Lock()
	st.business = b
	st.mu.Unlock()
	if setter, ok := c.imRuntime.(interface {
		SetBusinessListener(aim_sdk_callback.OnCustomBusinessListener)
	}); ok {
		setter.SetBusinessListener(b)
	}
}

func (c *Client) detachBusinessRouter(st *rtcState) {
	if st == nil {
		return
	}
	c.mu.RLock()
	b := c.business
	c.mu.RUnlock()
	if b != nil {
		// 只摘除群通话路由，保留业务通知桥，避免登出/重登后自定义业务事件丢失。
		b.setGroup(nil)
	}
}

func (c *Client) stopRTC() {
	// 先摘除业务通知路由，避免关闭过程中还有通知进来改状态。
	c.mu.RLock()
	cur := c.rtc
	c.mu.RUnlock()
	if cur != nil {
		c.detachBusinessRouter(cur)
	}
	c.mu.Lock()
	st := c.rtc
	c.rtc = nil
	c.mu.Unlock()
	if st == nil {
		return
	}
	close(st.stopWatch)
	if st.unsubscribe != nil {
		st.unsubscribe()
	}
	if st.unsubscribeGroup != nil {
		st.unsubscribeGroup()
	}
	st.mu.Lock()
	if st.manager != nil {
		st.manager.Reset()
	}
	st.manager = nil
	if st.group != nil {
		st.group.Reset()
	}
	st.group = nil
	st.mu.Unlock()
}

// bridgeRTCEvents 把 rtc 模块事件统一改名为 rtc.* 后发到全局总线。
func (c *Client) bridgeRTCEvents(m *rtc.Manager) func() {
	return subscribeRTCEvents(m, func(e rtc.Event) {
		c.events.Emit(event.Event{
			Category: event.CategoryRTC,
			Type:     "rtc." + string(e.Type),
			Key:      e.CallID,
			Payload:  e,
			At:       e.At,
		})
	})
}

// subscribeRTCEvents 订阅 rtc 事件并返回退订函数。
//
// rtc 的 Emitter.OnAny 在 P7-B 基线版本里没有返回值，在 RTC 后续版本里返回退订函数。
// 这里通过接口断言探测能力：支持退订就返回真实退订句柄，否则退化为“订阅但不退订”（
// 订阅随 Manager 一起被丢弃）。两种 rtc 版本都能编译，且不改变已有行为。
func subscribeRTCEvents(m *rtc.Manager, h rtc.EventHandler) func() {
	if m == nil {
		return func() {}
	}
	if emitter, ok := any(m.Events()).(interface{ OnAny(rtc.EventHandler) func() }); ok {
		return emitter.OnAny(h)
	}
	m.Events().OnAny(h)
	return func() {}
}

// watchIncoming 轮询服务端来电列表，补上没有来电推送时的缺口。
// 同一 call_id 只派发一次，避免监听方重复弹窗。
func (c *Client) watchIncoming(ctx context.Context, st *rtcState) {
	interval := time.Duration(c.rtcCfg.IncomingInterval) * time.Second
	if interval <= 0 {
		interval = 3 * time.Second
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		seen := make(map[string]struct{})
		for {
			select {
			case <-ctx.Done():
				return
			case <-st.stopWatch:
				return
			case <-ticker.C:
				m := c.managerOf(st)
				if m == nil {
					continue
				}
				list, err := m.IncomingCalls(ctx)
				if err == nil {
					for _, call := range list {
						if _, ok := seen[call.CallID]; ok {
							continue
						}
						seen[call.CallID] = struct{}{}
						c.events.Emit(event.Event{
							Category: event.CategoryRTC,
							Type:     "rtc.call.incoming",
							Key:      call.CallID,
							Payload:  call,
						})
					}
				}
				// 主叫/被叫都可能收不到对方挂断的推送：只要本地还有非终态通话，
				// 就按服务端状态对账。已连接状态同样需要，否则远端挂断后收不到 ended。
				// 事件已由 Manager 通过 EventBus 桥接发出，这里不重复派发。
				if snap := m.GetActiveCall(); snap != nil && !snap.State.IsTerminalState() {
					_, _ = m.Reconcile(ctx)
				}
				// 群通话来电轮询补偿：服务端事件可能因断线丢失，按 call 去重后只派发一次。
				if g := c.groupOf(st); g != nil {
					if gCalls, gerr := g.ListIncomingGroupCalls(ctx); gerr == nil {
						for _, call := range gCalls {
							key := "group:" + call.CallID
							if _, ok := seen[key]; ok {
								continue
							}
							seen[key] = struct{}{}
							c.events.Emit(event.Event{
								Category: event.CategoryRTC,
								Type:     "rtc.group.call.incoming",
								Key:      call.CallID,
								Payload:  call,
							})
						}
					}
				}
			}
		}
	}()
}

func (c *Client) managerOf(st *rtcState) *rtc.Manager {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.manager
}

func (c *Client) groupOf(st *rtcState) *rtc.GroupManager {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.group
}

// ---- 面向上层的通话 API：全部转发到 rtc.Manager，保证只有一套状态机 ----

func (r *RTC) StartCall(ctx context.Context, calleeID string, callType rtc.CallType) (*rtc.Snapshot, error) {
	m, err := r.require()
	if err != nil {
		return nil, err
	}
	// 一个平台媒体引擎同一时刻只能连一个 Room：群通话进行中不允许再发起一对一。
	if g := r.groupActive(); g != nil {
		return nil, rtc.ErrCallBusy
	}
	return m.StartCall(ctx, calleeID, callType)
}

func (r *RTC) AcceptCall(ctx context.Context, callID string) (*rtc.Snapshot, error) {
	m, err := r.require()
	if err != nil {
		return nil, err
	}
	return m.AcceptCall(ctx, callID)
}

func (r *RTC) RejectCall(ctx context.Context, callID, reason string) (*rtc.Snapshot, error) {
	m, err := r.require()
	if err != nil {
		return nil, err
	}
	return m.RejectCall(ctx, callID, reason)
}

func (r *RTC) CancelCall(ctx context.Context, callID string) (*rtc.Snapshot, error) {
	m, err := r.require()
	if err != nil {
		return nil, err
	}
	return m.CancelCall(ctx, callID)
}

func (r *RTC) EndCall(ctx context.Context, callID, reason string) (*rtc.Snapshot, error) {
	m, err := r.require()
	if err != nil {
		return nil, err
	}
	snap, err := m.EndCall(ctx, callID, reason)
	if err == nil || !errors.Is(err, rtc.ErrNoActiveCall) {
		return snap, err
	}
	// 本地没有该通话视图（重启、多设备登录）时，仍然按 call_id 结束服务端通话。
	// 该能力由 rtc 的 EndCallRemote 提供（P7-B 基线版本尚未包含）：支持时透传，
	// 不支持时保留原始错误，不伪造结果。
	if remote, ok := any(m).(interface {
		EndCallRemote(context.Context, string, string) (*rtc.Snapshot, error)
	}); ok {
		return remote.EndCallRemote(ctx, callID, reason)
	}
	return snap, err
}

func (r *RTC) GetCallState(ctx context.Context, callID string) (*rtc.ServerCall, error) {
	m, err := r.require()
	if err != nil {
		return nil, err
	}
	return m.GetCallState(ctx, callID)
}

func (r *RTC) IncomingCalls(ctx context.Context) ([]*rtc.ServerCall, error) {
	m, err := r.require()
	if err != nil {
		return nil, err
	}
	return m.IncomingCalls(ctx)
}

func (r *RTC) ActiveCall() *rtc.Snapshot {
	if m := r.Manager(); m != nil {
		return m.GetActiveCall()
	}
	return nil
}

func (r *RTC) Participants() []rtc.Participant {
	if m := r.Manager(); m != nil {
		return m.GetParticipants()
	}
	return nil
}

// SetMicrophoneEnabled 开关麦克风。当前有进行中的群通话时作用于群通话，否则作用于一对一通话。
func (r *RTC) SetMicrophoneEnabled(ctx context.Context, enabled bool) error {
	if g := r.groupActive(); g != nil {
		return g.SetMicrophoneEnabled(ctx, enabled)
	}
	m, err := r.require()
	if err != nil {
		return err
	}
	return m.SetMicrophoneEnabled(ctx, enabled)
}

// SetCameraEnabled 开关摄像头（路由规则同麦克风）。
func (r *RTC) SetCameraEnabled(ctx context.Context, enabled bool) error {
	if g := r.groupActive(); g != nil {
		return g.SetCameraEnabled(ctx, enabled)
	}
	m, err := r.require()
	if err != nil {
		return err
	}
	return m.SetCameraEnabled(ctx, enabled)
}

// SetSpeakerEnabled 开关扬声器（路由规则同麦克风）。
func (r *RTC) SetSpeakerEnabled(ctx context.Context, enabled bool) error {
	if g := r.groupActive(); g != nil {
		return g.SetSpeakerEnabled(ctx, enabled)
	}
	m, err := r.require()
	if err != nil {
		return err
	}
	return m.SetSpeakerEnabled(ctx, enabled)
}

// SwitchCamera 切换前后摄像头（路由规则同麦克风）。
func (r *RTC) SwitchCamera(ctx context.Context) error {
	if g := r.groupActive(); g != nil {
		return g.SwitchCamera(ctx)
	}
	m, err := r.require()
	if err != nil {
		return err
	}
	return m.SwitchCamera(ctx)
}

// SetVideoQuality 调整发送视频质量（路由规则同麦克风）。
func (r *RTC) SetVideoQuality(ctx context.Context, q rtc.VideoQuality) error {
	if g := r.groupActive(); g != nil {
		return g.SetVideoQuality(ctx, q)
	}
	m, err := r.require()
	if err != nil {
		return err
	}
	return m.SetVideoQuality(ctx, q)
}

// MediaDevices 列出可用媒体设备（路由规则同麦克风）。
func (r *RTC) MediaDevices(ctx context.Context) ([]rtc.MediaDeviceInfo, error) {
	if g := r.groupActive(); g != nil {
		return g.MediaDevices(ctx)
	}
	m, err := r.require()
	if err != nil {
		return nil, err
	}
	return m.GetMediaDevices(ctx)
}

// MediaState 返回媒体连接状态：群通话进行中返回群通话媒体状态，否则返回一对一媒体状态。
func (r *RTC) MediaState() rtc.MediaConnectionState {
	if g := r.groupActive(); g != nil {
		return g.MediaState()
	}
	if m := r.Manager(); m != nil {
		return m.GetMediaConnectionState()
	}
	return rtc.MediaDisconnected
}

// 群通话门面见 client/rtc_group.go（P7-C 接入，依赖 rtc.GroupManager/GroupSignaling）。

func (r *RTC) require() (*rtc.Manager, error) {
	if !r.c.isInitialized() {
		return nil, ErrNotInitialized
	}
	if m := r.Manager(); m != nil {
		return m, nil
	}
	return nil, ErrNotLoggedIn
}
