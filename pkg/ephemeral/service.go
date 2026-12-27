package ephemeral

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/aim-im/aim-tools/log"
)

// 事件类型。平台端只按 type 分流，不需要再区分「是分钟级还是秒级」之类的业务细节。
const (
	EventPolicyUpdated     = "policy.updated"
	EventLifecyclePending  = "lifecycle.pending"  // 已下发快照但还没开始计时（after_read 未读）
	EventLifecycleStarted  = "lifecycle.started"  // 倒计时开始（服务端给了权威 expire_at）
	EventLifecycleExpiring = "lifecycle.expiring" // 即将过期（本地提醒用，≤10s）
	EventLifecycleExpired  = "lifecycle.expired"  // 已到期（展示层遮罩正文）
	EventLifecyclePurged   = "lifecycle.purged"   // 服务端确认正文已清除，本地同步清除
	EventViewOnceOpened    = "view_once.opened"   // 一次性查看授权成功
	EventViewOnceRejected  = "view_once.rejected" // 服务端拒绝（已消费 / 已过期 / 无权限）
	EventViewOnceConsumed  = "view_once.consumed" // 本地判定该消息已消费，不可再打开
)

// Event 是所有生命周期事件的统一载体，序列化成 JSON 字符串后交给平台端。
type Event struct {
	Type            string   `json:"type"`
	ConversationID  string   `json:"conversation_id"`
	MessageID       string   `json:"message_id,omitempty"`
	MessageIDs      []string `json:"message_ids,omitempty"`
	Mode            string   `json:"mode,omitempty"`
	DurationSeconds int32    `json:"duration_seconds,omitempty"`
	PolicyVersion   int32    `json:"policy_version,omitempty"`
	State           string   `json:"state,omitempty"`
	Status          string   `json:"status,omitempty"`
	ExpireAtMs      int64    `json:"expire_at_ms,omitempty"`
	ViewOnce        bool     `json:"view_once,omitempty"`
	EventTimeMs     int64    `json:"event_time_ms"`
	ServerTimeMs    int64    `json:"server_time_ms,omitempty"`
}

// Listener 是平台端订阅生命周期事件的唯一入口。
// 走 SDK 既有 listener 注册机制（aim_sdk.SetEphemeralListener），不另建通知通道。
type Listener interface {
	OnEphemeralEvent(eventJSON string)
}

// MessageRef 是「一条消息里与生命周期相关的最小信息」，由消息收发链路在落库后喂进来。
type MessageRef struct {
	ConversationID string
	MessageID      string
	ContentType    int32
	Ex             string
}

// Policy 是会话策略的对外视图。
type Policy struct {
	ConversationID  string `json:"conversation_id"`
	Mode            string `json:"mode"`
	DurationSeconds int32  `json:"duration_seconds"`
	PolicyVersion   int32  `json:"policy_version"`
	UpdatedBy       string `json:"updated_by,omitempty"`
	UpdatedAtMs     int64  `json:"updated_at_ms,omitempty"`
	ServerTimeMs    int64  `json:"server_time_ms,omitempty"`
	State           string `json:"state"`
	FromCache       bool   `json:"from_cache,omitempty"`
}

// MessageExpiration 是单条消息生命周期的对外视图（平台端展示倒计时用这个）。
type MessageExpiration struct {
	MessageID       string             `json:"message_id"`
	ConversationID  string             `json:"conversation_id"`
	Snapshot        *LifecycleSnapshot `json:"snapshot,omitempty"`
	State           string             `json:"state"`
	Status          string             `json:"status,omitempty"`
	Mode            string             `json:"mode,omitempty"`
	ViewOnce        bool               `json:"view_once"`
	ExpireAtMs      int64              `json:"expire_at_ms,omitempty"`
	ReadAtMs        int64              `json:"read_at_ms,omitempty"`
	RemainingMs     int64              `json:"remaining_ms"`
	BodyPurged      bool               `json:"body_purged"`
	AllowView       bool               `json:"allow_view"`
	Consumed        bool               `json:"consumed"`
	ServerTimeMs    int64              `json:"server_time_ms,omitempty"`
	ServerTimeDrift int64              `json:"server_time_drift_ms,omitempty"`
}

// ViewOnceEntry 对应服务端 view_once_status 返回的 views[]。
type ViewOnceEntry struct {
	MessageID      string        `json:"message_id"`
	ConversationID string        `json:"conversation_id"`
	UserID         string        `json:"user_id"`
	OpenedAt       LifecycleTime `json:"opened_at"`
	ExpiresAt      LifecycleTime `json:"expires_at"`
	AccessStatus   string        `json:"access_status"`
	RevokedAt      LifecycleTime `json:"revoked_at,omitempty"`
}

// ViewOnceOpenResult 是一次性查看授权成功后的结果。
//
// 安全边界：Content 只在内存里存活于本次调用栈内，Service 不会把它写进本地消息库、
// 日志或缓存；平台端拿到后应尽快交给播放/渲染层并丢弃引用。
type ViewOnceOpenResult struct {
	MessageID      string `json:"message_id"`
	ConversationID string `json:"conversation_id"`
	Content        string `json:"content"`
	OpenedAtMs     int64  `json:"opened_at_ms"`
	ExpiresAtMs    int64  `json:"expires_at_ms"`
	SenderView     bool   `json:"sender_view"`
	ServerTimeMs   int64  `json:"server_time_ms"`
}

// ViewOnceStatus 是 view_once_status 的 SDK 视图。
type ViewOnceStatus struct {
	MessageID      string          `json:"message_id"`
	ConversationID string          `json:"conversation_id"`
	Opened         bool            `json:"opened"`
	Consumed       bool            `json:"consumed"`
	Expired        bool            `json:"expired"`
	AllowView      bool            `json:"allow_view"`
	AccessStatus   string          `json:"access_status,omitempty"`
	OpenedAtMs     int64           `json:"opened_at_ms,omitempty"`
	ExpiresAtMs    int64           `json:"expires_at_ms,omitempty"`
	ServerTimeMs   int64           `json:"server_time_ms,omitempty"`
	Views          []ViewOnceEntry `json:"views"`
}

// NotificationTips 是 2103/2104 通知里 ephemeralTips 的结构（全 snake_case）。
type NotificationTips struct {
	Type            string   `json:"type"`
	ConversationID  string   `json:"conversation_id"`
	MessageIDs      []string `json:"message_ids,omitempty"`
	Mode            string   `json:"mode,omitempty"`
	DurationSeconds int32    `json:"duration_seconds,omitempty"`
	PolicyVersion   int32    `json:"policy_version,omitempty"`
	ReaderUserID    string   `json:"reader_user_id,omitempty"`
	OperatorUserID  string   `json:"operator_user_id,omitempty"`
	ExpireAtMs      int64    `json:"expire_at,omitempty"`
	Status          string   `json:"status,omitempty"`
	EventTimeMs     int64    `json:"event_time,omitempty"`
}

// Remote 是服务端 6 个接口的 SDK 侧抽象。
// 由 internal/conversation_msg 用 pkg/api 的实现注入，本包不直接依赖 HTTP 层。
type Remote interface {
	GetPolicy(ctx context.Context, conversationID string) (*Policy, int64, error)
	SetPolicy(ctx context.Context, conversationID, mode string, durationSeconds int32) (*Policy, int64, error)
	Read(ctx context.Context, conversationID string, messageIDs []string) (map[string]*LifecycleSnapshot, int64, error)
	GetStatus(ctx context.Context, conversationID string, messageIDs []string) (map[string]*LifecycleSnapshot, int64, error)
	OpenViewOnce(ctx context.Context, conversationID, messageID string) (*ViewOnceOpenResult, error)
	ViewOnceStatus(ctx context.Context, conversationID, messageID string) ([]ViewOnceEntry, int64, error)
}

// MessageAdapter 由消息模块实现：真正清正文、清附件缓存的地方。
// Service 只决定「什么时候清」，不直接碰 SQLite 与文件系统。
type MessageAdapter interface {
	// PurgeMessageBody 清空正文与敏感扩展，只保留生命周期快照；
	// 消息行、seq、content_type、发送者必须保留，保证历史分页与列表排序不受影响。
	PurgeMessageBody(ctx context.Context, conversationID, messageID string, snapshot *LifecycleSnapshot) error
	// PurgeMessageMedia 清理该消息在本地磁盘上的图片/视频/语音/文件/缩略图缓存。
	PurgeMessageMedia(ctx context.Context, conversationID, messageID string) error
}

// Options 是 Service 的构造参数。
type Options struct {
	Client      Remote
	Store       Store
	Adapter     MessageAdapter
	Listener    func() Listener
	LoginUserID string
	// SweepInterval 默认 30s；同一个 goroutine 批量扫描，不为每条消息建 timer。
	SweepInterval time.Duration
	// DueBatch 单次扫描最多处理的到期记录数（默认 200）。
	DueBatch int
	NowFn    func() time.Time
}

// Service 是 SDK 内唯一的生命周期实现，Android/iOS/Web 都通过它工作。
type Service struct {
	client   Remote
	store    Store
	adapter  MessageAdapter
	listener func() Listener
	loginID  string

	sweepInterval time.Duration
	dueBatch      int
	nowFn         func() time.Time

	mu           sync.Mutex
	readReported map[string]struct{} // convID|messageID -> 已上报过首次阅读
	readPending  map[string][]string // convID -> 待重试的 messageID
	inflight     map[string]chan struct{}

	cancel context.CancelFunc
	done   chan struct{}
	closed bool
}

// NewService 构造 Service。Store 为空时退化为 MemoryStore（wasm/测试），并打印一次告警。
func NewService(opts Options) *Service {
	store := opts.Store
	if store == nil {
		store = NewMemoryStore()
		log.ZWarn(context.Background(), "ephemeral: no persistent store, falling back to memory (no cross-restart persistence)", nil)
	}
	interval := opts.SweepInterval
	if interval < 5*time.Second {
		interval = 30 * time.Second
	}
	batch := opts.DueBatch
	if batch <= 0 {
		batch = 200
	}
	nowFn := opts.NowFn
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Service{
		client:        opts.Client,
		store:         store,
		adapter:       opts.Adapter,
		listener:      opts.Listener,
		loginID:       opts.LoginUserID,
		sweepInterval: interval,
		dueBatch:      batch,
		nowFn:         nowFn,
		readReported:  map[string]struct{}{},
		readPending:   map[string][]string{},
		inflight:      map[string]chan struct{}{},
		done:          make(chan struct{}),
	}
}

// Store 暴露底层索引（供上层做本地查询/诊断）。
func (s *Service) Store() Store { return s.store }

// SetListener 替换事件监听器提供者（登录期由 SDK 注入，登出后置空即可）。
func (s *Service) SetListener(fn func() Listener) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.listener = fn
	s.mu.Unlock()
}

// Start 启动统一的后台清理循环（一个 goroutine，批量扫描，退出即回收）。
func (s *Service) Start(ctx context.Context) {
	if s == nil || s.closed {
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	if s.cancel != nil {
		s.mu.Unlock()
		cancel()
		return
	}
	s.cancel = cancel
	s.mu.Unlock()

	go func() {
		defer close(s.done)
		// 冷启动/登录后立即补偿一次：App 关闭期间到期的消息在这里对齐。
		if n, err := s.SweepOnce(runCtx); err != nil {
			log.ZWarn(runCtx, "ephemeral startup sweep failed", err)
		} else if n > 0 {
			log.ZInfo(runCtx, "ephemeral startup sweep done", "count", n)
		}
		ticker := time.NewTicker(s.sweepInterval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				if _, err := s.SweepOnce(runCtx); err != nil {
					log.ZWarn(runCtx, "ephemeral sweep failed", err)
				}
			}
		}
	}()
}

// Stop 停止后台循环（退出登录/切换账号时必须调用）。
func (s *Service) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	cancel := s.cancel
	s.cancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
		<-s.done
	}
}

func (s *Service) emit(ev Event) {
	if s == nil || s.listener == nil {
		return
	}
	l := s.listener()
	if l == nil {
		return
	}
	if ev.EventTimeMs == 0 {
		ev.EventTimeMs = s.nowFn().UnixMilli()
	}
	b, err := json.Marshal(ev)
	if err != nil {
		return
	}
	// 事件里只有 id 和状态，不含正文；直接交给平台端。
	l.OnEphemeralEvent(string(b))
}

// ApplyMessages 在消息落库后调用：把服务端快照固化成本地索引并发出状态事件。
// 幂等：同一条消息重复同步（分页、重连、多设备）不会重复触发开始计时事件。
func (s *Service) ApplyMessages(ctx context.Context, msgs []MessageRef) {
	now := s.nowFn()
	for _, m := range msgs {
		if strings.TrimSpace(m.ConversationID) == "" || strings.TrimSpace(m.MessageID) == "" {
			continue
		}
		snap := ExtractLifecycleFromEx(m.Ex)
		if snap == nil {
			continue // 普通消息：不建索引，永不计时
		}
		old, err := s.store.GetLifecycle(ctx, m.MessageID)
		if err != nil {
			log.ZWarn(ctx, "ephemeral get lifecycle failed", err, "messageID", m.MessageID)
		}
		prevState := StateNormal
		if old != nil {
			prevState = recordState(old, now)
		}
		rec := &Record{
			MessageID:       m.MessageID,
			ConversationID:  m.ConversationID,
			Mode:            snap.Mode,
			DurationSeconds: snap.DurationSeconds,
			PolicyVersion:   snap.PolicyVersion,
			ViewOnce:        snap.ViewOnce,
			Status:          snap.Status,
			ExpireAtMs:      msOrZero(snap.ExpireAt.Time),
			ReadAtMs:        msOrZero(snap.ReadAt.Time),
			UpdatedAtMs:     now.UnixMilli(),
		}
		if old != nil {
			rec.Consumed = old.Consumed
			rec.Purged = old.Purged
			// 服务端快照没有 expire_at 但本地已有（首次阅读已开始计时）时，保留本地已知的权威时间，
			// 避免历史分页把倒计时「打回去」。
			if rec.ExpireAtMs == 0 && old.ExpireAtMs != 0 && old.Status == StatusActive {
				rec.ExpireAtMs = old.ExpireAtMs
			}
			if rec.ReadAtMs == 0 {
				rec.ReadAtMs = old.ReadAtMs
			}
		}
		if err := s.store.UpsertLifecycle(ctx, rec); err != nil {
			log.ZWarn(ctx, "ephemeral upsert lifecycle failed", err, "messageID", m.MessageID)
			continue
		}
		state := recordState(rec, now)
		if state == prevState {
			continue
		}
		switch state {
		case StatePending:
			s.emit(Event{Type: EventLifecyclePending, ConversationID: m.ConversationID, MessageID: m.MessageID,
				Mode: rec.Mode, DurationSeconds: rec.DurationSeconds, PolicyVersion: rec.PolicyVersion,
				State: state, Status: rec.Status, ViewOnce: rec.ViewOnce})
		case StateActive:
			if prevState == StatePending || prevState == StateNormal {
				s.emit(Event{Type: EventLifecycleStarted, ConversationID: m.ConversationID, MessageID: m.MessageID,
					Mode: rec.Mode, DurationSeconds: rec.DurationSeconds, PolicyVersion: rec.PolicyVersion,
					State: state, Status: rec.Status, ExpireAtMs: rec.ExpireAtMs, ViewOnce: rec.ViewOnce})
			}
		}
	}
}

// OnNotification 处理 2103 / 2104 瞬态通知。
// 事件可能重复、也可能乱序：以 event_time 与不可逆状态（purged/consumed）为准。
func (s *Service) OnNotification(ctx context.Context, tips *NotificationTips) error {
	if tips == nil || strings.TrimSpace(tips.ConversationID) == "" {
		return nil
	}
	switch tips.Type {
	case "policy_updated":
		s.savePolicy(ctx, &PolicyRecord{
			ConversationID:  tips.ConversationID,
			Mode:            tips.Mode,
			DurationSeconds: tips.DurationSeconds,
			PolicyVersion:   tips.PolicyVersion,
			UpdatedBy:       tips.OperatorUserID,
			UpdatedAtMs:     tips.EventTimeMs,
			ServerTimeMs:    tips.EventTimeMs,
		})
		p, _ := s.store.GetPolicy(ctx, tips.ConversationID)
		s.emit(Event{Type: EventPolicyUpdated, ConversationID: tips.ConversationID, Mode: tips.Mode,
			DurationSeconds: tips.DurationSeconds, PolicyVersion: tips.PolicyVersion,
			EventTimeMs: tips.EventTimeMs})
		_ = p
		return nil
	case "read_started":
		for _, id := range tips.MessageIDs {
			rec, err := s.store.GetLifecycle(ctx, id)
			if err != nil || rec == nil {
				continue
			}
			if tips.EventTimeMs > 0 && rec.UpdatedAtMs > tips.EventTimeMs {
				continue // 乱序：本地已经有更新的事实
			}
			prev := recordState(rec, s.nowFn())
			rec.ExpireAtMs = tips.ExpireAtMs
			rec.Status = StatusActive
			if tips.Status != "" {
				rec.Status = tips.Status
			}
			rec.UpdatedAtMs = s.nowFn().UnixMilli()
			if err := s.store.UpsertLifecycle(ctx, rec); err != nil {
				continue
			}
			if prev != StateActive {
				s.emit(Event{Type: EventLifecycleStarted, ConversationID: tips.ConversationID, MessageID: id,
					Mode: rec.Mode, DurationSeconds: rec.DurationSeconds, PolicyVersion: rec.PolicyVersion,
					State: StateActive, Status: rec.Status, ExpireAtMs: rec.ExpireAtMs, ViewOnce: rec.ViewOnce,
					EventTimeMs: tips.EventTimeMs})
			}
		}
		return nil
	case "view_once_opened":
		for _, id := range tips.MessageIDs {
			rec, err := s.store.GetLifecycle(ctx, id)
			if err != nil || rec == nil {
				continue
			}
			// 别人打开也会收到通知；只有本人打开才把本地标记成已消费。
			if tips.ReaderUserID != "" && tips.ReaderUserID != s.loginID {
				continue
			}
			rec.Consumed = true
			rec.UpdatedAtMs = s.nowFn().UnixMilli()
			if err := s.store.UpsertLifecycle(ctx, rec); err != nil {
				continue
			}
			s.emit(Event{Type: EventViewOnceConsumed, ConversationID: tips.ConversationID, MessageID: id,
				State: StateConsumed, Status: rec.Status, ViewOnce: true, EventTimeMs: tips.EventTimeMs})
		}
		return nil
	case "view_once_rejected":
		for _, id := range tips.MessageIDs {
			s.emit(Event{Type: EventViewOnceRejected, ConversationID: tips.ConversationID, MessageID: id,
				Status: tips.Status, ViewOnce: true, EventTimeMs: tips.EventTimeMs})
		}
		return nil
	case "message_expired":
		return s.purge(ctx, tips.ConversationID, tips.MessageIDs, StatusPurged, tips.EventTimeMs)
	}
	return nil
}

// purge 是「服务端确认过期/已清除」的唯一入口：清正文 + 清附件 + 更新索引 + 发事件。
func (s *Service) purge(ctx context.Context, conversationID string, messageIDs []string, status string, eventTimeMs int64) error {
	if len(messageIDs) == 0 {
		return nil
	}
	var emitted []string
	for _, id := range messageIDs {
		rec, err := s.store.GetLifecycle(ctx, id)
		if err != nil {
			log.ZWarn(ctx, "ephemeral purge get lifecycle failed", err, "messageID", id)
			continue
		}
		snap := snapshotFromRecord(rec)
		if rec == nil {
			// 本地没有索引（例如只在别的设备上见过）：仍要把可能存在的正文清掉。
			if s.adapter != nil {
				// 先清附件再清正文：正文一旦被清空，正文里的本地路径就丢了。
				if err := s.adapter.PurgeMessageMedia(ctx, conversationID, id); err != nil {
					log.ZWarn(ctx, "ephemeral purge media failed", err, "messageID", id)
				}
				if err := s.adapter.PurgeMessageBody(ctx, conversationID, id, nil); err != nil {
					log.ZWarn(ctx, "ephemeral purge body failed", err, "messageID", id)
				}
			}
			emitted = append(emitted, id)
			continue
		}
		alreadyPurged := rec.Purged
		if alreadyPurged {
			// 重复投递的过期事件：本地已经清过，不重复触发破坏性操作。
			continue
		}
		rec.Purged = true
		rec.Status = status
		if snap != nil {
			snap.Status = status
		}
		rec.UpdatedAtMs = s.nowFn().UnixMilli()
		if s.adapter != nil {
			if err := s.adapter.PurgeMessageMedia(ctx, conversationID, id); err != nil {
				log.ZWarn(ctx, "ephemeral purge media failed", err, "messageID", id)
			}
			if err := s.adapter.PurgeMessageBody(ctx, conversationID, id, snap); err != nil {
				log.ZWarn(ctx, "ephemeral purge body failed", err, "messageID", id)
			}
		}
		if err := s.store.UpsertLifecycle(ctx, rec); err != nil {
			log.ZWarn(ctx, "ephemeral purge index failed", err, "messageID", id)
		}
		emitted = append(emitted, id)
	}
	if len(emitted) > 0 {
		s.emit(Event{Type: EventLifecyclePurged, ConversationID: conversationID, MessageIDs: emitted,
			MessageID: firstOf(emitted), State: StateUnavailable, Status: status, EventTimeMs: eventTimeMs})
	}
	return nil
}

// GetPolicy 读取会话策略：优先服务端，失败时回落到本地缓存（FromCache=true）。
func (s *Service) GetPolicy(ctx context.Context, conversationID string) (*Policy, error) {
	if strings.TrimSpace(conversationID) == "" {
		return nil, invalidError("conversation_id is required")
	}
	if s.client != nil {
		p, serverMs, err := s.client.GetPolicy(ctx, conversationID)
		if err == nil && p != nil {
			s.savePolicy(ctx, &PolicyRecord{
				ConversationID:  p.ConversationID,
				Mode:            p.Mode,
				DurationSeconds: p.DurationSeconds,
				PolicyVersion:   p.PolicyVersion,
				UpdatedBy:       p.UpdatedBy,
				UpdatedAtMs:     p.UpdatedAtMs,
				ServerTimeMs:    serverMs,
			})
			p.ServerTimeMs = serverMs
			p.State = policyState(p.Mode)
			return p, nil
		}
		if err != nil {
			log.ZWarn(ctx, "ephemeral get policy failed", err, "conversationID", conversationID)
			if cached, cErr := s.store.GetPolicy(ctx, conversationID); cErr == nil && cached != nil {
				return policyFromRecord(cached, true), nil
			}
			return nil, err
		}
	}
	cached, err := s.store.GetPolicy(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	if cached == nil {
		return &Policy{ConversationID: conversationID, Mode: ModeNone, State: policyState(ModeNone), FromCache: true}, nil
	}
	return policyFromRecord(cached, true), nil
}

// SetPolicy 修改会话策略。权限与群聊降级由服务端裁决，SDK 只做本地白名单校验。
func (s *Service) SetPolicy(ctx context.Context, conversationID, mode string, durationSeconds int32) (*Policy, error) {
	if strings.TrimSpace(conversationID) == "" {
		return nil, invalidError("conversation_id is required")
	}
	req, err := SendRequest{Mode: mode, DurationSeconds: durationSeconds}.Normalize()
	if err != nil {
		return nil, err
	}
	// view_once 不是会话策略；服务端 NormalizePolicy 支持但不建议按会话设置，这里直接拒绝，
	// 避免把「整会话都变成一次性」这种破坏性配置写进服务端。
	if req.Mode == ModeViewOnce {
		return nil, invalidError("view_once is a per-message option, not a conversation policy")
	}
	if s.client == nil {
		return nil, errors.New("ephemeral: remote client is not configured")
	}
	p, serverMs, err := s.client.SetPolicy(ctx, conversationID, req.Mode, req.DurationSeconds)
	if err != nil {
		return nil, err
	}
	if p != nil {
		s.savePolicy(ctx, &PolicyRecord{
			ConversationID:  p.ConversationID,
			Mode:            p.Mode,
			DurationSeconds: p.DurationSeconds,
			PolicyVersion:   p.PolicyVersion,
			UpdatedBy:       p.UpdatedBy,
			UpdatedAtMs:     p.UpdatedAtMs,
			ServerTimeMs:    serverMs,
		})
		p.ServerTimeMs = serverMs
		p.State = policyState(p.Mode)
		s.emit(Event{Type: EventPolicyUpdated, ConversationID: conversationID, Mode: p.Mode,
			DurationSeconds: p.DurationSeconds, PolicyVersion: p.PolicyVersion, ServerTimeMs: serverMs})
	}
	return p, nil
}

// ReportRead 上报「用户真实看到」的消息，由既有已读流程调用（不是第二套已读实现）。
//
// 只有 after_read 且还没开始计时的消息才会真正发请求；普通消息、after_send、已开始计时的
// 消息全部本地短路，所以把整个已读列表传进来也不会产生无意义请求。
func (s *Service) ReportRead(ctx context.Context, conversationID string, messageIDs []string) error {
	if s.client == nil || len(messageIDs) == 0 {
		return nil
	}
	toReport := make([]string, 0, len(messageIDs))
	for _, id := range messageIDs {
		rec, err := s.store.GetLifecycle(ctx, id)
		if err != nil || rec == nil {
			continue // 没有索引 = 不是生命周期消息
		}
		if rec.ConversationID != conversationID {
			continue
		}
		if rec.Mode != ModeAfterRead || rec.ViewOnce || rec.Purged || rec.Status != StatusActive || rec.ReadAtMs != 0 {
			continue
		}
		key := conversationID + "|" + id
		s.mu.Lock()
		_, done := s.readReported[key]
		if !done {
			s.readReported[key] = struct{}{}
		}
		s.mu.Unlock()
		if done {
			continue
		}
		toReport = append(toReport, id)
	}
	if len(toReport) == 0 {
		return nil
	}
	snaps, serverMs, err := s.client.Read(ctx, conversationID, toReport)
	if err != nil {
		// 失败允许重试：把标记撤回，挂到待重试队列，下次已读或后台扫描时再发。
		s.mu.Lock()
		for _, id := range toReport {
			delete(s.readReported, conversationID+"|"+id)
		}
		s.readPending[conversationID] = append(s.readPending[conversationID], toReport...)
		s.mu.Unlock()
		return err
	}
	s.applyAuthoritative(ctx, conversationID, snaps, serverMs)
	return nil
}

// applyAuthoritative 用服务端返回的快照校正本地索引（服务端永远是权威）。
func (s *Service) applyAuthoritative(ctx context.Context, conversationID string, snaps map[string]*LifecycleSnapshot, serverMs int64) {
	now := s.nowFn()
	var expired []string
	for id, snap := range snaps {
		if snap == nil {
			continue
		}
		rec, err := s.store.GetLifecycle(ctx, id)
		if err != nil {
			continue
		}
		if rec == nil {
			rec = &Record{MessageID: id, ConversationID: conversationID}
		}
		prev := recordState(rec, now)
		rec.Mode = snap.Mode
		rec.DurationSeconds = snap.DurationSeconds
		rec.PolicyVersion = snap.PolicyVersion
		rec.ViewOnce = snap.ViewOnce
		rec.Status = snap.Status
		if !snap.ExpireAt.IsZero() {
			rec.ExpireAtMs = snap.ExpireAt.UnixMilli()
		}
		if !snap.ReadAt.IsZero() {
			rec.ReadAtMs = snap.ReadAt.UnixMilli()
		}
		rec.UpdatedAtMs = now.UnixMilli()
		if err := s.store.UpsertLifecycle(ctx, rec); err != nil {
			continue
		}
		state := recordState(rec, now)
		if state == prev {
			continue
		}
		switch state {
		case StateActive:
			s.emit(Event{Type: EventLifecycleStarted, ConversationID: conversationID, MessageID: id,
				Mode: rec.Mode, DurationSeconds: rec.DurationSeconds, PolicyVersion: rec.PolicyVersion,
				State: state, Status: rec.Status, ExpireAtMs: rec.ExpireAtMs, ViewOnce: rec.ViewOnce, ServerTimeMs: serverMs})
		case StatePending:
			s.emit(Event{Type: EventLifecyclePending, ConversationID: conversationID, MessageID: id,
				Mode: rec.Mode, DurationSeconds: rec.DurationSeconds, State: state, Status: rec.Status, ServerTimeMs: serverMs})
		case StateExpired, StateUnavailable:
			if snap.Status == StatusPurged {
				expired = append(expired, id)
			} else {
				expired = append(expired, id)
			}
		}
	}
	if len(expired) > 0 {
		_ = s.purge(ctx, conversationID, expired, StatusPurged, serverMs)
	}
}

// SweepOnce 执行一次批量扫描：
//  1. 重试挂起的阅读上报；
//  2. 取到期记录，按会话批量向服务端要权威状态；
//  3. 服务端确认过期/清除的立即清本地正文与附件；
//  4. 服务端不可用时只发 expiring/expired 展示事件，绝不本地删正文。
func (s *Service) SweepOnce(ctx context.Context) (int, error) {
	if s == nil {
		return 0, nil
	}
	s.retryPendingReads(ctx)
	now := s.nowFn()
	due, err := s.store.ListDueLifecycles(ctx, now.UnixMilli(), s.dueBatch)
	if err != nil || len(due) == 0 {
		return 0, err
	}
	grouped := map[string][]string{}
	for _, rec := range due {
		grouped[rec.ConversationID] = append(grouped[rec.ConversationID], rec.MessageID)
	}
	handled := 0
	expiring := 0
	for conversationID, ids := range grouped {
		if s.client != nil {
			snaps, serverMs, cErr := s.client.GetStatus(ctx, conversationID, ids)
			if cErr != nil {
				log.ZWarn(ctx, "ephemeral get status failed, keep local body", cErr, "conversationID", conversationID)
				s.emitExpiringOnly(ctx, conversationID, ids, now)
				expiring += len(ids)
				continue
			}
			s.applyAuthoritative(ctx, conversationID, snaps, serverMs)
			handled += len(ids)
			continue
		}
		s.emitExpiringOnly(ctx, conversationID, ids, now)
		expiring += len(ids)
	}
	return handled + expiring, nil
}

func (s *Service) emitExpiringOnly(ctx context.Context, conversationID string, ids []string, now time.Time) {
	for _, id := range ids {
		rec, err := s.store.GetLifecycle(ctx, id)
		if err != nil || rec == nil {
			continue
		}
		remain := rec.ExpireAtMs - now.UnixMilli()
		ev := Event{ConversationID: conversationID, MessageID: id, Mode: rec.Mode, Status: rec.Status,
			ExpireAtMs: rec.ExpireAtMs, ViewOnce: rec.ViewOnce}
		if remain > 0 && remain <= 10_000 {
			ev.Type = EventLifecycleExpiring
			ev.State = StateActive
		} else {
			ev.Type = EventLifecycleExpired
			ev.State = StateExpired
		}
		s.emit(ev)
	}
}

func (s *Service) retryPendingReads(ctx context.Context) {
	s.mu.Lock()
	pending := s.readPending
	s.readPending = map[string][]string{}
	s.mu.Unlock()
	if len(pending) == 0 || s.client == nil {
		return
	}
	for conversationID, ids := range pending {
		snaps, serverMs, err := s.client.Read(ctx, conversationID, ids)
		if err != nil {
			s.mu.Lock()
			s.readPending[conversationID] = append(s.readPending[conversationID], ids...)
			s.mu.Unlock()
			log.ZWarn(ctx, "ephemeral retry read failed", err, "conversationID", conversationID)
			continue
		}
		s.applyAuthoritative(ctx, conversationID, snaps, serverMs)
	}
}

// OpenViewOnce 走服务端授权拿一次性正文。
//
// 硬约束：
//   - 未授权、已消费、已过期一律失败，不允许用本地占位符冒充正文；
//   - 返回的正文不落本地库、不写日志、不进缓存；
//   - 失败后把消息标记为不可再访问（消费过的不可恢复）。
func (s *Service) OpenViewOnce(ctx context.Context, conversationID, messageID string) (*ViewOnceOpenResult, error) {
	if strings.TrimSpace(conversationID) == "" || strings.TrimSpace(messageID) == "" {
		return nil, invalidError("conversation_id and message_id are required")
	}
	// 已消费/已清除的消息本地直接拒绝：多设备重复点击、UI 重试都不该再消耗额度。
	if rec, _ := s.store.GetLifecycle(ctx, messageID); rec != nil && (rec.Consumed || rec.Purged) {
		return nil, ErrAlreadyConsumed
	}
	if s.client == nil {
		return nil, errors.New("ephemeral: remote client is not configured")
	}
	// 同一个 message 的并发点击合并成一次请求，避免快速连点把一次性额度浪费在并发上。
	if ch, ok := s.acquire(messageID); !ok {
		<-ch
		if rec, _ := s.store.GetLifecycle(ctx, messageID); rec != nil && (rec.Consumed || rec.Purged) {
			return nil, ErrAlreadyConsumed
		}
		return nil, ErrAlreadyConsumed
	}
	defer s.release(messageID)

	// 拿到 inflight 所有权后再确认一次本地状态：从上面的检查到 acquire 成功之间，
	// 前一个并发请求可能已经完成了服务端调用并写入 consumed。不做这次复检，
	// 这个窗口会让同一条消息打两次 open_view_once，白吃一次性额度（并发用例可复现）。
	if rec, _ := s.store.GetLifecycle(ctx, messageID); rec != nil && (rec.Consumed || rec.Purged) {
		return nil, ErrAlreadyConsumed
	}

	res, err := s.client.OpenViewOnce(ctx, conversationID, messageID)
	if err != nil {
		rec, _ := s.store.GetLifecycle(ctx, messageID)
		if rec != nil {
			rec.Consumed = true
			rec.UpdatedAtMs = s.nowFn().UnixMilli()
			_ = s.store.UpsertLifecycle(ctx, rec)
		}
		s.emit(Event{Type: EventViewOnceRejected, ConversationID: conversationID, MessageID: messageID, ViewOnce: true})
		return nil, err
	}
	rec, _ := s.store.GetLifecycle(ctx, messageID)
	if rec != nil {
		rec.Consumed = !res.SenderView
		rec.UpdatedAtMs = s.nowFn().UnixMilli()
		_ = s.store.UpsertLifecycle(ctx, rec)
	}
	s.emit(Event{Type: EventViewOnceOpened, ConversationID: conversationID, MessageID: messageID,
		ViewOnce: true, ExpireAtMs: res.ExpiresAtMs, ServerTimeMs: res.ServerTimeMs})
	return res, nil
}

// GetViewOnceStatus 查询一次性查看状态（服务端为准，本地补充「已消费」结论）。
func (s *Service) GetViewOnceStatus(ctx context.Context, conversationID, messageID string) (*ViewOnceStatus, error) {
	out := &ViewOnceStatus{MessageID: messageID, ConversationID: conversationID, Views: []ViewOnceEntry{}}
	if rec, err := s.store.GetLifecycle(ctx, messageID); err == nil && rec != nil {
		out.Consumed = rec.Consumed
		out.Opened = rec.Consumed
		out.Expired = rec.Purged || rec.Status != StatusActive
	}
	if s.client == nil {
		out.AllowView = !out.Consumed && !out.Expired
		return out, nil
	}
	views, serverMs, err := s.client.ViewOnceStatus(ctx, conversationID, messageID)
	if err != nil {
		return nil, err
	}
	out.Views = views
	out.ServerTimeMs = serverMs
	for _, v := range views {
		if v.UserID != s.loginID {
			continue
		}
		if !v.OpenedAt.IsZero() {
			out.Opened = true
			out.OpenedAtMs = v.OpenedAt.UnixMilli()
		}
		if !v.ExpiresAt.IsZero() {
			out.ExpiresAtMs = v.ExpiresAt.UnixMilli()
		}
		out.AccessStatus = v.AccessStatus
	}
	out.AllowView = !out.Opened && !out.Expired
	return out, nil
}

// GetMessageExpiration 返回单条消息的生命周期视图；本地没有索引时按普通消息处理，
// 只有显式要求校验（reconcile=true）才会向服务端补拉。
func (s *Service) GetMessageExpiration(ctx context.Context, conversationID, messageID string) (*MessageExpiration, error) {
	rec, err := s.store.GetLifecycle(ctx, messageID)
	if err != nil {
		return nil, err
	}
	now := s.nowFn()
	out := &MessageExpiration{MessageID: messageID, ConversationID: conversationID, State: StateNormal, AllowView: true}
	if rec == nil {
		return out, nil
	}
	snap := snapshotFromRecord(rec)
	out.Snapshot = snap
	out.Status = rec.Status
	out.Mode = rec.Mode
	out.ViewOnce = rec.ViewOnce
	out.ExpireAtMs = rec.ExpireAtMs
	out.ReadAtMs = rec.ReadAtMs
	out.BodyPurged = rec.Purged
	out.Consumed = rec.Consumed
	out.State = recordState(rec, now)
	if rec.ExpireAtMs > 0 {
		out.RemainingMs = rec.ExpireAtMs - now.UnixMilli()
		if out.RemainingMs < 0 {
			out.RemainingMs = 0
		}
	}
	out.AllowView = rec.ViewOnce && !rec.Consumed && out.State == StateActive || !rec.ViewOnce && out.State != StateUnavailable
	return out, nil
}

// Reconcile 用服务端状态校正指定消息（重连、冷启动、多设备同步时调用）。
func (s *Service) Reconcile(ctx context.Context, conversationID string, messageIDs []string) error {
	if s.client == nil || len(messageIDs) == 0 {
		return nil
	}
	snaps, serverMs, err := s.client.GetStatus(ctx, conversationID, messageIDs)
	if err != nil {
		return err
	}
	s.applyAuthoritative(ctx, conversationID, snaps, serverMs)
	return nil
}

func (s *Service) acquire(key string) (chan struct{}, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ch, ok := s.inflight[key]; ok {
		return ch, false
	}
	ch := make(chan struct{})
	s.inflight[key] = ch
	return ch, true
}

func (s *Service) release(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ch, ok := s.inflight[key]; ok {
		delete(s.inflight, key)
		close(ch)
	}
}

func (s *Service) savePolicy(ctx context.Context, p *PolicyRecord) {
	if p == nil || p.ConversationID == "" {
		return
	}
	if p.UpdatedAtMs <= 0 {
		p.UpdatedAtMs = s.nowFn().UnixMilli()
	}
	if err := s.store.SavePolicy(ctx, p); err != nil {
		log.ZWarn(ctx, "ephemeral save policy failed", err, "conversationID", p.ConversationID)
	}
}

// ErrAlreadyConsumed 表示一次性消息已被消费（并发点击、重复调用）。
var ErrAlreadyConsumed = errors.New("view-once media has already been opened")

func recordState(rec *Record, now time.Time) string {
	if rec == nil {
		return StateNormal
	}
	snap := snapshotFromRecord(rec)
	if snap == nil {
		return StateNormal
	}
	return snap.State(now, rec.Consumed)
}

func snapshotFromRecord(rec *Record) *LifecycleSnapshot {
	if rec == nil {
		return nil
	}
	snap := &LifecycleSnapshot{
		Mode:            rec.Mode,
		DurationSeconds: rec.DurationSeconds,
		PolicyVersion:   rec.PolicyVersion,
		ViewOnce:        rec.ViewOnce,
		Status:          rec.Status,
	}
	if rec.ExpireAtMs > 0 {
		snap.ExpireAt = LifecycleTime{Time: msToTime(rec.ExpireAtMs)}
	}
	if rec.ReadAtMs > 0 {
		snap.ReadAt = LifecycleTime{Time: msToTime(rec.ReadAtMs)}
	}
	return snap
}

func policyFromRecord(p *PolicyRecord, fromCache bool) *Policy {
	return &Policy{
		ConversationID:  p.ConversationID,
		Mode:            p.Mode,
		DurationSeconds: p.DurationSeconds,
		PolicyVersion:   p.PolicyVersion,
		UpdatedBy:       p.UpdatedBy,
		UpdatedAtMs:     p.UpdatedAtMs,
		ServerTimeMs:    p.ServerTimeMs,
		State:           policyState(p.Mode),
		FromCache:       fromCache,
	}
}

func policyState(mode string) string {
	if mode == "" || mode == ModeNone {
		return "disabled"
	}
	return "enabled"
}

func firstOf(list []string) string {
	if len(list) == 0 {
		return ""
	}
	return list[0]
}
