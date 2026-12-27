package unified

import (
	"context"
	"encoding/json"

	"aim/aim-sdk-core/client"

	pbofficial "github.com/aim-im/aim-protocol/official"
)

// 官方账号平台（Official Accounts）在统一协议方法表中的分发。
//
//	official.accounts          发现/搜索
//	official.account.get       主页
//	official.account.resolve   由 im_user_id 解析官方身份
//	official.follow / unfollow 关注（幂等）
//	official.notify            通知偏好
//	official.following         关注列表
//	official.chat.open         开通官方私聊
//	official.message.send      运营成员代发消息
//	official.feed              关注信息流
//	official.posts / post.get  动态列表 / 详情
//	official.post.create / publish / withdraw
//	official.broadcast.create / preview / start
//
// 返回 (result, handled, err)：handled=false 表示不是官方账号方法，交回主 dispatch。
func (c *Core) dispatchOfficial(ctx context.Context, cli *client.Client, method, argsJSON string) (string, bool, error) {
	im := cli.IM()
	switch method {
	case "official.accounts":
		var req pbofficial.ListAccountsReq
		if err := decodeOfficialArgs(argsJSON, &req); err != nil {
			return "", true, err
		}
		res, err := im.ListOfficialAccounts(ctx, &req)
		if err != nil {
			return "", true, err
		}
		out, err := marshal(res)
		return out, true, err

	case "official.account.get":
		var req pbofficial.GetAccountReq
		if err := decodeOfficialArgs(argsJSON, &req); err != nil {
			return "", true, err
		}
		res, err := im.GetOfficialAccount(ctx, &req)
		if err != nil {
			return "", true, err
		}
		out, err := marshal(res)
		return out, true, err

	case "official.account.resolve":
		var in struct {
			IMUserID string `json:"imUserID"`
		}
		if err := decodeOfficialArgs(argsJSON, &in); err != nil {
			return "", true, err
		}
		res, err := im.ResolveOfficialIdentity(ctx, in.IMUserID)
		if err != nil {
			return "", true, err
		}
		out, err := marshal(res)
		return out, true, err

	case "official.follow", "official.unfollow":
		var in struct {
			OfficialAccountID string `json:"officialAccountID"`
		}
		if err := decodeOfficialArgs(argsJSON, &in); err != nil {
			return "", true, err
		}
		var res *pbofficial.FollowResp
		var err error
		if method == "official.follow" {
			res, err = im.FollowOfficialAccount(ctx, in.OfficialAccountID)
		} else {
			res, err = im.UnfollowOfficialAccount(ctx, in.OfficialAccountID)
		}
		if err != nil {
			return "", true, err
		}
		out, err := marshal(res)
		return out, true, err

	case "official.notify":
		var in struct {
			OfficialAccountID string          `json:"officialAccountID"`
			Policy            map[string]bool `json:"policy"`
		}
		if err := decodeOfficialArgs(argsJSON, &in); err != nil {
			return "", true, err
		}
		policy, err := im.SetOfficialNotifyPolicy(ctx, in.OfficialAccountID, in.Policy)
		if err != nil {
			return "", true, err
		}
		out, err := marshal(map[string]any{"policy": policy})
		return out, true, err

	case "official.following":
		var in struct {
			Page     int `json:"page"`
			PageSize int `json:"pageSize"`
		}
		_ = decodeOfficialArgs(argsJSON, &in)
		res, err := im.ListFollowedOfficialAccounts(ctx, in.Page, in.PageSize)
		if err != nil {
			return "", true, err
		}
		out, err := marshal(res)
		return out, true, err

	case "official.chat.open":
		var in struct {
			OfficialAccountID string `json:"officialAccountID"`
		}
		if err := decodeOfficialArgs(argsJSON, &in); err != nil {
			return "", true, err
		}
		res, err := im.OpenOfficialConversation(ctx, in.OfficialAccountID)
		if err != nil {
			return "", true, err
		}
		out, err := marshal(res)
		return out, true, err

	case "official.message.send":
		var req pbofficial.SendOfficialMessageReq
		if err := decodeOfficialArgs(argsJSON, &req); err != nil {
			return "", true, err
		}
		res, err := im.SendOfficialMessage(ctx, &req)
		if err != nil {
			return "", true, err
		}
		out, err := marshal(res)
		return out, true, err

	case "official.feed":
		var in struct {
			Page     int `json:"page"`
			PageSize int `json:"pageSize"`
		}
		_ = decodeOfficialArgs(argsJSON, &in)
		res, err := im.GetOfficialFeed(ctx, in.Page, in.PageSize)
		if err != nil {
			return "", true, err
		}
		out, err := marshal(res)
		return out, true, err

	case "official.posts":
		var req pbofficial.ListPostsReq
		if err := decodeOfficialArgs(argsJSON, &req); err != nil {
			return "", true, err
		}
		res, err := im.ListOfficialPosts(ctx, &req)
		if err != nil {
			return "", true, err
		}
		out, err := marshal(res)
		return out, true, err

	case "official.post.get":
		var in struct {
			PostID string `json:"postID"`
		}
		if err := decodeOfficialArgs(argsJSON, &in); err != nil {
			return "", true, err
		}
		res, err := im.GetOfficialPost(ctx, in.PostID)
		if err != nil {
			return "", true, err
		}
		out, err := marshal(res)
		return out, true, err

	case "official.post.create":
		var req pbofficial.CreatePostReq
		if err := decodeOfficialArgs(argsJSON, &req); err != nil {
			return "", true, err
		}
		postID, err := im.CreateOfficialPost(ctx, &req)
		if err != nil {
			return "", true, err
		}
		out, err := marshal(map[string]string{"postID": postID})
		return out, true, err

	case "official.post.publish", "official.post.withdraw":
		var in struct {
			PostID string `json:"postID"`
		}
		if err := decodeOfficialArgs(argsJSON, &in); err != nil {
			return "", true, err
		}
		var status string
		var err error
		if method == "official.post.publish" {
			status, err = im.PublishOfficialPost(ctx, in.PostID)
		} else {
			status, err = im.WithdrawOfficialPost(ctx, in.PostID)
		}
		if err != nil {
			return "", true, err
		}
		out, err := marshal(map[string]string{"status": status})
		return out, true, err

	case "official.broadcast.create":
		var in struct {
			OfficialAccountID string `json:"officialAccountID"`
			PostID            string `json:"postID"`
		}
		if err := decodeOfficialArgs(argsJSON, &in); err != nil {
			return "", true, err
		}
		id, err := im.CreateOfficialBroadcast(ctx, in.OfficialAccountID, in.PostID)
		if err != nil {
			return "", true, err
		}
		out, err := marshal(map[string]string{"broadcastID": id})
		return out, true, err

	case "official.broadcast.preview":
		var in struct {
			BroadcastID string `json:"broadcastID"`
		}
		if err := decodeOfficialArgs(argsJSON, &in); err != nil {
			return "", true, err
		}
		res, err := im.PreviewOfficialBroadcast(ctx, in.BroadcastID)
		if err != nil {
			return "", true, err
		}
		out, err := marshal(res)
		return out, true, err

	case "official.broadcast.start":
		var in struct {
			BroadcastID string `json:"broadcastID"`
		}
		if err := decodeOfficialArgs(argsJSON, &in); err != nil {
			return "", true, err
		}
		res, err := im.StartOfficialBroadcast(ctx, in.BroadcastID)
		if err != nil {
			return "", true, err
		}
		out, err := marshal(res)
		return out, true, err
	}
	return "", false, nil
}

// decodeOfficialArgs 接受对象或空串；空串视为零值，便于全默认参数的方法。
func decodeOfficialArgs(argsJSON string, dst any) error {
	if argsJSON == "" || argsJSON == "null" || argsJSON == "{}" {
		return nil
	}
	if err := json.Unmarshal([]byte(argsJSON), dst); err != nil {
		return newError(CodeInvalidArgument, "invalid_argument", "official args: "+err.Error())
	}
	return nil
}