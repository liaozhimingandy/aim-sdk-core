package ephemeral

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"
)

// Record 是本地生命周期索引行（表 im_message_lifecycle）。
//
// 只存「生命周期相关」的最小字段：正文永远不在这个表里。
// 时间一律用 Unix 毫秒，便于 SQLite 建索引与批量扫描。
type Record struct {
	MessageID       string `gorm:"column:message_id;primaryKey;type:char(64)" json:"message_id"`
	ConversationID  string `gorm:"column:conversation_id;type:char(128);index:idx_ephemeral_conv" json:"conversation_id"`
	Mode            string `gorm:"column:mode;type:varchar(32)" json:"mode"`
	DurationSeconds int32  `gorm:"column:duration_seconds" json:"duration_seconds"`
	PolicyVersion   int32  `gorm:"column:policy_version" json:"policy_version"`
	ViewOnce        bool   `gorm:"column:view_once" json:"view_once"`
	Status          string `gorm:"column:status;type:varchar(16)" json:"status"`
	ExpireAtMs      int64  `gorm:"column:expire_at_ms;index:idx_ephemeral_due" json:"expire_at_ms"`
	ReadAtMs        int64  `gorm:"column:read_at_ms" json:"read_at_ms"`
	Consumed        bool   `gorm:"column:consumed" json:"consumed"`
	Purged          bool   `gorm:"column:purged" json:"purged"`
	UpdatedAtMs     int64  `gorm:"column:updated_at_ms" json:"updated_at_ms"`
}

// TableName 固定表名，与 SDK 既有 im_ 前缀一致。
func (Record) TableName() string { return "im_message_lifecycle" }

// PolicyRecord 是会话策略的本地缓存（表 im_ephemeral_policy）。
// 策略永远以服务端为准，本地缓存只用于设置页秒开与断网展示，不参与计时。
type PolicyRecord struct {
	ConversationID  string `gorm:"column:conversation_id;primaryKey;type:char(128)" json:"conversation_id"`
	Mode            string `gorm:"column:mode;type:varchar(32)" json:"mode"`
	DurationSeconds int32  `gorm:"column:duration_seconds" json:"duration_seconds"`
	PolicyVersion   int32  `gorm:"column:policy_version" json:"policy_version"`
	UpdatedBy       string `gorm:"column:updated_by;type:char(64)" json:"updated_by"`
	UpdatedAtMs     int64  `gorm:"column:updated_at_ms" json:"updated_at_ms"`
	ServerTimeMs    int64  `gorm:"column:server_time_ms" json:"server_time_ms"`
}

func (PolicyRecord) TableName() string { return "im_ephemeral_policy" }

// Store 是生命周期本地索引的最小接口。
// gorm 实现位于 pkg/db（只依赖本接口，不反向依赖 DB 包）；测试与 wasm 使用 MemoryStore。
type Store interface {
	// UpsertLifecycle 写入或更新一条消息生命周期；UpdatedAtMs 更旧的事件会被忽略（防乱序/重复）。
	UpsertLifecycle(ctx context.Context, rec *Record) error
	GetLifecycle(ctx context.Context, messageID string) (*Record, error)
	ListLifecycleByConversation(ctx context.Context, conversationID string) ([]*Record, error)
	// ListDueLifecycles 按 expire_at 索引取「已到期且未清除」的记录，最多 limit 条。
	ListDueLifecycles(ctx context.Context, nowMs int64, limit int) ([]*Record, error)
	// SavePolicy / GetPolicy 是策略缓存。
	SavePolicy(ctx context.Context, p *PolicyRecord) error
	GetPolicy(ctx context.Context, conversationID string) (*PolicyRecord, error)
}

// MemoryStore 是纯内存实现：单测、以及没有 SQLite 的平台（wasm/js）使用。
// 它不做持久化，进程退出即丢；这一点在文档里明确标注，不冒充持久化。
type MemoryStore struct {
	mu      sync.RWMutex
	records map[string]*Record
	policys map[string]*PolicyRecord
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{records: map[string]*Record{}, policys: map[string]*PolicyRecord{}}
}

func (m *MemoryStore) UpsertLifecycle(_ context.Context, rec *Record) error {
	if rec == nil || strings.TrimSpace(rec.MessageID) == "" {
		return invalidError("message_id is required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if old, ok := m.records[rec.MessageID]; ok {
		if old.UpdatedAtMs > rec.UpdatedAtMs {
			return nil
		}
		merged := *rec
		// 已清除/已消费是不可逆状态，不能被更旧或并发事件回退。
		if old.Purged {
			merged.Purged = true
			merged.Status = StatusPurged
		}
		if old.Consumed {
			merged.Consumed = true
		}
		m.records[rec.MessageID] = &merged
		return nil
	}
	cp := *rec
	m.records[rec.MessageID] = &cp
	return nil
}

func (m *MemoryStore) GetLifecycle(_ context.Context, messageID string) (*Record, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.records[messageID]
	if !ok {
		return nil, nil
	}
	cp := *rec
	return &cp, nil
}

func (m *MemoryStore) ListLifecycleByConversation(_ context.Context, conversationID string) ([]*Record, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*Record, 0, 4)
	for _, rec := range m.records {
		if rec.ConversationID != conversationID {
			continue
		}
		cp := *rec
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].MessageID < out[j].MessageID })
	return out, nil
}

func (m *MemoryStore) ListDueLifecycles(_ context.Context, nowMs int64, limit int) ([]*Record, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*Record, 0, 8)
	for _, rec := range m.records {
		if rec.Purged || rec.Status == StatusPurged {
			continue
		}
		if rec.ExpireAtMs <= 0 || rec.ExpireAtMs > nowMs {
			continue
		}
		cp := *rec
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ExpireAtMs < out[j].ExpireAtMs })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemoryStore) SavePolicy(_ context.Context, p *PolicyRecord) error {
	if p == nil || strings.TrimSpace(p.ConversationID) == "" {
		return invalidError("conversation_id is required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *p
	m.policys[p.ConversationID] = &cp
	return nil
}

func (m *MemoryStore) GetPolicy(_ context.Context, conversationID string) (*PolicyRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.policys[conversationID]
	if !ok {
		return nil, nil
	}
	cp := *p
	return &cp, nil
}

// storeFromAny 尝试把外部对象（通常是 *db.DataBase）适配成 Store。
// 适配失败时返回 nil，由调用方降级为 MemoryStore 并记录一次告警，绝不 panic。
func storeFromAny(v any) Store {
	if v == nil {
		return nil
	}
	if s, ok := v.(Store); ok {
		return s
	}
	return nil
}

func msOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func msToTime(ms int64) time.Time {
	if ms <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}
