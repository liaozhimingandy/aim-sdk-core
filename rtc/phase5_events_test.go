package rtc

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestTokenExpiringDelay(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	// 剩余 600s，提前 60s → 540s 后触发
	d, ok := tokenExpiringDelay(now.Add(600*time.Second), now, 60*time.Second)
	if !ok || d != 540*time.Second {
		t.Fatalf("600s ttl: delay=%v ok=%v", d, ok)
	}
	// 剩余 30s，提前 60s → 在剩余一半 15s 触发，保证早于过期
	d, ok = tokenExpiringDelay(now.Add(30*time.Second), now, 60*time.Second)
	if !ok || d != 15*time.Second {
		t.Fatalf("short ttl: delay=%v ok=%v", d, ok)
	}
	// 已过期 / 无效
	if _, ok := tokenExpiringDelay(now, now, 60*time.Second); ok {
		t.Fatal("expired token should not schedule event")
	}
	if _, ok := tokenExpiringDelay(time.Time{}, now, 60*time.Second); ok {
		t.Fatal("zero expiry should not schedule event")
	}
	// lead 为 0 使用默认 60s
	d, ok = tokenExpiringDelay(now.Add(600*time.Second), now, 0)
	if !ok || d != 540*time.Second {
		t.Fatalf("default lead: delay=%v ok=%v", d, ok)
	}
}

func TestSingleManagerMediaFailedEvent(t *testing.T) {
	sig := newFakeSignaling()
	eng := &fakeEngine{state: MediaDisconnected}
	m := NewManager(sig, eng, "dev1")
	var mu sync.Mutex
	var failed []Event
	unsub := m.Events().OnAny(func(e Event) {
		mu.Lock()
		if e.Type == EventMediaFailed {
			failed = append(failed, e)
		}
		mu.Unlock()
	})
	defer unsub()
	if _, err := m.StartCall(context.Background(), "bob", CallTypeAudio); err != nil {
		t.Fatalf("start call: %v", err)
	}
	waitFor(t, func() bool {
		snap := m.GetActiveCall()
		return snap != nil && snap.State == StateConnected
	})
	eng.mu.Lock()
	h := eng.handler
	eng.mu.Unlock()
	h(EngineEvent{Kind: "failed", Reason: "reconnect failed"})
	mu.Lock()
	defer mu.Unlock()
	if len(failed) != 1 || failed[0].MediaState != MediaFailed || failed[0].Reason != "reconnect failed" {
		t.Fatalf("media failed events: %+v", failed)
	}
	// 媒体失败不得改写业务状态
	if snap := m.GetActiveCall(); snap == nil || snap.State != StateConnected {
		t.Fatalf("business state must stay connected after media.failed: %+v", snap)
	}
}

func TestGroupManagerMediaFailedEvent(t *testing.T) {
	sig := newGroupFakeSignaling()
	eng := &groupFakeEngine{}
	owner, got, mu := newTestGroupManager(t, sig, eng, "devA1", "initiator")
	ctx := context.Background()
	snap, err := owner.StartGroupAudioCall(ctx, "group-1")
	if err != nil {
		t.Fatal(err)
	}
	eng.fire(EngineEvent{Kind: "failed", Reason: "reconnect failed"})
	if !hasGroupEvent(got, mu, EventGroupMediaFailed) {
		t.Fatal("missing group.media.failed event")
	}
	after := owner.GetGroupCall(snap.CallID)
	if after.BusinessState != GroupCallStateActive || after.MediaState != MediaFailed {
		t.Fatalf("snapshot after media failed: %+v", after)
	}
	waitFor(t, func() bool {
		sig.mu.Lock()
		defer sig.mu.Unlock()
		return len(sig.reports) >= 1 && sig.reports[0] == ConnectionStateDisconnected
	})
}

func TestGroupManagerTokenExpiringEvent(t *testing.T) {
	sig := newGroupFakeSignaling()
	eng := &groupFakeEngine{}
	owner, got, mu := newTestGroupManager(t, sig, eng, "devA1", "initiator")
	snap, err := owner.StartGroupAudioCall(context.Background(), "group-1")
	if err != nil {
		t.Fatal(err)
	}
	short := &JoinToken{
		CallID: snap.CallID, Token: "jwt-short", Identity: "gc_init",
		ExpiresAt: time.Now().Unix() + 2,
	}
	owner.mu.Lock()
	owner.tokenLead = 50 * time.Millisecond
	owner.mu.Unlock()
	gc := owner.localOf(snap.CallID)
	gc.mu.Lock()
	gc.join = short
	gc.mu.Unlock()
	owner.watchTokenExpiry(gc, short)
	waitFor(t, func() bool {
		return hasGroupEvent(got, mu, EventGroupTokenExpiring)
	})
	mu.Lock()
	defer mu.Unlock()
	for _, e := range *got {
		if e.Type == EventGroupTokenExpiring {
			if e.TokenExpiresAt != short.ExpiresAt || e.CallID != snap.CallID {
				t.Fatalf("unexpected token expiring event: %+v", e)
			}
			return
		}
	}
	t.Fatal("token expiring event missing")
}
