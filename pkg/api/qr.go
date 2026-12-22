package api

import (
	"context"
	"net/url"
	"strconv"

	pbqr "github.com/aim-im/aim-protocol/qr"

	"aim/aim-sdk-core/pkg/network"
)

// QR / Invite API endpoints. Request method, path and JSON fields match
// aim-server internal/api/qr.go.
var (
	CreateFriendInvite  = newApi[pbqr.CreateFriendInviteReq, pbqr.CreateInviteResult]("/qr/friend/create")
	RefreshFriendInvite = newApi[pbqr.RefreshFriendInviteReq, pbqr.CreateInviteResult]("/qr/friend/refresh")
	CreateGroupInvite   = newApi[pbqr.CreateGroupInviteReq, pbqr.CreateInviteResult]("/qr/group/create")
	ResolveInvite       = newApi[pbqr.ResolveInviteReq, pbqr.ResolveInviteResult]("/qr/resolve")
	AcceptFriendInvite  = newApi[pbqr.AcceptFriendInviteReq, pbqr.AcceptFriendInviteResult]("/qr/friend/accept")
	AcceptGroupInvite   = newApi[pbqr.AcceptGroupInviteReq, pbqr.AcceptGroupInviteResult]("/qr/group/accept")
	RevokeInvite        = newApi[pbqr.RevokeInviteReq, map[string]bool]("/qr/revoke")
)

// GetInviteList calls Server GET /qr/list. The query parameter names and
// zero-value omission match the Server handler; page/page_size defaults are
// applied by the Server.
func GetInviteList(ctx context.Context, req *pbqr.GetInviteListReq) (*pbqr.GetInviteListResp, error) {
	q := url.Values{}
	if req != nil {
		if req.Page > 0 {
			q.Set("page", strconv.Itoa(int(req.Page)))
		}
		if req.PageSize > 0 {
			q.Set("page_size", strconv.Itoa(int(req.PageSize)))
		}
		if req.InviteType > 0 {
			q.Set("invite_type", strconv.Itoa(int(req.InviteType)))
		}
		if req.Status > 0 {
			q.Set("status", strconv.Itoa(int(req.Status)))
		}
	}
	endpoint := "/qr/list"
	if encoded := q.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return network.CallApiGet[pbqr.GetInviteListResp](ctx, endpoint)
}
