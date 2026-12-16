package aim_sdk

import (
	"sync"
	"testing"

	"aim/aim-sdk-core/pkg/constant"
)

type stubDelegate struct {
	mu          sync.Mutex
	status      int
	user        string
	ok          bool
	statusCalls int
	userCalls   int
	sendCalls   int
	histCalls   int
	convCalls   int
	sendResult  string
	sendErr     error
}

func (s *stubDelegate) LoginStatus(string) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.statusCalls++
	return s.status, s.ok
}

func (s *stubDelegate) LoginUserID() (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.userCalls++
	return s.user, s.ok
}

func (s *stubDelegate) SendMessage(string, string, string, string, string, bool) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sendCalls++
	if !s.ok {
		return "", false, nil
	}
	if s.sendResult == "" {
		return `{"clientMsgID":"delegated"}`, true, s.sendErr
	}
	return s.sendResult, true, s.sendErr
}

func (s *stubDelegate) HistoryMessages(string, string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.histCalls++
	if !s.ok {
		return "", false, nil
	}
	return `{"messageList":[]}`, true, nil
}

func (s *stubDelegate) Conversations(string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.convCalls++
	if !s.ok {
		return "", false, nil
	}
	return `[]`, true, nil
}

func (s *stubDelegate) setOK(ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ok = ok
}

func (s *stubDelegate) calls() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusCalls, s.userCalls
}

// TestP7BRDelegateHookOptIn 验证委托钩子完全 opt-in：
// 未接入、委托拒绝、卸载后，旧 API 的返回值与未接入时一致。
func TestP7BRDelegateHookOptIn(t *testing.T) {
	prev := UserForSDK
	UserForSDK = NewLoginMgr()
	defer func() { UserForSDK = prev }()

	// 1) 未接入委托：遗留语义（新实例 loginStatus 为 0，未登录用户为空）。
	if got := GetLoginUserID(); got != "" {
		t.Fatalf("legacy userID before delegate = %q, want empty", got)
	}
	if got := GetLoginStatus("op-1"); got != 0 {
		t.Fatalf("legacy login status before delegate = %d, want 0", got)
	}

	// 2) 接入委托：旧 API 返回 Client 的状态与身份。
	d := &stubDelegate{status: 3, user: "u-from-client", ok: true}
	UserForSDK.SetDelegate(d)
	if got := GetLoginUserID(); got != "u-from-client" {
		t.Fatalf("delegated userID = %q", got)
	}
	if got := GetLoginStatus("op-1"); got != 3 {
		t.Fatalf("delegated login status = %d, want 3", got)
	}

	// 3) 委托拒绝接管：必须回退到遗留实现，而不是返回零值。
	d.setOK(false)
	if got := GetLoginUserID(); got != "" {
		t.Fatalf("fallback userID = %q, want empty legacy", got)
	}
	if got := GetLoginStatus("op-1"); got != 0 {
		t.Fatalf("fallback login status = %d, want legacy 0", got)
	}

	// 4) 卸载委托：回到遗留语义。
	d.setOK(true)
	UserForSDK.SetDelegate(nil)
	if got := GetLoginUserID(); got != "" {
		t.Fatalf("userID after detach = %q", got)
	}
	if got := GetLoginStatus("op-1"); got != 0 {
		t.Fatalf("login status after detach = %d", got)
	}

	// 5) SDK 未初始化时 nil 安全。
	UserForSDK = nil
	if got := GetLoginUserID(); got != "" {
		t.Fatalf("nil sdk userID = %q", got)
	}
	if got := GetLoginStatus("op-1"); got != constant.Uninitialized {
		t.Fatalf("nil sdk login status = %d, want %d", got, constant.Uninitialized)
	}
}

// TestP7BRDelegatePerInstance 验证委托挂在实例上而不是全局变量：
// 两个 LoginMgr 的委托互不影响。
func TestP7BRDelegatePerInstance(t *testing.T) {
	m1, m2 := NewLoginMgr(), NewLoginMgr()
	if m1.Delegate() != nil || m2.Delegate() != nil {
		t.Fatal("new manager should have no delegate")
	}
	d1 := &stubDelegate{status: 3, user: "u1", ok: true}
	d2 := &stubDelegate{status: 4, user: "u2", ok: true}
	m1.SetDelegate(d1)
	m2.SetDelegate(d2)
	if m1.Delegate() != d1 || m2.Delegate() != d2 {
		t.Fatal("delegate is not isolated per LoginMgr instance")
	}
	m1.SetDelegate(nil)
	if m1.Delegate() != nil || m2.Delegate() != d2 {
		t.Fatal("clearing m1 delegate should not affect m2")
	}
}

// delegateRecorder 记录遗留回调结果，用于验证委托分支。
type delegateRecorder struct {
	mu      sync.Mutex
	success int
	failed  int
	data    string
	code    int32
	msg     string
}

func (r *delegateRecorder) OnSuccess(data string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.success++
	r.data = data
}

func (r *delegateRecorder) OnError(errCode int32, errMsg string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failed++
	r.code = errCode
	r.msg = errMsg
}

func (r *delegateRecorder) OnProgress(int) {}

func (r *delegateRecorder) snapshot() (int, int, string, int32, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.success, r.failed, r.data, r.code, r.msg
}

// TestP7BRDelegateBusinessDispatch 验证业务 API（发送/历史/会话）在接入委托后
// 真正走统一 Client，而不是停留在旧包级实例；未接入或委托拒绝时回退旧实现。
func TestP7BRDelegateBusinessDispatch(t *testing.T) {
	prev := UserForSDK
	UserForSDK = NewLoginMgr()
	defer func() { UserForSDK = prev }()

	d := &stubDelegate{ok: true}
	UserForSDK.SetDelegate(d)

	rec := &delegateRecorder{}
	SendMessage(rec, "op-1", `{"clientMsgID":"m1","contentType":101}`, "u2", "", "{}", false)
	if s, f, data, _, _ := rec.snapshot(); s != 1 || f != 0 || data == "" {
		t.Fatalf("delegated SendMessage = success:%d failed:%d data:%q", s, f, data)
	}

	rec2 := &delegateRecorder{}
	GetAdvancedHistoryMessageList(rec2, "op-1", `{"conversationID":"si_a_b","count":10}`)
	if s, _, data, _, _ := rec2.snapshot(); s != 1 || data == "" {
		t.Fatalf("delegated history = success:%d data:%q", s, data)
	}

	rec3 := &delegateRecorder{}
	GetAllConversationList(rec3, "op-1")
	if s, _, data, _, _ := rec3.snapshot(); s != 1 || data == "" {
		t.Fatalf("delegated conversations = success:%d data:%q", s, data)
	}

	d.mu.Lock()
	send, hist, conv := d.sendCalls, d.histCalls, d.convCalls
	d.mu.Unlock()
	if send != 1 || hist != 1 || conv != 1 {
		t.Fatalf("delegate call counts = send:%d hist:%d conv:%d", send, hist, conv)
	}

	// 委托拒绝接管时不得静默成功：必须回退遗留实现（此处表现为未登录错误回调）。
	d.setOK(false)
	rec4 := &delegateRecorder{}
	SendMessage(rec4, "op-1", `{"clientMsgID":"m2","contentType":101}`, "u2", "", "{}", false)
	if s, f, _, _, _ := rec4.snapshot(); s != 0 || f != 1 {
		t.Fatalf("fallback SendMessage = success:%d failed:%d", s, f)
	}
}
