package module

import (
	"aim/aim-sdk-core/pkg/api"
	"github.com/aim-im/aim-protocol/relation"
)

type TestFriendManager struct {
	*MetaManager
}

func (t *TestFriendManager) ImportFriends(ownerUserID string, friendUserIDs []string) error {
	req := &relation.ImportFriendReq{
		OwnerUserID:   ownerUserID,
		FriendUserIDs: friendUserIDs,
	}
	return t.postWithCtx(api.ImportFriendList.Route(), &req, nil)
}
