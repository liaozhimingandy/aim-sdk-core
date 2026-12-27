package client

import (
	"context"
	"strings"

	"aim/aim-sdk-core/aim_sdk"
	"aim/aim-sdk-core/core"
	"aim/aim-sdk-core/pkg/api"

	pbofficial "github.com/aim-im/aim-protocol/official"
)

// 官方账号平台（Official Accounts）在 SDK Core 的统一入口。
//
// 约定：
//   - 这里只做参数校验、上下文绑定与错误映射，业务规则（认证、RBAC、能力、广播）
//     一律由 Server 判定，SDK 不允许出现第二套判权逻辑；
//   - 所有方法要求已登录，返回结构直接复用 aim-protocol/official，保证五端字段一致；
//   - 发送者身份、成员角色、能力字段只从 Server 读取，客户端传入值不会被采信。

func (i *IM) officialContext(ctx context.Context) (context.Context, context.CancelFunc, error) {
	_, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.User() != nil })
	if err != nil {
		return nil, nil, err
	}
	return opCtx, cancel, nil
}

// CodeOfficialInvalidArgument 是 SDK 侧的入参校验错误码（19xx 段为业务扩展段）。
const CodeOfficialInvalidArgument int32 = 1951

func officialInvalidArg(msg string) error {
	return core.NewError(core.KindInvalidArgument, CodeOfficialInvalidArgument, "", "official: "+msg, nil)
}

// ListOfficialAccounts 发现/搜索官方账号。
func (i *IM) ListOfficialAccounts(ctx context.Context, req *pbofficial.ListAccountsReq) (*pbofficial.ListAccountsResp, error) {
	if req == nil {
		req = &pbofficial.ListAccountsReq{}
	}
	opCtx, cancel, err := i.officialContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.OfficialListAccounts.Invoke(opCtx, req)
	if err != nil {
		return nil, mapQRError(err)
	}
	return res, nil
}

// GetOfficialAccount 读取主页信息（支持 ID / username / IMUserID 三种键）。
func (i *IM) GetOfficialAccount(ctx context.Context, req *pbofficial.GetAccountReq) (*pbofficial.AccountDetail, error) {
	if req == nil || (strings.TrimSpace(req.OfficialAccountID) == "" &&
		strings.TrimSpace(req.Username) == "" && strings.TrimSpace(req.IMUserID) == "") {
		return nil, officialInvalidArg("officialAccountID / username / imUserID is required")
	}
	opCtx, cancel, err := i.officialContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.OfficialAccountDetail.Invoke(opCtx, req)
	if err != nil {
		return nil, mapQRError(err)
	}
	return res, nil
}

// ResolveOfficialIdentity 把聊天里的 sendID 解析成官方账号身份。
// 非官方账号返回错误，调用方应回落到普通用户展示。
func (i *IM) ResolveOfficialIdentity(ctx context.Context, imUserID string) (*pbofficial.AccountSummary, error) {
	imUserID = strings.TrimSpace(imUserID)
	if imUserID == "" {
		return nil, officialInvalidArg("imUserID is required")
	}
	opCtx, cancel, err := i.officialContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.OfficialResolveIdentity.Invoke(opCtx, &pbofficial.GetAccountReq{IMUserID: imUserID})
	if err != nil {
		return nil, mapQRError(err)
	}
	return res, nil
}

// FollowOfficialAccount / UnfollowOfficialAccount 是幂等操作。
func (i *IM) FollowOfficialAccount(ctx context.Context, accountID string) (*pbofficial.FollowResp, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return nil, officialInvalidArg("officialAccountID is required")
	}
	opCtx, cancel, err := i.officialContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.OfficialFollow.Invoke(opCtx, &pbofficial.FollowReq{OfficialAccountID: accountID})
	if err != nil {
		return nil, mapQRError(err)
	}
	return res, nil
}

func (i *IM) UnfollowOfficialAccount(ctx context.Context, accountID string) (*pbofficial.FollowResp, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return nil, officialInvalidArg("officialAccountID is required")
	}
	opCtx, cancel, err := i.officialContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.OfficialUnfollow.Invoke(opCtx, &pbofficial.FollowReq{OfficialAccountID: accountID})
	if err != nil {
		return nil, mapQRError(err)
	}
	return res, nil
}

// SetOfficialNotifyPolicy 只控制该账号的通知偏好；announcement 不受营销开关影响（Server 保证）。
func (i *IM) SetOfficialNotifyPolicy(ctx context.Context, accountID string, policy map[string]bool) (map[string]bool, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return nil, officialInvalidArg("officialAccountID is required")
	}
	opCtx, cancel, err := i.officialContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.OfficialUpdateNotify.Invoke(opCtx, &pbofficial.UpdateNotifyPolicyReq{
		OfficialAccountID: accountID, Policy: policy,
	})
	if err != nil {
		return nil, mapQRError(err)
	}
	if res == nil {
		return nil, nil
	}
	// 统一返回扁平 map，避免把 JSON 解码细节漏给调用方。
	out, _ := (*res)["policy"].(map[string]any)
	flat := make(map[string]bool, len(out))
	for k, v := range out {
		if b, ok := v.(bool); ok {
			flat[k] = b
		}
	}
	return flat, nil
}

// ListFollowedOfficialAccounts 关注列表。
func (i *IM) ListFollowedOfficialAccounts(ctx context.Context, page, pageSize int) (*pbofficial.ListAccountsResp, error) {
	opCtx, cancel, err := i.officialContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.OfficialListFollowed.Invoke(opCtx, &pbofficial.ListFollowedReq{Page: page, PageSize: pageSize})
	if err != nil {
		return nil, mapQRError(err)
	}
	return res, nil
}

// OpenOfficialConversation 开通/复用与官方账号的单聊，返回会话 ID 与传输身份。
// 注意：返回的 imUserID 只用于消息链路，展示身份必须使用 officialAccountID。
func (i *IM) OpenOfficialConversation(ctx context.Context, accountID string) (*pbofficial.OpenConversationResp, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return nil, officialInvalidArg("officialAccountID is required")
	}
	opCtx, cancel, err := i.officialContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.OfficialOpenChat.Invoke(opCtx, &pbofficial.OpenConversationReq{OfficialAccountID: accountID})
	if err != nil {
		return nil, mapQRError(err)
	}
	return res, nil
}

// SendOfficialMessage 由有权限的运营成员代发私聊消息（Server 校验角色与账号状态）。
func (i *IM) SendOfficialMessage(ctx context.Context, req *pbofficial.SendOfficialMessageReq) (*pbofficial.SendOfficialMessageResp, error) {
	if req == nil || strings.TrimSpace(req.OfficialAccountID) == "" || strings.TrimSpace(req.ToUserID) == "" ||
		strings.TrimSpace(req.Text) == "" {
		return nil, officialInvalidArg("officialAccountID / toUserID / text are required")
	}
	opCtx, cancel, err := i.officialContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.OfficialSendMessage.Invoke(opCtx, req)
	if err != nil {
		return nil, mapQRError(err)
	}
	return res, nil
}

// ListOfficialPosts 动态列表；includeDrafts 只对有 post.write 权限的成员生效。
func (i *IM) ListOfficialPosts(ctx context.Context, req *pbofficial.ListPostsReq) (*pbofficial.ListPostsResp, error) {
	if req == nil || strings.TrimSpace(req.OfficialAccountID) == "" {
		return nil, officialInvalidArg("officialAccountID is required")
	}
	opCtx, cancel, err := i.officialContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.OfficialListPosts.Invoke(opCtx, req)
	if err != nil {
		return nil, mapQRError(err)
	}
	return res, nil
}

// GetOfficialPost 动态详情（FOLLOWERS 可见性由 Server 判权）。
func (i *IM) GetOfficialPost(ctx context.Context, postID string) (*pbofficial.Post, error) {
	postID = strings.TrimSpace(postID)
	if postID == "" {
		return nil, officialInvalidArg("postID is required")
	}
	opCtx, cancel, err := i.officialContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.OfficialPostDetail.Invoke(opCtx, &pbofficial.GetPostReq{PostID: postID})
	if err != nil {
		return nil, mapQRError(err)
	}
	return res, nil
}

// GetOfficialFeed 已关注账号的动态信息流。
func (i *IM) GetOfficialFeed(ctx context.Context, page, pageSize int) (*pbofficial.ListPostsResp, error) {
	opCtx, cancel, err := i.officialContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.OfficialFeed.Invoke(opCtx, &pbofficial.ListFollowedReq{Page: page, PageSize: pageSize})
	if err != nil {
		return nil, mapQRError(err)
	}
	return res, nil
}

// ReportOfficialPost 举报动态（幂等：同一用户对同一动态只留一条待处理记录）。
func (i *IM) ReportOfficialPost(ctx context.Context, accountID, postID, reason, detail string) error {
	postID = strings.TrimSpace(postID)
	if postID == "" || strings.TrimSpace(reason) == "" {
		return officialInvalidArg("postID and reason are required")
	}
	opCtx, cancel, err := i.officialContext(ctx)
	if err != nil {
		return err
	}
	defer cancel()
	_, err = api.OfficialReportPost.Invoke(opCtx, &pbofficial.ReportReq{
		OfficialAccountID: strings.TrimSpace(accountID), PostID: postID,
		Reason: strings.TrimSpace(reason), Detail: detail,
	})
	if err != nil {
		return mapQRError(err)
	}
	return nil
}

// CreateOfficialPost 由运营成员创建动态/文章。
func (i *IM) CreateOfficialPost(ctx context.Context, req *pbofficial.CreatePostReq) (string, error) {
	if req == nil || strings.TrimSpace(req.OfficialAccountID) == "" || strings.TrimSpace(req.Title) == "" {
		return "", officialInvalidArg("officialAccountID and title are required")
	}
	opCtx, cancel, err := i.officialContext(ctx)
	if err != nil {
		return "", err
	}
	defer cancel()
	res, err := api.OfficialCreatePost.Invoke(opCtx, req)
	if err != nil {
		return "", mapQRError(err)
	}
	if res == nil {
		return "", nil
	}
	return (*res)["post_id"], nil
}

// PublishOfficialPost / WithdrawOfficialPost 切换动态发布状态。
func (i *IM) PublishOfficialPost(ctx context.Context, postID string) (string, error) {
	return i.officialPostAction(ctx, postID, func(opCtx context.Context, req *pbofficial.PostActionReq) (*map[string]string, error) {
		return api.OfficialPublishPost.Invoke(opCtx, req)
	})
}

func (i *IM) WithdrawOfficialPost(ctx context.Context, postID string) (string, error) {
	return i.officialPostAction(ctx, postID, func(opCtx context.Context, req *pbofficial.PostActionReq) (*map[string]string, error) {
		return api.OfficialWithdrawPost.Invoke(opCtx, req)
	})
}

func (i *IM) officialPostAction(ctx context.Context, postID string,
	call func(context.Context, *pbofficial.PostActionReq) (*map[string]string, error)) (string, error) {
	postID = strings.TrimSpace(postID)
	if postID == "" {
		return "", officialInvalidArg("postID is required")
	}
	opCtx, cancel, err := i.officialContext(ctx)
	if err != nil {
		return "", err
	}
	defer cancel()
	res, err := call(opCtx, &pbofficial.PostActionReq{PostID: postID})
	if err != nil {
		return "", mapQRError(err)
	}
	if res == nil {
		return "", nil
	}
	return (*res)["status"], nil
}

// CreateOfficialBroadcast / StartOfficialBroadcast 广播任务（只写投递台账，不发 IM 消息）。
func (i *IM) CreateOfficialBroadcast(ctx context.Context, accountID, postID string) (string, error) {
	accountID = strings.TrimSpace(accountID)
	postID = strings.TrimSpace(postID)
	if accountID == "" || postID == "" {
		return "", officialInvalidArg("officialAccountID and postID are required")
	}
	opCtx, cancel, err := i.officialContext(ctx)
	if err != nil {
		return "", err
	}
	defer cancel()
	res, err := api.OfficialCreateBroadcast.Invoke(opCtx, &pbofficial.CreateBroadcastReq{
		OfficialAccountID: accountID, PostID: postID,
	})
	if err != nil {
		return "", mapQRError(err)
	}
	if res == nil {
		return "", nil
	}
	return (*res)["broadcast_id"], nil
}

func (i *IM) PreviewOfficialBroadcast(ctx context.Context, broadcastID string) (*pbofficial.PreviewBroadcastResp, error) {
	broadcastID = strings.TrimSpace(broadcastID)
	if broadcastID == "" {
		return nil, officialInvalidArg("broadcastID is required")
	}
	opCtx, cancel, err := i.officialContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.OfficialPreviewBroadcast.Invoke(opCtx, &pbofficial.BroadcastActionReq{BroadcastID: broadcastID})
	if err != nil {
		return nil, mapQRError(err)
	}
	return res, nil
}

func (i *IM) StartOfficialBroadcast(ctx context.Context, broadcastID string) (map[string]any, error) {
	broadcastID = strings.TrimSpace(broadcastID)
	if broadcastID == "" {
		return nil, officialInvalidArg("broadcastID is required")
	}
	opCtx, cancel, err := i.officialContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.OfficialStartBroadcast.Invoke(opCtx, &pbofficial.BroadcastActionReq{BroadcastID: broadcastID})
	if err != nil {
		return nil, mapQRError(err)
	}
	if res == nil {
		return map[string]any{}, nil
	}
	out := make(map[string]any, len(*res))
	for k, v := range *res {
		out[k] = v
	}
	return out, nil
}