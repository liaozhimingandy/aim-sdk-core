package api

// 消息回应（Reaction）的服务端契约。
//
// 字段与 Server `internal/api/reaction.go` 的请求/响应一一对应，是 Android / iOS / Web
// 三端共用的唯一事实源：端上不再各自拼 JSON、各自判断错误码。
type ReactionToggleReq struct {
	ConversationID string `json:"conversationID"`
	MessageID      string `json:"messageID"`
	Emoji          string `json:"emoji"`
}

// ReactionSummary 是单条消息某一 emoji 的聚合视图，Count 以 Server 返回为准。
type ReactionSummary struct {
	Emoji   string   `json:"emoji"`
	Count   int      `json:"count"`
	UserIDs []string `json:"userIDs"`
}

// ReactionToggleResp 是 add / remove 的返回，携带该消息最新的完整汇总。
type ReactionToggleResp struct {
	MessageID string            `json:"messageID"`
	Reactions []ReactionSummary `json:"reactions"`
}

type ReactionListReq struct {
	ConversationID string   `json:"conversationID"`
	MessageIDs     []string `json:"messageIDs,omitempty"`
}

type ReactionListItem struct {
	MessageID string            `json:"messageID"`
	Reactions []ReactionSummary `json:"reactions"`
}

type ReactionListResp struct {
	Items []ReactionListItem `json:"items"`
}

var (
	AddReaction    = newApi[ReactionToggleReq, ReactionToggleResp]("/msg/reaction/add")
	RemoveReaction = newApi[ReactionToggleReq, ReactionToggleResp]("/msg/reaction/remove")
	ListReactions  = newApi[ReactionListReq, ReactionListResp]("/msg/reaction/list")
)
