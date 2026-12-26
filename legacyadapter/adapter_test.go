package legacyadapter

import (
	"context"
	"errors"
	"testing"

	"aim/aim-sdk-core/aim_sdk"
	"aim/aim-sdk-core/aim_sdk_callback"
	"aim/aim-sdk-core/client"
	"aim/aim-sdk-core/core"
	"aim/aim-sdk-core/pkg/constant"
	"aim/aim-sdk-core/storage"
)

// fakeIMRuntime 只实现 adapter 测试需要的最小接口：登录/登出/状态。
type fakeIMRuntime struct {
	initialized bool
	userID      string
	status      int
}

func (f *fakeIMRuntime) Initialize(ctx context.Context, cfg client.Config, opID string, conn aim_sdk_callback.OnConnListener) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.initialized = true
	f.status = 1
	return nil
}

func (f *fakeIMRuntime) Login(ctx context.Context, userID, token string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.userID = userID
	f.status = 3
	return nil
}

func (f *fakeIMRuntime) Logout(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.userID = ""
	f.status = 1
	return nil
}

func (f *fakeIMRuntime) Close(ctx context.Context) error { f.status = 0; return nil }

func (f *fakeIMRuntime) LoginStatus(ctx context.Context) int { return f.status }

func (f *fakeIMRuntime) CreateTextMessage(ctx context.Context, text string) (string, error) {
	return `{"clientMsgID":"m-1"}`, ctx.Err()
}

func (f *fakeIMRuntime) SendMessage(ctx context.Context, message, recvID, groupID, offlinePushInfo string, onlineOnly bool) (string, error) {
	return `{"errCode":0}`, ctx.Err()
}

func (f *fakeIMRuntime) HistoryMessages(ctx context.Context, conversationID, startClientMsgID string, count int) (string, error) {
	return `[]`, ctx.Err()
}

func (f *fakeIMRuntime) SearchMessages(ctx context.Context, argsJSON string) (string, error) {
	return `{"totalCount":0,"searchResultItems":[]}`, ctx.Err()
}

func (f *fakeIMRuntime) SearchConversations(ctx context.Context, keyword string) (string, error) {
	return `[]`, ctx.Err()
}

func (f *fakeIMRuntime) UnreadSummary(ctx context.Context) (string, error) {
	return `{"total":0,"conversations":[]}`, ctx.Err()
}

func (f *fakeIMRuntime) Conversations(ctx context.Context) (string, error)         { return `[]`, ctx.Err() }
func (f *fakeIMRuntime) Friends(ctx context.Context) (string, error)               { return `[]`, ctx.Err() }
func (f *fakeIMRuntime) JoinedGroups(ctx context.Context) (string, error)          { return `[]`, ctx.Err() }
func (f *fakeIMRuntime) SetMessageListener(aim_sdk_callback.OnAdvancedMsgListener) {}
func (f *fakeIMRuntime) SetConversationListener(aim_sdk_callback.OnConversationListener) {
}

func testAdapterConfig() client.Config {
	return client.Config{
		APIURL:      "http://127.0.0.1:10002",
		WSURL:       "ws://127.0.0.1:10001",
		PlatformID:  5,
		DeviceStore: core.NewMemoryDeviceStore(),
		Storage:     storage.NewMemory(),
		IMRuntime:   &fakeIMRuntime{},
		RTC:         client.RTCSettings{Disabled: true},
	}
}

// TestAdapterIdentityDelegation 验证挂接后旧 API 读到的是 Client 的身份状态，
// 未登录/已登出/已卸载时自动交回遗留实现。
func TestAdapterIdentityDelegation(t *testing.T) {
	prev := aim_sdk.UserForSDK
	aim_sdk.UserForSDK = aim_sdk.NewLoginMgr()
	defer func() { aim_sdk.UserForSDK = prev }()

	ctx := context.Background()

	a, err := New(testAdapterConfig())
	if err != nil {
		t.Fatal(err)
	}

	// 未 Start 时挂接必须失败，避免出现“Client 未就绪但已接管身份”的真空。
	if err := a.Attach(); !errors.Is(err, ErrClientNotStarted) {
		t.Fatalf("attach before start error = %v", err)
	}
	if err := a.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := a.Attach(); err != nil {
		t.Fatalf("attach: %v", err)
	}
	if !a.Attached() {
		t.Fatal("adapter should be attached")
	}

	// Client 已启动但未登录：委托必须拒绝接管，旧 API 保持遗留值。
	if got := aim_sdk.GetLoginUserID(); got != "" {
		t.Fatalf("userID before login = %q, want legacy empty", got)
	}
	if got := aim_sdk.GetLoginStatus("op-1"); got != 0 {
		t.Fatalf("status before login = %d, want legacy 0", got)
	}

	if err := a.Client().Login(ctx, "u-1", "tok-1"); err != nil {
		t.Fatalf("login: %v", err)
	}
	if got := aim_sdk.GetLoginUserID(); got != "u-1" {
		t.Fatalf("delegated userID = %q, want u-1", got)
	}
	if got := aim_sdk.GetLoginStatus("op-1"); got != 3 {
		t.Fatalf("delegated status = %d, want 3", got)
	}

	// 卸载后回到遗留实现。
	if err := a.Detach(); err != nil {
		t.Fatalf("detach: %v", err)
	}
	if a.Attached() {
		t.Fatal("adapter should be detached")
	}
	if got := aim_sdk.GetLoginUserID(); got != "" {
		t.Fatalf("userID after detach = %q", got)
	}
	if got := aim_sdk.GetLoginStatus("op-1"); got != 0 {
		t.Fatalf("status after detach = %d", got)
	}

	// Client 关闭后即使挂接也不接管。
	if err := a.Attach(); err != nil {
		t.Fatalf("re-attach: %v", err)
	}
	if err := a.Client().Close(ctx); err != nil {
		t.Fatalf("close: %v", err)
	}
	if got := aim_sdk.GetLoginUserID(); got != "" {
		t.Fatalf("userID after client close = %q", got)
	}
	if got := aim_sdk.GetLoginStatus("op-1"); got != 0 {
		t.Fatalf("status after client close = %d", got)
	}
	if err := a.Detach(); err != nil {
		t.Fatalf("detach after close: %v", err)
	}
}

// TestAdapterRequiresLegacyInstance 验证未初始化 aim_sdk 时不静默挂接。
func TestAdapterRequiresLegacyInstance(t *testing.T) {
	prev := aim_sdk.UserForSDK
	aim_sdk.UserForSDK = nil
	defer func() { aim_sdk.UserForSDK = prev }()

	a, err := New(testAdapterConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Start(context.Background()); err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := a.Attach(); !errors.Is(err, ErrNoLegacyInstance) {
		t.Fatalf("attach without legacy instance error = %v, want ErrNoLegacyInstance", err)
	}
	if err := a.Detach(); err != nil {
		t.Fatalf("detach without legacy instance: %v", err)
	}
}

// TestAdapterKeepsLegacyUninitializedStatus 验证 nil 实例下旧 API 语义不变。
func TestAdapterKeepsLegacyUninitializedStatus(t *testing.T) {
	prev := aim_sdk.UserForSDK
	aim_sdk.UserForSDK = nil
	defer func() { aim_sdk.UserForSDK = prev }()

	if got := aim_sdk.GetLoginStatus("op"); got != constant.Uninitialized {
		t.Fatalf("status = %d, want %d", got, constant.Uninitialized)
	}
}
