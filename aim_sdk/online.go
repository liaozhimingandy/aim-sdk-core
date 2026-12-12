package aim_sdk

import (
	"github.com/aim-im/aim-core-sdk/v3/aim_sdk_callback"
)

// SubscribeUsersStatus Presence status of subscribed users.
func SubscribeUsersStatus(callback aim_sdk_callback.Base, operationID string, userIDs string) {
	call(callback, operationID, UserForSDK.LongConnMgr().SubscribeUsersStatus, userIDs)
}

// UnsubscribeUsersStatus Unsubscribe a user's presence.
func UnsubscribeUsersStatus(callback aim_sdk_callback.Base, operationID string, userIDs string) {
	call(callback, operationID, UserForSDK.LongConnMgr().UnsubscribeUsersStatus, userIDs)
}

// GetSubscribeUsersStatus Get the online status of subscribers.
func GetSubscribeUsersStatus(callback aim_sdk_callback.Base, operationID string) {
	call(callback, operationID, UserForSDK.LongConnMgr().GetSubscribeUsersStatus)
}

// GetUserStatus Get the online status of users.
func GetUserStatus(callback aim_sdk_callback.Base, operationID string, userIDs string) {
	call(callback, operationID, UserForSDK.LongConnMgr().SubscribeUsersStatus, userIDs)
}
