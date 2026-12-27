package sdk_struct

import "strings"

// Reaction 是「消息回应」在 SDK Core 侧的统一定义。
//
// 它与 Server 端 pkg/common/msgcontent.Reaction 字段一一对应，是 Android / iOS /
// Web 三端共享的唯一协议事实源：客户端只负责采集 emoji 与展示聚合结果，
// 幂等、鉴权、聚合、计数全部由 Server 负责，不允许各端重复实现业务规则。
//
// 说明：Reaction 不是聊天消息，不进入会话历史、不占 seq、不计未读，
// 因此这里只描述协议与展示模型，不参与 OutgoingMessageDraft 的发送链路。
type Reaction struct {
	MessageID      string `json:"messageID"`
	ConversationID string `json:"conversationID,omitempty"`
	Emoji          string `json:"emoji"`
	Action         string `json:"action,omitempty"`
}

const (
	ReactionActionAdd    = "add"
	ReactionActionRemove = "remove"

	MaxReactionMessageIDLen = 128
	MaxReactionEmojiLen     = 32
)

// AllowedReactions 是产品约定的 6 个回应，顺序即客户端快捷栏顺序。
var AllowedReactions = []string{"👍", "❤️", "😂", "😮", "😢", "🙏"}

// IsAllowedReaction 精确匹配白名单表情（不做 trim，避免服务端与客户端判断不一致）。
func IsAllowedReaction(emoji string) bool {
	for _, allowed := range AllowedReactions {
		if emoji == allowed {
			return true
		}
	}
	return false
}

// NormalizeReactionAction 把空 action 归一为 add，未知 action 原样返回交给调用方拒绝。
func NormalizeReactionAction(action string) string {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "":
		return ReactionActionAdd
	case ReactionActionAdd, ReactionActionRemove:
		return strings.ToLower(strings.TrimSpace(action))
	default:
		return action
	}
}

// ReactionSummary 是单条消息某一 emoji 的聚合视图：
// Count 为最终计数（以 Server 返回为准），UserIDs 用于「谁回应了」列表，
// Mine 由客户端用当前登录 uid 与 UserIDs 比对得出，仅用于高亮自己的回应。
type ReactionSummary struct {
	Emoji   string   `json:"emoji"`
	Count   int      `json:"count"`
	UserIDs []string `json:"userIDs"`
}

// Mine 判断当前用户是否在这条回应的用户列表里。
func (s ReactionSummary) Mine(uid string) bool {
	if uid == "" {
		return false
	}
	for _, id := range s.UserIDs {
		if id == uid {
			return true
		}
	}
	return false
}

// ToggleTarget 计算点击某个 emoji 时应执行的动作：已回应则取消，否则添加。
func ToggleTarget(current []ReactionSummary, emoji, uid string) string {
	for _, s := range current {
		if s.Emoji == emoji && s.Mine(uid) {
			return ReactionActionRemove
		}
	}
	return ReactionActionAdd
}
