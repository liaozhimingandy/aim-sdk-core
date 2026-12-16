// E2E 探针：用两个独立的统一 Client 打真实 AIM Server，覆盖 IM 收发、Token 共享、
// RTC 信令发起/接听/结束、Client Close 隔离，以及旧 aim_sdk 全局状态与新 Client 的共存。
// 用法（真实地址与账号由环境变量提供，禁止硬编码 token）：
//
//	AIM_API=http://127.0.0.1:10002 AIM_WS=ws://127.0.0.1:10001 \
//	AIM_USER_A=... AIM_TOKEN_A=... AIM_USER_B=... AIM_TOKEN_B=... \
//	go run ./e2e/p7br
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"aim/aim-sdk-core/aim_sdk"
	"aim/aim-sdk-core/aim_sdk_callback"
	"aim/aim-sdk-core/client"
	"aim/aim-sdk-core/rtc"
)

// 旧 SDK 登录状态枚举：LogoutStatus=1 / Logging=2 / Logged=3（aim_sdk/userRelated.go 常量块）。
const loggedInStatus = 3

type runner struct {
	mu   sync.Mutex
	fail int
}

func (r *runner) step(name string, ok bool, detail string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ok {
		fmt.Printf("STEP PASS  %-34s %s\n", name, detail)
		return
	}
	r.fail++
	fmt.Printf("STEP FAIL  %-34s %s\n", name, detail)
}

type msgSink struct {
	ch chan string
}

func (s *msgSink) push(m string) {
	select {
	case s.ch <- m:
	default:
	}
}

func (s *msgSink) OnRecvNewMessage(message string)        { s.push(message) }
func (s *msgSink) OnRecvC2CReadReceipt(string)            {}
func (s *msgSink) OnNewRecvMessageRevoked(string)         {}
func (s *msgSink) OnRecvOfflineNewMessage(message string) { s.push(message) }
func (s *msgSink) OnMsgDeleted(string)                    {}
func (s *msgSink) OnRecvOnlineOnlyMessage(message string) { s.push(message) }

var _ aim_sdk_callback.OnAdvancedMsgListener = (*msgSink)(nil)

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func newClient(tag, apiURL, wsURL, dataDir string) (*client.Client, error) {
	return client.NewClient(client.Config{
		SystemType:          "linux",
		PlatformID:          5,
		APIURL:              apiURL,
		WSURL:               wsURL,
		DataDir:             dataDir,
		LogLevel:            4,
		IsLogStandardOutput: false,
		LogFilePath:         filepath.Join(dataDir, "sdk.log"),
		DeviceID:            "p7br-e2e-" + tag,
		// RTC 媒体引擎由平台注入；探针用无音视频的平台替身，真实媒体由 rtcprobe 验证。
		RTC: client.RTCSettings{Engine: newProbeEngine()},
	})
}

func waitMessage(ch chan string, want string, timeout time.Duration) string {
	deadline := time.After(timeout)
	for {
		select {
		case got := <-ch:
			if want == "" || strings.Contains(got, want) {
				return got
			}
		case <-deadline:
			return ""
		}
	}
}

func main() {
	apiURL := env("AIM_API", "http://127.0.0.1:10002")
	wsURL := env("AIM_WS", "ws://127.0.0.1:10001")
	userA := os.Getenv("AIM_USER_A")
	tokenA := os.Getenv("AIM_TOKEN_A")
	userB := os.Getenv("AIM_USER_B")
	tokenB := os.Getenv("AIM_TOKEN_B")
	if userA == "" || tokenA == "" || userB == "" || tokenB == "" {
		fmt.Println("E2E ABORT: 缺少 AIM_USER_A/AIM_TOKEN_A/AIM_USER_B/AIM_TOKEN_B 环境变量")
		os.Exit(2)
	}
	fmt.Printf("E2E TARGET api=%s ws=%s userA=%s userB=%s\n", apiURL, wsURL, userA, userB)

	r := &runner{}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	root, err := os.MkdirTemp("", "p7br-e2e-")
	if err != nil {
		fmt.Printf("E2E ABORT: %v\n", err)
		os.Exit(2)
	}
	defer os.RemoveAll(root)

	a, err := newClient("a", apiURL, wsURL, filepath.Join(root, "a"))
	r.step("client_a_new", err == nil, errText(err))
	b, err := newClient("b", apiURL, wsURL, filepath.Join(root, "b"))
	r.step("client_b_new", err == nil, errText(err))
	if a == nil || b == nil {
		os.Exit(1)
	}

	r.step("client_a_start", a.Start(ctx) == nil, "state="+stateOf(a))
	r.step("client_b_start", b.Start(ctx) == nil, "state="+stateOf(b))

	// 1) 双 Client 并行登录，两个不同账号
	errA := a.Login(ctx, userA, tokenA)
	errB := b.Login(ctx, userB, tokenB)
	r.step("dual_login_a", errA == nil && a.UserID() == userA, errText(errA)+" userID="+a.UserID()+" status="+itoa(a.LoginStatus()))
	r.step("dual_login_b", errB == nil && b.UserID() == userB, errText(errB)+" userID="+b.UserID()+" status="+itoa(b.LoginStatus()))
	r.step("distinct_users", a.UserID() != b.UserID(), a.UserID()+" vs "+b.UserID())

	// 2) Token 共享与独立性：各自 Peek 应等于各自登录 token
	ta, tb := a.Token(), b.Token()
	r.step("token_isolation", ta == tokenA && tb == tokenB, "lenA="+itoa(len(ta))+" lenB="+itoa(len(tb)))
	r.step("token_unified_state", a.Auth().Peek() == a.Token(), "Client.Auth 与 Client.Token 同源")

	// 3) 旧 aim_sdk 全局状态与新 Client 共存（新 Client 不依赖包级 UserForSDK）
	legacyStatus := aim_sdk.GetLoginStatus("p7br-e2e-legacy")
	legacyUser := aim_sdk.GetLoginUserID()
	r.step("legacy_global_untouched", legacyUser == "" || legacyUser != userA, "legacyStatus="+itoa(legacyStatus)+" legacyUserID="+legacyUser)

	// 4) IM 发送与接收
	sink := &msgSink{ch: make(chan string, 8)}
	sinkA := &msgSink{ch: make(chan string, 8)}
	b.IM().SetMessageListener(sink)
	a.IM().SetMessageListener(sinkA)
	time.Sleep(500 * time.Millisecond)
	text := fmt.Sprintf("p7br-e2e-%d", time.Now().UnixNano())
	msgID, sendErr := a.IM().SendTextMessage(ctx, userB, text)
	// 旧 SDK 的 SendMessage 成功时返回 {"clientMsgID":...}，失败时可能返回字面量 "null"，
	// 因此 "null" 必须视为发送失败，不能只判断非空。
	r.step("im_send_text", sendErr == nil && msgID != "" && msgID != "null", errText(sendErr)+" msgID="+msgID)
	recv := waitMessage(sink.ch, text, 30*time.Second)
	r.step("im_recv_text", strings.Contains(recv, text), "recvLen="+itoa(len(recv)))

	// 5) RTC 信令：发起 → 接听 → 结束（本轮只验证信令与通话状态机，媒体连接由平台引擎负责）
	call, callErr := a.RTC().StartCall(ctx, userB, rtc.CallTypeAudio)
	r.step("rtc_start_call", callErr == nil && call != nil, errText(callErr))
	if call != nil {
		callID := call.CallID
		var incoming *rtc.ServerCall
		for i := 0; i < 20 && incoming == nil; i++ {
			list, lerr := b.RTC().IncomingCalls(ctx)
			if lerr == nil {
				for _, item := range list {
					if item.CallID == callID {
						incoming = item
					}
				}
			}
			if incoming == nil {
				time.Sleep(1 * time.Second)
			}
		}
		r.step("rtc_incoming_visible", incoming != nil, "callID="+callID)
		if incoming != nil {
			snapB, aerr := b.RTC().AcceptCall(ctx, callID)
			r.step("rtc_accept_call", aerr == nil && snapB != nil, errText(aerr))
			if snapB != nil {
				st, gerr := a.RTC().GetCallState(ctx, callID)
				r.step("rtc_state_after_accept", gerr == nil && st != nil, errText(gerr))
				_, eerr := a.RTC().EndCall(ctx, callID, "p7br-e2e-end")
				r.step("rtc_end_call", eerr == nil, errText(eerr))
			}
		}
	}

	// 5b) RTC 结束后 IM 连接不受影响：B 仍在线，A 仍能收到 B 的私聊消息。
	textAfterRTC := text + "-after-rtc"
	_, errAfterRTC := b.IM().SendTextMessage(ctx, userA, textAfterRTC)
	r.step("im_after_rtc_end_send", errAfterRTC == nil, errText(errAfterRTC))
	recvAfterRTC := waitMessage(sinkA.ch, textAfterRTC, 30*time.Second)
	r.step("im_after_rtc_end_recv", strings.Contains(recvAfterRTC, textAfterRTC), "recvLen="+itoa(len(recvAfterRTC)))

	// 6) Close 隔离：关闭 A 后 B 仍在线且可继续发送
	closeErr := a.Close(ctx)
	r.step("client_a_close", closeErr == nil, errText(closeErr)+" stateA="+stateOf(a))
	time.Sleep(500 * time.Millisecond)
	r.step("client_b_survives_close", b.LoginStatus() == loggedInStatus, "statusB="+itoa(b.LoginStatus()))
	text2 := text + "-after-close-a"
	_, err2 := b.IM().SendTextMessage(ctx, userA, text2)
	r.step("client_b_send_after_a_close", err2 == nil, errText(err2))

	_ = b.Close(ctx)
	fmt.Printf("E2E RESULT fail=%d\n", r.fail)
	if r.fail > 0 {
		os.Exit(1)
	}
}

func stateOf(c *client.Client) string {
	if c == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%v", c.State())
}

func errText(err error) string {
	if err == nil {
		return "ok"
	}
	return "err=" + err.Error()
}

func itoa(i int) string { return fmt.Sprintf("%d", i) }
