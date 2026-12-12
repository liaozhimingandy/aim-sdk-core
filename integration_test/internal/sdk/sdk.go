package sdk

import (
	"github.com/aim-im/aim-core-sdk/v3/aim_sdk"
)

var (
	// TestSDKs SDK slice. Index is user num
	TestSDKs []*TestSDK
)

type TestSDK struct {
	UserID string
	Num    int
	SDK    *aim_sdk.LoginMgr
}

func NewTestSDK(userID string, num int, loginMgr *aim_sdk.LoginMgr) *TestSDK {
	return &TestSDK{
		UserID: userID,
		Num:    num,
		SDK:    loginMgr,
	}
}
