package client

import (
	"context"
	"errors"
	"strings"

	"aim/aim-sdk-core/aim_sdk"
	"aim/aim-sdk-core/core"
	"aim/aim-sdk-core/pkg/api"
	"aim/aim-sdk-core/qr"

	pbqr "github.com/aim-im/aim-protocol/qr"
	"github.com/aim-im/aim-tools/errs"
)

func (i *IM) qrContext(ctx context.Context) (context.Context, context.CancelFunc, error) {
	_, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.User() != nil })
	if err != nil {
		return nil, nil, err
	}
	return opCtx, cancel, nil
}

// CreateFriendInvite creates or reuses the current user's personal invite.
func (i *IM) CreateFriendInvite(ctx context.Context) (*qr.CreateInviteResult, error) {
	opCtx, cancel, err := i.qrContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.CreateFriendInvite.Invoke(opCtx, &pbqr.CreateFriendInviteReq{})
	if err != nil {
		return nil, mapQRError(err)
	}
	return createInviteResultFromPB(res)
}

// RefreshFriendInvite revokes the old personal invite and creates a new one.
func (i *IM) RefreshFriendInvite(ctx context.Context) (*qr.CreateInviteResult, error) {
	opCtx, cancel, err := i.qrContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.RefreshFriendInvite.Invoke(opCtx, &pbqr.RefreshFriendInviteReq{})
	if err != nil {
		return nil, mapQRError(err)
	}
	return createInviteResultFromPB(res)
}

// CreateGroupInvite creates or reuses a group join invite.
func (i *IM) CreateGroupInvite(ctx context.Context, req *qr.CreateGroupInviteRequest) (*qr.CreateInviteResult, error) {
	if req == nil || strings.TrimSpace(req.GroupID) == "" {
		return nil, core.NewError(core.KindInvalidArgument, qr.CodeInvalidInviteArgument, "", "qr: groupID is required", nil)
	}
	opCtx, cancel, err := i.qrContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.CreateGroupInvite.Invoke(opCtx, &pbqr.CreateGroupInviteReq{
		GroupId:          strings.TrimSpace(req.GroupID),
		ExpireAt:         req.ExpireAt,
		ExpireSeconds:    req.ExpireSeconds,
		UsageLimit:       req.UsageLimit,
		ApprovalRequired: req.ApprovalRequired,
	})
	if err != nil {
		return nil, mapQRError(err)
	}
	return createInviteResultFromPB(res)
}

// ResolveInvite validates a token or invite URL locally, then resolves the
// target's public profile through Server /qr/resolve.
func (i *IM) ResolveInvite(ctx context.Context, tokenOrURI string) (*qr.ResolveInviteResult, error) {
	token, err := qr.ParseInviteToken(tokenOrURI)
	if err != nil {
		return nil, err
	}
	opCtx, cancel, err := i.qrContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.ResolveInvite.Invoke(opCtx, &pbqr.ResolveInviteReq{Token: token})
	if err != nil {
		return nil, mapQRError(err)
	}
	return resolveInviteResultFromPB(res)
}

// AcceptFriendInvite accepts a friend invite after local link validation.
func (i *IM) AcceptFriendInvite(ctx context.Context, tokenOrURI, reqMsg, ex string) (*qr.AcceptFriendInviteResult, error) {
	token, err := qr.ParseInviteToken(tokenOrURI)
	if err != nil {
		return nil, err
	}
	opCtx, cancel, err := i.qrContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.AcceptFriendInvite.Invoke(opCtx, &pbqr.AcceptFriendInviteReq{
		Token:  token,
		ReqMsg: reqMsg,
		Ex:     ex,
	})
	if err != nil {
		return nil, mapQRError(err)
	}
	if res == nil {
		return nil, core.NewError(core.KindInternal, 4099, "", "qr: empty accept friend invite response", nil)
	}
	return &qr.AcceptFriendInviteResult{
		Status:       res.Status,
		TargetUserID: res.TargetUserId,
		NeedApproval: res.NeedApproval,
	}, nil
}

// AcceptGroupInvite accepts a group invite after local link validation.
func (i *IM) AcceptGroupInvite(ctx context.Context, tokenOrURI, reqMsg, ex string) (*qr.AcceptGroupInviteResult, error) {
	token, err := qr.ParseInviteToken(tokenOrURI)
	if err != nil {
		return nil, err
	}
	opCtx, cancel, err := i.qrContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.AcceptGroupInvite.Invoke(opCtx, &pbqr.AcceptGroupInviteReq{
		Token:  token,
		ReqMsg: reqMsg,
		Ex:     ex,
	})
	if err != nil {
		return nil, mapQRError(err)
	}
	if res == nil {
		return nil, core.NewError(core.KindInternal, 4099, "", "qr: empty accept group invite response", nil)
	}
	return &qr.AcceptGroupInviteResult{
		Status:       res.Status,
		GroupID:      res.GroupId,
		NeedApproval: res.NeedApproval,
	}, nil
}

// RevokeInvite revokes an invite created by the current user.
func (i *IM) RevokeInvite(ctx context.Context, inviteID int64) (*qr.RevokeInviteResult, error) {
	if inviteID <= 0 {
		return nil, core.NewError(core.KindInvalidArgument, qr.CodeInvalidInviteArgument, "", "qr: inviteID must be positive", nil)
	}
	opCtx, cancel, err := i.qrContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.RevokeInvite.Invoke(opCtx, &pbqr.RevokeInviteReq{Id: inviteID})
	if err != nil {
		return nil, mapQRError(err)
	}
	revoked := false
	if res != nil {
		revoked = (*res)["revoked"]
	}
	return &qr.RevokeInviteResult{Revoked: revoked}, nil
}

// GetInviteList paginates invites created by the current user.
func (i *IM) GetInviteList(ctx context.Context, req *qr.GetInviteListRequest) (*qr.InviteListResult, error) {
	opCtx, cancel, err := i.qrContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	pageReq := &pbqr.GetInviteListReq{}
	if req != nil {
		pageReq.Page = int32(req.Page)
		pageReq.PageSize = int32(req.PageSize)
		pageReq.InviteType = req.InviteType
		pageReq.Status = req.Status
	}
	res, err := api.GetInviteList(opCtx, pageReq)
	if err != nil {
		return nil, mapQRError(err)
	}
	out := &qr.InviteListResult{List: []qr.Invite{}}
	if res == nil {
		return out, nil
	}
	out.Total = res.Total
	if len(res.List) > 0 {
		out.List = make([]qr.Invite, 0, len(res.List))
		for _, item := range res.List {
			if inv := inviteFromPB(item); inv != nil {
				out.List = append(out.List, *inv)
			}
		}
	}
	return out, nil
}

func inviteFromPB(p *pbqr.InviteCode) *qr.Invite {
	if p == nil {
		return nil
	}
	return &qr.Invite{
		ID:               p.Id,
		InviteType:       p.InviteType,
		InviteTypeName:   qr.InviteTypeName(p.InviteType),
		CreatorUserID:    p.CreatorUserId,
		TargetID:         p.TargetId,
		ExpireAt:         p.ExpireAt,
		UsageLimit:       p.UsageLimit,
		UsageCount:       p.UsageCount,
		ApprovalRequired: p.ApprovalRequired,
		Status:           p.Status,
		StatusName:       qr.InviteStatusName(p.Status),
		CreatedAt:        p.CreatedAt,
		UpdatedAt:        p.UpdatedAt,
	}
}

func createInviteResultFromPB(p *pbqr.CreateInviteResult) (*qr.CreateInviteResult, error) {
	if p == nil {
		return nil, core.NewError(core.KindInternal, 4099, "", "qr: empty create invite response", nil)
	}
	return &qr.CreateInviteResult{
		Token:      p.Token,
		URI:        p.Uri,
		Invite:     inviteFromPB(p.Invite),
		Reused:     p.Reused,
		RevokedOld: int(p.RevokedOld),
	}, nil
}

func resolveInviteResultFromPB(p *pbqr.ResolveInviteResult) (*qr.ResolveInviteResult, error) {
	if p == nil {
		return nil, core.NewError(core.KindInternal, 4099, "", "qr: empty resolve invite response", nil)
	}
	out := &qr.ResolveInviteResult{
		InviteType:       p.InviteType,
		InviteTypeName:   qr.InviteTypeName(p.InviteType),
		InviteStatus:     qr.InviteStatusActive,
		ApprovalRequired: p.ApprovalRequired,
		ExpireAt:         p.ExpireAt,
		UsageLimit:       p.UsageLimit,
		RemainingUses:    p.RemainingUses,
	}
	if p.User != nil {
		out.User = &qr.UserProfile{
			UserID:   p.User.UserId,
			Nickname: p.User.Nickname,
			FaceURL:  p.User.FaceUrl,
		}
		out.TargetID = p.User.UserId
	}
	if p.Group != nil {
		out.Group = &qr.GroupProfile{
			GroupID:          p.Group.GroupId,
			GroupName:        p.Group.GroupName,
			FaceURL:          p.Group.FaceUrl,
			Notification:     p.Group.Notification,
			Introduction:     p.Group.Introduction,
			OwnerUserID:      p.Group.OwnerUserId,
			MemberCount:      p.Group.MemberCount,
			Status:           p.Group.Status,
			NeedVerification: p.Group.NeedVerification,
		}
		if out.TargetID == "" {
			out.TargetID = p.Group.GroupId
		}
	}
	return out, nil
}

// mapQRError preserves Server code/message and exposes a stable unified error.
// The error message never includes the invite token.
func mapQRError(err error) error {
	if err == nil {
		return nil
	}
	var ce *core.Error
	if errors.As(err, &ce) {
		return ce
	}
	var se errs.CodeError
	if errors.As(err, &se) {
		msg := se.Msg()
		if detail := strings.TrimSpace(se.Detail()); detail != "" {
			msg += ": " + detail
		}
		code := int32(se.Code())
		return core.NewError(core.ErrorKind(qr.InviteErrorKind(code)), code, "", msg, err)
	}
	return err
}
