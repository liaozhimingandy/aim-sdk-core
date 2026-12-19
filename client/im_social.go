package client

import (
	"context"
	"os"

	"aim/aim-sdk-core/aim_sdk"
	"aim/aim-sdk-core/core"
	filepkg "aim/aim-sdk-core/internal/third/file"
	"aim/aim-sdk-core/pkg/ccontext"
	"aim/aim-sdk-core/pkg/db/model_struct"
	"aim/aim-sdk-core/pkg/sdk_params_callback"
	"aim/aim-sdk-core/sdk_struct"

	pbConversation "github.com/aim-im/aim-protocol/conversation"
	pbGroup "github.com/aim-im/aim-protocol/group"
	pbRelation "github.com/aim-im/aim-protocol/relation"
	"github.com/aim-im/aim-protocol/sdkws"
	"github.com/aim-im/aim-protocol/wrapperspb"
)

// withManager returns the per-instance LoginMgr and an operation context scoped
// to this Client. It keeps the unified protocol layer free of manager details.
func (i *IM) withManager(ctx context.Context, ready func(*aim_sdk.LoginMgr) bool) (*aim_sdk.LoginMgr, context.Context, context.CancelFunc, error) {
	if err := i.ensure(); err != nil {
		return nil, nil, nil, err
	}
	rt, ok := i.c.imRuntime.(*legacyIMRuntime)
	if !ok {
		return nil, nil, nil, ErrNotInitialized
	}
	mgr := rt.getMgr()
	if mgr == nil {
		return nil, nil, nil, ErrNotInitialized
	}
	if !ready(mgr) {
		return nil, nil, nil, ErrNotLoggedIn
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, nil, core.IsContextError(ctx, err)
	}
	parent := ccontext.WithOperationID(mgr.Context(), rt.opID)
	opCtx, cancel := mergeContext(parent, ctx)
	return mgr, opCtx, cancel, nil
}

// UsersInfo proxies user profile lookups to the SDK Core user manager.
func (i *IM) UsersInfo(ctx context.Context, userIDs []string) (string, error) {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.User() != nil })
	if err != nil {
		return "", err
	}
	defer cancel()
	list, err := mgr.User().GetUsersInfo(opCtx, userIDs)
	if err != nil {
		return "", mapLegacyError(err)
	}
	if list == nil {
		list = []*sdk_struct.PublicUser{}
	}
	return marshalLegacyJSON(map[string]interface{}{"usersInfo": list})
}

// UpdateSelfInfo updates the logged-in user's profile through SDK Core.
func (i *IM) UpdateSelfInfo(ctx context.Context, nickname, faceURL string, ex *string) error {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.User() != nil })
	if err != nil {
		return err
	}
	defer cancel()
	info := &sdkws.UserInfoWithEx{
		Nickname: wrapperspb.String(nickname),
		FaceURL:  wrapperspb.String(faceURL),
	}
	if ex != nil {
		info.Ex = wrapperspb.String(*ex)
	}
	return mapLegacyError(mgr.User().SetSelfInfo(opCtx, info))
}

// FriendApplications returns received friend requests as LocalFriendRequest JSON.
func (i *IM) FriendApplications(ctx context.Context) (string, error) {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Relation() != nil })
	if err != nil {
		return "", err
	}
	defer cancel()
	list, err := mgr.Relation().GetFriendApplicationListAsRecipient(opCtx, &sdk_params_callback.GetFriendApplicationListAsRecipientReq{
		HandleResults: []int32{},
		Offset:        0,
		Count:         100,
	})
	if err != nil {
		return "", mapLegacyError(err)
	}
	if list == nil {
		list = []*model_struct.LocalFriendRequest{}
	}
	return marshalLegacyJSON(map[string]interface{}{"friendRequests": list})
}

func (i *IM) AddFriend(ctx context.Context, toUserID, reqMsg string) error {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Relation() != nil })
	if err != nil {
		return err
	}
	defer cancel()
	req := &pbRelation.ApplyToAddFriendReq{ToUserID: toUserID, ReqMsg: reqMsg}
	return mapLegacyError(mgr.Relation().AddFriend(opCtx, req))
}

func (i *IM) RespondFriendApplication(ctx context.Context, fromUserID string, accept bool, handleMsg string) error {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Relation() != nil })
	if err != nil {
		return err
	}
	defer cancel()
	params := &sdk_params_callback.ProcessFriendApplicationParams{ToUserID: fromUserID, HandleMsg: handleMsg}
	if accept {
		return mapLegacyError(mgr.Relation().AcceptFriendApplication(opCtx, params))
	}
	return mapLegacyError(mgr.Relation().RefuseFriendApplication(opCtx, params))
}

func (i *IM) DeleteFriend(ctx context.Context, friendUserID string) error {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Relation() != nil })
	if err != nil {
		return err
	}
	defer cancel()
	return mapLegacyError(mgr.Relation().DeleteFriend(opCtx, friendUserID))
}

func (i *IM) UpdateFriend(ctx context.Context, friendUserID string, remark *string, isPinned *bool, ex *string) error {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Relation() != nil })
	if err != nil {
		return err
	}
	defer cancel()
	req := &pbRelation.UpdateFriendsReq{FriendUserIDs: []string{friendUserID}}
	if remark != nil {
		req.Remark = wrapperspb.String(*remark)
	}
	if isPinned != nil {
		req.IsPinned = wrapperspb.Bool(*isPinned)
	}
	if ex != nil {
		req.Ex = wrapperspb.String(*ex)
	}
	return mapLegacyError(mgr.Relation().UpdateFriends(opCtx, req))
}

func (i *IM) Blacklist(ctx context.Context) (string, error) {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Relation() != nil })
	if err != nil {
		return "", err
	}
	defer cancel()
	list, err := mgr.Relation().GetBlackList(opCtx)
	if err != nil {
		return "", mapLegacyError(err)
	}
	if list == nil {
		list = []*model_struct.LocalBlack{}
	}
	return marshalLegacyJSON(map[string]interface{}{"blacks": list})
}

func (i *IM) AddBlack(ctx context.Context, blackUserID, ex string) error {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Relation() != nil })
	if err != nil {
		return err
	}
	defer cancel()
	return mapLegacyError(mgr.Relation().AddBlack(opCtx, blackUserID, ex))
}

func (i *IM) RemoveBlack(ctx context.Context, blackUserID string) error {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Relation() != nil })
	if err != nil {
		return err
	}
	defer cancel()
	return mapLegacyError(mgr.Relation().RemoveBlack(opCtx, blackUserID))
}

func (i *IM) GroupsInfo(ctx context.Context, groupIDs []string) (string, error) {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Group() != nil })
	if err != nil {
		return "", err
	}
	defer cancel()
	list, err := mgr.Group().GetSpecifiedGroupsInfo(opCtx, groupIDs)
	if err != nil {
		return "", mapLegacyError(err)
	}
	if list == nil {
		list = []*model_struct.LocalGroup{}
	}
	return marshalLegacyJSON(map[string]interface{}{"groupInfos": list})
}

func (i *IM) GroupMembers(ctx context.Context, groupID string, filter, offset, count int32) (string, error) {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Group() != nil })
	if err != nil {
		return "", err
	}
	defer cancel()
	list, err := mgr.Group().GetGroupMemberList(opCtx, groupID, filter, offset, count)
	if err != nil {
		return "", mapLegacyError(err)
	}
	if list == nil {
		list = []*model_struct.LocalGroupMember{}
	}
	return marshalLegacyJSON(map[string]interface{}{"members": list})
}

func (i *IM) CreateGroup(ctx context.Context, groupName string, memberUserIDs []string) (string, error) {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Group() != nil })
	if err != nil {
		return "", err
	}
	defer cancel()
	info, err := mgr.Group().CreateGroup(opCtx, &pbGroup.CreateGroupReq{
		MemberUserIDs: memberUserIDs,
		GroupInfo:     &sdkws.GroupInfo{GroupName: groupName, GroupType: 2},
	})
	if err != nil {
		return "", mapLegacyError(err)
	}
	return marshalLegacyJSON(map[string]interface{}{"groupInfo": info})
}

func (i *IM) UpdateGroupInfo(ctx context.Context, groupID string, groupName, faceURL, introduction, notification *string) error {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Group() != nil })
	if err != nil {
		return err
	}
	defer cancel()
	req := &pbGroup.SetGroupInfoExReq{GroupID: groupID}
	if groupName != nil {
		req.GroupName = wrapperspb.String(*groupName)
	}
	if faceURL != nil {
		req.FaceURL = wrapperspb.String(*faceURL)
	}
	if introduction != nil {
		req.Introduction = wrapperspb.String(*introduction)
	}
	if notification != nil {
		req.Notification = wrapperspb.String(*notification)
	}
	return mapLegacyError(mgr.Group().SetGroupInfo(opCtx, req))
}

func (i *IM) InviteGroupMembers(ctx context.Context, groupID string, userIDs []string, reason string) error {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Group() != nil })
	if err != nil {
		return err
	}
	defer cancel()
	return mapLegacyError(mgr.Group().InviteUserToGroup(opCtx, groupID, reason, userIDs))
}

func (i *IM) KickGroupMember(ctx context.Context, groupID string, userIDs []string, reason string) error {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Group() != nil })
	if err != nil {
		return err
	}
	defer cancel()
	return mapLegacyError(mgr.Group().KickGroupMember(opCtx, groupID, reason, userIDs))
}

func (i *IM) QuitGroup(ctx context.Context, groupID string) error {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Group() != nil })
	if err != nil {
		return err
	}
	defer cancel()
	return mapLegacyError(mgr.Group().QuitGroup(opCtx, groupID))
}

func (i *IM) DismissGroup(ctx context.Context, groupID string) error {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Group() != nil })
	if err != nil {
		return err
	}
	defer cancel()
	return mapLegacyError(mgr.Group().DismissGroup(opCtx, groupID))
}

func (i *IM) SetGroupMemberRole(ctx context.Context, groupID, userID string, roleLevel int32) error {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Group() != nil })
	if err != nil {
		return err
	}
	defer cancel()
	return mapLegacyError(mgr.Group().SetGroupMemberInfo(opCtx, &pbGroup.SetGroupMemberInfo{
		GroupID:   groupID,
		UserID:    userID,
		RoleLevel: wrapperspb.Int32(roleLevel),
	}))
}

func (i *IM) TransferGroupOwner(ctx context.Context, groupID, newOwnerUserID string) error {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Group() != nil })
	if err != nil {
		return err
	}
	defer cancel()
	return mapLegacyError(mgr.Group().TransferGroupOwner(opCtx, groupID, newOwnerUserID))
}

func (i *IM) MarkConversationRead(ctx context.Context, conversationID string) error {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Conversation() != nil })
	if err != nil {
		return err
	}
	defer cancel()
	return mapLegacyError(mgr.Conversation().MarkConversationMessageAsRead(opCtx, conversationID))
}

func (i *IM) SetConversation(ctx context.Context, conversationID string, isPinned *bool, recvMsgOpt *int32) error {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Conversation() != nil })
	if err != nil {
		return err
	}
	defer cancel()
	req := &pbConversation.ConversationReq{ConversationID: conversationID}
	if isPinned != nil {
		req.IsPinned = wrapperspb.Bool(*isPinned)
	}
	if recvMsgOpt != nil {
		req.RecvMsgOpt = wrapperspb.Int32(*recvMsgOpt)
	}
	return mapLegacyError(mgr.Conversation().SetConversation(opCtx, conversationID, req))
}

func (i *IM) SetConversationDraft(ctx context.Context, conversationID, draftText string) error {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Conversation() != nil })
	if err != nil {
		return err
	}
	defer cancel()
	return mapLegacyError(mgr.Conversation().SetConversationDraft(opCtx, conversationID, draftText))
}

func (i *IM) ClearConversation(ctx context.Context, conversationID string) error {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Conversation() != nil })
	if err != nil {
		return err
	}
	defer cancel()
	return mapLegacyError(mgr.Conversation().ClearConversationAndDeleteAllMsg(opCtx, conversationID))
}

// RevokeMessage 撤回当前账号发送成功且仍在 2 分钟窗口内的消息。
// 成功时 Core 会更新本地消息/会话缓存并触发 im.message_revoked 事件。
func (i *IM) RevokeMessage(ctx context.Context, conversationID, clientMsgID string) error {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.Conversation() != nil })
	if err != nil {
		return err
	}
	defer cancel()
	return mapLegacyError(mgr.Conversation().RevokeMessage(opCtx, conversationID, clientMsgID))
}

// UploadFile uploads a local file through the SDK Core file manager and returns
// the public object URL. Platforms only handle local path/file selection.
func (i *IM) UploadFile(ctx context.Context, path, name, contentType string) (string, error) {
	mgr, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.File() != nil })
	if err != nil {
		return "", err
	}
	defer cancel()
	if name == "" {
		name = path
	}
	info, statErr := os.Stat(path)
	var size int64
	if statErr == nil {
		size = info.Size()
	}
	resp, err := mgr.File().UploadFile(opCtx, &filepkg.UploadFileReq{
		Filepath:    path,
		Name:        name,
		ContentType: contentType,
	}, nil)
	if err != nil {
		return "", mapLegacyError(err)
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	return marshalLegacyJSON(map[string]interface{}{
		"url":         resp.URL,
		"name":        name,
		"size":        size,
		"contentType": contentType,
	})
}
