package unified

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"aim/aim-sdk-core/client"
	"aim/aim-sdk-core/core"
	"aim/aim-sdk-core/event"
	"aim/aim-sdk-core/platform"
	"aim/aim-sdk-core/qr"
	"aim/aim-sdk-core/rtc"
	"aim/aim-sdk-core/storage"
)

// EngineBridge 是平台媒体通道（命令 + 事件），由各平台按自己的 LiveKit SDK 实现。
//
// Web：JS 用 livekit-client 执行命令，事件回灌到 HandleEngineEvent。
// iOS/Android：LiveKit Swift/Kotlin 执行命令；Flutter/RN 由插件层转发。
type EngineBridge interface {
	Send(ctx context.Context, method string, params map[string]interface{}) (map[string]interface{}, error)
}

// Option 调整 Open 行为，全部可选。
type Option func(*openOptions)

type openOptions struct {
	engine  EngineBridge
	storage storage.Storage
	now     func() time.Time
}

// WithEngine 注入平台媒体桥。未注入时 RTC 可用，但连接媒体会返回 EngineNotReady。
func WithEngine(b EngineBridge) Option { return func(o *openOptions) { o.engine = b } }

// WithStorage 注入平台存储（Web 用 localStorage/IndexedDB 适配，其它平台可用 SQLite）。
func WithStorage(s storage.Storage) Option { return func(o *openOptions) { o.storage = s } }

// Config 是 Open 接受的初始化配置，字段名与 TypeScript/Swift/Kotlin/Dart 完全一致。
type Config struct {
	APIURL      string `json:"apiUrl"`
	WSURL       string `json:"wsUrl"`
	TLSCAPem    string `json:"tlsCaPem"`
	SystemType  string `json:"systemType"`
	PlatformID  int32  `json:"platformID"`
	DataDir     string `json:"dataDir"`
	LogLevel    uint32 `json:"logLevel"`
	LogToStdout bool   `json:"logToStdout"`
	OperationID string `json:"operationID"`
	DeviceID    string `json:"deviceID"`
	// Engine 为 "remote" 表示使用平台桥；"none" 表示纯业务（无媒体）。
	Engine string `json:"engine"`
}

// Core 管理多个 Client 句柄。一个句柄 = 一个 Client = 一套登录与生命周期。
type Core struct {
	mu      sync.RWMutex
	nextID  uint64
	clients map[string]*instance
	sink    atomic.Value // func(EventEnvelope)
	seq     uint64
	opts    openOptions
}

type instance struct {
	handle string
	cfg    Config
	client *client.Client
	engine rtc.MediaEngine

	unsubscribe func()
	closeOnce   sync.Once
}

// NewCore 创建协议层。sink 可为 nil，之后用 SetEventSink 设置。
func NewCore(opts ...Option) *Core {
	c := &Core{clients: map[string]*instance{}}
	for _, o := range opts {
		o(&c.opts)
	}
	return c
}

// SetEventSink 设置事件出口。平台在初始化时设置一次，Close 后不应再设置。
func (c *Core) SetEventSink(fn func(EventEnvelope)) {
	if fn == nil {
		c.sink.Store((func(EventEnvelope))(nil))
		return
	}
	c.sink.Store(fn)
}

// Open 按 JSON 配置创建一个 Client 句柄，返回句柄 ID（形如 c1）。
func (c *Core) Open(configJSON string) (string, error) {
	var cfg Config
	if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
		return "", newError(CodeInvalidArgument, "invalid_argument", "config is not valid JSON: "+err.Error())
	}
	if cfg.APIURL == "" || cfg.WSURL == "" {
		return "", newError(CodeInvalidArgument, "invalid_argument", "apiUrl and wsUrl are required")
	}
	if cfg.SystemType == "" {
		cfg.SystemType = defaultSystemType()
	}
	if cfg.Engine == "" {
		cfg.Engine = "remote"
	}

	cc := client.Config{
		SystemType:          cfg.SystemType,
		PlatformID:          cfg.PlatformID,
		APIURL:              cfg.APIURL,
		WSURL:               cfg.WSURL,
		TLSCAPem:            cfg.TLSCAPem,
		DataDir:             cfg.DataDir,
		LogLevel:            cfg.LogLevel,
		IsLogStandardOutput: cfg.LogToStdout,
		OperationID:         cfg.OperationID,
		DeviceID:            cfg.DeviceID,
		RTC: client.RTCSettings{
			Disabled: cfg.Engine == "none",
		},
	}
	st := c.opts.storage
	if st == nil {
		st = defaultStorage()
	}
	cc.Storage = st
	if c.opts.engine != nil && cfg.Engine != "none" {
		engine := platform.NewRemoteEngine(c.opts.engine)
		cc.RTC.Engine = engine
	}

	cli, err := client.NewClient(cc)
	if err != nil {
		return "", asError(err)
	}
	// 统一语义：initialize() = open + Start。平台不需要再单独调一次初始化。
	// Start 只准备日志/存储/IM runtime/RTC 管理器，不触发登录，也不建 WS 连接。
	startCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := cli.Start(startCtx); err != nil {
		return "", asError(err)
	}

	c.mu.Lock()
	c.nextID++
	handle := fmt.Sprintf("c%d", c.nextID)
	inst := &instance{handle: handle, cfg: cfg, client: cli, engine: cc.RTC.Engine}
	c.clients[handle] = inst
	c.mu.Unlock()

	// 事件桥：Bus → 统一信封 → 平台 sink。Close 时退订，避免关闭后继续派发。
	inst.unsubscribe = cli.Events().SubscribeAll(func(evt event.Event) {
		c.forward(inst, evt)
	})

	return handle, nil
}

func (c *Core) forward(inst *instance, evt event.Event) {
	fn, _ := c.sink.Load().(func(EventEnvelope))
	if fn == nil {
		return
	}
	env := EventEnvelope{
		Protocol:       ProtocolVersion,
		Handle:         inst.handle,
		Seq:            atomic.AddUint64(&c.seq, 1),
		EventID:        evt.ID,
		Category:       string(evt.Category),
		Type:           evt.Type,
		Key:            evt.Key,
		At:             evt.At.UnixMilli(),
		AccountID:      evt.AccountID,
		ConversationID: evt.ConversationID,
		ClientMsgID:    evt.ClientMsgID,
		ServerMsgID:    evt.ServerMsgID,
		CorrelationID:  evt.CorrelationID,
		Error:          evt.Error,
	}
	if evt.Payload != nil {
		switch p := evt.Payload.(type) {
		case json.RawMessage:
			env.Payload = p
		case []byte:
			env.Payload = p
		default:
			if raw, err := json.Marshal(evt.Payload); err == nil {
				env.Payload = raw
			}
		}
	}
	fn(env)
}

func (c *Core) get(handle string) (*instance, error) {
	c.mu.RLock()
	inst, ok := c.clients[handle]
	c.mu.RUnlock()
	if !ok {
		return nil, newError(CodeInvalidArgument, "invalid_handle", "unknown handle: "+handle)
	}
	return inst, nil
}

// Close 关闭句柄：退订事件、Close Client（内部已释放 RTC 媒体与 Storage）。
func (c *Core) Close(handle string) error {
	c.mu.Lock()
	inst, ok := c.clients[handle]
	delete(c.clients, handle)
	c.mu.Unlock()
	if !ok {
		return newError(CodeInvalidArgument, "invalid_handle", "unknown handle: "+handle)
	}
	inst.closeOnce.Do(func() {
		if inst.unsubscribe != nil {
			inst.unsubscribe()
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := inst.client.Close(ctx); err != nil {
		var ue *Error
		if errors.As(asError(err), &ue) && ue.Code == CodeNotInitialized {
			return nil // 已关闭，幂等
		}
		// 关闭阶段已经完成资源回收（runtimeStop/conn/storage 均已释放），
		// 遗留的超时只反映某一步未能及时收尾，不应让平台侧认为句柄仍然可用。
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return nil
		}
		return asError(err)
	}
	return nil
}

// HandleEngineEvent 接收平台回灌的媒体事件（单条 JSON）。
// 事件形状：{"kind":"connected","participant":{"userID":"u","identity":"i"},"trackSID":"...","reason":"..."}
func (c *Core) HandleEngineEvent(handle, eventJSON string) error {
	inst, err := c.get(handle)
	if err != nil {
		return err
	}
	if inst.engine == nil {
		return nil // 无媒体模式，忽略
	}
	var ev struct {
		Kind        string `json:"kind"`
		TrackSID    string `json:"trackSID"`
		Reason      string `json:"reason"`
		Participant *struct {
			UserID   string `json:"userID"`
			Identity string `json:"identity"`
			DeviceID string `json:"deviceID"`
		} `json:"participant"`
	}
	if err := json.Unmarshal([]byte(eventJSON), &ev); err != nil {
		return newError(CodeInvalidArgument, "invalid_argument", "engine event is not valid JSON: "+err.Error())
	}
	e := rtc.EngineEvent{Kind: ev.Kind, TrackSID: ev.TrackSID, Reason: ev.Reason}
	if ev.Participant != nil {
		e.Participant = &rtc.Participant{UserID: ev.Participant.UserID, Identity: ev.Participant.Identity, DeviceID: ev.Participant.DeviceID}
	}
	if h, ok := inst.engine.(interface{ HandleEvent(rtc.EngineEvent) }); ok {
		h.HandleEvent(e)
	}
	return nil
}

// Call 执行一个协议方法。返回 JSON 结果；错误以 *Error 返回（平台负责转成自己的错误类型）。
func (c *Core) Call(ctx context.Context, handle, method, argsJSON string) (string, error) {
	inst, err := c.get(handle)
	if err != nil {
		return "", err
	}
	if argsJSON == "" {
		argsJSON = "{}"
	}
	res, err := c.dispatch(ctx, inst, method, argsJSON)
	if err != nil {
		return "", asError(err)
	}
	return res, nil
}

func (c *Core) dispatch(ctx context.Context, inst *instance, method, argsJSON string) (string, error) {
	cli := inst.client
	// 官方账号平台独立成文件，避免主分发继续膨胀；未命中的方法原样交回。
	if res, handled, err := c.dispatchOfficial(ctx, cli, method, argsJSON); handled {
		return res, err
	}
	r := cli.RTC()
	switch method {
	case "client.status":
		return marshal(map[string]interface{}{
			"handle":      inst.handle,
			"protocol":    ProtocolVersion,
			"state":       string(cli.State()),
			"login":       cli.LoginStatus(),
			"userID":      cli.UserID(),
			"deviceID":    cli.DeviceID(),
			"initialized": string(cli.State()) != string(core.StateCreated) && string(cli.State()) != string(core.StateClosed),
		})

	case "client.setBackgroundStatus":
		var in struct {
			IsBackground bool `json:"isBackground"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "client.setBackgroundStatus args: "+err.Error())
		}
		if err := cli.SetBackgroundStatus(ctx, in.IsBackground); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"isBackground": in.IsBackground})

	case "auth.login":
		var in struct {
			UserID string `json:"userID"`
			Token  string `json:"token"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "auth.login args: "+err.Error())
		}
		if in.UserID == "" || in.Token == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "auth.login requires userID and token")
		}
		if err := cli.Login(ctx, in.UserID, in.Token); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"userID": cli.UserID(), "login": cli.LoginStatus()})

	case "auth.logout":
		if err := cli.Logout(ctx); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"login": cli.LoginStatus()})

	case "auth.setToken":
		var in struct {
			Token     string `json:"token"`
			ExpiresAt int64  `json:"expiresAt"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.Token == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "auth.setToken requires token")
		}
		t := time.Time{}
		if in.ExpiresAt > 0 {
			t = time.UnixMilli(in.ExpiresAt)
		}
		if err := cli.SetToken(ctx, in.Token, t); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "client.close":
		return "", c.Close(inst.handle)

	case "auth.devices":
		res, err := cli.IM().ListDevices(ctx)
		if err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"devices": res})

	case "auth.deviceEvents":
		var in struct {
			SinceMs int64 `json:"sinceMs"`
		}
		_ = json.Unmarshal([]byte(argsJSON), &in)
		res, err := cli.IM().ListDeviceEvents(ctx, in.SinceMs)
		if err != nil {
			return "", err
		}
		return marshal(res)

	case "auth.revokeDevice":
		var in struct {
			DeviceID string `json:"deviceID"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.DeviceID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "auth.revokeDevice requires deviceID")
		}
		if err := cli.IM().RevokeDevice(ctx, in.DeviceID); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"deviceID": in.DeviceID, "revoked": true})

	case "auth.revokeOtherDevices":
		n, err := cli.IM().RevokeOtherDevices(ctx)
		if err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"revokedDevices": n})

	case "auth.logoutAll":
		n, err := cli.IM().LogoutAllDevices(ctx)
		if err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"revokedSessions": n})

	case "auth.getSettings":
		res, err := cli.IM().GetUserSettings(ctx)
		if err != nil {
			return "", err
		}
		return marshal(res)

	case "auth.saveSettings":
		var in struct {
			Values map[string]interface{} `json:"values"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "auth.saveSettings requires values object")
		}
		res, err := cli.IM().SaveUserSettings(ctx, in.Values)
		if err != nil {
			return "", err
		}
		return marshal(res)

	case "auth.qrScan":
		var in struct {
			Ticket string `json:"ticket"`
			QRCode string `json:"qrCode"`
		}
		_ = json.Unmarshal([]byte(argsJSON), &in)
		ticket := in.Ticket
		if ticket == "" {
			ticket = in.QRCode
		}
		if ticket == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "auth.qrScan requires ticket")
		}
		res, err := cli.IM().QRScan(ctx, ticket)
		if err != nil {
			return "", err
		}
		return marshal(res)

	case "auth.qrConfirm":
		var in struct {
			QRLoginID string `json:"qrLoginID"`
			Approve   bool   `json:"approve"`
			Action    string `json:"action"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.QRLoginID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "auth.qrConfirm requires qrLoginID")
		}
		approve := in.Approve
		// action 是给不方便传布尔值的调用方（例如 Web/Flutter）的等价写法。
		if strings.EqualFold(in.Action, "approve") {
			approve = true
		} else if strings.EqualFold(in.Action, "reject") {
			approve = false
		}
		status, err := cli.IM().ConfirmQRLogin(ctx, in.QRLoginID, approve)
		if err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"status": status})

	case "user.self":
		// 只暴露 Core 自己持有的身份视图：不伪造昵称/头像等资料。
		// 需要完整资料请用 im.invoke 调用服务端接口，或由业务层直接访问 API。
		return marshal(map[string]interface{}{
			"userID":   cli.UserID(),
			"deviceID": cli.DeviceID(),
			"login":    cli.LoginStatus(),
			"state":    string(cli.State()),
		})

	case "im.sendText":
		var in struct {
			RecvID string `json:"recvID"`
			Text   string `json:"text"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.sendText args: "+err.Error())
		}
		if in.RecvID == "" || in.Text == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.sendText requires recvID and text")
		}
		raw, err := cli.IM().SendTextMessage(ctx, in.RecvID, in.Text)
		if err != nil {
			return "", err
		}
		// SendTextMessage 返回的是发送结果 JSON（含 clientMsgID/serverMsgID/seq），
		// 直接作为方法结果透出，避免平台侧再解析一层字符串。
		var msg map[string]interface{}
		if err := json.Unmarshal([]byte(raw), &msg); err != nil {
			return "", newError(CodeInternal, "internal", "sendText result: "+err.Error())
		}
		return marshal(msg)

	case "im.sendMessage":
		var in struct {
			Message         json.RawMessage `json:"message"`
			RecvID          string          `json:"recvID"`
			GroupID         string          `json:"groupID"`
			OfflinePushInfo string          `json:"offlinePushInfo"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.sendMessage args: "+err.Error())
		}
		rawMsg := in.Message
		if len(rawMsg) == 0 {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.sendMessage requires message")
		}
		if len(rawMsg) > 0 && rawMsg[0] == '"' {
			var encoded string
			if err := json.Unmarshal(rawMsg, &encoded); err != nil {
				return "", newError(CodeInvalidArgument, "invalid_argument", "im.sendMessage message string is invalid")
			}
			rawMsg = []byte(encoded)
		}
		var draft client.OutgoingMessageDraft
		if err := json.Unmarshal(rawMsg, &draft); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.sendMessage message: "+err.Error())
		}
		result, err := cli.IM().SendMessageDraft(ctx, draft, in.RecvID, in.GroupID)
		if err != nil {
			return "", err
		}
		// Preserve the runtime result fields (clientMsgID/serverMsgID/seq) and add the terminal status.
		// The status is produced only after the runtime callback succeeded; no synthetic server state.
		var msg map[string]interface{}
		if err := json.Unmarshal([]byte(result), &msg); err != nil || msg == nil {
			msg = map[string]interface{}{"raw": result}
		}
		msg["status"] = "sent"
		return marshal(msg)

	case "im.history":
		var in struct {
			ConversationID string `json:"conversationID"`
			StartClientMsg string `json:"startClientMsgID"`
			Count          int    `json:"count"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.history args: "+err.Error())
		}
		raw, err := cli.IM().HistoryMessages(ctx, in.ConversationID, in.StartClientMsg, in.Count)
		if err != nil {
			return "", err
		}
		return raw, nil

	case "im.searchMessages":
		return cli.IM().SearchMessages(ctx, argsJSON)

	case "im.searchConversations":
		var in struct {
			Keyword string `json:"keyword"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.searchConversations args: "+err.Error())
		}
		return cli.IM().SearchConversations(ctx, in.Keyword)

	case "im.unreadSummary":
		return cli.IM().UnreadSummary(ctx)

	case "im.notificationPolicy":
		var req NotificationRequest
		if err := json.Unmarshal([]byte(argsJSON), &req); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.notificationPolicy args: "+err.Error())
		}
		return marshal(DecideNotification(req))

	case "util.parseToken":
		var in struct {
			Token string `json:"token"`
			NowMS int64  `json:"nowMS"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "util.parseToken args: "+err.Error())
		}
		return marshal(ParseToken(in.Token, in.NowMS))

	case "util.healEndpoint":
		var in HealRequest
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "util.healEndpoint args: "+err.Error())
		}
		return marshal(HealEndpoint(in))

	case "im.conversations":
		return cli.IM().Conversations(ctx)

	case "im.friends":
		return cli.IM().Friends(ctx)

	case "im.groups":
		return cli.IM().JoinedGroups(ctx)

	case "im.invoke":
		var in struct {
			Method string `json:"method"`
			Args   string `json:"args"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.Method == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.invoke requires method")
		}
		if in.Args == "" {
			in.Args = "{}"
		}
		return cli.IM().InvokeWith(ctx, in.Method, in.Args)

	case "user.getUsersInfo":
		var in struct {
			UserIDs []string `json:"userIDs"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "user.getUsersInfo args: "+err.Error())
		}
		if len(in.UserIDs) == 0 {
			return marshal(map[string]interface{}{"usersInfo": []interface{}{}})
		}
		return cli.IM().UsersInfo(ctx, in.UserIDs)

	case "user.updateSelfInfo":
		var in struct {
			Nickname string  `json:"nickname"`
			FaceURL  string  `json:"faceURL"`
			Ex       *string `json:"ex"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "user.updateSelfInfo args: "+err.Error())
		}
		if err := cli.IM().UpdateSelfInfo(ctx, in.Nickname, in.FaceURL, in.Ex); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	// ---- 公开用户名（user_name）：可空、全局唯一、大小写不敏感 ----
	case "user.getUserName":
		return cli.IM().GetMyUserName(ctx)

	case "user.setUserName":
		var in struct {
			UserName string `json:"userName"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "user.setUserName args: "+err.Error())
		}
		return cli.IM().SetMyUserName(ctx, in.UserName)

	case "user.checkUserName":
		var in struct {
			UserName string `json:"userName"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "user.checkUserName args: "+err.Error())
		}
		return cli.IM().CheckUserName(ctx, in.UserName)

	case "user.searchByUserName":
		var in struct {
			UserName string `json:"userName"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "user.searchByUserName args: "+err.Error())
		}
		return cli.IM().SearchUserByUserName(ctx, in.UserName)

	case "im.friendApplications":
		return cli.IM().FriendApplications(ctx)

	case "im.addFriend":
		var in struct {
			ToUserID string `json:"toUserID"`
			ReqMsg   string `json:"reqMsg"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.ToUserID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.addFriend requires toUserID")
		}
		if err := cli.IM().AddFriend(ctx, in.ToUserID, in.ReqMsg); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "im.respondFriendApplication":
		var in struct {
			FromUserID string `json:"fromUserID"`
			Accept     bool   `json:"accept"`
			HandleMsg  string `json:"handleMsg"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.FromUserID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.respondFriendApplication requires fromUserID")
		}
		if err := cli.IM().RespondFriendApplication(ctx, in.FromUserID, in.Accept, in.HandleMsg); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "im.deleteFriend":
		var in struct {
			FriendUserID string `json:"friendUserID"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.FriendUserID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.deleteFriend requires friendUserID")
		}
		if err := cli.IM().DeleteFriend(ctx, in.FriendUserID); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "im.updateFriend":
		var in struct {
			FriendUserID string  `json:"friendUserID"`
			Remark       *string `json:"remark"`
			IsPinned     *bool   `json:"isPinned"`
			Ex           *string `json:"ex"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.FriendUserID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.updateFriend requires friendUserID")
		}
		if in.Remark == nil && in.IsPinned == nil && in.Ex == nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.updateFriend requires remark, isPinned or ex")
		}
		if err := cli.IM().UpdateFriend(ctx, in.FriendUserID, in.Remark, in.IsPinned, in.Ex); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "im.blacklist":
		return cli.IM().Blacklist(ctx)

	case "im.addBlack":
		var in struct {
			BlackUserID string `json:"blackUserID"`
			Ex          string `json:"ex"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.BlackUserID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.addBlack requires blackUserID")
		}
		if err := cli.IM().AddBlack(ctx, in.BlackUserID, in.Ex); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "im.removeBlack":
		var in struct {
			BlackUserID string `json:"blackUserID"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.BlackUserID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.removeBlack requires blackUserID")
		}
		if err := cli.IM().RemoveBlack(ctx, in.BlackUserID); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "im.groupsInfo":
		var in struct {
			GroupIDs []string `json:"groupIDs"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.groupsInfo args: "+err.Error())
		}
		if len(in.GroupIDs) == 0 {
			return marshal(map[string]interface{}{"groupInfos": []interface{}{}})
		}
		return cli.IM().GroupsInfo(ctx, in.GroupIDs)

	case "im.groupMembers":
		var in struct {
			GroupID string `json:"groupID"`
			Filter  int32  `json:"filter"`
			Offset  int32  `json:"offset"`
			Count   int32  `json:"count"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.GroupID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.groupMembers requires groupID")
		}
		if in.Count <= 0 {
			in.Count = 500
		}
		return cli.IM().GroupMembers(ctx, in.GroupID, in.Filter, in.Offset, in.Count)

	case "im.createGroup":
		var in struct {
			GroupName     string   `json:"groupName"`
			MemberUserIDs []string `json:"memberUserIDs"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.GroupName == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.createGroup requires groupName")
		}
		return cli.IM().CreateGroup(ctx, in.GroupName, in.MemberUserIDs)

	case "im.updateGroup":
		var in struct {
			GroupID      string  `json:"groupID"`
			GroupName    *string `json:"groupName"`
			FaceURL      *string `json:"faceURL"`
			Introduction *string `json:"introduction"`
			Notification *string `json:"notification"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.GroupID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.updateGroup requires groupID")
		}
		if err := cli.IM().UpdateGroupInfo(ctx, in.GroupID, in.GroupName, in.FaceURL, in.Introduction, in.Notification); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "im.inviteGroupMembers":
		var in struct {
			GroupID string   `json:"groupID"`
			UserIDs []string `json:"userIDs"`
			Reason  string   `json:"reason"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.GroupID == "" || len(in.UserIDs) == 0 {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.inviteGroupMembers requires groupID and userIDs")
		}
		if err := cli.IM().InviteGroupMembers(ctx, in.GroupID, in.UserIDs, in.Reason); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "im.kickGroupMember":
		var in struct {
			GroupID string `json:"groupID"`
			UserID  string `json:"userID"`
			Reason  string `json:"reason"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.GroupID == "" || in.UserID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.kickGroupMember requires groupID and userID")
		}
		if err := cli.IM().KickGroupMember(ctx, in.GroupID, []string{in.UserID}, in.Reason); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "im.quitGroup":
		var in struct {
			GroupID string `json:"groupID"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.GroupID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.quitGroup requires groupID")
		}
		if err := cli.IM().QuitGroup(ctx, in.GroupID); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "im.dismissGroup":
		var in struct {
			GroupID string `json:"groupID"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.GroupID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.dismissGroup requires groupID")
		}
		if err := cli.IM().DismissGroup(ctx, in.GroupID); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "im.setGroupMemberRole":
		var in struct {
			GroupID   string `json:"groupID"`
			UserID    string `json:"userID"`
			RoleLevel int32  `json:"roleLevel"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.GroupID == "" || in.UserID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.setGroupMemberRole requires groupID and userID")
		}
		if err := cli.IM().SetGroupMemberRole(ctx, in.GroupID, in.UserID, in.RoleLevel); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "im.transferGroupOwner":
		var in struct {
			GroupID        string `json:"groupID"`
			NewOwnerUserID string `json:"newOwnerUserID"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.GroupID == "" || in.NewOwnerUserID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.transferGroupOwner requires groupID and newOwnerUserID")
		}
		if err := cli.IM().TransferGroupOwner(ctx, in.GroupID, in.NewOwnerUserID); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "im.markConversationRead":
		var in struct {
			ConversationID string `json:"conversationID"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.ConversationID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.markConversationRead requires conversationID")
		}
		if err := cli.IM().MarkConversationRead(ctx, in.ConversationID); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "im.setConversation":
		var in struct {
			ConversationID string `json:"conversationID"`
			IsPinned       *bool  `json:"isPinned"`
			RecvMsgOpt     *int32 `json:"recvMsgOpt"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.ConversationID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.setConversation requires conversationID")
		}
		if in.IsPinned == nil && in.RecvMsgOpt == nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.setConversation requires isPinned or recvMsgOpt")
		}
		if err := cli.IM().SetConversation(ctx, in.ConversationID, in.IsPinned, in.RecvMsgOpt); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "im.setConversationDraft":
		var in struct {
			ConversationID string `json:"conversationID"`
			DraftText      string `json:"draftText"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.ConversationID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.setConversationDraft requires conversationID")
		}
		if err := cli.IM().SetConversationDraft(ctx, in.ConversationID, in.DraftText); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "im.clearConversation":
		var in struct {
			ConversationID string `json:"conversationID"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.ConversationID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.clearConversation requires conversationID")
		}
		if err := cli.IM().ClearConversation(ctx, in.ConversationID); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "im.revokeMessage":
		var in struct {
			ConversationID string `json:"conversationID"`
			ClientMsgID    string `json:"clientMsgID"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.ConversationID == "" || in.ClientMsgID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.revokeMessage requires conversationID and clientMsgID")
		}
		if err := cli.IM().RevokeMessage(ctx, in.ConversationID, in.ClientMsgID); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "im.uploadFile":
		var in struct {
			Path        string `json:"path"`
			Name        string `json:"name"`
			ContentType string `json:"contentType"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.Path == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.uploadFile requires path")
		}
		return cli.IM().UploadFile(ctx, in.Path, in.Name, in.ContentType)

	case "im.addReaction":
		var in struct {
			ConversationID string `json:"conversationID"`
			MessageID      string `json:"messageID"`
			Emoji          string `json:"emoji"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.MessageID == "" || in.Emoji == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.addReaction requires messageID and emoji")
		}
		res, err := cli.IM().AddReaction(ctx, in.ConversationID, in.MessageID, in.Emoji)
		if err != nil {
			return "", err
		}
		return marshal(res)

	case "im.removeReaction":
		var in struct {
			ConversationID string `json:"conversationID"`
			MessageID      string `json:"messageID"`
			Emoji          string `json:"emoji"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.MessageID == "" || in.Emoji == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.removeReaction requires messageID and emoji")
		}
		res, err := cli.IM().RemoveReaction(ctx, in.ConversationID, in.MessageID, in.Emoji)
		if err != nil {
			return "", err
		}
		return marshal(res)

	case "im.reactionList":
		var in struct {
			ConversationID string   `json:"conversationID"`
			MessageIDs     []string `json:"messageIDs"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.reactionList args: "+err.Error())
		}
		res, err := cli.IM().ListReactions(ctx, in.ConversationID, in.MessageIDs)
		if err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"items": res})

	case "im.createFriendInvite":
		res, err := cli.IM().CreateFriendInvite(ctx)
		if err != nil {
			return "", err
		}
		return marshal(res)

	case "im.refreshFriendInvite":
		res, err := cli.IM().RefreshFriendInvite(ctx)
		if err != nil {
			return "", err
		}
		return marshal(res)

	case "im.createGroupInvite":
		var in struct {
			GroupID          string `json:"groupID"`
			ExpireAt         int64  `json:"expireAt"`
			ExpireSeconds    int64  `json:"expireSeconds"`
			UsageLimit       int32  `json:"usageLimit"`
			ApprovalRequired bool   `json:"approvalRequired"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.GroupID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.createGroupInvite requires groupID")
		}
		res, err := cli.IM().CreateGroupInvite(ctx, &qr.CreateGroupInviteRequest{
			GroupID:          in.GroupID,
			ExpireAt:         in.ExpireAt,
			ExpireSeconds:    in.ExpireSeconds,
			UsageLimit:       in.UsageLimit,
			ApprovalRequired: in.ApprovalRequired,
		})
		if err != nil {
			return "", err
		}
		return marshal(res)

	case "im.resolveInvite":
		var in struct {
			Token string `json:"token"`
			URI   string `json:"uri"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.resolveInvite args: "+err.Error())
		}
		raw := in.Token
		if raw == "" {
			raw = in.URI
		}
		if raw == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.resolveInvite requires token or uri")
		}
		res, err := cli.IM().ResolveInvite(ctx, raw)
		if err != nil {
			return "", err
		}
		return marshal(res)

	case "im.acceptFriendInvite":
		var in struct {
			Token  string `json:"token"`
			URI    string `json:"uri"`
			ReqMsg string `json:"reqMsg"`
			Ex     string `json:"ex"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.acceptFriendInvite args: "+err.Error())
		}
		raw := in.Token
		if raw == "" {
			raw = in.URI
		}
		if raw == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.acceptFriendInvite requires token or uri")
		}
		res, err := cli.IM().AcceptFriendInvite(ctx, raw, in.ReqMsg, in.Ex)
		if err != nil {
			return "", err
		}
		return marshal(res)

	case "im.acceptGroupInvite":
		var in struct {
			Token  string `json:"token"`
			URI    string `json:"uri"`
			ReqMsg string `json:"reqMsg"`
			Ex     string `json:"ex"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.acceptGroupInvite args: "+err.Error())
		}
		raw := in.Token
		if raw == "" {
			raw = in.URI
		}
		if raw == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.acceptGroupInvite requires token or uri")
		}
		res, err := cli.IM().AcceptGroupInvite(ctx, raw, in.ReqMsg, in.Ex)
		if err != nil {
			return "", err
		}
		return marshal(res)

	case "im.revokeInvite":
		var in struct {
			InviteID int64 `json:"inviteID"`
			ID       int64 `json:"id"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.revokeInvite args: "+err.Error())
		}
		inviteID := in.InviteID
		if inviteID == 0 {
			inviteID = in.ID
		}
		if inviteID <= 0 {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.revokeInvite requires inviteID")
		}
		res, err := cli.IM().RevokeInvite(ctx, inviteID)
		if err != nil {
			return "", err
		}
		return marshal(res)

	case "im.getInviteList":
		var in struct {
			Page       int   `json:"page"`
			PageSize   int   `json:"pageSize"`
			InviteType int32 `json:"inviteType"`
			Status     int32 `json:"status"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "im.getInviteList args: "+err.Error())
		}
		res, err := cli.IM().GetInviteList(ctx, &qr.GetInviteListRequest{
			Page:       in.Page,
			PageSize:   in.PageSize,
			InviteType: in.InviteType,
			Status:     in.Status,
		})
		if err != nil {
			return "", err
		}
		return marshal(res)

	case "rtc.startCall":
		var in struct {
			CalleeID string `json:"calleeID"`
			CallType int16  `json:"callType"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", "rtc.startCall args: "+err.Error())
		}
		ct := rtc.CallType(in.CallType)
		if ct != rtc.CallTypeAudio && ct != rtc.CallTypeVideo {
			return "", newError(CodeInvalidArgument, "invalid_argument", "callType must be 1(audio) or 2(video)")
		}
		snap, err := r.StartCall(ctx, in.CalleeID, ct)
		if err != nil {
			return "", err
		}
		return marshal(callDTO(snap))

	case "rtc.acceptCall":
		callID, err := argCallID(argsJSON)
		if err != nil {
			return "", err
		}
		snap, err := r.AcceptCall(ctx, callID)
		if err != nil {
			return "", err
		}
		return marshal(callDTO(snap))

	case "rtc.rejectCall":
		callID, err := argCallID(argsJSON)
		if err != nil {
			return "", err
		}
		snap, err := r.RejectCall(ctx, callID, argReason(argsJSON))
		if err != nil {
			return "", err
		}
		return marshal(callDTO(snap))

	case "rtc.cancelCall":
		callID, err := argCallID(argsJSON)
		if err != nil {
			return "", err
		}
		snap, err := r.CancelCall(ctx, callID)
		if err != nil {
			return "", err
		}
		return marshal(callDTO(snap))

	case "rtc.endCall":
		callID, err := argCallID(argsJSON)
		if err != nil {
			return "", err
		}
		snap, err := r.EndCall(ctx, callID, argReason(argsJSON))
		if err != nil {
			return "", err
		}
		return marshal(callDTO(snap))

	case "rtc.getState":
		callID, err := argCallID(argsJSON)
		if err != nil {
			return "", err
		}
		sc, err := r.GetCallState(ctx, callID)
		if err != nil {
			return "", err
		}
		return marshal(sc)

	case "rtc.activeCall":
		snap := r.ActiveCall()
		if snap == nil {
			return "{}", nil
		}
		return marshal(callDTO(snap))

	case "rtc.participants":
		return marshal(r.Participants())

	case "rtc.incomingCalls":
		list, err := r.IncomingCalls(ctx)
		if err != nil {
			return "", err
		}
		return marshal(list)

	case "rtc.media.microphone", "rtc.media.camera", "rtc.media.speaker":
		var in struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
			return "", newError(CodeInvalidArgument, "invalid_argument", method+" args: "+err.Error())
		}
		var err error
		switch method {
		case "rtc.media.microphone":
			err = r.SetMicrophoneEnabled(ctx, in.Enabled)
		case "rtc.media.camera":
			err = r.SetCameraEnabled(ctx, in.Enabled)
		default:
			err = r.SetSpeakerEnabled(ctx, in.Enabled)
		}
		if err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "rtc.media.switchCamera":
		if err := r.SwitchCamera(ctx); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "rtc.media.videoQuality":
		var in struct {
			Quality string `json:"quality"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.Quality == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "rtc.media.videoQuality requires quality")
		}
		if err := r.SetVideoQuality(ctx, rtc.VideoQuality(in.Quality)); err != nil {
			return "", err
		}
		return marshal(map[string]interface{}{"ok": true})

	case "rtc.media.devices":
		list, err := r.MediaDevices(ctx)
		if err != nil {
			return "", err
		}
		return marshal(list)

	case "rtc.media.state":
		return marshal(map[string]interface{}{"state": string(r.MediaState())})

	case "rtc.group.start":
		var in struct {
			GroupID       string   `json:"groupID"`
			InviteUserIDs []string `json:"inviteUserIDs"`
			CallType      int16    `json:"callType"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.GroupID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "rtc.group.start requires groupID")
		}
		var snap *rtc.GroupCallSnapshot
		var err error
		if rtc.CallType(in.CallType) == rtc.CallTypeVideo {
			snap, err = r.StartGroupVideoCall(ctx, in.GroupID, in.InviteUserIDs...)
		} else {
			snap, err = r.StartGroupAudioCall(ctx, in.GroupID, in.InviteUserIDs...)
		}
		if err != nil {
			return "", err
		}
		return marshal(groupDTO(snap))

	case "rtc.group.invite":
		var in struct {
			CallID string   `json:"callID"`
			Users  []string `json:"userIDs"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.CallID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "rtc.group.invite requires callID")
		}
		added, err := r.InviteGroupParticipants(ctx, in.CallID, in.Users...)
		if err != nil {
			return "", err
		}
		return marshal(added)

	case "rtc.group.accept", "rtc.group.join", "rtc.group.leave", "rtc.group.end", "rtc.group.state", "rtc.group.participants":
		callID, err := argCallID(argsJSON)
		if err != nil {
			return "", err
		}
		var snap *rtc.GroupCallSnapshot
		switch method {
		case "rtc.group.accept":
			var e error
			if snap, e = r.AcceptGroupCall(ctx, callID); e != nil {
				return "", e
			}
		case "rtc.group.join":
			var e error
			if snap, e = r.JoinGroupCall(ctx, callID); e != nil {
				return "", e
			}
		case "rtc.group.leave":
			var e error
			if snap, e = r.LeaveGroupCall(ctx, callID, argReason(argsJSON)); e != nil {
				return "", e
			}
		case "rtc.group.end":
			var e error
			if snap, e = r.EndGroupCall(ctx, callID, argReason(argsJSON)); e != nil {
				return "", e
			}
		case "rtc.group.state":
			var e error
			if snap, e = r.GetGroupCallState(ctx, callID); e != nil {
				return "", e
			}
		case "rtc.group.participants":
			list, e := r.GroupCallParticipants(ctx, callID)
			if e != nil {
				return "", e
			}
			return marshal(list)
		}
		return marshal(groupDTO(snap))

	case "rtc.group.reject":
		callID, err := argCallID(argsJSON)
		if err != nil {
			return "", err
		}
		snap, err := r.RejectGroupCall(ctx, callID, argReason(argsJSON))
		if err != nil {
			return "", err
		}
		return marshal(groupDTO(snap))

	case "rtc.group.remove":
		var in struct {
			CallID string `json:"callID"`
			UserID string `json:"userID"`
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.CallID == "" || in.UserID == "" {
			return "", newError(CodeInvalidArgument, "invalid_argument", "rtc.group.remove requires callID and userID")
		}
		snap, err := r.RemoveGroupCallMember(ctx, in.CallID, in.UserID, in.Reason)
		if err != nil {
			return "", err
		}
		return marshal(groupDTO(snap))

	case "rtc.group.active":
		snap := r.ActiveGroupCall()
		if snap == nil {
			return "{}", nil
		}
		return marshal(groupDTO(snap))

	case "rtc.group.incoming":
		list, err := r.IncomingGroupCalls(ctx)
		if err != nil {
			return "", err
		}
		return marshal(list)

	case "rtc.group.mediaState":
		return marshal(map[string]interface{}{"state": string(r.GroupMediaState())})

	default:
		return "", newError(CodeUnknownMethod, "unknown_method", "unknown method: "+method)
	}
}

func marshal(v interface{}) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", newError(CodeInternal, "internal", "marshal result: "+err.Error())
	}
	return string(b), nil
}

func argCallID(argsJSON string) (string, error) {
	var in struct {
		CallID string `json:"callID"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &in); err != nil || in.CallID == "" {
		return "", newError(CodeInvalidArgument, "invalid_argument", "callID is required")
	}
	return in.CallID, nil
}

func argReason(argsJSON string) string {
	var in struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal([]byte(argsJSON), &in)
	return in.Reason
}

// defaultSystemType 返回当前运行平台的标准名称，避免把占位值 “unknown” 写入设备信息。
func defaultSystemType() string {
	if runtime.GOOS == "js" {
		return "web"
	}
	return runtime.GOOS
}
