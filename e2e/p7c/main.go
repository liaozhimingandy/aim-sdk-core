// p7cgroup 是 AIM P7-C 群通话端到端验收探针（真实 AIM Server + 真实 SDK Client）。
//
// 覆盖：创建群通话、多人邀请/接听、9 人上限、第 10 人被拒、最后一个名额并发争抢、
// 同账号多设备加入、成员主动退出、主持人结束、服务端状态回收、群通话记录消息入 IM。
//
// 媒体层使用平台替身（probeEngine，不做音视频）；真实音视频由
// test/cmd/groupcallprobe（pion + LiveKit）验证。
//
// 用法：
//
//	AIM_API / AIM_WS / AIM_GROUP / AIM_USERS="user1:token1,user2:token2,..." go run ./e2e/p7c
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"aim/aim-sdk-core/client"
	"aim/aim-sdk-core/rtc"
)

type runner struct {
	fail int
}

func (r *runner) step(name string, ok bool, detail string) {
	if ok {
		fmt.Printf("STEP PASS  %-24s %s\n", name, detail)
		return
	}
	r.fail++
	fmt.Printf("STEP FAIL  %-24s %s\n", name, detail)
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

type account struct {
	user  string
	token string
}

func parseUsers(raw string) ([]account, error) {
	out := make([]account, 0, 16)
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		i := strings.Index(part, ":")
		if i <= 0 || i == len(part)-1 {
			return nil, fmt.Errorf("bad user entry %q, want user:token", part)
		}
		out = append(out, account{user: part[:i], token: part[i+1:]})
	}
	if len(out) < 10 {
		return nil, fmt.Errorf("need >=10 accounts, got %d", len(out))
	}
	return out, nil
}

func newClient(tag, apiURL, wsURL, dataDir string) (*client.Client, error) {
	return client.NewClient(client.Config{
		SystemType:          "linux",
		PlatformID:          5,
		APIURL:              apiURL,
		WSURL:               wsURL,
		DataDir:             dataDir,
		LogLevel:            3,
		IsLogStandardOutput: false,
		LogFilePath:         filepath.Join(dataDir, "sdk.log"),
		DeviceID:            "p7c-" + tag,
		RTC:                 client.RTCSettings{Engine: newProbeEngine()},
	})
}

type recordSink struct {
	mu   sync.Mutex
	msgs []string
}

func (s *recordSink) add(m string) {
	s.mu.Lock()
	s.msgs = append(s.msgs, m)
	s.mu.Unlock()
}

func (s *recordSink) OnRecvNewMessage(message string)        { s.add(message) }
func (s *recordSink) OnRecvC2CReadReceipt(string)            {}
func (s *recordSink) OnNewRecvMessageRevoked(string)         {}
func (s *recordSink) OnRecvOfflineNewMessage(message string) { s.add(message) }
func (s *recordSink) OnMsgDeleted(string)                    {}
func (s *recordSink) OnRecvOnlineOnlyMessage(message string) { s.add(message) }

func (s *recordSink) findGroupCallRecord(groupID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.msgs {
		if !strings.Contains(m, groupID) {
			continue
		}
		if strings.Contains(m, `"contentType":123`) || strings.Contains(m, `"contentType":124`) ||
			strings.Contains(m, "callRecordElem") {
			return m
		}
	}
	return ""
}

func main() {
	apiURL := env("AIM_API", "http://127.0.0.1:10002")
	wsURL := env("AIM_WS", "ws://127.0.0.1:10001")
	groupID := os.Getenv("AIM_GROUP")
	usersRaw := os.Getenv("AIM_USERS")
	ctx := context.Background()
	r := &runner{}

	accounts, err := parseUsers(usersRaw)
	if err != nil || groupID == "" {
		fmt.Printf("CONFIG ERROR: group=%q users_err=%v\n", groupID, err)
		os.Exit(1)
	}

	root, err := os.MkdirTemp("", "p7c-e2e-")
	if err != nil {
		fmt.Printf("temp dir: %v\n", err)
		os.Exit(1)
	}
	defer os.RemoveAll(root)

	clients := make([]*client.Client, 0, len(accounts))
	defer func() {
		for _, c := range clients {
			_ = c.Close(ctx)
		}
	}()

	for i, acc := range accounts {
		c, nerr := newClient(fmt.Sprintf("u%02d", i+1), apiURL, wsURL, filepath.Join(root, fmt.Sprintf("u%02d", i+1)))
		if nerr != nil {
			r.step(fmt.Sprintf("client_%d_new", i+1), false, nerr.Error())
			os.Exit(1)
		}
		clients = append(clients, c)
		if serr := c.Start(ctx); serr != nil {
			r.step(fmt.Sprintf("client_%d_start", i+1), false, serr.Error())
			os.Exit(1)
		}
		if lerr := c.Login(ctx, acc.user, acc.token); lerr != nil {
			r.step(fmt.Sprintf("client_%d_login", i+1), false, lerr.Error())
			os.Exit(1)
		}
	}
	r.step("ten_clients_login", true, fmt.Sprintf("%d clients online", len(clients)))

	owner := clients[0]
	invitees := make([]string, 0, len(accounts)-1)
	for _, acc := range accounts[1:] {
		invitees = append(invitees, acc.user)
	}

	// 1) 发起群语音通话（发起者计入名额）
	snap, serr := owner.RTC().StartGroupAudioCall(ctx, groupID, invitees...)
	if serr != nil || snap == nil {
		r.step("start_group_call", false, fmt.Sprint(serr))
		os.Exit(1)
	}
	r.step("start_group_call", snap.BusinessState == rtc.GroupCallStateActive,
		fmt.Sprintf("callID=%s state=%d participants=%d", snap.CallID, snap.BusinessState, len(snap.Participants)))
	callID := snap.CallID

	// 2) 被邀请者接听（接听不占名额）
	acceptFail := 0
	for i := 1; i < len(clients); i++ {
		if _, aerr := clients[i].RTC().AcceptGroupCall(ctx, callID); aerr != nil {
			acceptFail++
		}
	}
	r.step("accept_invited", acceptFail == 0, fmt.Sprintf("accept_fail=%d", acceptFail))

	// 3) 发起者 + 8 位成员加入媒体，占满 9 个名额
	joinOK := 0
	if _, jerr := owner.RTC().JoinGroupCall(ctx, callID); jerr == nil {
		joinOK++
	}
	for i := 1; i <= 8; i++ {
		if _, jerr := clients[i].RTC().JoinGroupCall(ctx, callID); jerr == nil {
			joinOK++
		}
	}
	r.step("join_nine_members", joinOK == 9, fmt.Sprintf("joined=%d", joinOK))

	parts, perr := owner.RTC().GroupCallParticipants(ctx, callID)
	if perr != nil {
		r.step("participants_nine", false, perr.Error())
	} else {
		occ, uniq := occupied(parts)
		r.step("participants_nine", occ == 9 && uniq == 9,
			fmt.Sprintf("occupied=%d users=%d total=%d", occ, uniq, len(parts)))
	}

	// 4) 第 10 人必须被服务端拒绝
	_, tenthErr := clients[9].RTC().JoinGroupCall(ctx, callID)
	full := errors.Is(tenthErr, rtc.ErrGroupCallFull) || (tenthErr != nil && strings.Contains(tenthErr.Error(), "full"))
	r.step("tenth_rejected", tenthErr != nil && full, fmt.Sprintf("err=%v", tenthErr))

	// 5) 释放一个名额后，两人并发争抢最后一个名额：只能一人成功
	if _, lerr := clients[8].RTC().LeaveGroupCall(ctx, callID, "race-setup"); lerr != nil {
		r.step("leave_for_race", false, lerr.Error())
	} else {
		r.step("leave_for_race", true, "slot released by member 9")
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for _, idx := range []int{8, 9} {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, jerr := clients[i].RTC().JoinGroupCall(ctx, callID); jerr == nil {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}(idx)
	}
	wg.Wait()
	r.step("race_last_slot", wins == 1, fmt.Sprintf("winners=%d", wins))
	parts, _ = owner.RTC().GroupCallParticipants(ctx, callID)
	occ, _ := occupied(parts)
	r.step("participants_after_race", occ == 9, fmt.Sprintf("occupied=%d", occ))

	// 6) 同账号第二个设备加入不能突破上限
	dev2, derr := newClient("dev2", apiURL, wsURL, filepath.Join(root, "dev2"))
	if derr == nil {
		clients = append(clients, dev2)
		_ = dev2.Start(ctx)
		if lerr := dev2.Login(ctx, accounts[8].user, accounts[8].token); lerr == nil {
			_, jerr := dev2.RTC().JoinGroupCall(ctx, callID)
			parts, _ = owner.RTC().GroupCallParticipants(ctx, callID)
			occ, uniq := occupied(parts)
			// 满员时服务端必须拒绝；即使允许（该用户已在通话中），也不能把名额算成 10 人。
			r.step("same_account_second_device", occ <= 9 && uniq <= 9,
				fmt.Sprintf("join_err=%v occupied=%d users=%d", jerr, occ, uniq))
		} else {
			r.step("same_account_second_device", false, "login: "+lerr.Error())
		}
	} else {
		r.step("same_account_second_device", false, derr.Error())
	}

	// 7) 群通话记录消息必须由服务端生成并进入 IM 消息体系
	sink := &recordSink{}
	owner.IM().SetMessageListener(sink)
	time.Sleep(500 * time.Millisecond)

	// 8) 主持人结束通话
	endSnap, eerr := owner.RTC().EndGroupCall(ctx, callID, "e2e done")
	r.step("end_group_call", eerr == nil && endSnap != nil && endSnap.BusinessState == rtc.GroupCallStateEnded,
		fmt.Sprintf("err=%v state=%v", eerr, snapState(endSnap)))

	// 9) 其他成员按服务端权威状态看到已结束
	time.Sleep(2 * time.Second)
	viewSnap, verr := clients[9].RTC().GetGroupCallState(ctx, callID)
	r.step("state_after_end", verr == nil && viewSnap != nil && viewSnap.BusinessState == rtc.GroupCallStateEnded,
		fmt.Sprintf("err=%v state=%v", verr, snapState(viewSnap)))

	record := ""
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && record == "" {
		record = sink.findGroupCallRecord(groupID)
		if record == "" {
			time.Sleep(500 * time.Millisecond)
		}
	}
	r.step("group_call_record_msg", record != "", truncate(record, 220))

	// 10) 结束后 IM 群消息仍可投递（群通话不长期占用 IM 通道）
	text := fmt.Sprintf("p7c-group-after-call-%d", time.Now().UnixNano())
	msg := fmt.Sprintf(`{"clientMsgID":"p7c-call-%d","sessionType":2,"contentType":101,"textElem":{"content":%q}}`,
		time.Now().UnixNano(), text)
	msgID, serr2 := owner.IM().SendMessage(ctx, msg, "", groupID)
	r.step("im_group_send_after_call", serr2 == nil && msgID != "" && msgID != "null",
		"err="+errText(serr2))

	fmt.Printf("E2E RESULT fail=%d\n", r.fail)
	if r.fail > 0 {
		os.Exit(1)
	}
}

func snapState(s *rtc.GroupCallSnapshot) int16 {
	if s == nil {
		return -1
	}
	return int16(s.BusinessState)
}

// occupied 统计真正占名额的成员数与去重后的用户数：
// 只有 Joined/Disconnected 占名额，Invited/Accepted 等不占。
func occupied(parts []rtc.GroupParticipant) (slots int, users int) {
	seen := map[string]bool{}
	for _, p := range parts {
		if !p.State.OccupiesSlot() {
			continue
		}
		slots++
		seen[p.UserID] = true
	}
	return slots, len(seen)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
