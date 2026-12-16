package interaction

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestRedactURLToken(t *testing.T) {
	got := redactURLToken("ws://127.0.0.1:10001/ws?sendID=u1&token=secret&platformID=1")
	if got == "" || strings.Contains(got, "secret") || !strings.Contains(got, "token=%2A%2A%2A") {
		t.Fatalf("token was not redacted: %s", got)
	}
}

func TestStopSendFailsQueuedRequests(t *testing.T) {
	mgr := &LongConnMgr{
		ctx:        context.Background(),
		send:       make(chan Message, 1),
		sendClosed: make(chan struct{}),
		Syncer:     NewWsRespAsyn(),
	}
	message := Message{Resp: make(chan *GeneralWsResp, 1)}
	mgr.send <- message

	mgr.stopSend()

	select {
	case resp := <-message.Resp:
		if resp == nil || resp.ErrCode == 0 {
			t.Fatalf("queued request should fail after stopSend, got %+v", resp)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("queued request was not failed by stopSend")
	}

	select {
	case <-mgr.sendClosed:
	default:
		t.Fatal("sendClosed must be closed after stopSend")
	}
}
