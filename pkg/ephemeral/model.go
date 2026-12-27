// Package ephemeral 是 AIM SDK Core 的消息生命周期（阅后即焚 / 一次性查看）统一模型。
//
// 设计边界：
//   - 协议的唯一事实源是 AIM Server（分支 feat/ephemeral-messages）。本包只做 SDK 侧的
//     解析、状态机、本地索引与事件分发，不重新定义协议，也不允许客户端拼 expire_at。
//   - 快照（LifecycleSnapshot）是服务端「发送时定死」的不可变数据，客户端只读。
//   - 这里不依赖 Android / iOS 任何类型，全部用基础类型 + JSON，便于 gomobile / C ABI 绑定。
package ephemeral

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// 生命周期模式，与服务端 model.LifecycleMode* 一一对应。
const (
	ModeNone      = "none"
	ModeAfterSend = "after_send"
	ModeAfterRead = "after_read"
	ModeViewOnce  = "view_once"
)

// 服务端权威状态。
const (
	StatusActive  = "active"
	StatusExpired = "expired"
	StatusPurged  = "purged"
)

// SDK 内部展示状态（状态机）。平台端只消费这些值，不再自己推导。
const (
	StateNormal      = "NORMAL"      // 普通消息，永不计时
	StatePending     = "PENDING"     // after_read 已下发但尚未开始计时（expire_at 为 null）
	StateActive      = "ACTIVE"      // 倒计时进行中
	StateExpired     = "EXPIRED"     // 已到期（本地展示层已遮罩正文），等待服务端确认清除
	StateConsumed    = "CONSUMED"    // 一次性查看已被消费（不可恢复）
	StateUnavailable = "UNAVAILABLE" // 正文已被清除，不可再访问
)

// ExLifecycleKey 是快照在 MsgData.Ex（JSON 对象）里的键名，与服务端一致。
const ExLifecycleKey = "lifecycle"

// ExLifecycleRequestKey 是发送意图键，服务端解析后会从 ex 中删除，不会落库。
const ExLifecycleRequestKey = "lifecycle_request"

// ViewOncePlaceholderContent 是服务端对一次性消息正文的占位符。
// 客户端命中它时不得把占位符当成真实正文渲染。
const ViewOncePlaceholderContent = `{"view_once":true,"opened":false}`

// PurgedPlaceholderContent 与服务端 PurgeMessageContent 保持一致（content 置为 {}）。
const PurgedPlaceholderContent = `{}`

// AllowAfterSendDurations / AllowAfterReadDurations 与服务端校验白名单一致，
// SDK 在本地先挡一次，避免把明显的参数错误发到服务端。
var (
	AllowAfterSendDurations = map[int32]bool{24 * 3600: true, 7 * 24 * 3600: true, 30 * 24 * 3600: true}
	AllowAfterReadDurations = map[int32]bool{5: true, 30: true, 60: true, 300: true}
)

// LifecycleTime 兼容服务端三种时间形态：
//   - RFC3339 字符串（服务端 *time.Time 序列化结果，带纳秒）
//   - 数字：Unix 毫秒（通知里的 expire_at 是 UnixMilli）
//   - null / 空串：表示未开始计时
//
// 解析失败不返回错误：把字段当作「没有时间」，由上层按普通消息/待计时处理，
// 这样一条格式异常的消息不会把整个会话的解析打挂。
type LifecycleTime struct {
	time.Time
}

func (t *LifecycleTime) UnmarshalJSON(b []byte) error {
	raw := strings.TrimSpace(string(b))
	if raw == "" || raw == "null" || raw == `""` {
		t.Time = time.Time{}
		return nil
	}
	if raw[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			t.Time = time.Time{}
			return nil
		}
		s = strings.TrimSpace(s)
		if s == "" {
			t.Time = time.Time{}
			return nil
		}
		// 数字字符串也接受（部分端上历史数据把毫秒存成字符串）。
		if ms, err := strconv.ParseInt(s, 10, 64); err == nil {
			t.Time = fromMillis(ms)
			return nil
		}
		parsed, err := parseRFC3339Loose(s)
		if err != nil {
			t.Time = time.Time{}
			return nil
		}
		t.Time = parsed
		return nil
	}
	var f float64
	if err := json.Unmarshal(b, &f); err != nil {
		t.Time = time.Time{}
		return nil
	}
	t.Time = fromMillis(int64(f))
	return nil
}

func (t LifecycleTime) MarshalJSON() ([]byte, error) {
	if t.Time.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(t.Time.UTC().Format(time.RFC3339Nano))
}

func (t LifecycleTime) IsZero() bool { return t.Time.IsZero() }

// Ptr 返回「有值才给出时间指针」。
func (t LifecycleTime) Ptr() *time.Time {
	if t.Time.IsZero() {
		return nil
	}
	v := t.Time
	return &v
}

func fromMillis(ms int64) time.Time {
	if ms <= 0 {
		return time.Time{}
	}
	// 兼容「秒」精度写入的历史数据：小于 1e11 视为秒。
	if ms < 100_000_000_000 {
		return time.Unix(ms, 0).UTC()
	}
	return time.UnixMilli(ms).UTC()
}

func parseRFC3339Loose(s string) (time.Time, error) {
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05.999999999Z0700",
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
	}
	var lastErr error
	for _, layout := range layouts {
		if v, err := time.Parse(layout, s); err == nil {
			return v.UTC(), nil
		} else {
			lastErr = err
		}
	}
	return time.Time{}, lastErr
}

// LifecycleSnapshot 与服务端 model.LifecycleSnapshot 字段一一对应（snake_case）。
// 未知字段一律忽略，保证服务端后续加字段不需要 SDK 同步发版。
type LifecycleSnapshot struct {
	Mode            string        `json:"mode"`
	DurationSeconds int32         `json:"duration_seconds"`
	PolicyVersion   int32         `json:"policy_version"`
	ViewOnce        bool          `json:"view_once"`
	Status          string        `json:"status"`
	ExpireAt        LifecycleTime `json:"expire_at,omitempty"`
	ReadAt          LifecycleTime `json:"read_at,omitempty"`
}

// Normalize 补齐缺省值：status 缺失视为 active（与服务端解析一致）。
func (s *LifecycleSnapshot) Normalize() *LifecycleSnapshot {
	if s == nil {
		return nil
	}
	out := *s
	if out.Status == "" {
		out.Status = StatusActive
	}
	if out.Mode == "" && !out.ViewOnce {
		return nil
	}
	if out.Mode == "" && out.ViewOnce {
		out.Mode = ModeViewOnce
	}
	return &out
}

// IsEphemeral 判断这条消息是否需要销毁（与 Server IsEphemeral 等价）。
func (s *LifecycleSnapshot) IsEphemeral() bool {
	if s == nil {
		return false
	}
	return s.Mode == ModeAfterSend || s.Mode == ModeAfterRead || s.ViewOnce
}

// State 按服务端权威状态 + 本地时间推导展示状态。
// 注意：Expired 只是「展示层不再展示正文」，并不等于服务端已清除；
// 真正的清除由服务端事件 message_expired / get_status 返回 purged 触发。
func (s *LifecycleSnapshot) State(now time.Time, consumed bool) string {
	if s == nil || !s.IsEphemeral() {
		return StateNormal
	}
	switch s.Status {
	case StatusPurged:
		return StateUnavailable
	case StatusExpired:
		return StateExpired
	}
	if s.ViewOnce && consumed {
		return StateConsumed
	}
	if s.ExpireAt.IsZero() {
		if s.Mode == ModeViewOnce {
			return StateActive
		}
		return StatePending
	}
	if !now.Before(s.ExpireAt.Time) {
		return StateExpired
	}
	return StateActive
}

// SendRequest 是客户端表达「发送意图」的结构，服务端解析后删除该键并注入快照。
type SendRequest struct {
	Mode            string `json:"mode"`
	DurationSeconds int32  `json:"duration_seconds"`
	ViewOnce        bool   `json:"view_once,omitempty"`
}

// Normalize 做本地白名单校验；与服务端校验规则保持一致。
func (r SendRequest) Normalize() (SendRequest, error) {
	mode := strings.ToLower(strings.TrimSpace(r.Mode))
	switch mode {
	case ModeNone:
		return SendRequest{Mode: ModeNone}, nil
	case ModeAfterSend:
		if !AllowAfterSendDurations[r.DurationSeconds] {
			return SendRequest{}, errInvalid("unsupported after_send duration_seconds")
		}
		return SendRequest{Mode: mode, DurationSeconds: r.DurationSeconds}, nil
	case ModeAfterRead:
		if !AllowAfterReadDurations[r.DurationSeconds] {
			return SendRequest{}, errInvalid("unsupported after_read duration_seconds")
		}
		return SendRequest{Mode: mode, DurationSeconds: r.DurationSeconds}, nil
	case ModeViewOnce:
		return SendRequest{Mode: ModeViewOnce, ViewOnce: true}, nil
	}
	return SendRequest{}, errInvalid("unsupported lifecycle mode: " + r.Mode)
}

// ExtractLifecycleFromEx 从消息 ex 里取出快照。
// 兼容：空串、非对象 JSON、没有 lifecycle 键、lifecycle 不是对象。
func ExtractLifecycleFromEx(ex string) *LifecycleSnapshot {
	obj := decodeExObject(ex)
	if obj == nil {
		return nil
	}
	raw, ok := obj[ExLifecycleKey]
	if !ok {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var snap LifecycleSnapshot
	dec := json.NewDecoder(bytes.NewReader(b))
	if err := dec.Decode(&snap); err != nil {
		return nil
	}
	return snap.Normalize()
}

// MergeSendRequestIntoEx 把发送意图写进 ex，保留其它键；ex 非法时重建为对象。
func MergeSendRequestIntoEx(ex string, req SendRequest) (string, error) {
	obj := decodeExObject(ex)
	if obj == nil {
		obj = map[string]any{}
	}
	obj[ExLifecycleRequestKey] = req
	b, err := json.Marshal(obj)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// AttachSnapshotToEx 用服务端下发的快照覆盖 ex 里的 lifecycle，并清掉发送意图。
// 用于本地把 push / 同步回来的快照固化到消息行。
func AttachSnapshotToEx(ex string, snap *LifecycleSnapshot) (string, error) {
	obj := decodeExObject(ex)
	if obj == nil {
		obj = map[string]any{}
	}
	delete(obj, ExLifecycleRequestKey)
	if snap == nil {
		delete(obj, ExLifecycleKey)
	} else {
		obj[ExLifecycleKey] = snap
	}
	b, err := json.Marshal(obj)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// StripExKeepLifecycle 清除 ex 里除生命周期快照以外的全部键（正文清除时使用，
// 避免把可能含敏感内容的扩展键留在本地）。
func StripExKeepLifecycle(ex string) string {
	snap := ExtractLifecycleFromEx(ex)
	if snap == nil {
		return ""
	}
	b, err := json.Marshal(map[string]*LifecycleSnapshot{ExLifecycleKey: snap})
	if err != nil {
		return ""
	}
	return string(b)
}

func decodeExObject(ex string) map[string]any {
	ex = strings.TrimSpace(ex)
	if ex == "" {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(ex), &obj); err != nil || obj == nil {
		return nil
	}
	return obj
}

// errInvalid 是包内轻量参数错误；对外统一由 service 包装成 sdk 错误码。
type invalidError string

func (e invalidError) Error() string { return string(e) }

func errInvalid(msg string) error { return invalidError(msg) }

// IsInvalidArgument 判断是否为本地参数校验错误。
func IsInvalidArgument(err error) bool {
	var target invalidError
	return err != nil && (err == error(target) || strings.Contains(err.Error(), "unsupported") ||
		strings.Contains(err.Error(), "required"))
}
