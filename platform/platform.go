// Package platform 定义 Go Core 与各平台媒体 SDK 之间的适配契约。
//
// 关键事实：Go 不能直接调用浏览器的 livekit-client、iOS 的 LiveKit Swift SDK
// 或 Android 的 LiveKit SDK。因此平台媒体能力只有两条落地路径：
//
//  1. 平台侧实现 rtc.MediaEngine，再把该实现注册进来（同进程、可直接传参的场景，
//     例如 wasm 里 Go 与 JS 同进程，JS 通过回调把 engine 的 Go 实现绑定给 core）。
//  2. 平台侧只提供一条「命令 + 事件」通道（Transport），由 RemoteEngine 把
//     MediaEngine 的调用翻译成 JSON 命令下发给平台 SDK，并把平台上报的媒体事件
//     回灌给 rtc.Manager。
//
// 两条路径都在这里，Core 不假设自己能直接跨语言调用。
package platform

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"aim/aim-sdk-core/rtc"
)

// Kind 是平台标识。
type Kind string

const (
	Web         Kind = "web"
	IOS         Kind = "ios"
	Android     Kind = "android"
	Windows     Kind = "windows"
	MacOS       Kind = "macos"
	Flutter     Kind = "flutter"
	ReactNative Kind = "reactnative"
)

var (
	ErrNoFactory     = errors.New("platform: no engine factory registered")
	ErrDuplicateKind = errors.New("platform: engine factory already registered")
	ErrNilTransport  = errors.New("platform: transport is nil")
)

// Config 是创建媒体引擎时的平台上下文。
type Config struct {
	Kind     Kind
	DeviceID string
	// Options 由平台侧自行解释，Core 不读取具体键值。
	Options map[string]string
}

// Factory 由平台侧注册，返回一个可用的 MediaEngine。
type Factory func(cfg Config) (rtc.MediaEngine, error)

type registry struct {
	mu        sync.RWMutex
	factories map[Kind]Factory
}

var global = &registry{factories: map[Kind]Factory{}}

// Register 注册某个平台的媒体引擎工厂。重复注册同一平台返回错误，
// 避免两个实现同时生效导致事件串台。
func Register(kind Kind, f Factory) error {
	if kind == "" || f == nil {
		return ErrNoFactory
	}
	global.mu.Lock()
	defer global.mu.Unlock()
	if _, ok := global.factories[kind]; ok {
		return fmt.Errorf("%w: %s", ErrDuplicateKind, kind)
	}
	global.factories[kind] = f
	return nil
}

// Unregister 注销平台工厂，主要给测试与热重载使用。
func Unregister(kind Kind) {
	global.mu.Lock()
	delete(global.factories, kind)
	global.mu.Unlock()
}

// NewEngine 按平台创建媒体引擎。
func NewEngine(kind Kind, cfg Config) (rtc.MediaEngine, error) {
	global.mu.RLock()
	f, ok := global.factories[kind]
	global.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNoFactory, kind)
	}
	cfg.Kind = kind
	return f(cfg)
}

// Available 返回已注册的平台列表，便于客户端自检与文档化。
func Available() []Kind {
	global.mu.RLock()
	defer global.mu.RUnlock()
	out := make([]Kind, 0, len(global.factories))
	for k := range global.factories {
		out = append(out, k)
	}
	return out
}

// Transport 是「命令 + 事件」通道，由平台侧实现。
//
// Web（wasm）：JS 实现 Send 指向 livekit-client 的封装函数；
// iOS/Android：gomobile 或 C 回调里把命令转给 LiveKit Swift/Kotlin SDK；
// Flutter/RN：由插件层实现同名方法。
type Transport interface {
	// Send 执行一条命令并等平台返回。params/返回值都是可 JSON 序列化的结构。
	Send(ctx context.Context, method string, params map[string]interface{}) (map[string]interface{}, error)
}

// EventSink 是平台上报媒体事件的入口，由 Core 在启动时交给平台侧。
type EventSink interface {
	// HandleMediaEvent 接收平台上报的事件，转成 rtc.EngineEvent。
	HandleMediaEvent(evt rtc.EngineEvent)
}

type remoteEngine struct {
	tr      Transport
	handler func(rtc.EngineEvent)
	mu      sync.RWMutex
	state   rtc.MediaConnectionState
}

// NewRemoteEngine 用平台 Transport 构造一个 MediaEngine。
// 平台侧需要把媒体事件通过 RemoteEngine.HandleEvent 回灌。
func NewRemoteEngine(tr Transport) rtc.MediaEngine {
	return &remoteEngine{tr: tr, state: rtc.MediaDisconnected}
}

func (e *remoteEngine) call(ctx context.Context, method string, params map[string]interface{}) error {
	_, err := e.tr.Send(ctx, method, params)
	return err
}

func (e *remoteEngine) Connect(ctx context.Context, join *rtc.JoinToken) error {
	if e.tr == nil {
		return ErrNilTransport
	}
	if join == nil {
		return errors.New("platform: join token is nil")
	}
	// 只下发服务端签发的信息，平台侧不得自行拼 URL 或 token。
	err := e.call(ctx, "connect", map[string]interface{}{
		"url":       join.URL,
		"roomName":  join.RoomName,
		"identity":  join.Identity,
		"token":     join.Token,
		"expiresAt": join.ExpiresAt,
	})
	if err != nil {
		return err
	}
	e.setConnectionState(rtc.MediaConnecting)
	return nil
}

func (e *remoteEngine) Disconnect(ctx context.Context) error {
	if e.tr == nil {
		return ErrNilTransport
	}
	if err := e.call(ctx, "disconnect", nil); err != nil {
		return err
	}
	e.setConnectionState(rtc.MediaDisconnected)
	return nil
}

func (e *remoteEngine) ConnectionState() rtc.MediaConnectionState {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.state
}

func (e *remoteEngine) PublishAudio(ctx context.Context, enabled bool) error {
	return e.call(ctx, "publishAudio", map[string]interface{}{"enabled": enabled})
}

func (e *remoteEngine) PublishVideo(ctx context.Context, enabled bool) error {
	return e.call(ctx, "publishVideo", map[string]interface{}{"enabled": enabled})
}

func (e *remoteEngine) SubscribeTrack(ctx context.Context, participantIdentity, trackSID string) error {
	return e.call(ctx, "subscribeTrack", map[string]interface{}{"participantIdentity": participantIdentity, "trackSID": trackSID})
}

func (e *remoteEngine) UnsubscribeTrack(ctx context.Context, participantIdentity, trackSID string) error {
	return e.call(ctx, "unsubscribeTrack", map[string]interface{}{"participantIdentity": participantIdentity, "trackSID": trackSID})
}

func (e *remoteEngine) SetMicrophoneEnabled(ctx context.Context, enabled bool) error {
	return e.call(ctx, "setMicrophoneEnabled", map[string]interface{}{"enabled": enabled})
}

func (e *remoteEngine) SetCameraEnabled(ctx context.Context, enabled bool) error {
	return e.call(ctx, "setCameraEnabled", map[string]interface{}{"enabled": enabled})
}

func (e *remoteEngine) SetSpeakerEnabled(ctx context.Context, enabled bool) error {
	return e.call(ctx, "setSpeakerEnabled", map[string]interface{}{"enabled": enabled})
}

func (e *remoteEngine) SwitchCamera(ctx context.Context) error {
	return e.call(ctx, "switchCamera", nil)
}

func (e *remoteEngine) SetAudioOutputDevice(ctx context.Context, deviceID string) error {
	return e.call(ctx, "setAudioOutputDevice", map[string]interface{}{"deviceID": deviceID})
}

func (e *remoteEngine) SetVideoQuality(ctx context.Context, quality rtc.VideoQuality) error {
	return e.call(ctx, "setVideoQuality", map[string]interface{}{"quality": string(quality)})
}

func (e *remoteEngine) Devices(ctx context.Context) ([]rtc.MediaDeviceInfo, error) {
	res, err := e.tr.Send(ctx, "devices", nil)
	if err != nil {
		return nil, err
	}
	list, _ := res["devices"].([]interface{})
	out := make([]rtc.MediaDeviceInfo, 0, len(list))
	for _, item := range list {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		out = append(out, rtc.MediaDeviceInfo{
			DeviceID: fmt.Sprint(m["deviceID"]),
			Label:    fmt.Sprint(m["label"]),
			Kind:     fmt.Sprint(m["kind"]),
		})
	}
	return out, nil
}

func (e *remoteEngine) SetEventHandler(h func(rtc.EngineEvent)) {
	e.mu.Lock()
	e.handler = h
	e.mu.Unlock()
}

// HandleEvent 是平台上报媒体事件的入口：更新本地媒体状态并转给 rtc.Manager。
func (e *remoteEngine) HandleEvent(evt rtc.EngineEvent) {
	switch evt.Kind {
	case "connected":
		e.setConnectionState(rtc.MediaConnected)
	case "connecting":
		e.setConnectionState(rtc.MediaConnecting)
	case "reconnecting":
		e.setConnectionState(rtc.MediaReconnecting)
	case "disconnected":
		e.setConnectionState(rtc.MediaDisconnected)
	case "failed":
		e.setConnectionState(rtc.MediaFailed)
	}
	e.mu.RLock()
	h := e.handler
	e.mu.RUnlock()
	if h != nil {
		h(evt)
	}
}

func (e *remoteEngine) setConnectionState(s rtc.MediaConnectionState) {
	e.mu.Lock()
	e.state = s
	e.mu.Unlock()
}

// 编译期确保 remoteEngine 满足 MediaEngine 契约。
var _ rtc.MediaEngine = (*remoteEngine)(nil)
