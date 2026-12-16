// probeEngine 是 E2E 探针使用的「平台媒体适配」替身。
//
// 它只实现 rtc.MediaEngine 契约（连接/发布/订阅/设备开关），不做任何真实音视频：
// 真实音视频由 test/cmd/rtcprobe 与 test/cmd/groupcallprobe（pion + LiveKit）验证。
// 放在这里是为了让统一 Client 的 RTC 流程（StartCall/AcceptCall/EndCall）在没有
// 音视频硬件的 CI 环境里也能走完，而不是把媒体失败当作业务成功。
package main

import (
	"context"
	"sync"

	"aim/aim-sdk-core/rtc"
)

type probeEngine struct {
	mu       sync.Mutex
	state    rtc.MediaConnectionState
	handler  func(rtc.EngineEvent)
	connects int
}

func newProbeEngine() *probeEngine {
	return &probeEngine{state: rtc.MediaDisconnected}
}

func (e *probeEngine) Connect(_ context.Context, join *rtc.JoinToken) error {
	e.mu.Lock()
	e.connects++
	e.state = rtc.MediaConnected
	h := e.handler
	e.mu.Unlock()
	if h != nil {
		go h(rtc.EngineEvent{Kind: "connected"})
	}
	return nil
}

func (e *probeEngine) Disconnect(context.Context) error {
	e.mu.Lock()
	e.state = rtc.MediaDisconnected
	e.mu.Unlock()
	return nil
}

func (e *probeEngine) ConnectionState() rtc.MediaConnectionState {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.state
}

func (e *probeEngine) PublishAudio(context.Context, bool) error { return nil }
func (e *probeEngine) PublishVideo(context.Context, bool) error { return nil }
func (e *probeEngine) SubscribeTrack(context.Context, string, string) error {
	return nil
}
func (e *probeEngine) UnsubscribeTrack(context.Context, string, string) error { return nil }
func (e *probeEngine) SetMicrophoneEnabled(context.Context, bool) error       { return nil }
func (e *probeEngine) SetCameraEnabled(context.Context, bool) error           { return nil }
func (e *probeEngine) SetSpeakerEnabled(context.Context, bool) error          { return nil }
func (e *probeEngine) SwitchCamera(context.Context) error                     { return nil }
func (e *probeEngine) SetAudioOutputDevice(context.Context, string) error     { return nil }
func (e *probeEngine) SetVideoQuality(context.Context, rtc.VideoQuality) error {
	return nil
}

func (e *probeEngine) Devices(context.Context) ([]rtc.MediaDeviceInfo, error) {
	return []rtc.MediaDeviceInfo{{DeviceID: "probe-mic", Kind: "audioinput"}}, nil
}

func (e *probeEngine) SetEventHandler(h func(rtc.EngineEvent)) {
	e.mu.Lock()
	e.handler = h
	e.mu.Unlock()
}

func (e *probeEngine) connectsCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.connects
}
