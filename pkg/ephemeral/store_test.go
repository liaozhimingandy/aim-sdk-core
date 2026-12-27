package ephemeral

import (
	"context"
	"sync"
	"testing"
)

func TestMemoryStoreUpsertMonotonicAndIrreversible(t *testing.T) {
	ctx := context.Background()
	s := NewMemoryStore()

	base := &Record{MessageID: "m1", ConversationID: "si_a_b", Mode: ModeAfterSend,
		DurationSeconds: 86400, Status: StatusActive, ExpireAtMs: 1000, UpdatedAtMs: 10}
	if err := s.UpsertLifecycle(ctx, base); err != nil {
		t.Fatal(err)
	}

	// 更旧的事件不能覆盖现状
	older := *base
	older.ExpireAtMs = 1
	older.UpdatedAtMs = 5
	if err := s.UpsertLifecycle(ctx, &older); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetLifecycle(ctx, "m1")
	if got.ExpireAtMs != 1000 {
		t.Fatalf("stale event must be ignored, expire=%d", got.ExpireAtMs)
	}

	// 已清除是不可逆状态
	purged := *base
	purged.Purged = true
	purged.Status = StatusPurged
	purged.UpdatedAtMs = 20
	if err := s.UpsertLifecycle(ctx, &purged); err != nil {
		t.Fatal(err)
	}
	// 之后即使来一条更新的 active 事件，也不能把 purged 打回去
	revive := *base
	revive.UpdatedAtMs = 30
	revive.Status = StatusActive
	if err := s.UpsertLifecycle(ctx, &revive); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetLifecycle(ctx, "m1")
	if !got.Purged || got.Status != StatusPurged {
		t.Fatalf("purged must stay irreversible: %+v", got)
	}

	// 已消费同理
	consumed := *base
	consumed.MessageID = "m2"
	consumed.Mode = ModeViewOnce
	consumed.ViewOnce = true
	consumed.UpdatedAtMs = 1
	if err := s.UpsertLifecycle(ctx, &consumed); err != nil {
		t.Fatal(err)
	}
	consumed.Consumed = true
	consumed.UpdatedAtMs = 2
	if err := s.UpsertLifecycle(ctx, &consumed); err != nil {
		t.Fatal(err)
	}
	clear := consumed
	clear.Consumed = false
	clear.UpdatedAtMs = 3
	if err := s.UpsertLifecycle(ctx, &clear); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetLifecycle(ctx, "m2")
	if !got.Consumed {
		t.Fatal("consumed must stay irreversible")
	}
}

func TestMemoryStoreDueList(t *testing.T) {
	ctx := context.Background()
	s := NewMemoryStore()
	_ = s.UpsertLifecycle(ctx, &Record{MessageID: "a", ConversationID: "c", Status: StatusActive, ExpireAtMs: 100})
	_ = s.UpsertLifecycle(ctx, &Record{MessageID: "b", ConversationID: "c", Status: StatusActive, ExpireAtMs: 200})
	_ = s.UpsertLifecycle(ctx, &Record{MessageID: "c", ConversationID: "c", Status: StatusActive, ExpireAtMs: 50, Purged: true})

	due, err := s.ListDueLifecycles(ctx, 150, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 1 || due[0].MessageID != "a" {
		t.Fatalf("due = %+v", due)
	}
}

func TestMemoryStorePolicyAndConcurrency(t *testing.T) {
	ctx := context.Background()
	s := NewMemoryStore()
	if err := s.SavePolicy(ctx, &PolicyRecord{ConversationID: "c", Mode: ModeAfterRead, DurationSeconds: 30, PolicyVersion: 2}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetPolicy(ctx, "c")
	if err != nil || got.PolicyVersion != 2 {
		t.Fatalf("policy = %+v, %v", got, err)
	}
	if missing, err := s.GetPolicy(ctx, "nope"); err != nil || missing != nil {
		t.Fatalf("missing policy = %+v, %v", missing, err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			_ = s.UpsertLifecycle(ctx, &Record{MessageID: "same", ConversationID: "c", Status: StatusActive, UpdatedAtMs: int64(i)})
		}(i)
		go func() {
			defer wg.Done()
			_, _ = s.ListDueLifecycles(ctx, 1<<40, 10)
		}()
	}
	wg.Wait()
	if got, _ := s.GetLifecycle(ctx, "same"); got == nil {
		t.Fatal("record lost under concurrency")
	}
}
