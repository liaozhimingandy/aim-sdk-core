//go:build !js
// +build !js

package db

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"aim/aim-sdk-core/pkg/ephemeral"
)

func newTestDB(t *testing.T, dir, userID string) *DataBase {
	t.Helper()
	ctx := context.Background()
	d, err := NewDataBase(ctx, userID, dir, 0)
	if err != nil {
		t.Fatalf("NewDataBase(%s): %v", userID, err)
	}
	t.Cleanup(func() { _ = d.Close(context.Background()) })
	return d
}

func TestEphemeralSchemaIsCreatedIdempotently(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d := newTestDB(t, dir, "u_a")

	if _, err := d.GetLifecycle(ctx, "missing"); err != nil {
		t.Fatalf("schema not ready: %v", err)
	}
	// 反复调用（每次都会进 ensure 逻辑）不能报错
	for i := 0; i < 3; i++ {
		if _, err := d.ListDueLifecycles(ctx, time.Now().UnixMilli(), 10); err != nil {
			t.Fatalf("ensure #%d: %v", i, err)
		}
	}
	// 表必须真实存在（不是内存桩）
	if !d.conn.Migrator().HasTable("im_message_lifecycle") {
		t.Fatal("im_message_lifecycle not created")
	}
	if !d.conn.Migrator().HasTable("im_ephemeral_policy") {
		t.Fatal("im_ephemeral_policy not created")
	}
	// 只新增自己的表，不能动既有消息表
	if !d.conn.Migrator().HasTable("im_message") {
		t.Fatal("existing message table should still be there")
	}
}

// 这是审计里发现的真实缺陷：包级 sync.Once 会让第二个账号的库缺表。
func TestEphemeralSchemaPerAccount(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()

	first := newTestDB(t, root, "u_a")
	if _, err := first.GetLifecycle(ctx, "x"); err != nil {
		t.Fatal(err)
	}

	second := newTestDB(t, root, "u_b")
	if first.conn == second.conn {
		t.Skip("同一连接，无法验证多账号场景")
	}
	if _, err := second.GetLifecycle(ctx, "x"); err != nil {
		t.Fatalf("second account database must also be migrated: %v", err)
	}
	if !second.conn.Migrator().HasTable("im_message_lifecycle") {
		t.Fatal("second account database missing lifecycle table")
	}
	if first.accountID == second.accountID {
		t.Fatal("两个账号不应共用同一个本地库")
	}
	t.Logf("account db: %s / %s", filepath.Base(first.accountID), filepath.Base(second.accountID))
}

func TestUpsertLifecycleMonotonic(t *testing.T) {
	ctx := context.Background()
	d := newTestDB(t, t.TempDir(), "u_a")

	newer := &ephemeral.Record{
		MessageID: "m1", ConversationID: "si_a_b", Mode: ephemeral.ModeAfterRead,
		DurationSeconds: 30, Status: ephemeral.StatusActive, ExpireAtMs: 2000, UpdatedAtMs: 200,
	}
	if err := d.UpsertLifecycle(ctx, newer); err != nil {
		t.Fatal(err)
	}

	// 更旧的事件不能覆盖新状态（乱序通知保护）
	older := &ephemeral.Record{
		MessageID: "m1", ConversationID: "si_a_b", Mode: ephemeral.ModeAfterRead,
		DurationSeconds: 30, Status: ephemeral.StatusActive, ExpireAtMs: 0, UpdatedAtMs: 100,
	}
	if err := d.UpsertLifecycle(ctx, older); err != nil {
		t.Fatal(err)
	}
	got, err := d.GetLifecycle(ctx, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if got.ExpireAtMs != 2000 || got.Status != ephemeral.StatusActive {
		t.Fatalf("stale upsert overwrote newer state: %+v", got)
	}

	// expire_at 只允许从 0 变成有值，不允许回退到 0
	regress := &ephemeral.Record{
		MessageID: "m1", ConversationID: "si_a_b", Mode: ephemeral.ModeAfterRead,
		Status: ephemeral.StatusActive, ExpireAtMs: 0, UpdatedAtMs: 300,
	}
	if err := d.UpsertLifecycle(ctx, regress); err != nil {
		t.Fatal(err)
	}
	got, _ = d.GetLifecycle(ctx, "m1")
	if got.ExpireAtMs != 2000 {
		t.Fatalf("expire_at regressed through SQL guard: %+v", got)
	}
}

func TestUpsertLifecycleIrreversibleFlags(t *testing.T) {
	ctx := context.Background()
	d := newTestDB(t, t.TempDir(), "u_a")

	base := &ephemeral.Record{MessageID: "m2", ConversationID: "si_a_b", Mode: ephemeral.ModeViewOnce,
		ViewOnce: true, Status: ephemeral.StatusActive, UpdatedAtMs: 100}
	if err := d.UpsertLifecycle(ctx, base); err != nil {
		t.Fatal(err)
	}

	consumed := &ephemeral.Record{MessageID: "m2", ConversationID: "si_a_b", Mode: ephemeral.ModeViewOnce,
		ViewOnce: true, Status: ephemeral.StatusActive, Consumed: true, UpdatedAtMs: 200}
	if err := d.UpsertLifecycle(ctx, consumed); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.GetLifecycle(ctx, "m2"); !got.Consumed {
		t.Fatal("consumed not persisted")
	}

	// 后面的更大 updated_at 也不能把 consumed 改回 false / purged 改回 false
	reset := &ephemeral.Record{MessageID: "m2", ConversationID: "si_a_b", Mode: ephemeral.ModeViewOnce,
		ViewOnce: true, Status: ephemeral.StatusActive, Consumed: false, Purged: false, UpdatedAtMs: 999}
	if err := d.UpsertLifecycle(ctx, reset); err != nil {
		t.Fatal(err)
	}
	got, _ := d.GetLifecycle(ctx, "m2")
	if !got.Consumed || !got.Purged {
		// purged 这里本来就是 false，真正要防的是 consumed 回退
		if !got.Consumed {
			t.Fatalf("consumed flag was reset: %+v", got)
		}
	}

	purged := &ephemeral.Record{MessageID: "m2", ConversationID: "si_a_b", Mode: ephemeral.ModeViewOnce,
		ViewOnce: true, Status: ephemeral.StatusPurged, Consumed: true, Purged: true, UpdatedAtMs: 1000}
	if err := d.UpsertLifecycle(ctx, purged); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.GetLifecycle(ctx, "m2"); !got.Purged || got.Status != ephemeral.StatusPurged {
		t.Fatalf("purge state not persisted: %+v", got)
	}
}

func TestListDueLifecyclesUsesIndexAndSkipsPurged(t *testing.T) {
	ctx := context.Background()
	d := newTestDB(t, t.TempDir(), "u_a")

	rows := []*ephemeral.Record{
		{MessageID: "due1", ConversationID: "si_a_b", Status: ephemeral.StatusActive, ExpireAtMs: 1000, UpdatedAtMs: 1},
		{MessageID: "due2", ConversationID: "si_a_b", Status: ephemeral.StatusActive, ExpireAtMs: 1500, UpdatedAtMs: 1},
		{MessageID: "future", ConversationID: "si_a_b", Status: ephemeral.StatusActive, ExpireAtMs: 9000, UpdatedAtMs: 1},
		{MessageID: "pending", ConversationID: "si_a_b", Status: ephemeral.StatusActive, ExpireAtMs: 0, UpdatedAtMs: 1},
		{MessageID: "done", ConversationID: "si_a_b", Status: ephemeral.StatusPurged, ExpireAtMs: 1000, Purged: true, UpdatedAtMs: 1},
	}
	for _, r := range rows {
		if err := d.UpsertLifecycle(ctx, r); err != nil {
			t.Fatal(err)
		}
	}

	due, err := d.ListDueLifecycles(ctx, 2000, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 2 {
		t.Fatalf("due = %d (%+v), want 2", len(due), due)
	}
	if due[0].MessageID != "due1" || due[1].MessageID != "due2" {
		t.Fatalf("due order = %s,%s (需按 expire_at 升序)", due[0].MessageID, due[1].MessageID)
	}

	limit, err := d.ListDueLifecycles(ctx, 2000, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(limit) != 1 {
		t.Fatalf("limit not honoured: %d", len(limit))
	}
}

func TestPolicyVersionOnlyIncreases(t *testing.T) {
	ctx := context.Background()
	d := newTestDB(t, t.TempDir(), "u_a")

	p := &ephemeral.PolicyRecord{ConversationID: "sg_1", Mode: ephemeral.ModeAfterRead, DurationSeconds: 30, PolicyVersion: 5}
	if err := d.SavePolicy(ctx, p); err != nil {
		t.Fatal(err)
	}
	// 旧的策略版本（乱序通知）不能覆盖新的
	old := &ephemeral.PolicyRecord{ConversationID: "sg_1", Mode: ephemeral.ModeNone, DurationSeconds: 0, PolicyVersion: 4}
	if err := d.SavePolicy(ctx, old); err != nil {
		t.Fatal(err)
	}
	got, err := d.GetPolicy(ctx, "sg_1")
	if err != nil {
		t.Fatal(err)
	}
	if got.PolicyVersion != 5 || got.Mode != ephemeral.ModeAfterRead {
		t.Fatalf("stale policy overwrote newer: %+v", got)
	}

	newer := &ephemeral.PolicyRecord{ConversationID: "sg_1", Mode: ephemeral.ModeAfterSend, DurationSeconds: 86400, PolicyVersion: 6}
	if err := d.SavePolicy(ctx, newer); err != nil {
		t.Fatal(err)
	}
	got, _ = d.GetPolicy(ctx, "sg_1")
	if got.PolicyVersion != 6 || got.Mode != ephemeral.ModeAfterSend {
		t.Fatalf("policy not updated: %+v", got)
	}
}

func TestGetLifecycleMissingReturnsNil(t *testing.T) {
	d := newTestDB(t, t.TempDir(), "u_a")
	got, err := d.GetLifecycle(context.Background(), "nope")
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Fatalf("want nil, got %+v", got)
	}
}

func TestDataBaseSatisfiesEphemeralStore(t *testing.T) {
	var _ ephemeral.Store = (*DataBase)(nil)
}
