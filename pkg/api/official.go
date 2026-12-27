package api

import (
	pbofficial "github.com/aim-im/aim-protocol/official"
)

// 官方账号平台（Official Accounts）的 REST 端点声明。
// 路径与字段必须与 aim-server internal/api/router.go 中 /official 分组一致；
// 这里只做「请求结构 → HTTP」的映射，权限与业务判断全部在 Server 端完成。
var (
	OfficialListAccounts = newApi[pbofficial.ListAccountsReq, pbofficial.ListAccountsResp]("/official/accounts")
	OfficialAccountDetail = newApi[pbofficial.GetAccountReq, pbofficial.AccountDetail]("/official/account/detail")
	OfficialResolveIdentity = newApi[pbofficial.GetAccountReq, pbofficial.AccountSummary]("/official/account/resolve")
	OfficialCreateAccount = newApi[pbofficial.CreateAccountReq, map[string]string]("/official/account/create")
	OfficialUpdateAccount = newApi[pbofficial.UpdateAccountReq, map[string]bool]("/official/account/update")
	OfficialFollow = newApi[pbofficial.FollowReq, pbofficial.FollowResp]("/official/account/follow")
	OfficialUnfollow = newApi[pbofficial.FollowReq, pbofficial.FollowResp]("/official/account/unfollow")
	OfficialUpdateNotify = newApi[pbofficial.UpdateNotifyPolicyReq, map[string]any]("/official/account/notify")
	OfficialListFollowed = newApi[pbofficial.ListFollowedReq, pbofficial.ListAccountsResp]("/official/account/following")
	OfficialOpenChat = newApi[pbofficial.OpenConversationReq, pbofficial.OpenConversationResp]("/official/account/open_chat")
	OfficialSendMessage = newApi[pbofficial.SendOfficialMessageReq, pbofficial.SendOfficialMessageResp]("/official/account/message/send")

	OfficialApplyVerification = newApi[pbofficial.ApplyVerificationReq, map[string]string]("/official/account/verify/apply")
	OfficialVerificationInfo = newApi[pbofficial.GetAccountReq, pbofficial.VerificationInfo]("/official/account/verify/info")
	OfficialVerificationHistory = newApi[pbofficial.VerificationHistoryReq, pbofficial.VerificationHistoryResp]("/official/account/verify/history")

	OfficialListMembers = newApi[pbofficial.GetAccountReq, pbofficial.ListMembersResp]("/official/account/members")
	OfficialAddMember = newApi[pbofficial.AddMemberReq, map[string]any]("/official/account/member/add")
	OfficialUpdateMember = newApi[pbofficial.UpdateMemberReq, map[string]bool]("/official/account/member/update")
	OfficialRemoveMember = newApi[pbofficial.RemoveMemberReq, map[string]bool]("/official/account/member/remove")
	OfficialTransferOwner = newApi[pbofficial.TransferOwnerReq, map[string]bool]("/official/account/member/transfer")
	OfficialListAuditLogs = newApi[pbofficial.ListAuditLogsReq, pbofficial.ListAuditLogsResp]("/official/account/audit")

	OfficialCreatePost = newApi[pbofficial.CreatePostReq, map[string]string]("/official/post/create")
	OfficialUpdatePost = newApi[pbofficial.UpdatePostReq, map[string]bool]("/official/post/update")
	OfficialPublishPost = newApi[pbofficial.PostActionReq, map[string]string]("/official/post/publish")
	OfficialWithdrawPost = newApi[pbofficial.PostActionReq, map[string]string]("/official/post/withdraw")
	OfficialDeletePost = newApi[pbofficial.PostActionReq, map[string]string]("/official/post/delete")
	OfficialListPosts = newApi[pbofficial.ListPostsReq, pbofficial.ListPostsResp]("/official/post/list")
	OfficialPostDetail = newApi[pbofficial.GetPostReq, pbofficial.Post]("/official/post/detail")
	OfficialReportPost = newApi[pbofficial.ReportReq, map[string]bool]("/official/post/report")
	OfficialFeed = newApi[pbofficial.ListFollowedReq, pbofficial.ListPostsResp]("/official/feed")

	OfficialCreateBroadcast = newApi[pbofficial.CreateBroadcastReq, map[string]string]("/official/broadcast/create")
	OfficialPreviewBroadcast = newApi[pbofficial.BroadcastActionReq, pbofficial.PreviewBroadcastResp]("/official/broadcast/preview")
	OfficialStartBroadcast = newApi[pbofficial.BroadcastActionReq, map[string]any]("/official/broadcast/start")
	OfficialCancelBroadcast = newApi[pbofficial.BroadcastActionReq, map[string]string]("/official/broadcast/cancel")
	OfficialListBroadcasts = newApi[pbofficial.GetAccountReq, pbofficial.ListBroadcastsResp]("/official/broadcast/list")

	OfficialAdminListVerifications = newApi[pbofficial.GetAccountReq, pbofficial.AdminListPendingResp]("/official/admin/verify/list")
	OfficialAdminReviewVerification = newApi[pbofficial.AdminReviewVerificationReq, map[string]string]("/official/admin/verify/review")
	OfficialAdminAccountAction = newApi[pbofficial.AdminAccountActionReq, map[string]any]("/official/admin/account/action")
	OfficialAdminListReports = newApi[pbofficial.GetAccountReq, map[string]any]("/official/admin/reports")
	OfficialAdminHandleReport = newApi[pbofficial.AdminReportActionReq, map[string]string]("/official/admin/report/handle")
)