package client

import (
	"context"

	"aim/aim-sdk-core/aim_sdk_callback"
)

// IMRuntime is the injectable per-client IM runtime boundary.
// The default implementation owns an independent aim_sdk.LoginMgr and never reads
// the legacy global aim_sdk.UserForSDK.
type IMRuntime interface {
	Initialize(ctx context.Context, cfg Config, opID string, conn aim_sdk_callback.OnConnListener) error
	Login(ctx context.Context, userID, token string) error
	Logout(ctx context.Context) error
	Close(ctx context.Context) error
	LoginStatus(ctx context.Context) int
	CreateTextMessage(ctx context.Context, text string) (string, error)
	SendMessage(ctx context.Context, message, recvID, groupID, offlinePushInfo string, isOnlineOnly bool) (string, error)
	HistoryMessages(ctx context.Context, conversationID, startClientMsgID string, count int) (string, error)
	SearchMessages(ctx context.Context, argsJSON string) (string, error)
	SearchConversations(ctx context.Context, keyword string) (string, error)
	UnreadSummary(ctx context.Context) (string, error)
	Conversations(ctx context.Context) (string, error)
	Friends(ctx context.Context) (string, error)
	JoinedGroups(ctx context.Context) (string, error)
	SetMessageListener(l aim_sdk_callback.OnAdvancedMsgListener)
	SetConversationListener(l aim_sdk_callback.OnConversationListener)
}
