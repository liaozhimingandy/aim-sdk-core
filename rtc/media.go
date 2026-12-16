package rtc

import (
	"context"
	"fmt"
)

// 本文件承载媒体控制：只做参数校验与转发，具体能力由平台 MediaEngine 实现。

func (m *Manager) mediaEngine() (MediaEngine, error) {
	if err := ValidateEngine(m.engine); err != nil {
		return nil, err
	}
	return m.engine, nil
}

// SetMicrophoneEnabled 开关本地麦克风。
func (m *Manager) SetMicrophoneEnabled(ctx context.Context, enabled bool) error {
	e, err := m.mediaEngine()
	if err != nil {
		return err
	}
	return e.SetMicrophoneEnabled(ctx, enabled)
}

// SetCameraEnabled 开关本地摄像头。
func (m *Manager) SetCameraEnabled(ctx context.Context, enabled bool) error {
	e, err := m.mediaEngine()
	if err != nil {
		return err
	}
	return e.SetCameraEnabled(ctx, enabled)
}

// SetSpeakerEnabled 开关扬声器（平台不支持时返回明确错误）。
func (m *Manager) SetSpeakerEnabled(ctx context.Context, enabled bool) error {
	e, err := m.mediaEngine()
	if err != nil {
		return err
	}
	return e.SetSpeakerEnabled(ctx, enabled)
}

// SwitchCamera 切换前后摄像头。
func (m *Manager) SwitchCamera(ctx context.Context) error {
	e, err := m.mediaEngine()
	if err != nil {
		return err
	}
	return e.SwitchCamera(ctx)
}

// SetAudioOutputDevice 选择音频输出设备。
func (m *Manager) SetAudioOutputDevice(ctx context.Context, deviceID string) error {
	e, err := m.mediaEngine()
	if err != nil {
		return err
	}
	return e.SetAudioOutputDevice(ctx, deviceID)
}

// SetVideoQuality 调整发送视频质量。
func (m *Manager) SetVideoQuality(ctx context.Context, quality VideoQuality) error {
	switch quality {
	case VideoQualityLow, VideoQualityMedium, VideoQualityHigh:
	default:
		return fmt.Errorf("%w: unknown video quality %q", ErrIllegalTransition, quality)
	}
	e, err := m.mediaEngine()
	if err != nil {
		return err
	}
	return e.SetVideoQuality(ctx, quality)
}

// GetMediaDevices 列出可用媒体设备。
func (m *Manager) GetMediaDevices(ctx context.Context) ([]MediaDeviceInfo, error) {
	e, err := m.mediaEngine()
	if err != nil {
		return nil, err
	}
	return e.Devices(ctx)
}

// GetMediaConnectionState 返回 LiveKit 媒体连接状态，与业务通话状态分开。
func (m *Manager) GetMediaConnectionState() MediaConnectionState {
	if m.engine == nil {
		return MediaDisconnected
	}
	return m.engine.ConnectionState()
}
