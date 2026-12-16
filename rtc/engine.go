package rtc

import (
	"context"
	"fmt"
)

// MediaConnectionState 是 LiveKit 房间连接状态，独立于业务通话状态。
type MediaConnectionState string

const (
	MediaDisconnected MediaConnectionState = "disconnected"
	MediaConnecting   MediaConnectionState = "connecting"
	MediaConnected    MediaConnectionState = "connected"
	MediaReconnecting MediaConnectionState = "reconnecting"
	MediaFailed       MediaConnectionState = "failed"
)

// VideoQuality 是请求的发送视频质量，具体档位由平台 SDK 映射。
type VideoQuality string

const (
	VideoQualityLow    VideoQuality = "low"
	VideoQualityMedium VideoQuality = "medium"
	VideoQualityHigh   VideoQuality = "high"
)

// MediaDeviceInfo 描述一个可用媒体设备。
type MediaDeviceInfo struct {
	DeviceID string
	Label    string
	Kind     string // audioinput / audiooutput / videoinput
}

// MediaEngine 是平台媒体 SDK 的抽象。Go Core 不实现 WebRTC，
// Web/iOS/Android/桌面各自实现该接口（Web 用 livekit-client，移动端用官方 SDK）。
type MediaEngine interface {
	// Connect 用服务端签发的 token 加入 room。identity 由 token 决定，实现方不得改写。
	Connect(ctx context.Context, join *JoinToken) error
	Disconnect(ctx context.Context) error
	ConnectionState() MediaConnectionState

	PublishAudio(ctx context.Context, enabled bool) error
	PublishVideo(ctx context.Context, enabled bool) error
	SubscribeTrack(ctx context.Context, participantIdentity, trackSID string) error
	UnsubscribeTrack(ctx context.Context, participantIdentity, trackSID string) error

	SetMicrophoneEnabled(ctx context.Context, enabled bool) error
	SetCameraEnabled(ctx context.Context, enabled bool) error
	SetSpeakerEnabled(ctx context.Context, enabled bool) error
	SwitchCamera(ctx context.Context) error
	SetAudioOutputDevice(ctx context.Context, deviceID string) error
	SetVideoQuality(ctx context.Context, quality VideoQuality) error

	Devices(ctx context.Context) ([]MediaDeviceInfo, error)
	SetEventHandler(h func(EngineEvent))
}

// EngineEvent 是平台实现回灌给 Core 的媒体事件。
type EngineEvent struct {
	Kind        string // connected / disconnected / reconnecting / reconnected / failed / participant_joined / participant_left / track_subscribed
	Participant *Participant
	TrackSID    string
	Reason      string
}

// ChainEngineEventHandlers 让同一个 MediaEngine 的媒体事件同时分发给多个处理器
// （例如单人通话 Manager 与群通话 GroupManager 共用同一个平台媒体引擎）。
// MediaEngine 只有一个事件回调槽位，后注册会覆盖先注册，所以由 SDK 统一串联。
func ChainEngineEventHandlers(engine MediaEngine, handlers ...func(EngineEvent)) {
	if engine == nil {
		return
	}
	engine.SetEventHandler(func(e EngineEvent) {
		for _, h := range handlers {
			if h != nil {
				h(e)
			}
		}
	})
}

// ValidateEngine 用于在关键操作前确认平台实现可用。
func ValidateEngine(e MediaEngine) error {
	if e == nil {
		return fmt.Errorf("%w: nil engine", ErrEngineNotReady)
	}
	return nil
}
