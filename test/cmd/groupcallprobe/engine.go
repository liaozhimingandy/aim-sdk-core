package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"

	"aim/aim-sdk-core/rtc"
)

// vp8KeyFrame8x8 取自 LiveKit server-sdk-go 自身集成测试使用的 8x8 VP8 关键帧，
// 用于让探针向真实 LiveKit SFU 发布一路可解码的视频 RTP。
var vp8KeyFrame8x8 = []byte{
	0x10, 0x02, 0x00, 0x9d, 0x01, 0x2a, 0x08, 0x00,
	0x08, 0x00, 0x47, 0x08, 0x85, 0x85, 0x88,
	0x85, 0x84, 0x88, 0x02, 0x02, 0x00, 0x0c, 0x0d,
	0x60, 0x00, 0xfe, 0xff, 0xab, 0x50, 0x80,
}

// testSampleProvider 周期性地产生合成帧（静音 Opus 负载 / 8x8 VP8 关键帧）。
// 与 LiveKit server-sdk-go integration_test.go 的 SampleTestProvider 同构。
type testSampleProvider struct {
	lksdk.BaseSampleProvider
	duration time.Duration
	payload  []byte
}

func (p *testSampleProvider) NextSample(ctx context.Context) (media.Sample, error) {
	if ctx.Err() != nil {
		return media.Sample{}, ctx.Err()
	}
	data := make([]byte, len(p.payload))
	copy(data, p.payload)
	return media.Sample{Data: data, Duration: p.duration}, nil
}

// lkEngine 是 rtc.MediaEngine 的真实平台实现（面向桌面/服务端测试的 Go 版）：
//   - 用官方 LiveKit Go SDK 连接/断开房间、发布真实 WebRTC 音视频轨道
//   - 把 LiveKit 回调翻译成 rtc.EngineEvent 回灌给 Go Core
//   - 只把 LiveKit 当媒体层，业务状态/名额/Token 全部走 AIM SDK + AIM Server
type lkEngine struct {
	host string // 覆盖服务端下发 URL 的主机（容器内访问宿主机 LiveKit 用）

	mu       sync.Mutex
	room     *lksdk.Room
	hostURL  string
	token    string
	identity string
	state    rtc.MediaConnectionState
	onEvent  func(rtc.EngineEvent)

	audioTrack *lksdk.LocalTrack
	videoTrack *lksdk.LocalTrack
	audioPub   *lksdk.LocalTrackPublication
	videoPub   *lksdk.LocalTrackPublication
	wantAudio  bool // 本地设备开关（重连后据此自动重新发布）
	wantVideo  bool
	everAudio  bool // 本次进程内是否成功发布过真实音频轨道
	everVideo  bool

	stMu       sync.Mutex
	peerTracks map[string]map[string]string // identity -> trackSID -> kind
	connects   int
	reconnects int

	// 第六阶段真实媒体质量采样（来自 pion PeerConnection.GetStats()）。
	sampleMu     sync.Mutex
	samples      []MediaStatsSample
	sampleCancel context.CancelFunc
}

// MediaStatsSample 是一次 PeerConnection.GetStats() 的汇总快照（1s 间隔）。
type MediaStatsSample struct {
	TS                       int64   `json:"ts"`
	OutAudioPackets          uint64  `json:"outAudioPackets"`
	OutAudioBytes            uint64  `json:"outAudioBytes"`
	OutVideoPackets          uint64  `json:"outVideoPackets"`
	OutVideoBytes            uint64  `json:"outVideoBytes"`
	OutVideoFPS              float64 `json:"outVideoFPS"`
	OutVideoWidth            uint32  `json:"outVideoWidth"`
	OutVideoHeight           uint32  `json:"outVideoHeight"`
	InAudioPackets           uint64  `json:"inAudioPackets"`
	InAudioLost              int64   `json:"inAudioLost"`
	InAudioJitterMS          float64 `json:"inAudioJitterMS"`
	InAudioConcealedSamples  uint64  `json:"inAudioConcealedSamples"`
	InVideoPackets           uint64  `json:"inVideoPackets"`
	InVideoLost              int64   `json:"inVideoLost"`
	InVideoJitterMS          float64 `json:"inVideoJitterMS"`
	InVideoBytes             uint64  `json:"inVideoBytes"`
	InVideoFramesDecoded     uint32  `json:"inVideoFramesDecoded"`
	InVideoFPS               float64 `json:"inVideoFPS"`
	InVideoWidth             uint32  `json:"inVideoWidth"`
	InVideoHeight            uint32  `json:"inVideoHeight"`
	InVideoFreezeCount       uint32  `json:"inVideoFreezeCount"`
	InVideoFreezeDurationMS  float64 `json:"inVideoFreezeDurationMS"`
	TransportBytesSent       uint64  `json:"transportBytesSent"`
	TransportBytesReceived   uint64  `json:"transportBytesReceived"`
	TransportPacketsSent     uint64  `json:"transportPacketsSent"`
	TransportPacketsReceived uint64  `json:"transportPacketsReceived"`
	PairBytesSent            uint64  `json:"pairBytesSent"`
	PairBytesReceived        uint64  `json:"pairBytesReceived"`
	PairPacketsSent          uint64  `json:"pairPacketsSent"`
	PairPacketsReceived      uint64  `json:"pairPacketsReceived"`
	RTTMS                    float64 `json:"rttMS"`
	AvailableOutgoingBitrate float64 `json:"availableOutgoingBitrate"`
	ICEState                 string  `json:"iceState,omitempty"`
	DTLSState                string  `json:"dtlsState,omitempty"`
	ConnState                string  `json:"connState,omitempty"`
	LocalCandidateType       string  `json:"localCandidateType,omitempty"`
	RemoteCandidateType      string  `json:"remoteCandidateType,omitempty"`
}

func num(m map[string]any, k string) float64 {
	if v, ok := m[k]; ok {
		if f, ok := v.(float64); ok {
			return f
		}
	}
	return 0
}

func (e *lkEngine) startSampling() {
	e.sampleMu.Lock()
	if e.sampleCancel != nil {
		e.sampleCancel()
		e.sampleCancel = nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.sampleCancel = cancel
	e.sampleMu.Unlock()
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				e.sampleOnce()
			}
		}
	}()
}

func (e *lkEngine) stopSampling() {
	e.sampleMu.Lock()
	if e.sampleCancel != nil {
		e.sampleCancel()
		e.sampleCancel = nil
	}
	e.sampleMu.Unlock()
}

func (e *lkEngine) sampleOnce() {
	s := e.snapshotStats()
	if s == nil {
		return
	}
	e.sampleMu.Lock()
	if len(e.samples) < 900 {
		e.samples = append(e.samples, *s)
	}
	e.sampleMu.Unlock()
}

func (e *lkEngine) mediaStats() []MediaStatsSample {
	e.sampleMu.Lock()
	defer e.sampleMu.Unlock()
	out := make([]MediaStatsSample, len(e.samples))
	copy(out, e.samples)
	return out
}

func (e *lkEngine) snapshotStats() *MediaStatsSample {
	e.mu.Lock()
	room := e.room
	state := e.state
	e.mu.Unlock()
	if room == nil || room.LocalParticipant == nil {
		return nil
	}
	out := &MediaStatsSample{TS: time.Now().UnixMilli(), ConnState: string(state)}
	pcs := []*webrtc.PeerConnection{}
	pubPC := room.LocalParticipant.GetPublisherPeerConnection()
	subPC := room.LocalParticipant.GetSubscriberPeerConnection()
	if pubPC != nil {
		pcs = append(pcs, pubPC)
	}
	if subPC != nil {
		pcs = append(pcs, subPC)
	}
	localCand := map[string]string{}
	remoteCand := map[string]string{}
	type pairInfo struct {
		id        string
		rtt       float64
		bitrate   float64
		nominated bool
		bytesSent uint64
		bytesRecv uint64
		pktsSent  uint64
		pktsRecv  uint64
	}
	var pairs []pairInfo
	for _, pc := range pcs {
		report := pc.GetStats()
		raw := map[string]map[string]any{}
		for id, st := range report {
			b, err := json.Marshal(st)
			if err != nil {
				continue
			}
			var m map[string]any
			if json.Unmarshal(b, &m) == nil {
				raw[id] = m
			}
		}
		for id, m := range raw {
			switch m["type"] {
			case "outbound-rtp":
				switch m["kind"] {
				case "audio":
					out.OutAudioPackets += uint64(num(m, "packetsSent"))
					out.OutAudioBytes += uint64(num(m, "bytesSent"))
				case "video":
					out.OutVideoPackets += uint64(num(m, "packetsSent"))
					out.OutVideoBytes += uint64(num(m, "bytesSent"))
					out.OutVideoFPS = num(m, "framesPerSecond")
					out.OutVideoWidth = uint32(num(m, "frameWidth"))
					out.OutVideoHeight = uint32(num(m, "frameHeight"))
				}
			case "inbound-rtp":
				switch m["kind"] {
				case "audio":
					out.InAudioPackets += uint64(num(m, "packetsReceived"))
					out.InAudioLost += int64(num(m, "packetsLost"))
					out.InAudioJitterMS = num(m, "jitter") * 1000
					out.InAudioConcealedSamples += uint64(num(m, "concealedSamples"))
				case "video":
					out.InVideoPackets += uint64(num(m, "packetsReceived"))
					out.InVideoLost += int64(num(m, "packetsLost"))
					out.InVideoJitterMS = num(m, "jitter") * 1000
					out.InVideoBytes += uint64(num(m, "bytesReceived"))
					out.InVideoFramesDecoded += uint32(num(m, "framesDecoded"))
					out.InVideoFPS = num(m, "framesPerSecond")
					out.InVideoWidth = uint32(num(m, "frameWidth"))
					out.InVideoHeight = uint32(num(m, "frameHeight"))
					out.InVideoFreezeCount += uint32(num(m, "freezeCount"))
					out.InVideoFreezeDurationMS += num(m, "totalFreezesDuration") * 1000
				}
			case "transport":
				if s, ok := m["iceState"].(string); ok && s != "" {
					out.ICEState = s
				}
				if s, ok := m["dtlsState"].(string); ok && s != "" {
					out.DTLSState = s
				}
				out.TransportBytesSent += uint64(num(m, "bytesSent"))
				out.TransportBytesReceived += uint64(num(m, "bytesReceived"))
				out.TransportPacketsSent += uint64(num(m, "packetsSent"))
				out.TransportPacketsReceived += uint64(num(m, "packetsReceived"))
				out.TransportPacketsSent += uint64(num(m, "packetsSent"))
				out.TransportPacketsReceived += uint64(num(m, "packetsReceived"))
			case "local-candidate":
				if s, ok := m["candidateType"].(string); ok {
					localCand[id] = s
				}
			case "remote-candidate":
				if s, ok := m["candidateType"].(string); ok {
					remoteCand[id] = s
				}
			case "candidate-pair":
				state, _ := m["state"].(string)
				nom, _ := m["nominated"].(bool)
				if state == "succeeded" || nom {
					pairs = append(pairs, pairInfo{id: id, rtt: num(m, "currentRoundTripTime") * 1000,
						bitrate: num(m, "availableOutgoingBitrate"), nominated: nom,
						bytesSent: uint64(num(m, "bytesSent")), bytesRecv: uint64(num(m, "bytesReceived")),
						pktsSent: uint64(num(m, "packetsSent")), pktsRecv: uint64(num(m, "packetsReceived"))})
				}
			}
		}
	}
	// 优先使用 nominated/succeeded 的候选对；RTT 为秒，转为毫秒。
	var best *pairInfo
	for i := range pairs {
		if pairs[i].nominated {
			best = &pairs[i]
			break
		}
	}
	if best == nil && len(pairs) > 0 {
		best = &pairs[0]
	}
	if best != nil {
		out.RTTMS = best.rtt
		out.AvailableOutgoingBitrate = best.bitrate
		out.PairBytesSent = best.bytesSent
		out.PairBytesReceived = best.bytesRecv
		out.PairPacketsSent = best.pktsSent
		out.PairPacketsReceived = best.pktsRecv
		// 候选对的 local/remote candidate 引用在不同 PC 中可能不同，按 ID 查找。
		for _, pc := range pcs {
			if st, ok := pc.GetStats()[best.id]; ok {
				b, _ := json.Marshal(st)
				var mm map[string]any
				if json.Unmarshal(b, &mm) == nil {
					if id, ok := mm["localCandidateId"].(string); ok {
						if s := localCand[id]; s != "" {
							out.LocalCandidateType = s
						}
					}
					if id, ok := mm["remoteCandidateId"].(string); ok {
						if s := remoteCand[id]; s != "" {
							out.RemoteCandidateType = s
						}
					}
				}
			}
		}
	}
	return out
}

func newLKEngine(hostOverride string) *lkEngine {
	return &lkEngine{
		host:       hostOverride,
		state:      rtc.MediaDisconnected,
		peerTracks: map[string]map[string]string{},
	}
}

func (e *lkEngine) SetEventHandler(h func(rtc.EngineEvent)) {
	e.mu.Lock()
	e.onEvent = h
	e.mu.Unlock()
}

func (e *lkEngine) emit(ev rtc.EngineEvent) {
	e.mu.Lock()
	h := e.onEvent
	e.mu.Unlock()
	if h != nil {
		h(ev)
	}
}

func (e *lkEngine) setState(st rtc.MediaConnectionState) {
	e.mu.Lock()
	e.state = st
	e.mu.Unlock()
}

func (e *lkEngine) ConnectionState() rtc.MediaConnectionState {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.state
}

func (e *lkEngine) dial(ctx context.Context, host, token, identity string) (*lksdk.Room, error) {
	cb := &lksdk.RoomCallback{
		OnDisconnectedWithReason: func(reason lksdk.DisconnectionReason) {
			// 服务端把本端从 LiveKit 移除（admin remove / 结束通话删除房间）或连接被关闭时的回调
			go func() {
				if e.ConnectionState() == rtc.MediaConnected {
					e.setState(rtc.MediaDisconnected)
					e.emit(rtc.EngineEvent{Kind: "disconnected", Reason: "livekit:" + string(reason)})
				}
			}()
		},
		OnReconnecting: func() {
			e.emit(rtc.EngineEvent{Kind: "reconnecting"})
		},
		OnReconnected: func() {
			e.emit(rtc.EngineEvent{Kind: "reconnected"})
		},
		OnParticipantConnected: func(rp *lksdk.RemoteParticipant) {
			e.emit(rtc.EngineEvent{Kind: "participant_joined", Participant: &rtc.Participant{Identity: rp.Identity()}})
		},
		OnParticipantDisconnected: func(rp *lksdk.RemoteParticipant) {
			e.emit(rtc.EngineEvent{Kind: "participant_left", Participant: &rtc.Participant{Identity: rp.Identity()}})
		},
		ParticipantCallback: lksdk.ParticipantCallback{
			OnTrackSubscribed: func(track *webrtc.TrackRemote, pub *lksdk.RemoteTrackPublication, rp *lksdk.RemoteParticipant) {
				e.stMu.Lock()
				if e.peerTracks[rp.Identity()] == nil {
					e.peerTracks[rp.Identity()] = map[string]string{}
				}
				e.peerTracks[rp.Identity()][pub.SID()] = string(pub.Kind())
				e.stMu.Unlock()
				e.emit(rtc.EngineEvent{
					Kind:        "track_subscribed",
					Participant: &rtc.Participant{Identity: rp.Identity()},
					TrackSID:    pub.SID(),
				})
			},
		},
	}
	// ConnectToRoomWithToken 内部有超时控制；这里用 context 再兜一层
	type dialRes struct {
		room *lksdk.Room
		err  error
	}
	ch := make(chan dialRes, 1)
	go func() {
		room, err := lksdk.ConnectToRoomWithToken(host, token, cb)
		ch <- dialRes{room, err}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-ch:
		return r.room, r.err
	}
}

// rawConnect 用于安全测试：直接用给定 Token 连接 LiveKit，验证跨 Room/过期/已结束 Token 是否被媒体服务器拒绝。
func (e *lkEngine) rawConnect(ctx context.Context, host, token string) error {
	room, err := e.dial(ctx, host, token, "")
	if err != nil {
		return err
	}
	// 保持连接 3 秒：服务端 Webhook 若判定身份失效，会调用 RemoveParticipant 将其踢出。
	time.Sleep(3 * time.Second)
	state := room.ConnectionState()
	room.Disconnect()
	if state != lksdk.ConnectionStateConnected {
		return fmt.Errorf("disconnected during hold: state=%v", state)
	}
	return nil
}

// Connect 实现 rtc.MediaEngine：用服务端签发的 Token 连接 LiveKit。
func (e *lkEngine) Connect(ctx context.Context, join *rtc.JoinToken) error {
	if join == nil || join.Token == "" {
		return fmt.Errorf("empty join token")
	}
	host := join.URL
	if e.host != "" {
		host = e.host
	}
	room, err := e.dial(ctx, host, join.Token, join.Identity)
	if err != nil {
		return fmt.Errorf("livekit connect %s: %w", host, err)
	}
	// 连接成功前的握手期间可能已经收到远端参与者的 track 订阅事件，
	// 所以先把身份信息写入，再置状态。
	e.mu.Lock()
	e.room = room
	e.hostURL = host
	e.token = join.Token
	e.identity = join.Identity
	e.state = rtc.MediaConnected
	e.audioTrack, e.videoTrack = nil, nil
	e.audioPub, e.videoPub = nil, nil
	e.wantAudio, e.wantVideo = false, false
	e.mu.Unlock()
	e.stMu.Lock()
	e.connects++
	e.stMu.Unlock()
	e.startSampling()
	e.emit(rtc.EngineEvent{Kind: "connected"})
	return nil
}

// Disconnect 实现 rtc.MediaEngine：主动离开房间（对应 SDK 结束通话/被移除/主动退出时断开媒体）。
func (e *lkEngine) Disconnect(ctx context.Context) error {
	e.sampleOnce()
	e.stopSampling()
	e.mu.Lock()
	room := e.room
	e.room = nil
	e.audioTrack, e.videoTrack = nil, nil
	e.audioPub, e.videoPub = nil, nil
	e.wantAudio, e.wantVideo = false, false
	prev := e.state
	e.state = rtc.MediaDisconnected
	e.mu.Unlock()
	if room != nil {
		room.Disconnect()
	}
	if prev != rtc.MediaDisconnected && prev != rtc.MediaFailed {
		// 主动断开：向引擎事件回调补一条 disconnected，便于上层统一观测
		e.emit(rtc.EngineEvent{Kind: "disconnected", Reason: "local_disconnect"})
	}
	return nil
}

// simulateDrop 模拟网络中断：底层 LiveKit 连接被直接丢弃，并上报 disconnected 引擎事件。
// 之后用同一 Token 调 simulateReconnect 模拟网络恢复。
func (e *lkEngine) simulateDrop() error {
	e.sampleOnce()
	e.stopSampling()
	e.mu.Lock()
	room := e.room
	e.room = nil
	// 旧 PeerConnection 已丢弃：其上的本地轨道/发布也随之失效；wantAudio/wantVideo 保留表示"设备仍开着"
	e.audioTrack, e.videoTrack = nil, nil
	e.audioPub, e.videoPub = nil, nil
	e.state = rtc.MediaDisconnected
	e.mu.Unlock()
	if room != nil {
		room.Disconnect()
	}
	e.emit(rtc.EngineEvent{Kind: "disconnected", Reason: "simulated_network_drop"})
	return nil
}

// simulateReconnect 模拟网络恢复：用同一份 LiveKit Token 重新建立连接并上报 reconnected。
func (e *lkEngine) simulateReconnect(ctx context.Context) error {
	e.mu.Lock()
	host := e.hostURL
	token := e.token
	identity := e.identity
	e.mu.Unlock()
	if token == "" {
		return fmt.Errorf("no saved token to reconnect")
	}
	room, err := e.dial(ctx, host, token, identity)
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.room = room
	e.state = rtc.MediaConnected
	wantA, wantV := e.wantAudio, e.wantVideo
	e.mu.Unlock()
	// 与真实平台 SDK 一样：重连成功后按本地设备状态重新发布音视频轨道
	if wantA {
		if err := e.PublishAudio(ctx, true); err != nil {
			return fmt.Errorf("republish audio: %w", err)
		}
	}
	if wantV {
		if err := e.PublishVideo(ctx, true); err != nil {
			return fmt.Errorf("republish video: %w", err)
		}
	}
	e.stMu.Lock()
	e.reconnects++
	e.stMu.Unlock()
	e.startSampling()
	e.emit(rtc.EngineEvent{Kind: "reconnected"})
	return nil
}

func (e *lkEngine) PublishAudio(ctx context.Context, enabled bool) error {
	e.mu.Lock()
	room := e.room
	cur := e.audioPub
	e.mu.Unlock()
	if room == nil {
		return fmt.Errorf("not connected")
	}
	if !enabled {
		e.mu.Lock()
		e.wantAudio = false
		e.mu.Unlock()
		if cur != nil {
			_ = room.LocalParticipant.UnpublishTrack(cur.SID())
			e.mu.Lock()
			e.audioTrack, e.audioPub = nil, nil
			e.mu.Unlock()
		}
		return nil
	}
	if cur != nil {
		return nil
	}
	codec := webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}
	track, err := lksdk.NewLocalTrack(codec)
	if err != nil {
		return err
	}
	provider := &testSampleProvider{duration: 50 * time.Millisecond, payload: make([]byte, 512)}
	pub, err := room.LocalParticipant.PublishTrack(track, &lksdk.TrackPublicationOptions{
		Name:   "probe-mic",
		Source: livekit.TrackSource_MICROPHONE,
	})
	if err != nil {
		return err
	}
	go func() {
		for i := 0; i < 250; i++ {
			if track.IsBound() {
				_ = track.StartWrite(provider, func() {})
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	e.mu.Lock()
	e.audioTrack = track
	e.audioPub = pub
	e.wantAudio = true
	e.everAudio = true
	e.mu.Unlock()
	return nil
}

func (e *lkEngine) PublishVideo(ctx context.Context, enabled bool) error {
	e.mu.Lock()
	room := e.room
	cur := e.videoPub
	e.mu.Unlock()
	if room == nil {
		return fmt.Errorf("not connected")
	}
	if !enabled {
		e.mu.Lock()
		e.wantVideo = false
		e.mu.Unlock()
		if cur != nil {
			_ = room.LocalParticipant.UnpublishTrack(cur.SID())
			e.mu.Lock()
			e.videoTrack, e.videoPub = nil, nil
			e.mu.Unlock()
		}
		return nil
	}
	if cur != nil {
		return nil
	}
	codec := webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8, ClockRate: 90000}
	track, err := lksdk.NewLocalTrack(codec)
	if err != nil {
		return err
	}
	provider := &testSampleProvider{duration: 100 * time.Millisecond, payload: vp8KeyFrame8x8}
	pub, err := room.LocalParticipant.PublishTrack(track, &lksdk.TrackPublicationOptions{
		Name:        "probe-cam",
		Source:      livekit.TrackSource_CAMERA,
		VideoWidth:  8,
		VideoHeight: 8,
	})
	if err != nil {
		return err
	}
	go func() {
		for i := 0; i < 250; i++ {
			if track.IsBound() {
				_ = track.StartWrite(provider, func() {})
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	e.mu.Lock()
	e.videoTrack = track
	e.videoPub = pub
	e.wantVideo = true
	e.everVideo = true
	e.mu.Unlock()
	return nil
}

func (e *lkEngine) SubscribeTrack(ctx context.Context, participantIdentity, trackSID string) error {
	return nil
}

func (e *lkEngine) UnsubscribeTrack(ctx context.Context, participantIdentity, trackSID string) error {
	return nil
}

func (e *lkEngine) SetMicrophoneEnabled(ctx context.Context, enabled bool) error {
	return e.PublishAudio(ctx, enabled)
}

func (e *lkEngine) SetCameraEnabled(ctx context.Context, enabled bool) error {
	return e.PublishVideo(ctx, enabled)
}

func (e *lkEngine) SetSpeakerEnabled(ctx context.Context, enabled bool) error { return nil }
func (e *lkEngine) SwitchCamera(ctx context.Context) error                    { return nil }
func (e *lkEngine) SetAudioOutputDevice(ctx context.Context, deviceID string) error {
	return nil
}
func (e *lkEngine) SetVideoQuality(ctx context.Context, quality rtc.VideoQuality) error {
	return nil
}

func (e *lkEngine) Devices(ctx context.Context) ([]rtc.MediaDeviceInfo, error) {
	return []rtc.MediaDeviceInfo{
		{DeviceID: "probe-mic", Label: "probe synthetic microphone", Kind: "audioinput"},
		{DeviceID: "probe-speaker", Label: "probe synthetic speaker", Kind: "audiooutput"},
		{DeviceID: "probe-cam", Label: "probe synthetic camera", Kind: "videoinput"},
	}, nil
}

// ---- 观测数据 ----

type engineStats struct {
	Connects              int                      `json:"connects"`
	Reconnects            int                      `json:"reconnects"`
	HasAudioPublication   bool                     `json:"hasAudioPublication"`
	HasVideoPublication   bool                     `json:"hasVideoPublication"`
	AudioPubSID           string                   `json:"audioPubSID,omitempty"`
	VideoPubSID           string                   `json:"videoPubSID,omitempty"`
	LiveRemotePeers       []string                 `json:"liveRemotePeers"`
	LiveRemotePeerCount   int                      `json:"liveRemotePeerCount"`
	SubscribedAudioTracks int                      `json:"subscribedAudioTracks"`
	SubscribedVideoTracks int                      `json:"subscribedVideoTracks"`
	SubscribedByPeer      map[string][]string      `json:"subscribedByPeer"`
	State                 rtc.MediaConnectionState `json:"state"`
}

func (e *lkEngine) stats() engineStats {
	s := engineStats{State: e.ConnectionState()}
	e.mu.Lock()
	if e.audioPub != nil {
		s.AudioPubSID = e.audioPub.SID()
		s.HasAudioPublication = true
	}
	if e.everAudio {
		s.HasAudioPublication = true
	}
	if e.videoPub != nil {
		s.VideoPubSID = e.videoPub.SID()
		s.HasVideoPublication = true
	}
	if e.everVideo {
		s.HasVideoPublication = true
	}
	room := e.room
	e.mu.Unlock()
	if room != nil {
		peers := room.GetRemoteParticipants()
		s.LiveRemotePeerCount = len(peers)
		for _, p := range peers {
			s.LiveRemotePeers = append(s.LiveRemotePeers, p.Identity())
		}
		sort.Strings(s.LiveRemotePeers)
	}
	e.stMu.Lock()
	s.Connects = e.connects
	s.Reconnects = e.reconnects
	s.SubscribedByPeer = map[string][]string{}
	for id, tracks := range e.peerTracks {
		for sid, kind := range tracks {
			if kind == string(lksdk.TrackKindAudio) {
				s.SubscribedAudioTracks++
			} else {
				s.SubscribedVideoTracks++
			}
			s.SubscribedByPeer[id] = append(s.SubscribedByPeer[id], sid+":"+kind)
		}
		sort.Strings(s.SubscribedByPeer[id])
	}
	e.stMu.Unlock()
	return s
}
