package sdk_user_simulator

import (
	"sync"

	"aim/aim-sdk-core/aim_sdk"
	"aim/aim-sdk-core/pkg/utils"
	"aim/aim-sdk-core/sdk_struct"
	"github.com/aim-im/aim-tools/errs"
)

var (
	MapLock        sync.Mutex
	UserMessageMap = make(map[string]*MsgListenerCallBak)
	timeOffset     int64
)

func GetRelativeServerTime() int64 {
	return utils.GetCurrentTimestampByMill() + timeOffset
}

func InitSDK(userID string, cf sdk_struct.IMConfig) (*aim_sdk.LoginMgr, error) {
	userForSDK := aim_sdk.NewLoginMgr()
	var testConnListener testConnListener
	testConnListener.UserID = userID
	isInit := userForSDK.InitSDK(cf, &testConnListener)
	if !isInit {
		return nil, errs.New("sdk init failed").Wrap()
	}

	SetListener(userForSDK, userID)

	return userForSDK, nil
}

func SetListener(userForSDK *aim_sdk.LoginMgr, userID string) {
	var testConversation conversationCallBack
	userForSDK.SetConversationListener(&testConversation)
	var testUser userCallback
	userForSDK.SetUserListener(testUser)

	msgCallBack := NewMsgListenerCallBak(userID)
	MapLock.Lock()
	UserMessageMap[userID] = msgCallBack
	MapLock.Unlock()
	userForSDK.SetAdvancedMsgListener(msgCallBack)

	var friendshipListener testFriendshipListener
	userForSDK.SetFriendshipListener(friendshipListener)

	var groupListener testGroupListener
	userForSDK.SetGroupListener(groupListener)
}
