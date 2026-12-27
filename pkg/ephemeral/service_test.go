package ephemeral

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"sync"
	"testing"
	"time"
)

// ---------- 测试替身 ----------

type fakeRemote struct {
	mu sync.Mutex

	readCalls   int
	statusCalls int
	policyGets  int
	policySets  int
	openCalls   int

	readIDs [][]string

	readErr   error
	statusErr error
	policyErr error

	// readResult / statusResult 是服务端返回的快照
	readResult   map[string]*LifecycleSnapshot
	statusResult map[string]*LifecycleSnapshot
	serverMs     int64

	policy *Policy

	openResult *ViewOnceOpenResult
	openErr    error

	views []ViewOnceEntry
}

func (f *fakeRemote) GetPolicy(ctx context.Context, conversationID string) (*Policy, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.policyGets++
	if f.policyErr != nil {
		return nil, 0, f.policyErr
	}
	if f.policy == nil {
		return &Policy{ConversationID: conversationID, Mode: ModeNone}, f.serverMs, nil
	}
	return f.policy, f.serverMs, nil
}

func (f *fakeRemote) SetPolicy(ctx context.Context, conversationID, mode string, durationSeconds int32) (*Policy, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.policySets++
	f.policy = &Policy{ConversationID: conversationID, Mode: mode, DurationSeconds: durationSeconds, PolicyVersion: 2}
	return f.policy, f.serverMs, nil
}

func (f *fakeRemote) Read(ctx context.Context, conversationID string, messageIDs []string) (map[string]*LifecycleSnapshot, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.readCalls++
	f.readIDs = append(f.readIDs, append([]string(nil), messageIDs...))
	if f.readErr != nil {
		return nil, 0, f.readErr
	}
	return f.readResult, f.serverMs, nil
}

func (f *fakeRemote) GetStatus(ctx context.Context, conversationID string, messageIDs []string) (map[string]*LifecycleSnapshot, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statusCalls++
	if f.statusErr != nil {
		return nil, 0, f.statusErr
	}
	return f.statusResult, f.serverMs, nil
}

func (f *fakeRemote) OpenViewOnce(ctx context.Context, conversationID, messageID string) (*ViewOnceOpenResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.openCalls++
	if f.openErr != nil {
		return nil, f.openErr
	}
	if f.openResult != nil {
		return f.openResult, nil
	}
	return &ViewOnceOpenResult{MessageID: messageID, ConversationID: conversationID,
		Content: `{"sourcePicture":{"url":"https://example/x.jpg"}}`, OpenedAtMs: 1, ExpiresAtMs: 60001}, nil
}

func (f *fakeRemote) ViewOnceStatus(ctx context.Context, conversationID, messageID string) ([]ViewOnceEntry, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.views, f.serverMs, nil
}

func (f *fakeRemote) counts() (read, status, open int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.readCalls, f.statusCalls, f.openCalls
}

type recordAdapter struct {
	mu     sync.Mutex
	bodies []string
	medias []string
	snaps  map[string]*LifecycleSnapshot
	err    error
}

func (a *recordAdapter) PurgeMessageBody(ctx context.Context, conversationID, messageID string, snap *LifecycleSnapshot) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.err != nil {
		return a.err
	}
	a.bodies = append(a.bodies, messageID)
	if a.snaps == nil {
		a.snaps = map[string]*LifecycleSnapshot{}
	}
	a.snaps[messageID] = snap
	return nil
}

func (a *recordAdapter) PurgeMessageMedia(ctx context.Context, conversationID, messageID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.medias = append(a.medias, messageID)
	return nil
}

func (a *recordAdapter) purged() (bodies, medias []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.bodies...), append([]string(nil), a.medias...)
}

type captureListener struct {
	mu     sync.Mutex
	events []Event
}

func (l *captureListener) OnEphemeralEvent(s string) {
	var e Event
	if err := json.Unmarshal([]byte(s), &e); err != nil {
		return
	}
	l.mu.Lock()
	l.events = append(l.events, e)
	l.mu.Unlock()
}

func (l *captureListener) byType(t string) []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]Event, 0, len(l.events))
	for _, e := range l.events {
		if e.Type == t {
			out = append(out, e)
		}
	}
	return out
}

func (l *captureListener) reset() {
	l.mu.Lock()
	l.events = nil
	l.mu.Unlock()
}

// ---------- 脚手架 ----------

type harness struct {
	svc      *Service
	remote   *fakeRemote
	adapter  *recordAdapter
	listener *captureListener
	now      time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{
		remote:   &fakeRemote{},
		adapter:  &recordAdapter{},
		listener: &captureListener{},
		now:      time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC),
	}
	h.svc = NewService(Options{
		Client:      h.remote,
		Store:       NewMemoryStore(),
		Adapter:     h.adapter,
		Listener:    func() Listener { return h.listener },
		LoginUserID: "me",
		NowFn:       func() time.Time { return h.now },
	})
	return h
}

func (h *harness) apply(t *testing.T, conversationID, messageID string, snap map[string]any) {
	t.Helper()
	ex := ""
	if snap != nil {
		b, err := json.Marshal(map[string]any{"lifecycle": snap})
		if err != nil {
			t.Fatal(err)
		}
		ex = string(b)
	}
	h.svc.ApplyMessages(context.Background(), []MessageRef{{
		ConversationID: conversationID, MessageID: messageID, ContentType: 102, Ex: ex,
	}})
}

// ---------- 模型接入 ----------

func TestApplyMessagesIgnoresNormalMessages(t *testing.T) {
	h := newHarness(t)
	h.apply(t, "si_a_b", "m1", nil) // 没有 ex
	h.apply(t, "si_a_b", "m2", map[string]any{"other": 1})

	if rec, _ := h.svc.Store().GetLifecycle(context.Background(), "m1"); rec != nil {
		t.Fatal("normal message must not create lifecycle index")
	}
	if len(h.listener.events) != 0 {
		t.Fatalf("normal message must not emit events: %+v", h.listener.events)
	}
}

func TestApplyMessagesStartsCountdownAndIsIdempotent(t *testing.T) {
	h := newHarness(t)
	expire := h.now.Add(86400 * time.Second).Format(time.RFC3339Nano)
	h.apply(t, "si_a_b", "m1", map[string]any{
		"mode": "after_send", "duration_seconds": 86400, "policy_version": 1,
		"status": "active", "expire_at": expire,
	})

	rec, err := h.svc.Store().GetLifecycle(context.Background(), "m1")
	if err != nil || rec == nil {
		t.Fatalf("record = %+v, %v", rec, err)
	}
	if rec.ExpireAtMs == 0 || rec.Status != StatusActive {
		t.Fatalf("record not indexed correctly: %+v", rec)
	}
	started := h.listener.byType(EventLifecycleStarted)
	if len(started) != 1 {
		t.Fatalf("expected 1 started event, got %d", len(started))
	}
	if started[0].ExpireAtMs != rec.ExpireAtMs {
		t.Fatalf("event expire_at = %d, want %d", started[0].ExpireAtMs, rec.ExpireAtMs)
	}

	// 重复同步（分页/重连/多设备）不能再触发一次开始计时
	h.apply(t, "si_a_b", "m1", map[string]any{
		"mode": "after_send", "duration_seconds": 86400, "status": "active", "expire_at": expire,
	})
	if got := len(h.listener.byType(EventLifecycleStarted)); got != 1 {
		t.Fatalf("duplicate sync emitted %d started events", got)
	}
}

func TestApplyMessagesPendingForAfterRead(t *testing.T) {
	h := newHarness(t)
	h.apply(t, "si_a_b", "m1", map[string]any{"mode": "after_read", "duration_seconds": 30, "status": "active"})
	if got := len(h.listener.byType(EventLifecyclePending)); got != 1 {
		t.Fatalf("expected pending event, got %d", got)
	}
	if got := len(h.listener.byType(EventLifecycleStarted)); got != 0 {
		t.Fatal("未读的 after_read 不应开始计时")
	}
}

func TestApplyMessagesKeepsKnownExpireAt(t *testing.T) {
	h := newHarness(t)
	expire := h.now.Add(30 * time.Second).Format(time.RFC3339Nano)
	h.apply(t, "si_a_b", "m1", map[string]any{"mode": "after_read", "duration_seconds": 30, "expire_at": expire})
	before, _ := h.svc.Store().GetLifecycle(context.Background(), "m1")

	// 历史分页拿回来的旧快照（expire_at 为 null）不能把本地已开始的倒计时打回去
	h.apply(t, "si_a_b", "m1", map[string]any{"mode": "after_read", "duration_seconds": 30})
	after, _ := h.svc.Store().GetLifecycle(context.Background(), "m1")
	if after.ExpireAtMs != before.ExpireAtMs {
		t.Fatalf("expire_at regressed: %d -> %d", before.ExpireAtMs, after.ExpireAtMs)
	}
}

// ---------- 阅读上报 ----------

func TestReportReadFiltersAndDeduplicates(t *testing.T) {
	h := newHarness(t)
	h.apply(t, "si_a_b", "normal", nil)
	h.apply(t, "si_a_b", "send", map[string]any{"mode": "after_send", "duration_seconds": 86400,
		"expire_at": h.now.Add(time.Hour).Format(time.RFC3339Nano)})
	h.apply(t, "si_a_b", "read1", map[string]any{"mode": "after_read", "duration_seconds": 30})

	h.remote.readResult = map[string]*LifecycleSnapshot{
		"read1": {Mode: ModeAfterRead, DurationSeconds: 30, Status: StatusActive,
			ExpireAt: LifecycleTime{Time: h.now.Add(30 * time.Second)}},
	}
	if err := h.svc.ReportRead(context.Background(), "si_a_b", []string{"normal", "send", "read1"}); err != nil {
		t.Fatal(err)
	}
	read, _, _ := h.remote.counts()
	if read != 1 {
		t.Fatalf("read calls = %d, want 1", read)
	}
	if len(h.remote.readIDs[0]) != 1 || h.remote.readIDs[0][0] != "read1" {
		t.Fatalf("only after_read should be reported, got %v", h.remote.readIDs[0])
	}
	rec, _ := h.svc.Store().GetLifecycle(context.Background(), "read1")
	if rec.ExpireAtMs == 0 {
		t.Fatal("server authoritative expire_at not applied")
	}
	// after_send 的那条在 ApplyMessages 阶段已经发过 started，这里再 +1
	if got := len(h.listener.byType(EventLifecycleStarted)); got != 2 {
		t.Fatalf("started events = %d, want 2", got)
	}

	// 再调一次：本地已经记录 read_at，不允许再发请求
	if err := h.svc.ReportRead(context.Background(), "si_a_b", []string{"read1"}); err != nil {
		t.Fatal(err)
	}
	if read2, _, _ := h.remote.counts(); read2 != 1 {
		t.Fatalf("duplicate report hit server: %d", read2)
	}
}

func TestReportReadRetriesAfterFailure(t *testing.T) {
	h := newHarness(t)
	h.apply(t, "si_a_b", "m1", map[string]any{"mode": "after_read", "duration_seconds": 30})
	h.remote.readErr = errors.New("network down")
	if err := h.svc.ReportRead(context.Background(), "si_a_b", []string{"m1"}); err == nil {
		t.Fatal("expected error")
	}

	h.remote.readErr = nil
	h.remote.readResult = map[string]*LifecycleSnapshot{
		"m1": {Mode: ModeAfterRead, DurationSeconds: 30, Status: StatusActive,
			ExpireAt: LifecycleTime{Time: h.now.Add(30 * time.Second)}},
	}
	if _, err := h.svc.SweepOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	read, _, _ := h.remote.counts()
	if read != 2 {
		t.Fatalf("retry did not happen, read calls = %d", read)
	}
	rec, _ := h.svc.Store().GetLifecycle(context.Background(), "m1")
	if rec.ExpireAtMs == 0 {
		t.Fatal("retry result not applied")
	}
}

// ---------- 通知 ----------

func TestNotificationReadStartedOutOfOrderIgnored(t *testing.T) {
	h := newHarness(t)
	h.apply(t, "si_a_b", "m1", map[string]any{"mode": "after_read", "duration_seconds": 30})
	rec, _ := h.svc.Store().GetLifecycle(context.Background(), "m1")
	rec.UpdatedAtMs = h.now.UnixMilli()
	_ = h.svc.Store().UpsertLifecycle(context.Background(), rec)
	h.listener.reset()

	err := h.svc.OnNotification(context.Background(), &NotificationTips{
		Type: "read_started", ConversationID: "si_a_b", MessageIDs: []string{"m1"},
		ExpireAtMs:  h.now.Add(30 * time.Second).UnixMilli(),
		EventTimeMs: h.now.Add(-time.Minute).UnixMilli(), // 更旧的事件
	})
	if err != nil {
		t.Fatal(err)
	}
	after, _ := h.svc.Store().GetLifecycle(context.Background(), "m1")
	if after.ExpireAtMs != 0 {
		t.Fatalf("stale read_started must be ignored, expire=%d", after.ExpireAtMs)
	}
}

func TestNotificationMessageExpiredPurgesOnce(t *testing.T) {
	h := newHarness(t)
	h.apply(t, "si_a_b", "m1", map[string]any{"mode": "after_send", "duration_seconds": 86400,
		"expire_at": h.now.Add(time.Hour).Format(time.RFC3339Nano)})
	h.listener.reset()

	tips := &NotificationTips{Type: "message_expired", ConversationID: "si_a_b",
		MessageIDs: []string{"m1"}, Status: StatusPurged, EventTimeMs: h.now.UnixMilli()}
	if err := h.svc.OnNotification(context.Background(), tips); err != nil {
		t.Fatal(err)
	}
	bodies, medias := h.adapter.purged()
	if len(bodies) != 1 || bodies[0] != "m1" || len(medias) != 1 {
		t.Fatalf("purge not executed: bodies=%v medias=%v", bodies, medias)
	}
	rec, _ := h.svc.Store().GetLifecycle(context.Background(), "m1")
	if !rec.Purged || rec.Status != StatusPurged {
		t.Fatalf("record not marked purged: %+v", rec)
	}
	if got := len(h.listener.byType(EventLifecyclePurged)); got != 1 {
		t.Fatalf("purged events = %d, want 1", got)
	}

	// 重复投递不能再触发清理与事件
	if err := h.svc.OnNotification(context.Background(), tips); err != nil {
		t.Fatal(err)
	}
	bodies, _ = h.adapter.purged()
	if len(bodies) != 1 {
		t.Fatalf("duplicate notification re-purged: %v", bodies)
	}
	if got := len(h.listener.byType(EventLifecyclePurged)); got != 1 {
		t.Fatalf("duplicate purged events = %d", got)
	}
}

func TestNotificationPolicyUpdatedCachesPolicy(t *testing.T) {
	h := newHarness(t)
	if err := h.svc.OnNotification(context.Background(), &NotificationTips{
		Type: "policy_updated", ConversationID: "sg_1", Mode: ModeAfterSend,
		DurationSeconds: 604800, PolicyVersion: 4, OperatorUserID: "peer", EventTimeMs: h.now.UnixMilli(),
	}); err != nil {
		t.Fatal(err)
	}
	p, err := h.svc.Store().GetPolicy(context.Background(), "sg_1")
	if err != nil || p == nil || p.PolicyVersion != 4 || p.DurationSeconds != 604800 {
		t.Fatalf("policy cache = %+v, %v", p, err)
	}
	if got := len(h.listener.byType(EventPolicyUpdated)); got != 1 {
		t.Fatalf("policy.updated events = %d", got)
	}
}

// ---------- 后台清理 ----------

func TestSweepWithoutServerKeepsLocalBody(t *testing.T) {
	h := newHarness(t)
	expire := h.now.Add(-time.Minute)
	h.apply(t, "si_a_b", "m1", map[string]any{"mode": "after_send", "duration_seconds": 86400,
		"expire_at": expire.Format(time.RFC3339Nano)})
	h.listener.reset()

	h.remote.statusErr = errors.New("offline")
	if _, err := h.svc.SweepOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if bodies, _ := h.adapter.purged(); len(bodies) != 0 {
		t.Fatalf("offline sweep must not delete local body: %v", bodies)
	}
	if got := len(h.listener.byType(EventLifecycleExpired)); got != 1 {
		t.Fatalf("expected expired display event, got %d", got)
	}
	rec, _ := h.svc.Store().GetLifecycle(context.Background(), "m1")
	if rec.Purged {
		t.Fatal("local clock must not masquerade as server purge")
	}
}

func TestSweepWithServerPurgedClearsLocal(t *testing.T) {
	h := newHarness(t)
	expire := h.now.Add(-time.Minute)
	h.apply(t, "si_a_b", "m1", map[string]any{"mode": "after_send", "duration_seconds": 86400,
		"expire_at": expire.Format(time.RFC3339Nano)})
	h.remote.statusResult = map[string]*LifecycleSnapshot{
		"m1": {Mode: ModeAfterSend, DurationSeconds: 86400, Status: StatusPurged,
			ExpireAt: LifecycleTime{Time: expire}},
	}
	if _, err := h.svc.SweepOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if bodies, medias := h.adapter.purged(); len(bodies) != 1 || len(medias) != 1 {
		t.Fatalf("purge not executed: bodies=%v medias=%v", bodies, medias)
	}
	rec, _ := h.svc.Store().GetLifecycle(context.Background(), "m1")
	if !rec.Purged {
		t.Fatal("record should be purged")
	}
}

func TestSweepExpiringWindow(t *testing.T) {
	h := newHarness(t)
	h.apply(t, "si_a_b", "m1", map[string]any{"mode": "after_send", "duration_seconds": 86400,
		"expire_at": h.now.Add(5 * time.Second).Format(time.RFC3339Nano)})
	h.listener.reset()
	h.remote.statusErr = errors.New("offline")
	if _, err := h.svc.SweepOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	// 还没到期，ListDue 不会返回它 —— 这里验证的是「本地时钟不会提前清正文」
	if bodies, _ := h.adapter.purged(); len(bodies) != 0 {
		t.Fatalf("not-due message purged: %v", bodies)
	}
}

// ---------- 一次性查看 ----------

func TestOpenViewOnceSuccessThenRejected(t *testing.T) {
	h := newHarness(t)
	h.apply(t, "si_a_b", "vo", map[string]any{"mode": "view_once", "view_once": true, "status": "active"})

	res, err := h.svc.OpenViewOnce(context.Background(), "si_a_b", "vo")
	if err != nil {
		t.Fatal(err)
	}
	if res.Content == "" || res.SenderView {
		t.Fatalf("unexpected result: %+v", res)
	}
	rec, _ := h.svc.Store().GetLifecycle(context.Background(), "vo")
	if !rec.Consumed {
		t.Fatal("consumed flag not set")
	}
	if got := len(h.listener.byType(EventViewOnceOpened)); got != 1 {
		t.Fatalf("opened events = %d", got)
	}

	countBefore, _, _ := h.remote.counts()
	if _, err := h.svc.OpenViewOnce(context.Background(), "si_a_b", "vo"); !errors.Is(err, ErrAlreadyConsumed) {
		t.Fatalf("second open should be rejected locally, got %v", err)
	}
	countAfter, _, _ := h.remote.counts()
	if countAfter != countBefore {
		t.Fatal("已消费的消息不应再打服务端")
	}

	state, _ := h.svc.GetMessageExpiration(context.Background(), "si_a_b", "vo")
	if state.State != StateConsumed || state.AllowView {
		t.Fatalf("state = %+v", state)
	}
}

func TestOpenViewOnceRemoteRejection(t *testing.T) {
	h := newHarness(t)
	h.apply(t, "si_a_b", "vo", map[string]any{"mode": "view_once", "view_once": true, "status": "active"})
	h.remote.openErr = errors.New("NoPermissionError: view-once media has already been opened")

	if _, err := h.svc.OpenViewOnce(context.Background(), "si_a_b", "vo"); err == nil {
		t.Fatal("expected error")
	}
	rec, _ := h.svc.Store().GetLifecycle(context.Background(), "vo")
	if !rec.Consumed {
		t.Fatal("failed open must mark consumed so it cannot be retried into a fake success")
	}
	if got := len(h.listener.byType(EventViewOnceRejected)); got != 1 {
		t.Fatalf("rejected events = %d", got)
	}
}

func TestOpenViewOnceConcurrentClick(t *testing.T) {
	h := newHarness(t)
	h.apply(t, "si_a_b", "vo", map[string]any{"mode": "view_once", "view_once": true, "status": "active"})

	var wg sync.WaitGroup
	var mu sync.Mutex
	var success, rejected int
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := h.svc.OpenViewOnce(context.Background(), "si_a_b", "vo")
			mu.Lock()
			if err == nil {
				success++
			} else {
				rejected++
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("success = %d, want exactly 1 (一次性额度不能被并发浪费)", success)
	}
	if _, _, open := h.remote.counts(); open != 1 {
		t.Fatalf("server open calls = %d, want 1", open)
	}
}

func TestGetViewOnceStatus(t *testing.T) {
	h := newHarness(t)
	h.apply(t, "si_a_b", "vo", map[string]any{"mode": "view_once", "view_once": true, "status": "active"})
	h.remote.views = []ViewOnceEntry{{
		MessageID: "vo", ConversationID: "si_a_b", UserID: "me", AccessStatus: "opened",
		OpenedAt: LifecycleTime{Time: h.now}, ExpiresAt: LifecycleTime{Time: h.now.Add(time.Minute)},
	}}
	st, err := h.svc.GetViewOnceStatus(context.Background(), "si_a_b", "vo")
	if err != nil {
		t.Fatal(err)
	}
	if !st.Opened || st.AllowView {
		t.Fatalf("status = %+v", st)
	}
	if st.OpenedAtMs == 0 || st.ExpiresAtMs == 0 {
		t.Fatalf("timestamps missing: %+v", st)
	}
}

// staleFirstReadStore 让第一次 GetLifecycle 返回"尚未消费"的旧快照。
// 用来稳定复现这类窗口：调用方读到的还是未消费状态，但在它拿到 inflight 所有权之前，
// 前一个并发请求已经完成并写入了 consumed。
type staleFirstReadStore struct {
	*MemoryStore
	once sync.Once
}

func (s *staleFirstReadStore) GetLifecycle(ctx context.Context, messageID string) (*Record, error) {
	rec, err := s.MemoryStore.GetLifecycle(ctx, messageID)
	stale := false
	s.once.Do(func() { stale = true })
	if stale && rec != nil {
		cp := *rec
		cp.Consumed = false
		return &cp, nil
	}
	return rec, err
}

// TestOpenViewOnceRechecksStateAfterAcquire 锁住"拿到 inflight 所有权后必须复检本地状态"
// 这条不变量：否则并发窗口里会多打一次 open_view_once，白吃一次性额度。
func TestOpenViewOnceRechecksStateAfterAcquire(t *testing.T) {
	store := &staleFirstReadStore{MemoryStore: NewMemoryStore()}
	remote := &fakeRemote{}
	svc := NewService(Options{
		Client:      remote,
		Store:       store,
		LoginUserID: "me",
		NowFn:       func() time.Time { return time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC) },
	})
	// 底层记录已经是"已消费"，第一次读取会被替换成旧快照（未消费）。
	if err := store.MemoryStore.UpsertLifecycle(context.Background(), &Record{
		MessageID: "vo", ConversationID: "si_a_b", Mode: ModeViewOnce, ViewOnce: true,
		Status: StatusActive, Consumed: true, UpdatedAtMs: 1000,
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.OpenViewOnce(context.Background(), "si_a_b", "vo"); !errors.Is(err, ErrAlreadyConsumed) {
		t.Fatalf("err = %v, want ErrAlreadyConsumed", err)
	}
	if _, _, open := remote.counts(); open != 0 {
		t.Fatalf("server open calls = %d, want 0 (已消费的消息不得再打服务端)", open)
	}
}

// ---------- 策略 ----------

func TestPolicyGetAndCacheFallback(t *testing.T) {
	h := newHarness(t)
	h.remote.policy = &Policy{ConversationID: "si_a_b", Mode: ModeAfterRead, DurationSeconds: 30, PolicyVersion: 3}
	p, err := h.svc.GetPolicy(context.Background(), "si_a_b")
	if err != nil {
		t.Fatal(err)
	}
	if p.Mode != ModeAfterRead || p.PolicyVersion != 3 || p.FromCache {
		t.Fatalf("policy = %+v", p)
	}
	if cached, _ := h.svc.Store().GetPolicy(context.Background(), "si_a_b"); cached == nil || cached.PolicyVersion != 3 {
		t.Fatalf("policy not cached: %+v", cached)
	}

	// 断网时回落到缓存
	h.remote.policyErr = errors.New("offline")
	p2, err := h.svc.GetPolicy(context.Background(), "si_a_b")
	if err != nil {
		t.Fatal(err)
	}
	if !p2.FromCache || p2.PolicyVersion != 3 {
		t.Fatalf("fallback policy = %+v", p2)
	}

	// 完全没缓存且断网 -> 返回错误，不能编一个策略出来
	if _, err := h.svc.GetPolicy(context.Background(), "si_other"); err == nil {
		t.Fatal("expected error when no cache and offline")
	}
}

func TestSetPolicyValidation(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.SetPolicy(context.Background(), "sg_1", ModeViewOnce, 0); err == nil {
		t.Fatal("view_once must not be accepted as conversation policy")
	}
	if _, err := h.svc.SetPolicy(context.Background(), "sg_1", ModeAfterRead, 86400); err == nil {
		t.Fatal("invalid duration must be rejected locally")
	}
	p, err := h.svc.SetPolicy(context.Background(), "sg_1", ModeAfterSend, 86400)
	if err != nil {
		t.Fatal(err)
	}
	if p.Mode != ModeAfterSend || p.PolicyVersion != 2 {
		t.Fatalf("policy = %+v", p)
	}
	if got := len(h.listener.byType(EventPolicyUpdated)); got != 1 {
		t.Fatalf("policy events = %d", got)
	}
}

// ---------- 生命周期视图 / 稳定性 ----------

func TestGetMessageExpirationForNormalMessage(t *testing.T) {
	h := newHarness(t)
	out, err := h.svc.GetMessageExpiration(context.Background(), "si_a_b", "unknown")
	if err != nil {
		t.Fatal(err)
	}
	if out.State != StateNormal || !out.AllowView {
		t.Fatalf("normal message view = %+v", out)
	}
}

func TestReconcileAppliesServerTruth(t *testing.T) {
	h := newHarness(t)
	h.apply(t, "si_a_b", "m1", map[string]any{"mode": "after_send", "duration_seconds": 86400,
		"expire_at": h.now.Add(-time.Minute).Format(time.RFC3339Nano)})
	h.remote.statusResult = map[string]*LifecycleSnapshot{
		"m1": {Mode: ModeAfterSend, DurationSeconds: 86400, Status: StatusPurged},
	}
	if err := h.svc.Reconcile(context.Background(), "si_a_b", []string{"m1"}); err != nil {
		t.Fatal(err)
	}
	if bodies, _ := h.adapter.purged(); len(bodies) != 1 {
		t.Fatalf("reconcile should purge server-confirmed messages: %v", bodies)
	}
}

func TestStartStopDoesNotLeakGoroutines(t *testing.T) {
	h := newHarness(t)
	before := runtime.NumGoroutine()
	h.svc.Start(context.Background())
	h.svc.Start(context.Background()) // 重复 Start 不应开第二个循环
	h.svc.Stop()
	h.svc.Stop() // 幂等

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if runtime.NumGoroutine() <= before {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("goroutines leaked: before=%d after=%d", before, runtime.NumGoroutine())
}

func TestStopIsNoopWithoutStart(t *testing.T) {
	h := newHarness(t)
	h.svc.Stop()
}

func TestConcurrentApplyAndReport(t *testing.T) {
	h := newHarness(t)
	h.remote.readResult = map[string]*LifecycleSnapshot{
		"m1": {Mode: ModeAfterRead, DurationSeconds: 30, Status: StatusActive,
			ExpireAt: LifecycleTime{Time: h.now.Add(30 * time.Second)}},
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			h.apply(t, "si_a_b", "m1", map[string]any{"mode": "after_read", "duration_seconds": 30})
		}()
		go func() {
			defer wg.Done()
			_ = h.svc.ReportRead(context.Background(), "si_a_b", []string{"m1"})
		}()
	}
	wg.Wait()
	if rec, _ := h.svc.Store().GetLifecycle(context.Background(), "m1"); rec == nil {
		t.Fatal("record lost under concurrency")
	}
}
