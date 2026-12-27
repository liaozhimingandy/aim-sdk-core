package sdk_struct

import (
	"encoding/json"
	"strings"
)

// AIM 团队（官方系统通知账号）的稳定标识。
//
// 这些值是协议的一部分，不是界面文案：客户端按 UserID 识别官方身份，
// 服务端按同一 UserID 判断能否代发消息（share.aimTeamUserID）。
const (
	// AimTeamUserID 是「AIM 团队」系统账号的 user_id，由服务端迁移种入，客户端不可注册。
	AimTeamUserID = "u_aim_team"
	// AimTeamUserName 是系统账号的公开用户名（保留标识，普通用户不可占用）。
	AimTeamUserName = "aim_team"
	// AimTeamDisplayName 是作为发送者展示时的回退名称；服务端下发的 nickname 优先。
	AimTeamDisplayName = "AIM 团队"
)

// 通知严重程度。客户端据此决定视觉强调，不要自行推断。
const (
	NotifySeverityInfo     = "info"
	NotifySeverityWarning  = "warning"
	NotifySeverityCritical = "critical"
)

// 通知动作：客户端按 key 打开真实页面，不允许各自拼路由。
const (
	NotifyActionNone     = ""
	NotifyActionSecurity = "account.security"
	NotifyActionDevices  = "account.devices"
	NotifyActionStatus   = "account.status"
	NotifyActionContact  = "support.contact"
)

// 账号事件类型（与服务端 pkg/accountnotify 的 EventType 一一对应）。
const (
	NotifyEventRegistered      = "account.registered"
	NotifyEventFirstLogin      = "account.first_login"
	NotifyEventNewDeviceLogin  = "account.new_device_login"
	NotifyEventSuspiciousLogin = "account.suspicious_login"
	NotifyEventPasswordChanged = "account.password_changed"
	NotifyEventPasswordReset   = "account.password_reset"
	NotifyEventMFAEnabled      = "account.mfa_enabled"
	NotifyEventMFADisabled     = "account.mfa_disabled"
	NotifyEventDeviceRevoked   = "account.device_revoked"
	NotifyEventDisabled        = "account.disabled"
	NotifyEventRestored        = "account.restored"
	NotifyEventSecurityChanged = "account.security_changed"
	// NotifyMetadataVersion 是当前解析器支持的 Ex 结构版本。
	NotifyMetadataVersion = 1
)

// NotifyDevice 是通知里可公开的设备信息（只有平台与展示名，绝不包含 IP / token / 设备指纹）。
type NotifyDevice struct {
	Type string `json:"type,omitempty"`
	Name string `json:"name,omitempty"`
}

// AccountNotification 是「AIM 团队」消息 Ex 字段的结构化模型。
//
// 三端（Android / iOS / Web）必须通过本模型解析，不要各自维护一份 JSON 字段表：
// 协议演进时只改这里，客户端只消费字段。
type AccountNotification struct {
	NotificationID  string        `json:"notification_id"`
	EventType       string        `json:"event_type"`
	Title           string        `json:"title"`
	Body            string        `json:"body"`
	Severity        string        `json:"severity"`
	Action          string        `json:"action,omitempty"`
	MetadataVersion int32         `json:"metadata_version"`
	OccurredAt      int64         `json:"occurred_at"`
	Source          string        `json:"source,omitempty"`
	Device          *NotifyDevice `json:"device,omitempty"`
}

// IsAimTeam 判断一条消息是否来自官方系统通知账号。
//
// 只认发送者 UserID：服务端保证该 ID 不会被普通用户注册，
// 且只有服务端以 SysMsgType 身份才能代发（客户端 SendMsg 会被服务端拒绝）。
func (m *MsgStruct) IsAimTeam() bool {
	return m != nil && m.SendID == AimTeamUserID
}

// AccountNotification 解析官方账号消息的 Ex 字段。
//
// 返回 ok=false 的三种情况：不是 AIM 团队的消息、Ex 为空、Ex 不满足最小结构
// （缺 notification_id 或 title）。解析失败不等于消息无效——正文仍按普通文本消息展示。
func (m *MsgStruct) AccountNotification() (*AccountNotification, bool) {
	if !m.IsAimTeam() {
		return nil, false
	}
	return ParseAccountNotification(m.Ex)
}

// ParseAccountNotification 解析 Ex 中的通知元数据；对未知字段宽容，对必需字段严格。
func ParseAccountNotification(ex string) (*AccountNotification, bool) {
	ex = strings.TrimSpace(ex)
	if ex == "" || !strings.HasPrefix(ex, "{") {
		return nil, false
	}
	var n AccountNotification
	if err := json.Unmarshal([]byte(ex), &n); err != nil {
		return nil, false
	}
	if strings.TrimSpace(n.NotificationID) == "" || strings.TrimSpace(n.Title) == "" {
		return nil, false
	}
	if n.Severity == "" {
		n.Severity = NotifySeverityInfo
	}
	return &n, true
}

// IsHighRisk 表示需要更强视觉强调（warning / critical）。
func (n *AccountNotification) IsHighRisk() bool {
	if n == nil {
		return false
	}
	return n.Severity == NotifySeverityWarning || n.Severity == NotifySeverityCritical
}

// IsCritical 表示重要账号安全事件。
func (n *AccountNotification) IsCritical() bool {
	return n != nil && n.Severity == NotifySeverityCritical
}

// KnownAction 判断动作是否属于客户端已实现的入口，未实现的入口不应渲染按钮。
func (n *AccountNotification) KnownAction() bool {
	switch n.Action {
	case NotifyActionNone, NotifyActionSecurity, NotifyActionDevices, NotifyActionStatus, NotifyActionContact:
		return true
	}
	return false
}
