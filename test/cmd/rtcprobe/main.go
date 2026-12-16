// rtcprobe 是 AIM RTC 第三阶段（通话记录消息）的真实双端验证探针。
//
// 它用真实 aim-core-sdk 客户端登录真实 AIM Server，走真实 RTC 接口，
// 并在 SDK 的消息回调里检查是否收到了 contentType 123/124 的通话记录消息。
//
// 一个进程只能有一个 SDK 实例（InitSDK 是单例），所以"多设备"通过启动多个进程
// 实现，每个进程使用独立的 dataDir 与 platformID。
//
// 用法示例：
//
//	go run ./test/cmd/rtcprobe -role caller -user probe_a -device devA1 -peer probe_b \
//	    -api http://host.docker.internal:10002 -ws ws://host.docker.internal:10001
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"aim/aim-sdk-core/aim_sdk"
	"aim/aim-sdk-core/pkg/api"
	"aim/aim-sdk-core/pkg/ccontext"
	"aim/aim-sdk-core/sdk_struct"
	"github.com/aim-im/aim-protocol/auth"
)

const (
	adminUserID = "imAdmin"
	shareSecret = "4f74de471d624f4b854727360caf1913094ef2bef493ba96cdeb1e45390e076a"
)

var (
	role       = flag.String("role", "caller", "caller|callee|watch|idle")
	userID     = flag.String("user", "probe_a", "login user id")
	peer       = flag.String("peer", "probe_b", "peer user id")
	device     = flag.String("device", "devA1", "device id used for RTC calls")
	callType   = flag.Int("callType", 1, "1=voice 2=video")
	apiAddr    = flag.String("api", "http://host.docker.internal:10002", "aim api addr")
	wsAddr     = flag.String("ws", "ws://host.docker.internal:10001", "aim ws addr")
	dataDir    = flag.String("dataDir", "", "sdk data dir")
	outDir     = flag.String("out", "/out", "result output dir")
	platformID = flag.Int("platform", 5, "platform id")
	talkSec    = flag.Int("talk", 3, "talk seconds before hangup")
	timeoutSec = flag.Int("timeout", 45, "max wait seconds")
	logLevel   = flag.Int("logLevel", 4, "sdk log level")
	expectID   = flag.String("expect", "", "expected callID to observe (watch role)")
	holdSec    = flag.Int("hold", 3, "seconds to stay online for idle role")
)

type recordMsg struct {
	ServerMsgID string
	ClientMsgID string
	Seq         int64
	ContentType int32
	SendID      string
	RecvID      string
	MsgFrom     int32
	Call        *sdk_struct.CallRecordElem
}

type collector struct {
	mu           sync.Mutex
	records      []recordMsg
	offline      []recordMsg
	convList     []string
	texts        int
	offlineCount int
}

var col = &collector{}

func (c *collector) add(m sdk_struct.MsgStruct, offline bool) {
	rec := recordMsg{
		ServerMsgID: m.ServerMsgID, ClientMsgID: m.ClientMsgID, Seq: m.Seq,
		ContentType: m.ContentType, SendID: m.SendID, RecvID: m.RecvID,
		MsgFrom: m.MsgFrom, Call: m.CallRecordElem,
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if m.CallRecordElem != nil && (m.ContentType == 123 || m.ContentType == 124) {
		c.records = append(c.records, rec)
		if offline {
			c.offlineCount++
			c.offline = append(c.offline, rec)
		}
	} else {
		c.texts++
	}
}

func (c *collector) snapshot() ([]recordMsg, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]recordMsg, len(c.records))
	copy(out, c.records)
	return out, c.texts
}

// ---- listeners ----

type connListener struct {
	connected chan struct{}
	once      sync.Once
}

func (l *connListener) OnConnecting() {}
func (l *connListener) OnConnectSuccess() {
	l.once.Do(func() { close(l.connected) })
}
func (l *connListener) OnConnectFailed(errCode int32, errMsg string) {
	fmt.Printf("[probe] connect failed %d %s\n", errCode, errMsg)
}
func (l *connListener) OnKickedOffline()              { fmt.Println("[probe] kicked offline") }
func (l *connListener) OnUserTokenExpired()           { fmt.Println("[probe] token expired") }
func (l *connListener) OnUserTokenInvalid(msg string) { fmt.Println("[probe] token invalid", msg) }

type msgListener struct{}

func (l *msgListener) OnRecvNewMessage(message string) {
	var m sdk_struct.MsgStruct
	if err := json.Unmarshal([]byte(message), &m); err != nil {
		fmt.Println("[probe] bad message json", err)
		return
	}
	col.add(m, false)
}
func (l *msgListener) OnRecvNewMessages(messageList string) { l.each(messageList, false) }
func (l *msgListener) OnRecvOfflineNewMessage(message string) {
	var m sdk_struct.MsgStruct
	if err := json.Unmarshal([]byte(message), &m); err != nil {
		return
	}
	col.add(m, true)
}
func (l *msgListener) OnRecvOfflineNewMessages(messageList string)   { l.each(messageList, true) }
func (l *msgListener) OnRecvOnlineOnlyMessage(message string)        {}
func (l *msgListener) OnMsgDeleted(string)                           {}
func (l *msgListener) OnRecvC2CReadReceipt(string)                   {}
func (l *msgListener) OnRecvGroupReadReceipt(string)                 {}
func (l *msgListener) OnRecvMessageRevoked(string)                   {}
func (l *msgListener) OnNewRecvMessageRevoked(string)                {}
func (l *msgListener) OnRecvMessageExtensionsChanged(string, string) {}
func (l *msgListener) OnRecvMessageExtensionsDeleted(string, string) {}
func (l *msgListener) OnRecvMessageExtensionsAdded(string, string)   {}
func (l *msgListener) each(list string, offline bool) {
	var msgs []sdk_struct.MsgStruct
	if err := json.Unmarshal([]byte(list), &msgs); err != nil {
		return
	}
	for _, m := range msgs {
		col.add(m, offline)
	}
}

type convListener struct {
	synced chan struct{}
	once   sync.Once
}

func (l *convListener) OnSyncServerStart(bool)   {}
func (l *convListener) OnSyncServerFailed(bool)  { l.once.Do(func() { close(l.synced) }) }
func (l *convListener) OnSyncServerFinish(bool)  { l.once.Do(func() { close(l.synced) }) }
func (l *convListener) OnSyncServerProgress(int) {}
func (l *convListener) OnNewConversation(list string) {
	col.mu.Lock()
	col.convList = append(col.convList, list)
	col.mu.Unlock()
}
func (l *convListener) OnConversationChanged(string)                {}
func (l *convListener) OnTotalUnreadMessageCountChanged(int32)      {}
func (l *convListener) OnConversationUserInputStatusChanged(string) {}

// ---- helpers ----

type rtcResp struct {
	ErrCode int    `json:"errCode"`
	ErrMsg  string `json:"errMsg"`
	Data    struct {
		Call struct {
			CallID       string `json:"callID"`
			State        int    `json:"state"`
			CallerID     string `json:"callerID"`
			CalleeID     string `json:"calleeID"`
			CalleeDevice string `json:"calleeDevice"`
		} `json:"call"`
		Calls []struct {
			CallID string `json:"callID"`
			State  int    `json:"state"`
		} `json:"calls"`
	} `json:"data"`
}

func rtc(path, token string, body map[string]any) (*rtcResp, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequest("POST", *apiAddr+"/rtc/"+path, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("token", token)
	req.Header.Set("operationID", fmt.Sprintf("rtcprobe-%s-%d", *role, time.Now().UnixNano()))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out rtcResp
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("bad response %s: %w", string(raw), err)
	}
	return &out, nil
}

func opID(tag string) string { return fmt.Sprintf("%s-%s-%d", tag, *role, time.Now().UnixNano()) }

func getUserToken(cfg sdk_struct.IMConfig) (string, error) {
	// API 调用依赖 ccontext 里的 GlobalConfig（ApiAddr/Token），必须先注入再调用，
	// 否则 network.ApiPost 会在取 Info 时 panic。
	base := aim_sdk.UserForSDK.Context()
	ctx := ccontext.WithOperationID(base, opID("admintoken"))
	adminToken, err := api.ExtractField(ctx, api.GetAdminToken.Invoke,
		&auth.GetAdminTokenReq{UserID: adminUserID, Secret: shareSecret}, (*auth.GetAdminTokenResp).GetToken)
	if err != nil {
		return "", err
	}
	ctx = ccontext.WithOperationID(base, opID("usertoken"))
	ctx = ccontext.WithInfo(ctx, &ccontext.GlobalConfig{UserID: *userID, Token: adminToken, IMConfig: cfg})
	return api.ExtractField(ctx, api.GetUsersToken.Invoke,
		&auth.GetUserTokenReq{UserID: *userID, PlatformID: int32(*platformID)}, (*auth.GetUserTokenResp).GetToken)
}

func waitRecord(callID string, d time.Duration) []recordMsg {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		recs, _ := col.snapshot()
		hit := make([]recordMsg, 0, 1)
		for _, r := range recs {
			if r.Call != nil && (callID == "" || r.Call.CallID == callID) {
				hit = append(hit, r)
			}
		}
		if len(hit) > 0 {
			return hit
		}
		time.Sleep(300 * time.Millisecond)
	}
	return nil
}

func getState(token, callID string) int {
	r, err := rtc("get_call_state", token, map[string]any{"callID": callID})
	if err != nil || r.ErrCode != 0 {
		return -1
	}
	return r.Data.Call.State
}

func main() {
	flag.Parse()
	dir := *dataDir
	if dir == "" {
		dir = filepath.Join("/tmp", "rtcprobe", fmt.Sprintf("%s-%s", *userID, *role))
	}
	os.MkdirAll(dir, 0o755)
	os.MkdirAll(*outDir, 0o755)
	result := map[string]any{"role": *role, "user": *userID, "device": *device, "dataDir": dir}
	defer func() {
		b, _ := json.MarshalIndent(result, "", "  ")
		name := fmt.Sprintf("%s-%s-%d.json", *role, *userID, *platformID)
		os.WriteFile(filepath.Join(*outDir, name), b, 0o644)
		fmt.Println(string(b))
	}()

	cfg := sdk_struct.IMConfig{
		ApiAddr: *apiAddr, WsAddr: *wsAddr, DataDir: dir,
		LogLevel: uint32(*logLevel), PlatformID: int32(*platformID),
		LogFilePath: dir + "/", IsLogStandardOutput: false,
	}
	cfgJSON, _ := json.Marshal(cfg)

	conn := &connListener{connected: make(chan struct{})}
	conv := &convListener{synced: make(chan struct{})}
	if ok := aim_sdk.InitSDK(conn, opID("initsdk"), string(cfgJSON)); !ok {
		result["error"] = "InitSDK failed"
		return
	}
	defer aim_sdk.UnInitSDK(opID("uninitsdk"))

	token, err := getUserToken(cfg)
	if err != nil {
		result["error"] = "get token: " + err.Error()
		return
	}
	ctx := ccontext.WithOperationID(aim_sdk.UserForSDK.Context(), opID("login"))
	if err := aim_sdk.UserForSDK.Login(ctx, *userID, token); err != nil {
		result["error"] = "login: " + err.Error()
		return
	}
	aim_sdk.UserForSDK.SetAdvancedMsgListener(&msgListener{})
	aim_sdk.UserForSDK.SetConversationListener(conv)

	select {
	case <-conn.connected:
	case <-time.After(20 * time.Second):
		result["error"] = "connect timeout"
		return
	}
	select {
	case <-conv.synced:
		result["synced"] = true
	case <-time.After(20 * time.Second):
		result["synced"] = false
	}

	// 记录登录前的离线消息回调命中情况
	recs, texts := col.snapshot()
	result["records_at_login"] = len(recs)
	result["texts_at_login"] = texts
	result["login_done_at"] = time.Now().Format(time.RFC3339Nano)

	var callID string
	switch *role {
	case "caller":
		callID = runCaller(token, result)
	case "callee":
		callID = runCallee(token, result)
	case "watch":
		// 只观察：等待这段时间内到达的通话记录（可用 -expect 指定 callID）
		recs := waitRecord(*expectID, time.Duration(*timeoutSec)*time.Second)
		result["callID"] = *expectID
		fillResult(result, recs)
	case "idle":
		// 只登录保持在线，用于预热本地库或制造"在线后离线"的会话状态
		time.Sleep(time.Duration(*holdSec) * time.Second)
		result["idle"] = true
	}
	if callID != "" {
		result["callID"] = callID
		fillResult(result, waitRecord(callID, time.Duration(*timeoutSec)*time.Second))
		// 会话列表里的 latestMsg 是否就是这条通话记录
		result["conv_latest"] = convLatest(token)
	}
	col.mu.Lock()
	result["offline_record_count"] = col.offlineCount
	col.mu.Unlock()
	aim_sdk.UserForSDK.Logout(ccontext.WithOperationID(aim_sdk.UserForSDK.Context(), opID("logout")))
	time.Sleep(500 * time.Millisecond)
}

func runCaller(token string, result map[string]any) string {
	r, err := rtc("start_call", token, map[string]any{"calleeID": *peer, "callType": *callType, "deviceID": *device})
	if err != nil || r.ErrCode != 0 {
		result["start_error"] = fmt.Sprintf("err=%v resp=%+v", err, r)
		return ""
	}
	callID := r.Data.Call.CallID
	result["start_ok"] = true
	result["start_state"] = r.Data.Call.State
	fmt.Println("[probe] caller start_call ok", callID)

	// 等待被叫接听
	deadline := time.Now().Add(time.Duration(*timeoutSec) * time.Second)
	accepted := false
	for time.Now().Before(deadline) {
		if getState(token, callID) == 3 {
			accepted = true
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	result["accepted"] = accepted
	if accepted {
		time.Sleep(time.Duration(*talkSec) * time.Second)
		e, err := rtc("end_call", token, map[string]any{"callID": callID})
		result["end_error"] = fmt.Sprint(err)
		if e != nil {
			result["end_code"] = e.ErrCode
			result["end_state"] = e.Data.Call.State
		}
	} else {
		c, _ := rtc("cancel_call", token, map[string]any{"callID": callID})
		if c != nil {
			result["cancel_code"] = c.ErrCode
		}
	}
	return callID
}

func runCallee(token string, result map[string]any) string {
	deadline := time.Now().Add(time.Duration(*timeoutSec) * time.Second)
	var callID string
	for time.Now().Before(deadline) {
		r, err := rtc("get_incoming_calls", token, map[string]any{})
		if err == nil && r.ErrCode == 0 {
			for _, c := range r.Data.Calls {
				if c.State == 2 {
					callID = c.CallID
					break
				}
			}
		}
		if callID != "" {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if callID == "" {
		result["error"] = "no incoming call"
		return ""
	}
	result["incoming_call"] = callID
	a, err := rtc("accept_call", token, map[string]any{"callID": callID, "deviceID": *device})
	if err != nil || a.ErrCode != 0 {
		result["accept_error"] = fmt.Sprintf("err=%v code=%d", err, a.ErrCode)
		return callID
	}
	result["accept_ok"] = true
	result["accept_state"] = a.Data.Call.State

	// 等主叫挂断；若通话结束事件没来，自己挂断
	deadline = time.Now().Add(time.Duration(*timeoutSec) * time.Second)
	for time.Now().Before(deadline) {
		if s := getState(token, callID); s >= 4 {
			result["final_state"] = s
			return callID
		}
		time.Sleep(500 * time.Millisecond)
	}
	e, _ := rtc("end_call", token, map[string]any{"callID": callID})
	if e != nil {
		result["end_code"] = e.ErrCode
		result["final_state"] = e.Data.Call.State
	}
	return callID
}

func fillResult(result map[string]any, recs []recordMsg) {
	result["record_count"] = len(recs)
	if len(recs) == 0 {
		all, texts := col.snapshot()
		result["all_record_count"] = len(all)
		result["text_count"] = texts
		return
	}
	r := recs[0]
	result["record"] = map[string]any{
		"serverMsgID": r.ServerMsgID, "clientMsgID": r.ClientMsgID, "seq": r.Seq,
		"contentType": r.ContentType, "sendID": r.SendID, "recvID": r.RecvID,
		"msgFrom": r.MsgFrom, "callID": r.Call.CallID, "callType": r.Call.CallType,
		"status": r.Call.Status, "duration": r.Call.Duration,
		"initiatorID": r.Call.InitiatorID, "receiverID": r.Call.ReceiverID,
		"receiverDeviceID": r.Call.ReceiverDeviceID, "callerDeviceID": r.Call.CallerDeviceID,
	}
	result["dup_in_session"] = len(recs)
}

func convLatest(token string) map[string]any {
	body := map[string]any{"userID": *userID, "pagination": map[string]any{"pageNumber": 1, "showNumber": 50}}
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", *apiAddr+"/conversation/get_sorted_conversation_list", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("token", token)
	req.Header.Set("operationID", opID("convlist"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	defer resp.Body.Close()
	var out struct {
		ErrCode int `json:"errCode"`
		Data    struct {
			Elems []struct {
				ConversationID string `json:"conversationID"`
				MsgInfo        struct {
					ServerMsgID string `json:"serverMsgID"`
					ContentType int32  `json:"contentType"`
					Content     string `json:"content"`
				} `json:"msgInfo"`
			} `json:"conversationElems"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return map[string]any{"error": err.Error()}
	}
	for _, e := range out.Data.Elems {
		if e.ConversationID == "si_"+*userID+"_"+*peer || e.ConversationID == "si_"+*peer+"_"+*userID {
			return map[string]any{"convID": e.ConversationID, "serverMsgID": e.MsgInfo.ServerMsgID,
				"contentType": e.MsgInfo.ContentType, "content": e.MsgInfo.Content}
		}
	}
	return map[string]any{"convID": "", "note": strconv.Itoa(len(out.Data.Elems)) + " conversations, no match"}
}
