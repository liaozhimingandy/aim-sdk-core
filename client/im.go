package client

import (
	"context"
	"errors"

	"aim/aim-sdk-core/aim_sdk_callback"
	"aim/aim-sdk-core/core"
)

// IM 是统一客户端里的即时通讯模块门面。
type IM struct{ c *Client }

// Invoke 是兼容逃生口：任何仍未门面化的既有 API 都可以通过它按老签名调用。
// 注意：closure 内的 aim_sdk 包级函数仍属于旧全局适配层；新门面方法全部走本 Client
// 独立的 IMRuntime，不依赖 aim_sdk.UserForSDK，因此该逃生口不提供实例隔离。
// 需要按实例隔离的调用请使用 InvokeWith / InvokeWithCallback。
func (i *IM) Invoke(ctx context.Context, fn func(cb aim_sdk_callback.Base)) (string, error) {
	if !i.c.isInitialized() {
		return "", ErrNotInitialized
	}
	if fn == nil {
		return "", errors.New("aim client: invoke function is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", core.IsContextError(ctx, err)
	}
	return syncCallWithContext(ctx, syncCallTimeout, fn)
}

// LoginStatus / UserID 与 Client 保持一致，方便只拿到 IM 门面的代码读取身份。
func (i *IM) LoginStatus() int { return i.c.LoginStatus() }
func (i *IM) UserID() string   { return i.c.UserID() }

// InvokeWith 通过本 Client 的 Invoke 调度执行一个同步类遗留方法（如 "GetSdkVersion"）。
// 默认调度器就是旧注册表，因此旧调用方的行为不变；注入 Config.InvokeRunner 后，
// 不同 Client 可各自持有独立的方法表，互不共享全局状态。
func (i *IM) InvokeWith(ctx context.Context, method, argsJSON string) (string, error) {
	return i.InvokeWithCallback(ctx, method, argsJSON, nil)
}

// InvokeWithCallback 是 InvokeWith 的回调版本，用于异步（callback）类方法。
// callback 为 nil 时调用异步方法会返回“需要 callback”的错误，与旧 Invoke 一致。
func (i *IM) InvokeWithCallback(ctx context.Context, method, argsJSON string, cb aim_sdk_callback.SendMsgCallBack) (string, error) {
	if err := i.ensure(); err != nil {
		return "", err
	}
	if method == "" {
		return "", core.NewError(core.KindInvalidArgument, 0, i.c.opID, "invoke method is required", nil)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", core.IsContextError(ctx, err)
	}
	return i.c.invoke(ctx, method, argsJSON, cb)
}

func (i *IM) ensure() error {
	if !i.c.isInitialized() {
		return ErrNotInitialized
	}
	return nil
}

// SendTextMessage 创建文本消息并发送，返回与既有 SendMessage 回调一致的 JSON 结果。
func (i *IM) SendTextMessage(ctx context.Context, recvID, text string) (string, error) {
	if err := i.ensure(); err != nil {
		return "", err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", core.IsContextError(ctx, err)
	}
	msg, err := i.c.imRuntime.CreateTextMessage(ctx, text)
	if err != nil {
		return "", err
	}
	return i.SendMessage(ctx, msg, recvID, "")
}

// SendMessage 发送已创建的消息（CreateTextMessage 等的结果）。
// groupID 非空表示群聊。offlinePushInfo 保持 "{}" 兼容既有 JSON 解析行为。
func (i *IM) SendMessage(ctx context.Context, message, recvID, groupID string) (string, error) {
	if err := i.ensure(); err != nil {
		return "", err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", core.IsContextError(ctx, err)
	}
	return i.c.imRuntime.SendMessage(ctx, message, recvID, groupID, "{}", false)
}

// HistoryMessages 拉取会话历史消息，返回回调结构 JSON。
func (i *IM) HistoryMessages(ctx context.Context, conversationID, startClientMsgID string, count int) (string, error) {
	if err := i.ensure(); err != nil {
		return "", err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", core.IsContextError(ctx, err)
	}
	return i.c.imRuntime.HistoryMessages(ctx, conversationID, startClientMsgID, count)
}

// Conversations 返回全部会话（回调结构 JSON）。
func (i *IM) Conversations(ctx context.Context) (string, error) {
	if err := i.ensure(); err != nil {
		return "", err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", core.IsContextError(ctx, err)
	}
	return i.c.imRuntime.Conversations(ctx)
}

// Friends 返回好友列表（回调结构 JSON）。
func (i *IM) Friends(ctx context.Context) (string, error) {
	if err := i.ensure(); err != nil {
		return "", err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", core.IsContextError(ctx, err)
	}
	return i.c.imRuntime.Friends(ctx)
}

// JoinedGroups 返回已加入群列表（回调结构 JSON）。
func (i *IM) JoinedGroups(ctx context.Context) (string, error) {
	if err := i.ensure(); err != nil {
		return "", err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", core.IsContextError(ctx, err)
	}
	return i.c.imRuntime.JoinedGroups(ctx)
}

// SetMessageListener 注册消息监听器。SDK 只保留一个 OnAdvancedMsgListener，
// 门面在内部包一层：先派发到统一事件总线，再回调给业务监听器。
// 传 nil 只注销业务回调，统一事件总线桥接仍然保留。
func (i *IM) SetMessageListener(l aim_sdk_callback.OnAdvancedMsgListener) {
	i.c.listenerMu.Lock()
	i.c.msgListener = listenerHolder{v: l}
	i.c.listenerMu.Unlock()
	i.c.imRuntime.SetMessageListener(newMessageBridge(i.c.events, l))
}

// SetConversationListener 注册会话监听器，行为同 SetMessageListener。
func (i *IM) SetConversationListener(l aim_sdk_callback.OnConversationListener) {
	i.c.listenerMu.Lock()
	i.c.convListener = listenerHolder{v: l}
	i.c.listenerMu.Unlock()
	i.c.imRuntime.SetConversationListener(newConversationBridge(i.c.events, l))
}

// SetFriendshipListener 注册好友/黑名单监听器；nil 注销业务回调但保留事件总线桥接。
func (i *IM) SetFriendshipListener(l aim_sdk_callback.OnFriendshipListener) {
	if rt, ok := i.c.imRuntime.(interface {
		SetFriendshipListener(aim_sdk_callback.OnFriendshipListener)
	}); ok {
		rt.SetFriendshipListener(newFriendshipBridge(i.c.events, l))
	}
}

// SetGroupListener 注册群组监听器；nil 注销业务回调但保留事件总线桥接。
func (i *IM) SetGroupListener(l aim_sdk_callback.OnGroupListener) {
	if rt, ok := i.c.imRuntime.(interface {
		SetGroupListener(aim_sdk_callback.OnGroupListener)
	}); ok {
		rt.SetGroupListener(newGroupBridge(i.c.events, l))
	}
}

// SetUserListener 注册用户资料/状态监听器；nil 注销业务回调但保留事件总线桥接。
func (i *IM) SetUserListener(l aim_sdk_callback.OnUserListener) {
	if rt, ok := i.c.imRuntime.(interface {
		SetUserListener(aim_sdk_callback.OnUserListener)
	}); ok {
		rt.SetUserListener(newUserBridge(i.c.events, l))
	}
}

// SetBatchMessageListener 注册批量消息回调；nil 注销业务回调但保留事件总线。
func (i *IM) SetBatchMessageListener(l aim_sdk_callback.OnBatchMsgListener) {
	if rt, ok := i.c.imRuntime.(interface {
		SetBatchMessageListener(aim_sdk_callback.OnBatchMsgListener)
	}); ok {
		rt.SetBatchMessageListener(l)
	}
}

// SetBusinessListener 注册自定义业务通知回调；原始通知始终同时发到事件总线
// （im.business.message_received），传 nil 只注销业务回调。
func (i *IM) SetBusinessListener(l aim_sdk_callback.OnCustomBusinessListener) {
	i.c.mu.Lock()
	b := i.c.business
	if b == nil {
		b = &groupBusinessBridge{bus: i.c.events}
		i.c.business = b
	}
	i.c.mu.Unlock()
	b.setUser(l)
}

// SetMessageKvInfoListener 保留底层 KV 变更监听器注册入口。当前 Go Core
// 没有产生 OnMessageKvInfoChanged 的真实触发源，因此不会伪造事件。
func (i *IM) SetMessageKvInfoListener(l aim_sdk_callback.OnMessageKvInfoListener) {
	if rt, ok := i.c.imRuntime.(interface {
		SetMessageKvInfoListener(aim_sdk_callback.OnMessageKvInfoListener)
	}); ok {
		rt.SetMessageKvInfoListener(l)
	}
}

// SearchMessages 在本地库检索消息，args 为 SearchLocalMessagesParams 的 JSON。
func (i *IM) SearchMessages(ctx context.Context, argsJSON string) (string, error) {
	if err := i.ensure(); err != nil {
		return "", err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", core.IsContextError(ctx, err)
	}
	return i.c.imRuntime.SearchMessages(ctx, argsJSON)
}

// SearchConversations 按会话名检索本地会话。
func (i *IM) SearchConversations(ctx context.Context, keyword string) (string, error) {
	if err := i.ensure(); err != nil {
		return "", err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", core.IsContextError(ctx, err)
	}
	return i.c.imRuntime.SearchConversations(ctx, keyword)
}

// UnreadSummary 返回按 SDK 统一口径聚合的未读统计。
func (i *IM) UnreadSummary(ctx context.Context) (string, error) {
	if err := i.ensure(); err != nil {
		return "", err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", core.IsContextError(ctx, err)
	}
	return i.c.imRuntime.UnreadSummary(ctx)
}
