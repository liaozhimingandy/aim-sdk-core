// Package client 是 AIM SDK 的统一对外入口。
//
// 一个 Client = 一套初始化、登录、身份、事件、生命周期；IM 与 RTC 是这个 Client
// 的两个模块，共用同一个登录用户、同一份 TokenProvider 和同一个设备标识。
// 多个 Client 可独立创建、登录和并发运行；默认 IM runtime 使用独立的
// aim_sdk.LoginMgr，不读取旧的 aim_sdk.UserForSDK 全局单例。
package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"

	"aim/aim-sdk-core/aim_sdk_callback"
	"aim/aim-sdk-core/core"
	"aim/aim-sdk-core/event"
	"aim/aim-sdk-core/pkg/constant"
	"aim/aim-sdk-core/rtc"
	"aim/aim-sdk-core/storage"
	"aim/aim-sdk-core/transport"
)

// Config 是统一初始化配置。IM 与 RTC 共用 API 地址；RTC 不单独配置 LiveKit 地址，
// LiveKit 连接信息一律由 AIM Server 在通话时下发。
type Config struct {
	SystemType          string
	PlatformID          int32
	APIURL              string
	WSURL               string
	// TLSCAPem is an optional PEM root CA bundle appended to the system pool.
	TLSCAPem            string
	DataDir             string
	LogLevel            uint32
	IsLogStandardOutput bool
	LogFilePath         string

	// OperationID 只用于日志链路标识，留空时使用 "aim-sdk"。
	OperationID string
	// DeviceID 是设备身份。留空时从 DeviceStore/DataDir 持久化加载或生成随机 UUID；
	// 同一安装实例重启后保持一致，不同安装实例不同。
	DeviceID string

	// 可选依赖注入；留空时使用每 Client 独立默认实现。
	Logger        core.Logger
	HTTPClient    *http.Client
	Transport     transport.HTTP
	DeviceStore   core.DeviceStore
	TokenProvider *core.TokenManager
	Storage       storage.Storage
	IMRuntime     IMRuntime
	// InvokeRunner 是可选实例级 Invoke 调度器；留空时 IM.InvokeWith 走旧注册表。
	InvokeRunner InvokeRunner

	// RTC 是可选覆盖项：正常运行时留空即可，SDK 使用 AIM Server 的 HTTP
	// signaling 与 3s 来电轮询；只有测试或平台注入才需要设置。
	RTC RTCSettings
}

// RTC 可选覆盖项，仅用于测试或平台注入；正常运行不需要填。
type RTCSettings struct {
	// Engine 由平台适配层提供；Dart/JS/Kotlin 侧不能直接在 Go 里构造，通常用 platform 注册。
	Engine rtc.MediaEngine
	// Signaling 默认用 AIM Server 的 HTTP 接口；测试可注入假实现。
	Signaling rtc.Signaling
	// IncomingInterval 来电轮询间隔，默认 3s。服务端未提供来电推送时的兜底机制。
	IncomingInterval int
	// Disabled 为 true 时不启动 RTC 运行时（仅客户端/测试场景）。
	Disabled bool
}

var (
	ErrNotInitialized     = errors.New("aim client not initialized")
	ErrAlreadyInitialized = errors.New("aim client already initialized")
	ErrNotLoggedIn        = errors.New("aim client not logged in")
)

// Client 是 AIM SDK 的统一客户端。
type Client struct {
	cfg       Config
	opID      string
	device    *core.Device
	lifecycle *core.Lifecycle
	auth      *core.TokenManager
	logger    core.Logger
	events    *event.Bus
	transport transport.HTTP
	storage   storage.Storage
	imRuntime IMRuntime
	rtcCfg    RTCSettings
	im        *IM
	r         *RTC
	conn      *connListener
	logWriter core.Logger

	invokeRunner InvokeRunner

	mu          sync.RWMutex
	userID      string
	rtc         *rtcState
	runtimeCtx  context.Context
	runtimeStop context.CancelFunc

	// 用户注册的监听器（门面持有，内部再包一层用于派发统一事件）
	listenerMu   sync.RWMutex
	msgListener  listenerHolder
	convListener listenerHolder

	business *groupBusinessBridge
}

// NewClient 构造客户端。此时尚未触碰全局 SDK 状态，Start/Initialize 才真正生效。
func NewClient(cfg Config) (*Client, error) {
	cc := core.Config{
		SystemType:          cfg.SystemType,
		PlatformID:          cfg.PlatformID,
		APIURL:              cfg.APIURL,
		WSURL:               cfg.WSURL,
		TLSCAPem:            cfg.TLSCAPem,
		DataDir:             cfg.DataDir,
		LogLevel:            cfg.LogLevel,
		IsLogStandardOutput: cfg.IsLogStandardOutput,
		LogFilePath:         cfg.LogFilePath,
		OperationID:         cfg.OperationID,
		DeviceID:            cfg.DeviceID,
	}
	if err := cc.Validate(); err != nil {
		return nil, err
	}
	cfg.APIURL = cc.APIURL
	cfg.WSURL = cc.WSURL
	cfg.TLSCAPem = cc.TLSCAPem
	cfg.OperationID = cc.OperationID
	cfg.DeviceID = cc.DeviceID
	opID := cc.DefaultOperationID()

	device, err := core.NewDevice(context.Background(), core.DeviceConfig{
		ExplicitID: cfg.DeviceID,
		Store:      cfg.DeviceStore,
		DataDir:    cfg.DataDir,
		PlatformID: cfg.PlatformID,
		SystemType: cfg.SystemType,
	})
	if err != nil {
		return nil, err
	}

	logger := core.NewSanitizingLogger(cfg.Logger)
	auth := cfg.TokenProvider
	if auth == nil {
		auth = core.NewTokenProvider()
	}
	bus := event.New()
	rtCfg := cfg.RTC
	if rtCfg.IncomingInterval <= 0 {
		rtCfg.IncomingInterval = 3
	}

	c := &Client{
		cfg:       cfg,
		opID:      opID,
		device:    device,
		lifecycle: core.NewLifecycle(),
		auth:      auth,
		logger:    logger,
		logWriter: logger,
		events:    bus,
		rtcCfg:    rtCfg,
		storage:   cfg.Storage,
	}
	if c.storage == nil {
		c.storage = storage.NewMemory()
	}
	if cfg.Transport != nil {
		c.transport = cfg.Transport
	} else {
		c.transport = transport.New(transport.Config{
			BaseURL:     cfg.APIURL,
			Timeout:     10 * time.Second,
			HTTPClient:  cfg.HTTPClient,
			TLSCAPem:    cfg.TLSCAPem,
			TokenSource: auth,
			Logger:      logger,
			UserAgent:   "aim-core-sdk",
		})
	}
	if cfg.IMRuntime != nil {
		c.imRuntime = cfg.IMRuntime
	} else {
		rt := newLegacyIMRuntime(logger)
		// 入站消息桥：旧 SDK 只回调、不抛事件，这里补一条总线通路。
		rt.SetMessageSink(func(kind, payload string) {
			c.events.Emit(event.Event{Category: event.CategoryIM, Type: kind, Payload: json.RawMessage(payload), At: time.Now()})
		})
		rt.SetProgressSink(func(kind, payload string) {
			c.events.Emit(event.Event{Category: event.CategoryIM, Type: kind, Payload: json.RawMessage(payload), At: time.Now()})
		})
		c.imRuntime = rt
	}
	c.im = &IM{c: c}
	c.r = &RTC{c: c}
	bus.SetAccountProvider(func() string { return c.UserID() })
	c.invokeRunner = cfg.InvokeRunner
	return c, nil
}

func (c *Client) Config() Config            { return c.cfg }
func (c *Client) DeviceID() string          { return c.device.ID() }
func (c *Client) DeviceInfo() *core.Device  { return c.device }
func (c *Client) Events() *event.Bus        { return c.events }
func (c *Client) IM() *IM                   { return c.im }
func (c *Client) RTC() *RTC                 { return c.r }
func (c *Client) OperationID() string       { return c.opID }
func (c *Client) State() core.State         { return c.lifecycle.State() }
func (c *Client) Logger() core.Logger       { return c.logger }
func (c *Client) Storage() storage.Storage  { return c.storage }
func (c *Client) Transport() transport.HTTP { return c.transport }
func (c *Client) Auth() *core.TokenManager  { return c.auth }

// Start 初始化该 Client 独立的日志/存储/IM runtime 与事件适配器。
// 重复 Start 为幂等操作；Context 取消时不改变状态。
func (c *Client) Start(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	err := c.lifecycle.Start(ctx, func(ctx context.Context) error {
		if dir := c.cfg.DataDir; dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return fmt.Errorf("create data dir %s: %w", dir, err)
			}
		}
		if err := c.storage.Open(ctx, storage.Options{
			DataDir:  c.cfg.DataDir,
			ClientID: c.opID,
		}); err != nil {
			return core.WrapError(err, core.KindStorage, c.opID, "open storage failed")
		}
		conn := newConnListener(c.events, c.logger)
		if err := c.imRuntime.Initialize(ctx, c.cfg, c.opID, conn); err != nil {
			// Keep storage open for retry/Close; lifecycle rolls state back to Created.
			return err
		}
		// 默认桥接：即使宿主还没有注册业务监听器，统一事件总线也能收到
		// 消息/会话/好友/群组/用户事件。必须在登录前安装，避免错过登录后
		// 立即到达的同步事件。宿主随后注册的监听器会在桥接层内转发给宿主。
		c.installDefaultBridges()
		c.installBusinessBridge()
		rctx, cancel := context.WithCancel(context.Background())
		c.mu.Lock()
		c.conn = conn
		c.runtimeCtx = rctx
		c.runtimeStop = cancel
		c.mu.Unlock()
		c.events.Emit(event.Event{Category: event.CategorySDK, Type: "sdk.initialized", Payload: map[string]interface{}{"platformID": c.cfg.PlatformID}})
		c.logger.Info(ctx, "client started", core.Field{Key: "platformID", Value: c.cfg.PlatformID})
		return nil
	})
	if errors.Is(err, core.ErrNotStarted) {
		return nil
	}
	if err != nil {
		c.events.Emit(event.Event{
			Category: event.CategorySDK,
			Type:     "sdk.init_failed",
			Payload:  map[string]interface{}{"errMsg": err.Error()},
			Error:    &event.ErrorInfo{Code: -1, Message: err.Error(), Source: "init"},
		})
	}
	return err
}

// Initialize 是 Start 的无 Context 兼容入口；重复调用幂等返回 nil。
func (c *Client) Initialize() error { return c.Start(context.Background()) }

// installDefaultBridges 在登录前把各业务监听器桥接到统一事件总线。
// 只依赖可选 setter，兼容测试或第三方注入的最小 IMRuntime。
func (c *Client) installDefaultBridges() {
	if rt, ok := c.imRuntime.(interface {
		SetConversationListener(aim_sdk_callback.OnConversationListener)
	}); ok {
		rt.SetConversationListener(newConversationBridge(c.events, nil))
	}
	if rt, ok := c.imRuntime.(interface {
		SetMessageListener(aim_sdk_callback.OnAdvancedMsgListener)
	}); ok {
		rt.SetMessageListener(newMessageBridge(c.events, nil))
	}
	if rt, ok := c.imRuntime.(interface {
		SetFriendshipListener(aim_sdk_callback.OnFriendshipListener)
	}); ok {
		rt.SetFriendshipListener(newFriendshipBridge(c.events, nil))
	}
	if rt, ok := c.imRuntime.(interface {
		SetGroupListener(aim_sdk_callback.OnGroupListener)
	}); ok {
		rt.SetGroupListener(newGroupBridge(c.events, nil))
	}
	if rt, ok := c.imRuntime.(interface {
		SetUserListener(aim_sdk_callback.OnUserListener)
	}); ok {
		rt.SetUserListener(newUserBridge(c.events, nil))
	}
}

// installBusinessBridge 在登录前安装自定义业务通知桥：
// 既把群通话业务信令路由给 RTC，也把原始业务通知发到统一事件总线，
// 宿主可通过 IM.SetBusinessListener 额外订阅。它不再被登录时的 RTC 初始化覆盖。
func (c *Client) installBusinessBridge() {
	setter, ok := c.imRuntime.(interface {
		SetBusinessListener(aim_sdk_callback.OnCustomBusinessListener)
	})
	if !ok {
		return
	}
	c.mu.Lock()
	if c.business == nil {
		c.business = &groupBusinessBridge{bus: c.events}
	}
	b := c.business
	c.mu.Unlock()
	setter.SetBusinessListener(b)
}

// SetConnListener 注册业务方自己的连接监听器。统一事件总线始终可用，
// 这里注册的监听器只是额外回调，不替代总线。
func (c *Client) SetConnListener(l aim_sdk_callback.OnConnListener) {
	c.mu.RLock()
	conn := c.conn
	c.mu.RUnlock()
	if conn == nil {
		return
	}
	conn.setUser(l)
}

// Login 登录并初始化该用户的 RTC 上下文。RTC 的 token 与 IM 共用同一个 TokenProvider。
func (c *Client) Login(ctx context.Context, userID, token string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	st := c.lifecycle.State()
	if st == core.StateCreated || st == core.StateStarting {
		return ErrNotInitialized
	}
	if st == core.StateClosed || st == core.StateClosing {
		return core.ErrClosed
	}
	if userID == "" || token == "" {
		err := core.NewError(core.KindInvalidArgument, 0, c.opID, "userID and token are required", nil)
		c.emitLoginFailed(userID, err)
		return err
	}
	err := c.lifecycle.Login(ctx, func(ctx context.Context) error {
		c.auth.SetUserID(userID)
		c.auth.SetToken(token, time.Time{})
		if err := c.imRuntime.Login(ctx, userID, token); err != nil {
			c.auth.Clear()
			return mapRuntimeError(err)
		}
		c.mu.Lock()
		c.userID = userID
		rctx := c.runtimeCtx
		rtcDisabled := c.rtcCfg.Disabled
		c.mu.Unlock()
		if rctx == nil {
			rctx = context.Background()
		}
		if !rtcDisabled {
			c.startRTC(rctx, userID)
		}
		c.events.Emit(event.Event{Category: event.CategorySDK, Type: "sdk.login", Key: userID})
		c.logger.Info(ctx, "client login", core.Field{Key: "userID", Value: userID})
		return nil
	})
	if errors.Is(err, core.ErrNotStarted) {
		return ErrNotInitialized
	}
	if errors.Is(err, core.ErrAlreadyLoggedIn) {
		err = core.NewError(core.KindAlreadyLoggedIn, 0, c.opID, "already logged in", err)
		c.emitLoginFailed(userID, err)
		return err
	}
	if err != nil {
		c.emitLoginFailed(userID, err)
	}
	return err
}

// emitLoginFailed 发布登录失败异步事件；请求调用方仍通过 Login 返回值拿到同一错误。
func (c *Client) emitLoginFailed(userID string, err error) {
	if err == nil {
		return
	}
	code := int32(-1)
	if ce, ok := core.AsError(err); ok {
		code = ce.Code
	}
	c.events.Emit(event.Event{
		Category:  event.CategorySDK,
		Type:      "sdk.login_failed",
		Key:       userID,
		AccountID: userID,
		Payload: map[string]interface{}{
			"userID": userID,
			"errMsg": err.Error(),
		},
		Error: &event.ErrorInfo{Code: code, Message: err.Error(), Source: "auth"},
	})
}

// Logout 停止 RTC 来电轮询、清空通话，再退出 IM 登录。
func (c *Client) Logout(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	st := c.lifecycle.State()
	if st == core.StateCreated || st == core.StateStarting {
		return ErrNotInitialized
	}
	if st == core.StateClosed || st == core.StateClosing {
		return core.ErrClosed
	}
	if st == core.StateReady {
		return nil
	}
	err := c.lifecycle.Logout(ctx, func(ctx context.Context) error {
		if err := c.logoutInternal(ctx); err != nil {
			return err
		}
		return nil
	})
	if errors.Is(err, core.ErrNotStarted) {
		return ErrNotInitialized
	}
	return err
}

func (c *Client) logoutInternal(ctx context.Context) error {
	c.stopRTC()
	if err := c.imRuntime.Logout(ctx); err != nil {
		return mapRuntimeError(err)
	}
	c.auth.Clear()
	c.mu.Lock()
	accountID := c.userID
	c.userID = ""
	c.mu.Unlock()
	c.events.Emit(event.Event{Category: event.CategorySDK, Type: "sdk.logout", AccountID: accountID})
	return nil
}

// Close 退出登录、释放本 Client 独立 runtime/storage/事件总线。调用后 Client 不可复用。
// 重复 Close 幂等；一个 Client 的 Close 不会影响其它 Client 或全局 aim_sdk 实例。
func (c *Client) Close(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	return c.lifecycle.Close(ctx, func(prev core.State, ctx context.Context) error {
		var firstErr error
		if prev == core.StateLoggedIn {
			if err := c.logoutInternal(ctx); err != nil {
				firstErr = err
			}
		}
		c.stopRTC()
		c.auth.Clear()
		c.mu.Lock()
		c.userID = ""
		rstop := c.runtimeStop
		c.runtimeStop = nil
		c.runtimeCtx = nil
		c.conn = nil
		c.mu.Unlock()
		if rstop != nil {
			rstop()
		}
		if err := c.imRuntime.Close(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
		if err := c.storage.Close(ctx); err != nil && firstErr == nil {
			firstErr = wrapIfNotCore(err, core.KindStorage)
		}
		c.events.Emit(event.Event{Category: event.CategorySDK, Type: "sdk.closed"})
		if err := c.events.CloseContext(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
		return firstErr
	})
}

func wrapIfNotCore(err error, kind core.ErrorKind) error {
	if err == nil {
		return nil
	}
	if _, ok := core.AsError(err); ok {
		return err
	}
	return core.WrapError(err, kind, "", err.Error())
}

func mapRuntimeError(err error) error {
	if err == nil {
		return nil
	}
	var sdkErr *sdkError
	if errors.As(err, &sdkErr) {
		return sdkErr
	}
	return err
}

func (c *Client) isInitialized() bool {
	switch c.lifecycle.State() {
	case core.StateReady, core.StateLoggingIn, core.StateLoggedIn, core.StateLoggingOut:
		return true
	default:
		return false
	}
}

func (c *Client) ensureInitialized() error {
	st := c.lifecycle.State()
	if st == core.StateCreated || st == core.StateStarting {
		return ErrNotInitialized
	}
	if st == core.StateClosed || st == core.StateClosing {
		return core.ErrClosed
	}
	return nil
}

// LoginStatus 直接复用 IM 的登录状态枚举（未初始化 / 登录中 / 已登录 / 登出中）。
func (c *Client) LoginStatus() int {
	st := c.lifecycle.State()
	if st == core.StateCreated || st == core.StateStarting || st == core.StateClosed || st == core.StateClosing {
		return constant.Uninitialized
	}
	if c.imRuntime != nil {
		return c.imRuntime.LoginStatus(context.Background())
	}
	return 0
}

func (c *Client) UserID() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.userID
}

func (c *Client) Token() string { return c.auth.Peek() }

// SetToken 更新本 Client 的统一 TokenProvider；可配合外部刷新逻辑使用。
func (c *Client) SetToken(ctx context.Context, token string, expiresAt time.Time) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return core.IsContextError(ctx, err)
	}
	if err := c.ensureInitialized(); err != nil {
		return err
	}
	if token == "" {
		return core.NewError(core.KindInvalidArgument, 0, c.opID, "token is required", nil)
	}
	c.auth.SetToken(token, expiresAt)
	return nil
}

// RefreshToken 使用统一 TokenProvider 刷新当前 token（并发请求合并为一次）。
func (c *Client) RefreshToken(ctx context.Context) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	current := c.auth.Peek()
	return c.auth.Refresh(ctx, current)
}
