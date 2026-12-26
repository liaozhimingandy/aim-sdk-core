package client

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"aim/aim-sdk-core/aim_sdk"
	"aim/aim-sdk-core/aim_sdk_callback"
	"aim/aim-sdk-core/core"
	"aim/aim-sdk-core/pkg/ccontext"
	"aim/aim-sdk-core/pkg/constant"
	"aim/aim-sdk-core/pkg/db/model_struct"
	"aim/aim-sdk-core/pkg/sdk_params_callback"
	"aim/aim-sdk-core/pkg/sdkerrs"
	"aim/aim-sdk-core/pkg/server_api_params"
	"aim/aim-sdk-core/pkg/utils"
	"aim/aim-sdk-core/sdk_struct"
	"github.com/aim-im/aim-protocol/sdkws"
	"github.com/aim-im/aim-tools/errs"
)

// legacyIMRuntime is the per-Client adapter over an independent *aim_sdk.LoginMgr.
// It preserves the legacy JSON/callback/error-code semantics without touching the
// package-level aim_sdk.UserForSDK singleton.

// defaultSendTimeout 给异步发送一个上界：底层 submit 后立即返回，真正的
// 落库与 WS 上行在 worker 中完成，必须有独立于调用方 ctx 的超时兜底。
const defaultSendTimeout = 30 * time.Second

// loginSelfInfoTimeout 限制登录后自信息同步的等待时间。
const loginSelfInfoTimeout = 10 * time.Second

type legacyIMRuntime struct {
	mu           sync.Mutex
	mgr          *aim_sdk.LoginMgr
	batch        *batchMessageBridge
	opID         string
	log          core.Logger
	msgSink      func(kind, payloadJSON string)
	progressSink func(kind, payloadJSON string)
}

// SetMessageSink 把 SDK 的批量消息回调转成事件总线事件。
// 旧 SDK 的新消息只通过 OnBatchMsgListener 回调到达，没有走事件总线，
// 因此统一协议层必须显式桥接，否则平台侧收不到任何入站消息事件。
func (r *legacyIMRuntime) SetMessageSink(fn func(kind, payloadJSON string)) {
	r.mu.Lock()
	r.msgSink = fn
	r.mu.Unlock()
}

// SetProgressSink 把异步发送回调（上传进度、成功、失败）转成事件总线事件。
// 请求调用方仍通过返回值/错误拿到本次发送结果；事件用于多页面状态同步。
func (r *legacyIMRuntime) SetProgressSink(fn func(kind, payloadJSON string)) {
	r.mu.Lock()
	r.progressSink = fn
	r.mu.Unlock()
}

func (r *legacyIMRuntime) emitProgress(kind string, payload interface{}) {
	r.mu.Lock()
	fn := r.progressSink
	r.mu.Unlock()
	if fn == nil {
		return
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	fn(kind, string(raw))
}

type batchMessageBridge struct {
	rt   *legacyIMRuntime
	mu   sync.RWMutex
	user aim_sdk_callback.OnBatchMsgListener
}

func (b *batchMessageBridge) setUser(l aim_sdk_callback.OnBatchMsgListener) {
	b.mu.Lock()
	b.user = l
	b.mu.Unlock()
}

func (b *batchMessageBridge) emit(kind, payload string) {
	if b.rt != nil {
		b.rt.mu.Lock()
		fn := b.rt.msgSink
		b.rt.mu.Unlock()
		if fn != nil && payload != "" {
			fn(kind, payload)
		}
	}
}

func (b *batchMessageBridge) userListener() aim_sdk_callback.OnBatchMsgListener {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.user
}

func (b *batchMessageBridge) OnRecvNewMessages(messageList string) {
	b.emit("im.message.new", messageList)
	if u := b.userListener(); u != nil {
		u.OnRecvNewMessages(messageList)
	}
}

func (b *batchMessageBridge) OnRecvOfflineNewMessages(messageList string) {
	b.emit("im.message.offline", messageList)
	if u := b.userListener(); u != nil {
		u.OnRecvOfflineNewMessages(messageList)
	}
}

func newLegacyIMRuntime(logger core.Logger) *legacyIMRuntime {
	return &legacyIMRuntime{log: logger}
}

func (r *legacyIMRuntime) getMgr() *aim_sdk.LoginMgr {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.mgr
}

// mergeContext keeps manager context values (API address, token, operationID) and
// propagates caller cancellation/deadline for one off operations.
func mergeContext(parent, caller context.Context) (context.Context, context.CancelFunc) {
	if caller == nil {
		return context.WithCancel(parent)
	}
	if dl, ok := caller.Deadline(); ok {
		ctx, cancel := context.WithDeadline(parent, dl)
		if caller.Done() != nil {
			stop := context.AfterFunc(caller, cancel)
			return ctx, func() { stop(); cancel() }
		}
		return ctx, cancel
	}
	ctx, cancel := context.WithCancel(parent)
	if caller.Done() != nil {
		stop := context.AfterFunc(caller, cancel)
		return ctx, func() { stop(); cancel() }
	}
	return ctx, cancel
}

func (r *legacyIMRuntime) Initialize(ctx context.Context, cfg Config, opID string, conn aim_sdk_callback.OnConnListener) error {
	if ctx != nil && ctx.Err() != nil {
		return core.IsContextError(ctx, ctx.Err())
	}
	if conn == nil {
		return errors.New("aim client: conn listener is required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.mgr != nil {
		return nil
	}
	imCfg := sdk_struct.IMConfig{
		SystemType:          cfg.SystemType,
		PlatformID:          cfg.PlatformID,
		ApiAddr:             cfg.APIURL,
		WsAddr:              cfg.WSURL,
		TLSCAPem:            cfg.TLSCAPem,
		DataDir:             cfg.DataDir,
		LogLevel:            cfg.LogLevel,
		IsLogStandardOutput: cfg.IsLogStandardOutput,
		LogFilePath:         cfg.LogFilePath,
	}
	mgr := aim_sdk.NewLoginMgr()
	if !mgr.InitSDK(imCfg, conn) {
		return errors.New("aim_sdk.LoginMgr.InitSDK failed")
	}
	batch := &batchMessageBridge{rt: r}
	mgr.SetBatchMsgListener(batch)
	r.batch = batch
	r.mgr = mgr
	r.opID = opID
	return nil
}

func (r *legacyIMRuntime) Login(ctx context.Context, userID, token string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return core.IsContextError(ctx, err)
	}
	mgr := r.getMgr()
	if mgr == nil {
		return ErrNotInitialized
	}
	mgrCtx := ccontext.WithOperationID(mgr.Context(), r.opID)
	done := make(chan error, 1)
	go func() {
		done <- mgr.Login(mgrCtx, userID, token)
	}()
	select {
	case err := <-done:
		if err != nil {
			return mapLegacyError(err)
		}
		// 登录状态在 Login 返回时已经可用，但自信息（LocalUser）由登录通知链
		// 异步落地：新账号首次登录后立刻发送消息/读取资料会打到空缓存。
		// 这里同步一次自信息，保证 Login 返回即具备可用的身份上下文。
		r.syncSelfUserInfo(mgr)
		return nil
	case <-ctx.Done():
		// Best effort rollback if login completes after caller cancellation.
		go func() {
			if err := <-done; err == nil {
				lctx := ccontext.WithOperationID(mgr.Context(), r.opID)
				_ = mgr.Logout(lctx)
			}
		}()
		return core.IsContextError(ctx, ctx.Err())
	}
}

func (r *legacyIMRuntime) Logout(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return core.IsContextError(ctx, err)
	}
	mgr := r.getMgr()
	if mgr == nil {
		return ErrNotInitialized
	}
	base := mgr.Context()
	if base == nil {
		base = context.Background()
	}
	logoutCtx, cancel := context.WithTimeout(ccontext.WithOperationID(context.WithoutCancel(base), r.opID), 20*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- mgr.Logout(logoutCtx) }()
	select {
	case err := <-done:
		return mapLegacyError(err)
	case <-ctx.Done():
		return core.IsContextError(ctx, ctx.Err())
	}
}

func (r *legacyIMRuntime) Close(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	r.mu.Lock()
	mgr := r.mgr
	r.mgr = nil
	r.mu.Unlock()
	if mgr == nil {
		return nil
	}
	var firstErr error
	if mgr.GetLoginStatus(ctx) == 3 { // aim_sdk.Logged
		if err := r.logoutMgr(mgr, ctx); err != nil {
			firstErr = err
		}
	}
	// Cancel the manager context and clear per-instance resources.
	if mgr.Context() != nil {
		mgr.Exit()
	}
	mgr.UnInitSDK()
	return firstErr
}

// syncSelfUserInfo 在 Login 成功后同步一次自信息（LocalUser），
// 消除“登录返回但自信息尚未落地”的窗口。失败只记录日志，不改变登录结果。
func (r *legacyIMRuntime) syncSelfUserInfo(mgr *aim_sdk.LoginMgr) {
	u := mgr.User()
	if u == nil {
		return
	}
	base := mgr.Context()
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithTimeout(ccontext.WithOperationID(context.WithoutCancel(base), r.opID), loginSelfInfoTimeout)
	defer cancel()
	if err := u.SyncLoginUserInfo(ctx); err != nil {
		if r.log != nil {
			r.log.Warn(context.Background(), "client: login self user info sync failed", core.Field{Key: "error", Value: err.Error()})
		}
	}
}

func (r *legacyIMRuntime) logoutMgr(mgr *aim_sdk.LoginMgr, ctx context.Context) error {
	base := mgr.Context()
	if base == nil {
		base = context.Background()
	}
	logoutCtx, cancel := context.WithTimeout(ccontext.WithOperationID(context.WithoutCancel(base), r.opID), 20*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- mgr.Logout(logoutCtx) }()
	select {
	case err := <-done:
		return mapLegacyError(err)
	case <-ctx.Done():
		return core.IsContextError(ctx, ctx.Err())
	}
}

func (r *legacyIMRuntime) LoginStatus(ctx context.Context) int {
	mgr := r.getMgr()
	if mgr == nil {
		return constant.Uninitialized
	}
	return mgr.GetLoginStatus(ctx)
}

func (r *legacyIMRuntime) conversation() (*aim_sdk.LoginMgr, context.Context, context.CancelFunc, error) {
	mgr := r.getMgr()
	if mgr == nil {
		return nil, nil, nil, ErrNotInitialized
	}
	if mgr.Conversation() == nil {
		return nil, nil, nil, ErrNotLoggedIn
	}
	parent := ccontext.WithOperationID(mgr.Context(), r.opID)
	ctx, cancel := mergeContext(parent, nil)
	return mgr, ctx, cancel, nil
}

func (r *legacyIMRuntime) conversationWith(ctx context.Context) (*aim_sdk.LoginMgr, context.Context, context.CancelFunc, error) {
	mgr := r.getMgr()
	if mgr == nil {
		return nil, nil, nil, ErrNotInitialized
	}
	if mgr.Conversation() == nil {
		return nil, nil, nil, ErrNotLoggedIn
	}
	if ctx != nil && ctx.Err() != nil {
		return nil, nil, nil, core.IsContextError(ctx, ctx.Err())
	}
	parent := ccontext.WithOperationID(mgr.Context(), r.opID)
	c, cancel := mergeContext(parent, ctx)
	return mgr, c, cancel, nil
}

func marshalLegacyJSON(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", &sdkError{Code: sdkerrs.SdkInternalError, Msg: "function res json.Marshal error: " + err.Error()}
	}
	return string(b), nil
}

func (r *legacyIMRuntime) CreateTextMessage(ctx context.Context, text string) (string, error) {
	mgr, opCtx, cancel, err := r.conversationWith(ctx)
	if err != nil {
		return "", err
	}
	defer cancel()
	msg, err := mgr.Conversation().CreateTextMessage(opCtx, text)
	if err != nil {
		return "", mapLegacyError(err)
	}
	return marshalLegacyJSON(msg)
}

// sendResult 是一次异步发送的最终结果。
type sendResult struct {
	data   string
	code   int32
	msg    string
	failed bool
}

// sendResultCallback 把 legacy SendMsgCallBack 转换成同步等待。
// 底层 conversation_msg.SendMessage 是异步提交（submit 后立即返回），
// 结果只能通过 ctx 中的 callback 回传，因此这里必须实现等待，不能返回 nil,nil。
type sendResultCallback struct {
	once       sync.Once
	ch         chan sendResult
	onProgress func(int)
}

func newSendResultCallback() *sendResultCallback {
	return &sendResultCallback{ch: make(chan sendResult, 1)}
}

func (c *sendResultCallback) deliver(res sendResult) {
	c.once.Do(func() {
		c.ch <- res
	})
}

func (c *sendResultCallback) OnSuccess(data string) { c.deliver(sendResult{data: data}) }

func (c *sendResultCallback) OnError(errCode int32, errMsg string) {
	c.deliver(sendResult{code: errCode, msg: errMsg, failed: true})
}

func (c *sendResultCallback) OnProgress(progress int) {
	if c.onProgress != nil {
		defer func() { _ = recover() }()
		c.onProgress(progress)
	}
}

var _ aim_sdk_callback.SendMsgCallBack = (*sendResultCallback)(nil)

func (r *legacyIMRuntime) SendMessage(ctx context.Context, message, recvID, groupID, offlinePushInfo string, isOnlineOnly bool) (string, error) {
	mgr := r.getMgr()
	if mgr == nil {
		return "", ErrNotInitialized
	}
	if mgr.Conversation() == nil {
		return "", ErrNotLoggedIn
	}
	if ctx != nil && ctx.Err() != nil {
		return "", core.IsContextError(ctx, ctx.Err())
	}
	var msg sdk_struct.MsgStruct
	if err := json.Unmarshal([]byte(message), &msg); err != nil {
		return "", &sdkError{Code: sdkerrs.ArgsError, Msg: err.Error()}
	}
	var push sdkws.OfflinePushInfo
	if offlinePushInfo != "" {
		if err := json.Unmarshal([]byte(offlinePushInfo), &push); err != nil {
			return "", &sdkError{Code: sdkerrs.ArgsError, Msg: err.Error()}
		}
	}
	// 底层发送是异步的：ctx 的取消不能发生在提交返回时，否则后台 worker 的
	// DB 写入与 WS 上行会拿到已取消的 ctx（这正是首发消息丢失的根因）。
	// 因此这里用 mgr 生命周期派生的、带独立超时的 ctx，而不是逐次调用 cancel。
	clientMsgID := msg.ClientMsgID
	r.emitProgress("im.message.send_start", map[string]interface{}{
		"clientMsgID": clientMsgID,
		"recvID":      recvID,
		"groupID":     groupID,
		"contentType": msg.ContentType,
	})
	lastProgress := -1
	cb := newSendResultCallback()
	cb.onProgress = func(progress int) {
		if progress < 0 {
			progress = 0
		}
		if progress > 100 {
			progress = 100
		}
		if progress == lastProgress {
			return
		}
		lastProgress = progress
		r.emitProgress("im.message.send_progress", map[string]interface{}{
			"clientMsgID": clientMsgID,
			"recvID":      recvID,
			"groupID":     groupID,
			"progress":    progress,
		})
	}
	base := ccontext.WithOperationID(mgr.Context(), r.opID)
	base = ccontext.WithSendMessageCallback(base, cb)
	sendCtx, cancel := context.WithTimeout(base, defaultSendTimeout)
	defer cancel()
	if _, err := mgr.Conversation().SendMessage(sendCtx, &msg, recvID, groupID, &push, isOnlineOnly); err != nil {
		mapped := mapLegacyError(err)
		r.emitSendFailed(clientMsgID, recvID, groupID, mapped)
		return "", mapped
	}
	waitCtx := ctx
	if waitCtx == nil {
		waitCtx = context.Background()
	}
	select {
	case res := <-cb.ch:
		if res.failed {
			mapped := &sdkError{Code: res.code, Msg: res.msg}
			r.emitSendFailed(clientMsgID, recvID, groupID, mapped)
			return "", mapped
		}
		var sent map[string]interface{}
		if err := json.Unmarshal([]byte(res.data), &sent); err == nil && sent != nil {
			if id, _ := sent["clientMsgID"].(string); id != "" {
				clientMsgID = id
			}
			r.emitProgress("im.message.send_success", map[string]interface{}{
				"clientMsgID": clientMsgID,
				"recvID":      recvID,
				"groupID":     groupID,
				"message":     sent,
			})
		}
		return res.data, nil
	case <-waitCtx.Done():
		mapped := core.IsContextError(waitCtx, waitCtx.Err())
		r.emitSendFailed(clientMsgID, recvID, groupID, mapped)
		return "", mapped
	}
}

func (r *legacyIMRuntime) emitSendFailed(clientMsgID, recvID, groupID string, err error) {
	code := int32(-1)
	msg := err.Error()
	if e, ok := err.(*sdkError); ok {
		code = e.Code
		msg = e.Msg
	}
	r.emitProgress("im.message.send_failed", map[string]interface{}{
		"clientMsgID": clientMsgID,
		"recvID":      recvID,
		"groupID":     groupID,
		"code":        code,
		"message":     msg,
	})
}

func (r *legacyIMRuntime) HistoryMessages(ctx context.Context, conversationID, startClientMsgID string, count int) (string, error) {
	mgr, opCtx, cancel, err := r.conversationWith(ctx)
	if err != nil {
		return "", err
	}
	defer cancel()
	params := sdk_params_callback.GetAdvancedHistoryMessageListParams{
		ConversationID:   conversationID,
		StartClientMsgID: startClientMsgID,
		Count:            count,
	}
	res, err := mgr.Conversation().GetAdvancedHistoryMessageList(opCtx, params)
	if err != nil {
		return "", mapLegacyError(err)
	}
	return marshalLegacyJSON(res)
}

func (r *legacyIMRuntime) Conversations(ctx context.Context) (string, error) {
	mgr, opCtx, cancel, err := r.conversationWith(ctx)
	if err != nil {
		return "", err
	}
	defer cancel()
	list, err := mgr.Conversation().GetAllConversationList(opCtx)
	if err != nil {
		return "", mapLegacyError(err)
	}
	if list == nil {
		list = make([]*model_struct.LocalConversation, 0)
	}
	return marshalLegacyJSON(list)
}

func (r *legacyIMRuntime) Friends(ctx context.Context) (string, error) {
	mgr := r.getMgr()
	if mgr == nil {
		return "", ErrNotInitialized
	}
	if mgr.Relation() == nil {
		return "", ErrNotLoggedIn
	}
	if ctx != nil && ctx.Err() != nil {
		return "", core.IsContextError(ctx, ctx.Err())
	}
	parent := ccontext.WithOperationID(mgr.Context(), r.opID)
	opCtx, cancel := mergeContext(parent, ctx)
	defer cancel()
	list, err := mgr.Relation().GetFriendList(opCtx, false)
	if err != nil {
		return "", mapLegacyError(err)
	}
	if list == nil {
		list = make([]*model_struct.LocalFriend, 0)
	}
	return marshalLegacyJSON(list)
}

func (r *legacyIMRuntime) JoinedGroups(ctx context.Context) (string, error) {
	mgr := r.getMgr()
	if mgr == nil {
		return "", ErrNotInitialized
	}
	if mgr.Group() == nil {
		return "", ErrNotLoggedIn
	}
	if ctx != nil && ctx.Err() != nil {
		return "", core.IsContextError(ctx, ctx.Err())
	}
	parent := ccontext.WithOperationID(mgr.Context(), r.opID)
	opCtx, cancel := mergeContext(parent, ctx)
	defer cancel()
	list, err := mgr.Group().GetJoinedGroupList(opCtx)
	if err != nil {
		return "", mapLegacyError(err)
	}
	if list == nil {
		list = make([]*model_struct.LocalGroup, 0)
	}
	return marshalLegacyJSON(list)
}

func (r *legacyIMRuntime) SetMessageListener(l aim_sdk_callback.OnAdvancedMsgListener) {
	if mgr := r.getMgr(); mgr != nil {
		mgr.SetAdvancedMsgListener(l)
	}
}

func (r *legacyIMRuntime) SetConversationListener(l aim_sdk_callback.OnConversationListener) {
	if mgr := r.getMgr(); mgr != nil {
		mgr.SetConversationListener(l)
	}
}

func (r *legacyIMRuntime) SetFriendshipListener(l aim_sdk_callback.OnFriendshipListener) {
	if mgr := r.getMgr(); mgr != nil {
		mgr.SetFriendshipListener(l)
	}
}

func (r *legacyIMRuntime) SetGroupListener(l aim_sdk_callback.OnGroupListener) {
	if mgr := r.getMgr(); mgr != nil {
		mgr.SetGroupListener(l)
	}
}

func (r *legacyIMRuntime) SetUserListener(l aim_sdk_callback.OnUserListener) {
	if mgr := r.getMgr(); mgr != nil {
		mgr.SetUserListener(l)
	}
}

// SetBusinessListener 注册该 Client 自己的业务通知监听器（群通话事件复用 IM 通知通道）。
// 它只作用在本 Client 独立 LoginMgr 上，不触碰 aim_sdk 全局实例。
func (r *legacyIMRuntime) SetBusinessListener(l aim_sdk_callback.OnCustomBusinessListener) {
	if mgr := r.getMgr(); mgr != nil {
		mgr.SetCustomBusinessListener(l)
	}
}

// SetBatchMessageListener 保留内部批量消息桥接（事件总线）+ 外部业务回调。
func (r *legacyIMRuntime) SetBatchMessageListener(l aim_sdk_callback.OnBatchMsgListener) {
	r.mu.Lock()
	b := r.batch
	r.mu.Unlock()
	if b != nil {
		b.setUser(l)
	}
}

func mapLegacyError(err error) error {
	if err == nil {
		return nil
	}
	var sdkErr *sdkError
	if errors.As(err, &sdkErr) {
		return sdkErr
	}
	var ce errs.CodeError
	if errors.As(err, &ce) {
		return &sdkError{Code: int32(ce.Code()), Msg: ce.Error()}
	}
	return &sdkError{Code: sdkerrs.UnknownCode, Msg: err.Error()}
}

// SearchMessages 在本地库检索消息：会话内检索传 conversationID，全局检索留空。
// 参数与返回值沿用 legacy JSON 契约（SearchLocalMessagesParams / SearchLocalMessagesCallback）。
// 端上不再各自维护一套本地检索，Android/iOS 都通过 im.searchMessages 走这里。
func (r *legacyIMRuntime) SearchMessages(ctx context.Context, argsJSON string) (string, error) {
	params := sdk_params_callback.SearchLocalMessagesParams{}
	if strings.TrimSpace(argsJSON) != "" {
		if err := json.Unmarshal([]byte(argsJSON), &params); err != nil {
			return "", &sdkError{Code: sdkerrs.ArgsError, Msg: "im.searchMessages args: " + err.Error()}
		}
	}
	params.KeywordList = utils.TrimStringList(params.KeywordList)
	if len(params.KeywordList) == 0 {
		return "", &sdkError{Code: sdkerrs.ArgsError, Msg: "im.searchMessages requires keywordList"}
	}
	mgr, opCtx, cancel, err := r.conversationWith(ctx)
	if err != nil {
		return "", err
	}
	defer cancel()
	res, err := mgr.Conversation().SearchLocalMessages(opCtx, &params)
	if err != nil {
		return "", mapLegacyError(err)
	}
	if res == nil {
		res = &sdk_params_callback.SearchLocalMessagesCallback{}
	}
	if res.SearchResultItems == nil {
		res.SearchResultItems = []*sdk_params_callback.SearchByConversationResult{}
	}
	return marshalLegacyJSON(res)
}

// SearchConversations 按会话名（show_name）在本地库检索会话。
func (r *legacyIMRuntime) SearchConversations(ctx context.Context, keyword string) (string, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return "", &sdkError{Code: sdkerrs.ArgsError, Msg: "im.searchConversations requires keyword"}
	}
	mgr, opCtx, cancel, err := r.conversationWith(ctx)
	if err != nil {
		return "", err
	}
	defer cancel()
	list, err := mgr.Conversation().SearchConversation(opCtx, keyword)
	if err != nil {
		return "", mapLegacyError(err)
	}
	if list == nil {
		list = []*server_api_params.Conversation{}
	}
	return marshalLegacyJSON(list)
}

// UnreadSummary 汇总本地未读数。
//
// 规则统一放在 SDK：total 统计全部未读，mutedTotal 单列免打扰会话的未读，
// remindTotal 为需要提醒的未读，atMeTotal 统计 @我/@所有人 的会话数；
// recvMsgOpt==1（不接收）的会话不计入任何统计。端上此前各自聚合，口径已经出现分歧。
func (r *legacyIMRuntime) UnreadSummary(ctx context.Context) (string, error) {
	type conversationUnread struct {
		ConversationID string `json:"conversationID"`
		Unread         int32  `json:"unread"`
		RecvMsgOpt     int32  `json:"recvMsgOpt"`
		IsPinned       bool   `json:"isPinned"`
		GroupAtType    int32  `json:"groupAtType"`
	}
	type summary struct {
		Total         int32                `json:"total"`
		MutedTotal    int32                `json:"mutedTotal"`
		RemindTotal   int32                `json:"remindTotal"`
		AtMeTotal     int32                `json:"atMeTotal"`
		Conversations []conversationUnread `json:"conversations"`
	}
	mgr, opCtx, cancel, err := r.conversationWith(ctx)
	if err != nil {
		return "", err
	}
	defer cancel()
	list, err := mgr.Conversation().GetAllConversationList(opCtx)
	if err != nil {
		return "", mapLegacyError(err)
	}
	out := summary{Conversations: make([]conversationUnread, 0, len(list))}
	for _, c := range list {
		if c == nil || c.RecvMsgOpt == constant.NotReceiveMessage {
			continue
		}
		out.Conversations = append(out.Conversations, conversationUnread{
			ConversationID: c.ConversationID,
			Unread:         c.UnreadCount,
			RecvMsgOpt:     c.RecvMsgOpt,
			IsPinned:       c.IsPinned,
			GroupAtType:    c.GroupAtType,
		})
		out.Total += c.UnreadCount
		if c.RecvMsgOpt == constant.ReceiveNotNotifyMessage {
			out.MutedTotal += c.UnreadCount
		} else {
			out.RemindTotal += c.UnreadCount
		}
		if c.GroupAtType > 0 {
			out.AtMeTotal++
		}
	}
	return marshalLegacyJSON(out)
}
