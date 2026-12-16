// Package legacyadapter 是 P7-B-R1 的 Legacy Adapter 落地层：
// 它把遗留 aim_sdk 的默认实例（aim_sdk.UserForSDK）与统一 client.Client 连接起来，
// 让旧 API 可以按能力分批委托新 Client，而不改变任何旧入口签名与 JSON 契约。
//
// 分层原因：client 包依赖 aim_sdk（默认 IMRuntime 会创建独立 LoginMgr），因此
// aim_sdk 不能反向 import client。把连接点放在独立的 legacyadapter 包，是避免
// 循环依赖的唯一无损做法；aim_sdk 侧只保留 Delegate 接口与 LoginMgr 级钩子。
package legacyadapter

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"aim/aim-sdk-core/aim_sdk"
	"aim/aim-sdk-core/client"
	"aim/aim-sdk-core/core"
	"aim/aim-sdk-core/pkg/sdk_params_callback"
)

// adapterOpTimeout 限制单次委托调用的最长等待时间。
const adapterOpTimeout = 30 * time.Second

var (
	// ErrNoLegacyInstance 表示 aim_sdk 默认实例还未创建（宿主尚未调用 InitSDK）。
	ErrNoLegacyInstance = errors.New("legacyadapter: aim_sdk 默认实例未初始化，请先调用 aim_sdk.InitSDK")
	// ErrClientNotStarted 表示统一 Client 还没 Start，挂接会造成状态真空。
	ErrClientNotStarted = errors.New("legacyadapter: 统一 Client 尚未 Start")
	// ErrDetached 表示 adapter 当前未挂接。
	ErrDetached = errors.New("legacyadapter: adapter 未挂接")
)

// Adapter 持有一个统一 Client，并把它的身份/状态按需暴露给遗留包级 API。
type Adapter struct {
	c        *client.Client
	previous aim_sdk.Delegate
	attached bool
}

// New 构造 adapter（只创建 Client，不 Start、不挂接）。
func New(cfg client.Config) (*Adapter, error) {
	c, err := client.NewClient(cfg)
	if err != nil {
		return nil, err
	}
	return &Adapter{c: c}, nil
}

// Client 返回被适配的统一 Client。
func (a *Adapter) Client() *client.Client { return a.c }

// Start 启动统一 Client。
func (a *Adapter) Start(ctx context.Context) error { return a.c.Start(ctx) }

// Attach 把本 adapter 挂到遗留默认实例上。要求 Client 已 Start 且 aim_sdk 默认实例存在；
// 挂接后旧 GetLoginStatus/GetLoginUserID 在 Client 已登录时返回 Client 的值。
func (a *Adapter) Attach() error {
	if a.c == nil {
		return ErrClientNotStarted
	}
	switch a.c.State() {
	case core.StateCreated, core.StateStarting, core.StateClosing, core.StateClosed:
		return ErrClientNotStarted
	}
	u := aim_sdk.UserForSDK
	if u == nil {
		return ErrNoLegacyInstance
	}
	a.previous = u.Delegate()
	u.SetDelegate(a)
	a.attached = true
	return nil
}

// Detach 卸载挂接并恢复挂接前的委托（若有）。重复调用是安全的。
func (a *Adapter) Detach() error {
	u := aim_sdk.UserForSDK
	if u == nil {
		a.attached = false
		return nil
	}
	if d := u.Delegate(); d != nil {
		if other, ok := d.(*Adapter); ok && other != a {
			return ErrDetached
		}
	}
	u.SetDelegate(a.previous)
	a.attached = false
	return nil
}

// Attached 报告当前是否处于挂接状态。
func (a *Adapter) Attached() bool { return a.attached }

// LoginStatus 实现 aim_sdk.Delegate：只有在 Client 已登录时才接管，否则交回遗留实现。
func (a *Adapter) LoginStatus(operationID string) (int, bool) {
	if a.c == nil || a.c.State() != core.StateLoggedIn {
		return 0, false
	}
	return a.c.LoginStatus(), true
}

// LoginUserID 实现 aim_sdk.Delegate：Client 有登录用户时才接管。
func (a *Adapter) LoginUserID() (string, bool) {
	if a.c == nil {
		return "", false
	}
	uid := a.c.UserID()
	if uid == "" {
		return "", false
	}
	return uid, true
}

// loggedIn 报告统一 Client 是否可以接管业务调用。
func (a *Adapter) loggedIn() bool {
	if a.c == nil {
		return false
	}
	return a.c.State() == core.StateLoggedIn && a.c.UserID() != ""
}

func (a *Adapter) opCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), adapterOpTimeout)
}

// SendMessage 实现 aim_sdk.Delegate。
// 只接管与统一 Client 语义完全等价的形式（offlinePushInfo 为空或 "{}"、非 onlineOnly），
// 其余参数组合交回遗留实现，避免静默改变离线推送/在线消息行为。
func (a *Adapter) SendMessage(operationID, message, recvID, groupID, offlinePushInfo string, isOnlineOnly bool) (string, bool, error) {
	if !a.loggedIn() {
		return "", false, nil
	}
	if isOnlineOnly || (offlinePushInfo != "" && offlinePushInfo != "{}" && offlinePushInfo != "null") {
		return "", false, nil
	}
	ctx, cancel := a.opCtx()
	defer cancel()
	res, err := a.c.IM().SendMessage(ctx, message, recvID, groupID)
	if err != nil {
		return "", true, err
	}
	return res, true, nil
}

// HistoryMessages 实现 aim_sdk.Delegate。
// 仅接管只使用 conversationID/startClientMsgID/count 的请求；带 viewType 的请求交回遗留实现。
func (a *Adapter) HistoryMessages(operationID, paramsJSON string) (string, bool, error) {
	if !a.loggedIn() {
		return "", false, nil
	}
	var params sdk_params_callback.GetAdvancedHistoryMessageListParams
	if paramsJSON == "" || json.Unmarshal([]byte(paramsJSON), &params) != nil {
		return "", false, nil
	}
	if params.ViewType != 0 {
		return "", false, nil
	}
	ctx, cancel := a.opCtx()
	defer cancel()
	res, err := a.c.IM().HistoryMessages(ctx, params.ConversationID, params.StartClientMsgID, params.Count)
	if err != nil {
		return "", true, err
	}
	return res, true, nil
}

// Conversations 实现 aim_sdk.Delegate：Client 已登录时由统一运行时读取会话列表。
func (a *Adapter) Conversations(operationID string) (string, bool, error) {
	if !a.loggedIn() {
		return "", false, nil
	}
	ctx, cancel := a.opCtx()
	defer cancel()
	res, err := a.c.IM().Conversations(ctx)
	if err != nil {
		return "", true, err
	}
	return res, true, nil
}

// 编译期确认满足 aim_sdk 的委托契约。
var _ aim_sdk.Delegate = (*Adapter)(nil)
