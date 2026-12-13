package interaction

import (
	"context"
	"testing"
	"time"
)

func TestNotifyRespDuplicateDoesNotHoldLock(t *testing.T) {
	u := NewWsRespAsyn()
	incr, ch := u.AddCh("u1")

	first := GeneralWsResp{MsgIncr: incr, ErrCode: 0}
	if err := u.NotifyResp(context.Background(), first); err != nil {
		t.Fatalf("first response: %v", err)
	}
	select {
	case got := <-ch:
		if got.MsgIncr != incr {
			t.Fatalf("unexpected response: %+v", got)
		}
	default:
		t.Fatal("first response was not delivered")
	}

	// The channel is empty again, so a duplicate can be delivered. Fill it,
	// then send one more duplicate. The extra send must fail fast instead of
	// spinning while holding wsMutex.
	dup := GeneralWsResp{MsgIncr: incr, ErrCode: 0}
	if err := u.NotifyResp(context.Background(), dup); err != nil {
		t.Fatalf("second response: %v", err)
	}
	if err := u.NotifyResp(context.Background(), dup); err == nil {
		t.Fatal("expected duplicate response to be rejected")
	}

	done := make(chan struct{})
	go func() {
		u.DelCh(incr)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("DelCh blocked; NotifyResp held the lock")
	}
}

func TestNotifyRespUnknownRequest(t *testing.T) {
	u := NewWsRespAsyn()
	if err := u.NotifyResp(context.Background(), GeneralWsResp{MsgIncr: "missing"}); err == nil {
		t.Fatal("expected missing request to be rejected")
	}
}
