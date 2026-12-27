package api

// 消息生命周期（阅后即焚 / 一次性查看）的服务端契约。
//
// 字段与 Server `internal/api/ephemeral.go` 的请求/响应一一对应（**全部 snake_case**，
// 与 reaction 等旧接口的 camelCase 不同，不要照抄旧接口的 tag 风格）。
// 这里是 Android / iOS / Web 三端共用的唯一事实源：端上不再自己拼 JSON、自己判断错误码。
//
// 六个接口均为 POST，走 IM `token` 头鉴权（不是账户中心的 Bearer），
// 路径保持项目既有风格：无尾斜杠。

// EphemeralPolicy 是会话级策略（Server model.LifecyclePolicy）。
type EphemeralPolicy struct {
	ConversationID  string `json:"conversation_id"`
	Mode            string `json:"mode"`
	DurationSeconds int32  `json:"duration_seconds"`
	PolicyVersion   int32  `json:"policy_version"`
	UpdatedBy       string `json:"updated_by,omitempty"`
	UpdatedAt       string `json:"updated_at,omitempty"`
}

// EphemeralPolicyReq 是 get_policy / set_policy 的请求体。
// get_policy 只用到 ConversationID；set_policy 三个字段都要。
type EphemeralPolicyReq struct {
	ConversationID  string `json:"conversation_id"`
	Mode            string `json:"mode,omitempty"`
	DurationSeconds int32  `json:"duration_seconds,omitempty"`
}

// EphemeralPolicyResp 是 get_policy / set_policy 共用的返回体。
type EphemeralPolicyResp struct {
	Policy     *EphemeralPolicy `json:"policy"`
	ServerTime int64            `json:"server_time"`
}

// EphemeralMessagesReq 是 read / get_status 的请求体。
type EphemeralMessagesReq struct {
	ConversationID string   `json:"conversation_id"`
	MessageIDs     []string `json:"message_ids"`
}

// EphemeralLifecycleMap 是 read / get_status 的 message_id -> 快照映射。
// 快照字段原样透传（snake_case，expire_at 为 RFC3339 或 null）。
type EphemeralLifecycleMap map[string]map[string]any

// EphemeralLifecyclesResp 是 read / get_status 的返回体。
type EphemeralLifecyclesResp struct {
	Lifecycles EphemeralLifecycleMap `json:"lifecycles"`
	ServerTime int64                 `json:"server_time"`
}

// EphemeralViewOnceReq 是 open_view_once / view_once_status 的请求体。
type EphemeralViewOnceReq struct {
	ConversationID string `json:"conversation_id"`
	MessageID      string `json:"message_id"`
}

// EphemeralViewOnceResp 是一次性查看授权成功的返回体。
// Content 是消息原始正文 JSON（服务端保险箱里的那份），不是占位符。
type EphemeralViewOnceResp struct {
	Content    RawJSON `json:"content"`
	OpenedAt   int64   `json:"opened_at"`
	ExpiresAt  int64   `json:"expires_at"`
	SenderView bool    `json:"sender_view"`
	ServerTime int64   `json:"server_time"`
}

// EphemeralViewOnceEntry 是 view_once_status 的单条消费记录。
type EphemeralViewOnceEntry struct {
	MessageID      string `json:"message_id"`
	ConversationID string `json:"conversation_id"`
	UserID         string `json:"user_id"`
	OpenedAt       string `json:"opened_at"`
	ExpiresAt      string `json:"expires_at"`
	AccessStatus   string `json:"access_status"`
	RevokedAt      string `json:"revoked_at,omitempty"`
}

// EphemeralViewOnceStatusResp 是 view_once_status 的返回体。
type EphemeralViewOnceStatusResp struct {
	Views      []EphemeralViewOnceEntry `json:"views"`
	ServerTime int64                    `json:"server_time"`
}

// RawJSON 保留服务端返回的原始 JSON 片段（content 可能是字符串或对象），
// 避免因为端上类型假设不同把正文弄丢。
type RawJSON []byte

func (r *RawJSON) UnmarshalJSON(b []byte) error {
	cp := make([]byte, len(b))
	copy(cp, b)
	*r = cp
	return nil
}

func (r RawJSON) MarshalJSON() ([]byte, error) {
	if len(r) == 0 {
		return []byte("null"), nil
	}
	return r, nil
}

var (
	GetEphemeralPolicy    = newApi[EphemeralPolicyReq, EphemeralPolicyResp]("/msg/ephemeral/get_policy")
	SetEphemeralPolicy    = newApi[EphemeralPolicyReq, EphemeralPolicyResp]("/msg/ephemeral/set_policy")
	ReadEphemeralMessages = newApi[EphemeralMessagesReq, EphemeralLifecyclesResp]("/msg/ephemeral/read")
	GetEphemeralStatus    = newApi[EphemeralMessagesReq, EphemeralLifecyclesResp]("/msg/ephemeral/get_status")
	OpenEphemeralViewOnce = newApi[EphemeralViewOnceReq, EphemeralViewOnceResp]("/msg/ephemeral/open_view_once")
	EphemeralViewOnceStat = newApi[EphemeralViewOnceReq, EphemeralViewOnceStatusResp]("/msg/ephemeral/view_once_status")
)
