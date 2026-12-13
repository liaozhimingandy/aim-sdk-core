package interaction

import (
	"context"
	"errors"
	"testing"

	"github.com/aim-im/aim-core-sdk/v3/pkg/common"
	"github.com/aim-im/aim-protocol/sdkws"
)

func newSyncTestSyncer(pull func(context.Context, map[string][2]int64, int64) (*sdkws.PullMessageBySeqsResp, error)) (*MsgSyncer, chan common.Cmd2Value) {
	ch := make(chan common.Cmd2Value, 16)
	return &MsgSyncer{
		syncedMaxSeqs:  make(map[string]int64),
		conversationCh: ch,
		pullFn:         pull,
	}, ch
}

func pullBatch(seqs ...int64) *sdkws.PullMsgs {
	p := &sdkws.PullMsgs{}
	for _, seq := range seqs {
		p.Msgs = append(p.Msgs, &sdkws.MsgData{Seq: seq})
	}
	return p
}

// Server truncates a range by Num. The SDK must continue from the last received
// Seq until the server marks the range as ended.
func TestSyncAndTriggerMsgsLoopsUntilIsEnd(t *testing.T) {
	calls := 0
	pull := func(_ context.Context, seqMap map[string][2]int64, num int64) (*sdkws.PullMessageBySeqsResp, error) {
		calls++
		rng := seqMap["c1"]
		if calls == 1 {
			return &sdkws.PullMessageBySeqsResp{
				Msgs: map[string]*sdkws.PullMsgs{"c1": {Msgs: pullBatch(1, 2, 3, 4).Msgs, IsEnd: false}},
			}, nil
		}
		if rng[0] != 5 {
			t.Fatalf("second pull should start at 5, got %d", rng[0])
		}
		return &sdkws.PullMessageBySeqsResp{
			Msgs: map[string]*sdkws.PullMsgs{"c1": {Msgs: pullBatch(5, 6, 7, 8).Msgs, IsEnd: true}},
		}, nil
	}
	m, ch := newSyncTestSyncer(pull)
	if err := m.syncAndTriggerMsgs(context.Background(), map[string][2]int64{"c1": {1, 8}}, 4); err != nil {
		t.Fatalf("sync failed: %v", err)
	}
	if calls != 2 {
		t.Fatalf("want 2 pulls, got %d", calls)
	}
	if got, _ := m.getSyncedMaxSeq("c1"); got != 8 {
		t.Fatalf("want watermark 8, got %d", got)
	}
	for len(ch) > 0 {
		<-ch
	}
}

// If the local consumer rejects the batch, the watermark must not move.
func TestSyncAndTriggerMsgsKeepsWatermarkOnTriggerError(t *testing.T) {
	pull := func(context.Context, map[string][2]int64, int64) (*sdkws.PullMessageBySeqsResp, error) {
		return &sdkws.PullMessageBySeqsResp{
			Msgs: map[string]*sdkws.PullMsgs{"c1": {Msgs: pullBatch(1, 2).Msgs, IsEnd: true}},
		}, nil
	}
	m, _ := newSyncTestSyncer(pull)
	// A nil conversation channel makes TriggerCmdNewMsgCome fail immediately.
	m.conversationCh = nil
	if err := m.syncAndTriggerMsgs(context.Background(), map[string][2]int64{"c1": {1, 2}}, 2); err == nil {
		t.Fatal("expected trigger error")
	}
	if got, _ := m.getSyncedMaxSeq("c1"); got != 0 {
		t.Fatalf("watermark must not advance after trigger failure, got %d", got)
	}
}

func TestPushTriggerAndSyncKeepsWatermarkOnTriggerError(t *testing.T) {
	pull := func(context.Context, map[string][2]int64, int64) (*sdkws.PullMessageBySeqsResp, error) {
		return &sdkws.PullMessageBySeqsResp{}, nil
	}
	m, _ := newSyncTestSyncer(pull)
	err := m.pushTriggerAndSync(context.Background(), map[string]*sdkws.PullMsgs{
		"c1": {Msgs: pullBatch(1, 2).Msgs},
	}, func(context.Context, map[string]*sdkws.PullMsgs) error {
		return errors.New("local consumer rejected")
	})
	if err != nil {
		// The follow-up pull may fail too; the key assertion is the watermark.
		t.Logf("follow-up pull error (expected in this test): %v", err)
	}
	if got, _ := m.getSyncedMaxSeq("c1"); got != 0 {
		t.Fatalf("watermark advanced before local persistence, got %d", got)
	}
}

func TestAdvanceSyncedSeqByPullEmptyIsEndMovesToRangeEnd(t *testing.T) {
	m, _ := newSyncTestSyncer(nil)
	m.advanceSyncedSeqByPull(map[string][2]int64{"c1": {1, 10}}, nil,
		map[string]*sdkws.PullMsgs{"c1": {Msgs: nil, IsEnd: true}})
	if got, _ := m.getSyncedMaxSeq("c1"); got != 10 {
		t.Fatalf("empty IsEnd range should advance to 10, got %d", got)
	}
}
