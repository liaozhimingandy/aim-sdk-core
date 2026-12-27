package aim_sdk

import (
	"context"

	"aim/aim-sdk-core/aim_sdk_callback"
	"aim/aim-sdk-core/pkg/api"

	pbofficial "github.com/aim-im/aim-protocol/official"
)

// 官方账号平台（Official Accounts）的 legacy Invoke 入口。
//
// 非 Go 绑定（Kotlin/Swift/C ABI）通过 aim_sdk.Invoke("MethodName", argsJSON) 调用：
// 参数按声明类型从 JSON 解码，返回值由 call 统一封装成 {errCode,errMsg,data}。
//
// 这里直接用 pkg/api 的端点声明，鉴权 token 由 call_ 注入的上下文（含 operationID）
// 提供，与其它 REST 能力走同一条 HTTP 链路；本层不含任何业务规则。

func officialListAccounts(ctx context.Context, req *pbofficial.ListAccountsReq) (*pbofficial.ListAccountsResp, error) {
	return api.OfficialListAccounts.Invoke(ctx, req)
}

func officialGetAccount(ctx context.Context, req *pbofficial.GetAccountReq) (*pbofficial.AccountDetail, error) {
	return api.OfficialAccountDetail.Invoke(ctx, req)
}

func officialResolveIdentity(ctx context.Context, imUserID string) (*pbofficial.AccountSummary, error) {
	return api.OfficialResolveIdentity.Invoke(ctx, &pbofficial.GetAccountReq{IMUserID: imUserID})
}

func officialFollow(ctx context.Context, accountID string) (*pbofficial.FollowResp, error) {
	return api.OfficialFollow.Invoke(ctx, &pbofficial.FollowReq{OfficialAccountID: accountID})
}

func officialUnfollow(ctx context.Context, accountID string) (*pbofficial.FollowResp, error) {
	return api.OfficialUnfollow.Invoke(ctx, &pbofficial.FollowReq{OfficialAccountID: accountID})
}

func officialNotifyPolicy(ctx context.Context, req *pbofficial.UpdateNotifyPolicyReq) (*map[string]any, error) {
	return api.OfficialUpdateNotify.Invoke(ctx, req)
}

func officialFollowed(ctx context.Context, page, pageSize int32) (*pbofficial.ListAccountsResp, error) {
	return api.OfficialListFollowed.Invoke(ctx, &pbofficial.ListFollowedReq{Page: int(page), PageSize: int(pageSize)})
}

func officialOpenChat(ctx context.Context, accountID string) (*pbofficial.OpenConversationResp, error) {
	return api.OfficialOpenChat.Invoke(ctx, &pbofficial.OpenConversationReq{OfficialAccountID: accountID})
}

func officialSendMessage(ctx context.Context, req *pbofficial.SendOfficialMessageReq) (*pbofficial.SendOfficialMessageResp, error) {
	return api.OfficialSendMessage.Invoke(ctx, req)
}

func officialFeed(ctx context.Context, page, pageSize int32) (*pbofficial.ListPostsResp, error) {
	return api.OfficialFeed.Invoke(ctx, &pbofficial.ListFollowedReq{Page: int(page), PageSize: int(pageSize)})
}

func officialListPosts(ctx context.Context, req *pbofficial.ListPostsReq) (*pbofficial.ListPostsResp, error) {
	return api.OfficialListPosts.Invoke(ctx, req)
}

func officialGetPost(ctx context.Context, postID string) (*pbofficial.Post, error) {
	return api.OfficialPostDetail.Invoke(ctx, &pbofficial.GetPostReq{PostID: postID})
}

func officialCreatePost(ctx context.Context, req *pbofficial.CreatePostReq) (*map[string]string, error) {
	return api.OfficialCreatePost.Invoke(ctx, req)
}

func officialCreateBroadcast(ctx context.Context, req *pbofficial.CreateBroadcastReq) (*map[string]string, error) {
	return api.OfficialCreateBroadcast.Invoke(ctx, req)
}

func officialPreviewBroadcast(ctx context.Context, broadcastID string) (*pbofficial.PreviewBroadcastResp, error) {
	return api.OfficialPreviewBroadcast.Invoke(ctx, &pbofficial.BroadcastActionReq{BroadcastID: broadcastID})
}

func officialStartBroadcast(ctx context.Context, broadcastID string) (*map[string]any, error) {
	return api.OfficialStartBroadcast.Invoke(ctx, &pbofficial.BroadcastActionReq{BroadcastID: broadcastID})
}

// 以下是注册到 zz_invoke_registry 的公开方法（名称即跨语言调用名）。

func ListOfficialAccounts(callback aim_sdk_callback.Base, operationID string, req *pbofficial.ListAccountsReq) {
	call(callback, operationID, officialListAccounts, req)
}

func GetOfficialAccount(callback aim_sdk_callback.Base, operationID string, req *pbofficial.GetAccountReq) {
	call(callback, operationID, officialGetAccount, req)
}

func ResolveOfficialIdentity(callback aim_sdk_callback.Base, operationID string, imUserID string) {
	call(callback, operationID, officialResolveIdentity, imUserID)
}

func FollowOfficialAccount(callback aim_sdk_callback.Base, operationID string, accountID string) {
	call(callback, operationID, officialFollow, accountID)
}

func UnfollowOfficialAccount(callback aim_sdk_callback.Base, operationID string, accountID string) {
	call(callback, operationID, officialUnfollow, accountID)
}

func SetOfficialNotifyPolicy(callback aim_sdk_callback.Base, operationID string, req *pbofficial.UpdateNotifyPolicyReq) {
	call(callback, operationID, officialNotifyPolicy, req)
}

func ListFollowedOfficialAccounts(callback aim_sdk_callback.Base, operationID string, page int32, pageSize int32) {
	call(callback, operationID, officialFollowed, page, pageSize)
}

func OpenOfficialConversation(callback aim_sdk_callback.Base, operationID string, accountID string) {
	call(callback, operationID, officialOpenChat, accountID)
}

func SendOfficialMessage(callback aim_sdk_callback.Base, operationID string, req *pbofficial.SendOfficialMessageReq) {
	call(callback, operationID, officialSendMessage, req)
}

func GetOfficialFeed(callback aim_sdk_callback.Base, operationID string, page int32, pageSize int32) {
	call(callback, operationID, officialFeed, page, pageSize)
}

func ListOfficialPosts(callback aim_sdk_callback.Base, operationID string, req *pbofficial.ListPostsReq) {
	call(callback, operationID, officialListPosts, req)
}

func GetOfficialPost(callback aim_sdk_callback.Base, operationID string, postID string) {
	call(callback, operationID, officialGetPost, postID)
}

func CreateOfficialPost(callback aim_sdk_callback.Base, operationID string, req *pbofficial.CreatePostReq) {
	call(callback, operationID, officialCreatePost, req)
}

func CreateOfficialBroadcast(callback aim_sdk_callback.Base, operationID string, req *pbofficial.CreateBroadcastReq) {
	call(callback, operationID, officialCreateBroadcast, req)
}

func PreviewOfficialBroadcast(callback aim_sdk_callback.Base, operationID string, broadcastID string) {
	call(callback, operationID, officialPreviewBroadcast, broadcastID)
}

func StartOfficialBroadcast(callback aim_sdk_callback.Base, operationID string, broadcastID string) {
	call(callback, operationID, officialStartBroadcast, broadcastID)
}
