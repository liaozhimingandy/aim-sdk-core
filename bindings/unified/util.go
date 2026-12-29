package unified

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// 本文件收纳"端上各写一遍、规则又必须跨端一致"的纯函数：
//   - Access Token 声明解析（原先 Android JwtUtils / iOS Core/JWT.swift 各一份）
//   - 服务地址自愈判定（原先 Android EndpointHealer / iOS AppConfig 各一份）
//   - 通知提醒策略（原先 Android/iOS 各有一套免打扰与角标判断）
//
// 这些逻辑没有 IO、没有平台依赖，放进 SDK 后由 util.* / im.notificationPolicy 暴露，
// 端上只保留"取系统能力"的部分（Keychain/Keystore、系统通知投递、TCP 探测）。

// TokenClaims 是端上真正需要的 Access Token 声明。
type TokenClaims struct {
	Valid            bool   `json:"valid"`
	UserID           string `json:"userID"`
	PlatformID       int    `json:"platformID"`
	ExpiresAtMS      int64  `json:"expiresAtMS"`
	ExpiresInSeconds int64  `json:"expiresInSeconds"`
	IssuedAtMS       int64  `json:"issuedAtMS"`
	Error            string `json:"error,omitempty"`
}

// ParseToken 解析 JWT payload（不验签，签名校验永远在服务端）。
//
// 兼容 aim-server 的两种命名：UserID/userID、PlatformID/platformID；
// exp 按秒处理并换算成毫秒，ExpiresAt 允许直接给毫秒（>1e12 视为毫秒）。
func ParseToken(token string, nowMS int64) TokenClaims {
	out := TokenClaims{}
	raw := strings.TrimSpace(token)
	raw = strings.TrimPrefix(raw, "Bearer ")
	raw = strings.TrimSpace(raw)
	parts := strings.Split(raw, ".")
	if len(parts) < 2 {
		out.Error = "token is not a JWT"
		return out
	}
	payload, err := decodeJWTSegment(parts[1])
	if err != nil {
		out.Error = "token payload is not base64url: " + err.Error()
		return out
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		out.Error = "token payload is not JSON: " + err.Error()
		return out
	}
	out.Valid = true
	out.UserID = firstString(claims, "UserID", "userID", "UserId")
	out.PlatformID = int(firstNumber(claims, "PlatformID", "platformID"))
	if exp := firstNumber(claims, "exp"); exp > 0 {
		out.ExpiresAtMS = int64(exp) * 1000
	} else if expMS := firstNumber(claims, "ExpiresAt", "expiresAt"); expMS > 0 {
		if expMS > 1e12 {
			out.ExpiresAtMS = int64(expMS)
		} else {
			out.ExpiresAtMS = int64(expMS) * 1000
		}
	}
	if iat := firstNumber(claims, "iat"); iat > 0 {
		out.IssuedAtMS = int64(iat) * 1000
	}
	if out.ExpiresAtMS > 0 {
		sec := (out.ExpiresAtMS - nowMS) / 1000
		if sec < 0 {
			sec = 0
		}
		out.ExpiresInSeconds = sec
	} else {
		out.ExpiresInSeconds = -1
	}
	return out
}

func decodeJWTSegment(seg string) ([]byte, error) {
	if b, err := base64.RawURLEncoding.DecodeString(seg); err == nil {
		return b, nil
	}
	if b, err := base64.URLEncoding.DecodeString(seg); err == nil {
		return b, nil
	}
	return base64.StdEncoding.DecodeString(seg)
}

func firstString(claims map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := claims[k]; ok {
			if s, ok := v.(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}

func firstNumber(claims map[string]any, keys ...string) float64 {
	for _, k := range keys {
		switch v := claims[k].(type) {
		case float64:
			return v
		case json.Number:
			if f, err := v.Float64(); err == nil {
				return f
			}
		case string:
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				return f
			}
		}
	}
	return 0
}

// HealRequest 是服务地址自愈的输入。
//
// 可达性由端上探测后传入（TCP 探测依赖平台 socket，不进 SDK），
// 判定规则本身放在 SDK，避免 Android/iOS 对"什么算官方域名、哪些端口不许直连"理解不一致。
type HealRequest struct {
	Current           string `json:"current"`
	Official          string `json:"official"`
	CurrentReachable  bool   `json:"currentReachable"`
	OfficialReachable bool   `json:"officialReachable"`
}

// HealResult 是自愈结论：Changed 为 true 时应把 URL 写回本地设置。
type HealResult struct {
	URL     string `json:"url"`
	Changed bool   `json:"changed"`
	Action  string `json:"action"`
	Reason  string `json:"reason"`
}

// backendPorts 是 AIM 内部服务端口：只给 nginx 在容器网络里用，
// 端上直连会绕过 Host 分流与 TLS，外网也一定不可达，出现即判非法。
var backendPorts = map[int]bool{
	10001: true, 10002: true, 10005: true,
	7880: true, 7881: true, 7882: true,
	9000: true, 9001: true,
}

// HealEndpoint 判定当前持久化的服务地址是否应该回落到官方地址。
//
// 规则（顺序敏感）：
//  1. 已经是官方域名（含同站点子域）→ 保持；
//  2. 命中内部服务端口 → 无论是否可达都回落到官方（正式链路只有域名入口一条）；
//  3. 自定义地址当前可达 → 保持（局域网联调中）；
//  4. 自定义地址不可达、官方可达 → 回落；
//  5. 都不可达（整体离线）→ 保持，不把用户手填的地址悄悄改掉。
func HealEndpoint(req HealRequest) HealResult {
	current := strings.TrimSpace(req.Current)
	official := strings.TrimSpace(req.Official)
	if current == "" {
		return HealResult{URL: official, Changed: official != "", Action: "fallback", Reason: "empty_current"}
	}
	if official == "" {
		return HealResult{URL: current, Action: "keep", Reason: "no_official"}
	}
	if isSameOrSubdomainHost(current, official) {
		return HealResult{URL: current, Action: "keep", Reason: "official_host"}
	}
	if _, port, ok := splitEndpoint(current); ok && backendPorts[port] {
		return HealResult{URL: official, Changed: true, Action: "fallback", Reason: "direct_backend_port"}
	}
	if req.CurrentReachable {
		return HealResult{URL: current, Action: "keep", Reason: "reachable"}
	}
	if req.OfficialReachable {
		return HealResult{URL: official, Changed: true, Action: "fallback", Reason: "custom_unreachable"}
	}
	return HealResult{URL: current, Action: "keep", Reason: "offline"}
}

func isSameOrSubdomainHost(current, official string) bool {
	curHost, _, ok := splitEndpoint(current)
	if !ok {
		return false
	}
	offHost, _, ok := splitEndpoint(official)
	if !ok || offHost == "" {
		return false
	}
	curHost = strings.ToLower(curHost)
	offHost = strings.ToLower(offHost)
	if curHost == offHost {
		return true
	}
	// 官方入口与媒体/文件域名是同站点不同子域（api./file./ws./rtc.），
	// 因此按"官方域名的站点根"做后缀判定：api.aim.alsoapp.com → alsoapp.com。
	root := siteRoot(offHost)
	if root == "" || !strings.Contains(root, ".") {
		return false
	}
	return curHost == root || strings.HasSuffix(curHost, "."+root)
}

// siteRoot 取域名的站点根（末两段）：api.aim.alsoapp.com → alsoapp.com。
func siteRoot(host string) string {
	labels := strings.Split(host, ".")
	if len(labels) <= 2 {
		return host
	}
	return strings.Join(labels[len(labels)-2:], ".")
}

// splitEndpoint 解析 host 与端口，容忍缺 scheme 的输入（"192.168.1.5:10002"）。
func splitEndpoint(raw string) (host string, port int, ok bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", 0, false
	}
	candidate := raw
	if !strings.Contains(raw, "://") {
		candidate = "//" + raw
	}
	u, err := url.Parse(candidate)
	if err != nil || u.Host == "" {
		return "", 0, false
	}
	host = u.Hostname()
	portStr := u.Port()
	if portStr != "" {
		p, err := strconv.Atoi(portStr)
		if err != nil {
			return host, 0, host != ""
		}
		return host, p, true
	}
	if strings.HasPrefix(strings.ToLower(u.Scheme), "https") || strings.HasPrefix(strings.ToLower(u.Scheme), "wss") {
		return host, 443, true
	}
	return host, 80, true
}

// DNDWindow 是免打扰时段配置（分钟粒度，支持跨零点，如 23:00–07:30）。
type DNDWindow struct {
	Enabled     bool `json:"enabled"`
	StartMinute int  `json:"startMinute"`
	EndMinute   int  `json:"endMinute"`
}

// NotificationRequest 是"这条消息该不该提醒"的输入。
//
// 端上只需要把当前状态填进来：会话的接收选项、@ 类型、当前前台会话、免打扰时段。
type NotificationRequest struct {
	ConversationID         string    `json:"conversationID"`
	RecvMsgOpt             int32     `json:"recvMsgOpt"`
	GroupAtType            int32     `json:"groupAtType"`
	ForegroundConversation string    `json:"foregroundConversationID"`
	AppInForeground        bool      `json:"appInForeground"`
	NowMS                  int64     `json:"nowMS"`
	DND                    DNDWindow `json:"dnd"`
}

// NotificationDecision 是统一后的提醒结论。
//
// BadgeMode: number（数字角标）/ dot（静音会话只显示圆点）/ none。
type NotificationDecision struct {
	Notify    bool   `json:"notify"`
	Sound     bool   `json:"sound"`
	Vibrate   bool   `json:"vibrate"`
	BadgeMode string `json:"badgeMode"`
	Reason    string `json:"reason"`
}

// DecideNotification 是跨端唯一的提醒策略。
//
// 规则：
//   - recvMsgOpt==1（不接收）：不提醒、无角标；
//   - 应用在前台且正在看这个会话：不弹通知，但角标照常（number）；
//   - 应用退到后台时，即使端上残留了上次前台会话，仍按后台正常提醒；
//   - recvMsgOpt==2（免打扰）：默认不提醒、角标退化为 dot；被 @ 时仍提醒（微信行为）；
//   - 免打扰时段内：不提醒、不响铃，角标保留 number；被 @ 时恢复提醒与响铃；
//   - 其余：正常提醒。
func DecideNotification(req NotificationRequest) NotificationDecision {
	now := req.NowMS
	if now == 0 {
		now = time.Now().UnixMilli()
	}
	if req.RecvMsgOpt == 1 {
		return NotificationDecision{Notify: false, Sound: false, Vibrate: false, BadgeMode: "none", Reason: "receive_opt_rejected"}
	}
	if req.AppInForeground && req.ConversationID != "" && req.ConversationID == req.ForegroundConversation {
		return NotificationDecision{Notify: false, Sound: false, Vibrate: false, BadgeMode: "number", Reason: "foreground_conversation"}
	}
	mentioned := req.GroupAtType > 0
	muted := req.RecvMsgOpt == 2
	inDND := dndActive(now, req.DND)

	if muted {
		if mentioned {
			return NotificationDecision{Notify: true, Sound: true, Vibrate: true, BadgeMode: "number", Reason: "muted_but_mentioned"}
		}
		return NotificationDecision{Notify: false, Sound: false, Vibrate: false, BadgeMode: "dot", Reason: "muted"}
	}
	if inDND {
		if mentioned {
			return NotificationDecision{Notify: true, Sound: true, Vibrate: true, BadgeMode: "number", Reason: "dnd_but_mentioned"}
		}
		return NotificationDecision{Notify: false, Sound: false, Vibrate: false, BadgeMode: "number", Reason: "dnd_window"}
	}
	if !req.AppInForeground {
		return NotificationDecision{Notify: true, Sound: true, Vibrate: true, BadgeMode: "number", Reason: "background"}
	}
	return NotificationDecision{Notify: true, Sound: true, Vibrate: true, BadgeMode: "number", Reason: "default"}
}

// dndActive 判断当前是否落在免打扰时段内，支持跨零点区间。
func dndActive(nowMS int64, w DNDWindow) bool {
	if !w.Enabled {
		return false
	}
	start, end := w.StartMinute, w.EndMinute
	if start < 0 || start >= 24*60 || end < 0 || end >= 24*60 {
		return false
	}
	// start == end 表示「全天免打扰」：端上只有开关、没有时段配置时用它表达。
	if start == end {
		return true
	}
	t := time.UnixMilli(nowMS).UTC()
	minute := t.Hour()*60 + t.Minute()
	if start < end {
		return minute >= start && minute < end
	}
	// 跨零点：23:00–07:30 表示 minute>=start 或 minute<end
	return minute >= start || minute < end
}
