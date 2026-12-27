package client

import (
	"context"
	"strings"

	"aim/aim-sdk-core/aim_sdk"
	"aim/aim-sdk-core/core"
	"aim/aim-sdk-core/pkg/api"
	"aim/aim-sdk-core/sdk_struct"
)

// 消息回应（Reaction）的业务入口。
//
// 幂等、鉴权、聚合与计数全部由 Server 负责，SDK 只做三件事：
// 参数校验（白名单/长度，口径与 sdk_struct 一致）、带认证调用、把结果转成端上直接可用的结构。
// Reaction 不是聊天消息：不写消息表、不占 seq、不计未读。

const (
	// reactionCodeInvalidArgument 是 SDK 本地入参校验码，与 Server 业务错误码段（1xxx）区分。
	reactionCodeInvalidArgument int32 = 4101
	maxReactionListMessageIDs         = 100
)

// ReactionResult 是 add / remove 的返回：该消息最新的完整汇总。
type ReactionResult struct {
	MessageID string                       `json:"messageID"`
	Reactions []sdk_struct.ReactionSummary `json:"reactions"`
}

// ReactionListEntry 是批量查询里单条消息的汇总。
type ReactionListEntry struct {
	MessageID string                       `json:"messageID"`
	Reactions []sdk_struct.ReactionSummary `json:"reactions"`
}

func (i *IM) reactionContext(ctx context.Context) (context.Context, context.CancelFunc, error) {
	_, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.User() != nil })
	if err != nil {
		return nil, nil, err
	}
	return opCtx, cancel, nil
}

func validateReactionTarget(messageID, emoji string) error {
	if strings.TrimSpace(messageID) == "" {
		return core.NewError(core.KindInvalidArgument, reactionCodeInvalidArgument, "", "reaction: messageID is required", nil)
	}
	if len(messageID) > sdk_struct.MaxReactionMessageIDLen {
		return core.NewError(core.KindInvalidArgument, reactionCodeInvalidArgument, "", "reaction: messageID too long", nil)
	}
	if len(emoji) > sdk_struct.MaxReactionEmojiLen {
		return core.NewError(core.KindInvalidArgument, reactionCodeInvalidArgument, "", "reaction: emoji too long", nil)
	}
	if !sdk_struct.IsAllowedReaction(emoji) {
		return core.NewError(core.KindInvalidArgument, reactionCodeInvalidArgument, "", "reaction: unsupported emoji", nil)
	}
	return nil
}

func toReactionSummaries(in []api.ReactionSummary) []sdk_struct.ReactionSummary {
	if len(in) == 0 {
		return []sdk_struct.ReactionSummary{}
	}
	out := make([]sdk_struct.ReactionSummary, 0, len(in))
	for _, s := range in {
		userIDs := s.UserIDs
		if userIDs == nil {
			userIDs = []string{}
		}
		out = append(out, sdk_struct.ReactionSummary{Emoji: s.Emoji, Count: s.Count, UserIDs: userIDs})
	}
	return out
}

// AddReaction 为消息添加回应（同 emoji 重复添加由 Server 保幂等）。
func (i *IM) AddReaction(ctx context.Context, conversationID, messageID, emoji string) (*ReactionResult, error) {
	if err := validateReactionTarget(messageID, emoji); err != nil {
		return nil, err
	}
	opCtx, cancel, err := i.reactionContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.AddReaction.Invoke(opCtx, &api.ReactionToggleReq{
		ConversationID: conversationID,
		MessageID:      messageID,
		Emoji:          emoji,
	})
	if err != nil {
		return nil, err
	}
	return &ReactionResult{MessageID: res.MessageID, Reactions: toReactionSummaries(res.Reactions)}, nil
}

// RemoveReaction 取消回应；服务端保证同一用户同一 emoji 只有一行。
func (i *IM) RemoveReaction(ctx context.Context, conversationID, messageID, emoji string) (*ReactionResult, error) {
	if err := validateReactionTarget(messageID, emoji); err != nil {
		return nil, err
	}
	opCtx, cancel, err := i.reactionContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.RemoveReaction.Invoke(opCtx, &api.ReactionToggleReq{
		ConversationID: conversationID,
		MessageID:      messageID,
		Emoji:          emoji,
	})
	if err != nil {
		return nil, err
	}
	return &ReactionResult{MessageID: res.MessageID, Reactions: toReactionSummaries(res.Reactions)}, nil
}

// ListReactions 批量拉取回应汇总；一次最多 100 条消息，避免大群全量扫描。
func (i *IM) ListReactions(ctx context.Context, conversationID string, messageIDs []string) ([]ReactionListEntry, error) {
	ids := make([]string, 0, len(messageIDs))
	seen := make(map[string]struct{}, len(messageIDs))
	for _, id := range messageIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
		if len(ids) >= maxReactionListMessageIDs {
			break
		}
	}
	if strings.TrimSpace(conversationID) == "" && len(ids) == 0 {
		return []ReactionListEntry{}, nil
	}
	opCtx, cancel, err := i.reactionContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.ListReactions.Invoke(opCtx, &api.ReactionListReq{ConversationID: conversationID, MessageIDs: ids})
	if err != nil {
		return nil, err
	}
	out := make([]ReactionListEntry, 0, len(res.Items))
	for _, item := range res.Items {
		out = append(out, ReactionListEntry{MessageID: item.MessageID, Reactions: toReactionSummaries(item.Reactions)})
	}
	return out, nil
}
