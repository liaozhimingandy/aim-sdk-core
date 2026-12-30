package interaction

import (
	"context"
	"testing"
	"time"
)

func TestHeartbeatForegroundIntervalAndJitter(t *testing.T) {
	mgr := &LongConnMgr{}
	if got := mgr.currentHeartbeatInterval(); got != heartbeatBaseInterval {
		t.Fatalf("foreground interval = %v, want %v", got, heartbeatBaseInterval)
	}
	minF := float64(heartbeatBaseInterval) * (1 - float64(heartbeatJitterPercent)/100.0)
	maxF := float64(heartbeatBaseInterval) * (1 + float64(heartbeatJitterPercent)/100.0)
	minDelay := time.Duration(minF)
	maxDelay := time.Duration(maxF)
	for i := 0; i < 1000; i++ {
		delay := mgr.nextHeartbeatDelay()
		if delay < minDelay-2*time.Millisecond || delay > maxDelay+2*time.Millisecond {
			t.Fatalf("jittered delay = %v, want within [%v, %v]", delay, minDelay, maxDelay)
		}
	}
}

func TestHeartbeatBackgroundGraceKeepsBaseInterval(t *testing.T) {
	mgr := &LongConnMgr{}
	mgr.SetBackground(true)
	if got := mgr.currentHeartbeatInterval(); got != heartbeatBaseInterval {
		t.Fatalf("background grace interval = %v, want %v", got, heartbeatBaseInterval)
	}
	for i := 0; i < heartbeatSuccessToUpgrade*3; i++ {
		mgr.onHeartbeatSuccess(context.Background())
	}
	if got := mgr.currentHeartbeatInterval(); got != heartbeatBaseInterval {
		t.Fatalf("interval escalated during background grace: %v", got)
	}
}

func TestHeartbeatBackgroundAdaptiveUpgradeAndFallback(t *testing.T) {
	mgr := &LongConnMgr{}
	mgr.SetBackground(true)
	mgr.mutex.Lock()
	mgr.backgroundSince = time.Now().Add(-heartbeatBackgroundGrace - time.Second)
	mgr.mutex.Unlock()

	wantIntervals := []time.Duration{
		180 * time.Second,
		240 * time.Second,
		300 * time.Second,
		300 * time.Second,
	}
	for level, want := range wantIntervals {
		for i := 0; i < heartbeatSuccessToUpgrade; i++ {
			mgr.onHeartbeatSuccess(context.Background())
		}
		if got := mgr.currentHeartbeatInterval(); got != want {
			t.Fatalf("after level %d upgrade interval = %v, want %v", level+1, got, want)
		}
	}

	mgr.onHeartbeatFailure()
	if got := mgr.currentHeartbeatInterval(); got != heartbeatBaseInterval {
		t.Fatalf("after failure interval = %v, want reset to %v", got, heartbeatBaseInterval)
	}

	// 失败后重新进入后台宽限期，即使连续成功也不立即升级。
	mgr.onHeartbeatSuccess(context.Background())
	mgr.onHeartbeatSuccess(context.Background())
	mgr.onHeartbeatSuccess(context.Background())
	if got := mgr.currentHeartbeatInterval(); got != heartbeatBaseInterval {
		t.Fatalf("after failure grace interval = %v, want %v", got, heartbeatBaseInterval)
	}

	mgr.SetBackground(false)
	mgr.mutex.Lock()
	mgr.heartbeatLevel = 2
	mgr.backgroundSince = time.Time{}
	mgr.mutex.Unlock()
	if got := mgr.currentHeartbeatInterval(); got != heartbeatBaseInterval {
		t.Fatalf("foreground interval = %v, want %v", got, heartbeatBaseInterval)
	}
}

func TestHeartbeatReconnectResetsBackgroundLevel(t *testing.T) {
	mgr := &LongConnMgr{pongCh: make(chan struct{}, 1), heartbeatWake: make(chan struct{}, 1)}
	mgr.SetBackground(true)
	mgr.mutex.Lock()
	mgr.backgroundSince = time.Now().Add(-heartbeatBackgroundGrace - time.Second)
	mgr.heartbeatLevel = 3
	mgr.heartbeatOK = 2
	mgr.mutex.Unlock()

	mgr.onConnectionEstablished()
	if got := mgr.currentHeartbeatInterval(); got != heartbeatBaseInterval {
		t.Fatalf("after reconnect interval = %v, want %v", got, heartbeatBaseInterval)
	}
	select {
	case <-mgr.heartbeatWake:
	default:
		t.Fatal("reconnect should wake heartbeat loop")
	}
}

func TestHeartbeatAckTimeoutCoversJitteredMaxInterval(t *testing.T) {
	maxF := float64(heartbeatMaxInterval) * (1 + float64(heartbeatJitterPercent)/100.0)
	maxJittered := time.Duration(maxF)
	if pongWait <= maxJittered+heartbeatAckTimeout {
		t.Fatalf("pongWait=%v must exceed max jittered interval (%v) + ack timeout (%v)", pongWait, maxJittered, heartbeatAckTimeout)
	}
}
