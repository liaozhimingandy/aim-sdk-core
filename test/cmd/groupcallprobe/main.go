// groupcallprobe 是 AIM RTC 第四阶段（群组语音/视频通话）真实媒体验证探针。
//
// 它不是 AIM SDK 的一部分，只是测试工具：
//   - 业务层：完全走 aim-core-sdk 的 rtc.HTTPClient(/rtc/group/*) + rtc.GroupManager
//     （发起/接受/加入/离开/结束、Token 获取、设备身份、事件分发、媒体连接管理全部由 SDK 完成）
//   - 媒体层：通过 rtc.MediaEngine 接口接入真实 LiveKit：官方 server-sdk-go/v2 连接 LiveKit SFU，
//     用真实 WebRTC（pion）发布 Opus 音频 / VP8 视频轨道并自动订阅其他参与者的轨道
//
// 每个进程是一个独立客户端实例（独立 Token、独立 LiveKit Participant、独立 WebRTC PeerConnection），
// 用于在缺少 9 台物理设备时验证 9 人并发媒体发布/订阅。报告里必须把它标注为
// 「真实 LiveKit + 独立客户端进程（模拟客户端）」，不能等同于真实手机/PC 设备测试。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"aim/aim-sdk-core/rtc"
)

const (
	adminSecretDefault = "4f74de471d624f4b854727360caf1913094ef2bef493ba96cdeb1e45390e076a"
	tokenPlatformID    = 5
)

var (
	apiAddr    = flag.String("api", "http://host.docker.internal:10002", "aim api base url")
	secret     = flag.String("secret", adminSecretDefault, "admin share secret for fetching user token")
	userID     = flag.String("user", "gcall_u01", "login user id")
	deviceID   = flag.String("device", "dev-probe-u01", "device id")
	mode       = flag.String("mode", "start", "start|join|accept")
	groupID    = flag.String("group", "", "group id (mode=start)")
	callIDFlag = flag.String("callID", "", "call id (mode=join|accept)")
	callType   = flag.Int("callType", 1, "1=audio 2=video (mode=start)")
	inviteCSV  = flag.String("invite", "", "comma separated user ids to invite (mode=start)")
	outDir     = flag.String("out", "/tmp/p4out", "result output dir")
	tag        = flag.String("tag", "a", "result file tag: <user>_<tag>.json")
	ctlDir     = flag.String("ctl", "/tmp/p4ctl", "control dir: LEAVE_<user> / DROP_<user>")
	lkOverride = flag.String("lkurl", "ws://host.docker.internal:7880", "override LiveKit url host from join token")
	downFor    = flag.Int("downFor", 4, "seconds to stay disconnected during simulated network drop")
	maxWait    = flag.Int("maxWait", 240, "max seconds to stay in the probe before giving up")
	pollEvery  = flag.Int("poll", 1000, "milliseconds between GetGroupCallState polls")
	settleMS   = flag.Int("settle", 6000, "extra milliseconds to wait after media connected before polling ends (keep >0 so subscriptions settle)")
	rawToken   = flag.String("rawToken", "", "mode=rawjoin: raw LiveKit JWT to test")
)

type DropObs struct {
	BusinessStateBefore     int16  `json:"businessStateBefore"`
	SelfStateBefore         int16  `json:"selfStateBefore"`
	MediaBefore             string `json:"mediaBefore"`
	ParticipantsBefore      int    `json:"participantsBefore"`
	DuringDropBusiness      int16  `json:"duringDropBusiness"`
	DuringDropSelf          int16  `json:"duringDropSelf"`
	DuringDropMedia         string `json:"duringDropMedia"`
	DuringDropParticipants  int    `json:"duringDropParticipants"`
	DuringDropPollErr       string `json:"duringDropPollErr,omitempty"`
	AfterReconnBusiness     int16  `json:"afterReconnectBusiness"`
	AfterReconnSelf         int16  `json:"afterReconnectSelf"`
	AfterReconnMedia        string `json:"afterReconnectMedia"`
	AfterReconnParticipants int    `json:"afterReconnectParticipants"`
	AfterReconnErr          string `json:"afterReconnectErr,omitempty"`
	ReconnectCallErr        string `json:"reconnectCallErr,omitempty"`
	DownSeconds             int    `json:"downSeconds"`
}

type ProbeResult struct {
	User          string `json:"user"`
	Device        string `json:"device"`
	Tag           string `json:"tag"`
	Mode          string `json:"mode"`
	OK            bool   `json:"ok"`
	Error         string `json:"error,omitempty"`
	Full          bool   `json:"full"`
	Forbidden     bool   `json:"forbidden"`
	NotFound      bool   `json:"notFound"`
	NotMember     bool   `json:"notMember"`
	StateConflict bool   `json:"stateConflict"`
	CallID        string `json:"callID,omitempty"`
	GroupID       string `json:"groupID,omitempty"`
	CallType      int    `json:"callType,omitempty"`
	RoomName      string `json:"roomName,omitempty"`
	Identity      string `json:"identity,omitempty"`
	TokenURL      string `json:"tokenURL,omitempty"`
	StartedAtMS   int64  `json:"startedAtMS"`
	JoinedAtMS    int64  `json:"joinedAtMS,omitempty"`
	EndedAtMS     int64  `json:"endedAtMS,omitempty"`
	DurationMS    int64  `json:"durationMS"`

	MediaConnectedAtJoin bool   `json:"mediaConnectedAtJoin"`
	PublishAudioErr      string `json:"publishAudioErr,omitempty"`
	PublishVideoErr      string `json:"publishVideoErr,omitempty"`

	LeftReason string `json:"leftReason,omitempty"`
	LeaveErr   string `json:"leaveErr,omitempty"`
	PollErr    string `json:"pollErr,omitempty"`

	FinalBusinessState int16  `json:"finalBusinessState"`
	FinalSelfState     int16  `json:"finalSelfState"`
	FinalOccupied      int    `json:"finalOccupied"`
	FinalMediaState    string `json:"finalMediaState"`
	MediaLeft          bool   `json:"mediaLeft"`

	DropTest   *DropObs           `json:"dropTest,omitempty"`
	Engine     engineStats        `json:"engine"`
	MediaStats []MediaStatsSample `json:"mediaStats,omitempty"`
	Events     []string           `json:"events"`

	mu sync.Mutex
}

func (r *ProbeResult) addEvent(s string) {
	r.mu.Lock()
	r.Events = append(r.Events, s)
	r.mu.Unlock()
}

func errStr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func postJSON(ctx context.Context, url string, headers map[string]string, body any, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var env struct {
		ErrCode int             `json:"errCode"`
		ErrMsg  string          `json:"errMsg"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return fmt.Errorf("decode %s: %w", url, err)
	}
	if env.ErrCode != 0 {
		return fmt.Errorf("%s errCode=%d errMsg=%s", url, env.ErrCode, env.ErrMsg)
	}
	if out != nil {
		return json.Unmarshal(env.Data, out)
	}
	return nil
}

func fetchUserToken(ctx context.Context, api, shareSecret, uid string) (string, error) {
	var admin struct {
		Token string `json:"token"`
	}
	op := fmt.Sprintf("p4probe-admin-%d", time.Now().UnixNano())
	if err := postJSON(ctx, api+"/auth/get_admin_token", map[string]string{"operationID": op},
		map[string]any{"secret": shareSecret, "userID": "imAdmin"}, &admin); err != nil {
		return "", err
	}
	var ut struct {
		Token string `json:"token"`
	}
	op2 := fmt.Sprintf("p4probe-user-%s-%d", uid, time.Now().UnixNano())
	if err := postJSON(ctx, api+"/auth/get_user_token", map[string]string{"operationID": op2, "token": admin.Token},
		map[string]any{"platformID": tokenPlatformID, "userID": uid}, &ut); err != nil {
		return "", err
	}
	return ut.Token, nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func writeResult(dir string, r *ProbeResult) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Printf("[probe %s] mkdir out: %v\n", r.User, err)
		return
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		fmt.Printf("[probe %s] marshal result: %v\n", r.User, err)
		return
	}
	path := filepath.Join(dir, r.User+"_"+r.Tag+".json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		fmt.Printf("[probe %s] write result: %v\n", r.User, err)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		fmt.Printf("[probe %s] rename result: %v\n", r.User, err)
	}
	fmt.Printf("[probe %s] result written: %s ok=%v err=%q\n", r.User, path, r.OK, r.Error)
}

func main() {
	flag.Parse()
	res := &ProbeResult{
		User: *userID, Device: *deviceID, Tag: *tag, Mode: *mode,
		StartedAtMS: time.Now().UnixMilli(), Events: []string{},
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(*maxWait+60)*time.Second)
	defer cancel()

	token, err := fetchUserToken(ctx, *apiAddr, *secret, *userID)
	if err != nil {
		res.Error = "fetch token: " + err.Error()
		writeResult(*outDir, res)
		return
	}
	client := rtc.NewHTTPClient(*apiAddr, token)
	eng := newLKEngine(*lkOverride)
	gm := rtc.NewGroupManager(client, eng, *deviceID)
	gm.SetUserID(*userID)
	gm.Events().OnAny(func(ev rtc.GroupEvent) {
		res.addEvent(fmt.Sprintf("%s&t=%d&biz=%d&self=%d&media=%s", ev.Type, time.Now().UnixMilli(), ev.BusinessState, ev.SelfState, ev.MediaState))
	})

	var snap *rtc.GroupCallSnapshot
	switch *mode {
	case "start":
		var invite []string
		for _, u := range strings.Split(*inviteCSV, ",") {
			if u = strings.TrimSpace(u); u != "" {
				invite = append(invite, u)
			}
		}
		if *callType == int(rtc.CallTypeVideo) {
			snap, err = gm.StartGroupVideoCall(ctx, *groupID, invite...)
		} else {
			snap, err = gm.StartGroupAudioCall(ctx, *groupID, invite...)
		}
	case "join":
		snap, err = gm.JoinGroupCall(ctx, *callIDFlag)
	case "rawjoin":
		rctx, rcancel := context.WithTimeout(ctx, 10*time.Second)
		err = eng.rawConnect(rctx, *lkOverride, *rawToken)
		rcancel()
		if err == nil {
			res.OK = true
			res.addEvent("probe.rawjoin_connected")
		} else {
			res.OK = false
			res.Error = err.Error()
			res.addEvent(fmt.Sprintf("probe.rawjoin_rejected&err=%s", res.Error))
		}
		res.Engine = eng.stats()
		writeResult(*outDir, res)
		return
	case "accept":
		if _, err = gm.AcceptGroupCall(ctx, *callIDFlag); err == nil {
			snap, err = gm.JoinGroupCall(ctx, *callIDFlag)
		}
	default:
		err = fmt.Errorf("unknown mode %q", *mode)
	}
	if err != nil {
		res.OK = false
		res.Error = err.Error()
		res.Full = errors.Is(err, rtc.ErrGroupCallFull)
		res.Forbidden = errors.Is(err, rtc.ErrGroupCallForbidden)
		res.NotFound = errors.Is(err, rtc.ErrGroupCallNotFound)
		res.NotMember = errors.Is(err, rtc.ErrNotGroupMember)
		res.StateConflict = strings.Contains(err.Error(), "1802")
		res.Engine = eng.stats()
		res.FinalMediaState = string(eng.ConnectionState())
		writeResult(*outDir, res)
		return
	}

	callID := snap.CallID
	res.OK = true
	res.CallID = callID
	// 立即把 callID 打到 stdout：编排脚本需要在探针结束前拿到它来启动其他成员，
	// 结果文件仍然在探针退出时统一写入。
	fmt.Printf("CALLID=%s GROUP=%s ROOM=%s\n", callID, snap.GroupID, snap.RoomName)
	res.GroupID = snap.GroupID
	res.CallType = int(snap.CallType)
	res.RoomName = snap.RoomName
	res.Identity = snap.SelfIdentity
	if snap.Join != nil {
		res.TokenURL = snap.Join.URL
	}
	res.JoinedAtMS = time.Now().UnixMilli()
	res.MediaConnectedAtJoin = eng.ConnectionState() == rtc.MediaConnected

	if aerr := gm.SetMicrophoneEnabled(ctx, true); aerr != nil {
		res.PublishAudioErr = aerr.Error()
	}
	if snap.CallType == rtc.CallTypeVideo {
		if verr := gm.SetCameraEnabled(ctx, true); verr != nil {
			res.PublishVideoErr = verr.Error()
		}
	}
	res.addEvent(fmt.Sprintf("probe.media_connected_at_join=%v&t=%d", res.MediaConnectedAtJoin, time.Now().UnixMilli()))

	ctlDone := map[string]bool{}
	deadline := time.Now().Add(time.Duration(*maxWait) * time.Second)
	earlyUntil := time.Now().Add(time.Duration(*settleMS) * time.Millisecond)
	lastPoll := time.Now()
	pausedPoll := false

loop:
	for {
		if time.Now().After(deadline) {
			res.LeftReason = "max_wait"
			break loop
		}
		if ctx.Err() != nil {
			res.LeftReason = "ctx_done"
			break loop
		}
		time.Sleep(250 * time.Millisecond)

		if !ctlDone["leave"] && fileExists(filepath.Join(*ctlDir, "LEAVE_"+*userID)) {
			ctlDone["leave"] = true
			_, lerr := gm.LeaveGroupCall(ctx, callID, "probe_leave")
			res.LeaveErr = errStr(lerr)
			res.LeftReason = "local_leave"
			res.addEvent(fmt.Sprintf("probe.local_leave&err=%s", res.LeaveErr))
			time.Sleep(700 * time.Millisecond)
			break loop
		}

		if !ctlDone["end"] && fileExists(filepath.Join(*ctlDir, "END_"+*userID)) {
			ctlDone["end"] = true
			_, eerr := gm.EndGroupCall(ctx, callID, "media_e2e_end")
			res.LeaveErr = errStr(eerr)
			res.LeftReason = "end_requested"
			res.addEvent(fmt.Sprintf("probe.end_requested&err=%s&t=%d", res.LeaveErr, time.Now().UnixMilli()))
			time.Sleep(900 * time.Millisecond)
			break loop
		}

		if !ctlDone["drop"] && fileExists(filepath.Join(*ctlDir, "DROP_"+*userID)) {
			ctlDone["drop"] = true
			obs := &DropObs{DownSeconds: *downFor}
			before, _ := gm.GetGroupCallState(ctx, callID)
			if before != nil {
				obs.BusinessStateBefore = int16(before.BusinessState)
				obs.SelfStateBefore = int16(before.SelfState)
				obs.MediaBefore = string(before.MediaState)
				obs.ParticipantsBefore = before.OccupiedParticipants
			}
			res.addEvent(fmt.Sprintf("probe.simulate_drop&t=%d", time.Now().UnixMilli()))
			_ = eng.simulateDrop()
			pausedPoll = true
			time.Sleep(1800 * time.Millisecond)
			stD, errD := gm.GetGroupCallState(ctx, callID)
			obs.DuringDropPollErr = errStr(errD)
			if stD != nil {
				obs.DuringDropBusiness = int16(stD.BusinessState)
				obs.DuringDropSelf = int16(stD.SelfState)
				obs.DuringDropMedia = string(stD.MediaState)
				obs.DuringDropParticipants = stD.OccupiedParticipants
			}
			res.addEvent(fmt.Sprintf("probe.during_drop&biz=%d&self=%d&media=%s&occ=%d", obs.DuringDropBusiness, obs.DuringDropSelf, obs.DuringDropMedia, obs.DuringDropParticipants))
			time.Sleep(time.Duration(*downFor) * time.Second)
			rctx, rcancel := context.WithTimeout(ctx, 15*time.Second)
			obs.ReconnectCallErr = errStr(eng.simulateReconnect(rctx))
			rcancel()
			res.addEvent(fmt.Sprintf("probe.simulate_reconnect&err=%s&t=%d", obs.ReconnectCallErr, time.Now().UnixMilli()))
			time.Sleep(1800 * time.Millisecond)
			stA, errA := gm.GetGroupCallState(ctx, callID)
			obs.AfterReconnErr = errStr(errA)
			if stA != nil {
				obs.AfterReconnBusiness = int16(stA.BusinessState)
				obs.AfterReconnSelf = int16(stA.SelfState)
				obs.AfterReconnMedia = string(stA.MediaState)
				obs.AfterReconnParticipants = stA.OccupiedParticipants
			}
			res.addEvent(fmt.Sprintf("probe.after_reconnect&biz=%d&self=%d&media=%s&occ=%d", obs.AfterReconnBusiness, obs.AfterReconnSelf, obs.AfterReconnMedia, obs.AfterReconnParticipants))
			res.DropTest = obs
			pausedPoll = false
			lastPoll = time.Now()
		}

		if pausedPoll || time.Now().Before(earlyUntil) {
			continue
		}
		if time.Since(lastPoll) >= time.Duration(*pollEvery)*time.Millisecond {
			lastPoll = time.Now()
			st, gerr := gm.GetGroupCallState(ctx, callID)
			if gerr != nil {
				res.PollErr = gerr.Error()
				continue
			}
			if st.BusinessState == rtc.GroupCallStateEnded {
				res.LeftReason = "call_ended"
				res.addEvent(fmt.Sprintf("probe.call_ended_detected&reason=%s&t=%d", st.EndReason, time.Now().UnixMilli()))
				break loop
			}
		}
	}

	time.Sleep(400 * time.Millisecond)
	if fin := gm.GetGroupCall(callID); fin != nil {
		res.FinalBusinessState = int16(fin.BusinessState)
		res.FinalSelfState = int16(fin.SelfState)
		res.FinalOccupied = fin.OccupiedParticipants
		res.FinalMediaState = string(fin.MediaState)
	}
	eng.sampleOnce()
	res.Engine = eng.stats()
	res.MediaStats = eng.mediaStats()
	if res.FinalMediaState == "" {
		res.FinalMediaState = string(eng.ConnectionState())
	}
	res.MediaLeft = eng.ConnectionState() == rtc.MediaDisconnected
	res.EndedAtMS = time.Now().UnixMilli()
	res.DurationMS = res.EndedAtMS - res.StartedAtMS
	writeResult(*outDir, res)
}
