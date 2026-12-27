package utils

import "strings"

// AIM ID Standard 1.1：会话 ID 规则（与服务端 pkg/common/convid 必须完全一致）。
//
//	单聊 si_<a>$<b>、单聊通知 sn_<a>$<b>、通知 n_<a>$<b>（群通知 n_<groupID>）
//	读群 sg_<groupID>、写群 g_<groupID>
//
// 与 1.0 的区别：成员之间用 "$" 而不是 "_"。user_id 自带 "u_" 前缀，
// 用 "_" 拼接会让 "si_u_A_u_B" 无法无歧义解析（本地库表名 im_message_<conversationID>
// 也要求分隔符不能是 "."），因此统一改成 "$"。
const ConvIDSep = "$"

// SortPair 返回字典序升序的两个 ID，保证收发双方推导出同一个会话 ID。
func SortPair(a, b string) (string, string) {
	if a <= b {
		return a, b
	}
	return b, a
}

// SingleConversationID 生成单聊会话 ID：si_<a>$<b>。
func SingleConversationID(a, b string) string {
	x, y := SortPair(a, b)
	return "si_" + x + ConvIDSep + y
}

// SingleNotificationConversationID 生成单聊通知会话 ID：sn_<a>$<b>。
func SingleNotificationConversationID(a, b string) string {
	x, y := SortPair(a, b)
	return "sn_" + x + ConvIDSep + y
}

// NotificationConversationID 生成通知会话 ID：n_<a>$<b>。
func NotificationConversationID(a, b string) string {
	x, y := SortPair(a, b)
	return "n_" + x + ConvIDSep + y
}

// GroupConversationID 生成读群会话 ID：sg_<groupID>。
func GroupConversationID(groupID string) string {
	return "sg_" + groupID
}

// ShortGroupConversationID 生成写群会话 ID：g_<groupID>。
func ShortGroupConversationID(groupID string) string {
	return "g_" + groupID
}

// SplitSingleConversationID 解析单聊会话 ID 的双方；非 1.1 格式返回 ok=false，
// 调用方必须改用会话记录里的 user_id，不允许按 "_" 盲切。
func SplitSingleConversationID(conversationID string) (a, b string, ok bool) {
	rest, found := strings.CutPrefix(conversationID, "si_")
	if !found {
		return "", "", false
	}
	parts := strings.SplitN(rest, ConvIDSep, 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	if parts[0] > parts[1] {
		parts[0], parts[1] = parts[1], parts[0]
	}
	return parts[0], parts[1], true
}

// GroupIDOfConversationID 从群会话 ID 里取出 group_id；非群会话返回空。
func GroupIDOfConversationID(conversationID string) string {
	if rest, ok := strings.CutPrefix(conversationID, "sg_"); ok {
		return rest
	}
	if rest, ok := strings.CutPrefix(conversationID, "g_"); ok {
		return rest
	}
	return ""
}
