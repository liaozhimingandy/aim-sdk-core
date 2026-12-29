package conversation_msg

import (
	"testing"

	"aim/aim-sdk-core/pkg/constant"
)

func TestGetLostSeqListWithLimitLengthBoundsWorkAndDirection(t *testing.T) {
	minSeq := int64(1)
	maxSeq := int64(1_000_000_000)
	have := []int64{1, 2, 5}
	limit := constant.PullMsgNumForReadDiffusion

	rev := getLostSeqListWithLimitLength(minSeq, maxSeq, have, true)
	if len(rev) != limit {
		t.Fatalf("reverse len=%d, want %d", len(rev), limit)
	}
	if rev[0] != 3 || rev[1] != 4 || rev[2] != 6 {
		t.Fatalf("reverse prefix = %v, want [3 4 6 ...]", rev[:3])
	}

	fwd := getLostSeqListWithLimitLength(minSeq, maxSeq, have, false)
	if len(fwd) != limit {
		t.Fatalf("forward len=%d, want %d", len(fwd), limit)
	}
	if fwd[len(fwd)-1] != maxSeq || fwd[len(fwd)-2] != maxSeq-1 {
		t.Fatalf("forward tail = %v, want ending %d,%d", fwd[len(fwd)-2:], maxSeq-1, maxSeq)
	}
}

func TestGetLostSeqListWithLimitLengthSmallRangeUnchanged(t *testing.T) {
	got := getLostSeqListWithLimitLength(1, 6, []int64{2, 4, 5}, true)
	want := []int64{1, 3, 6}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if got2 := getLostSeqListWithLimitLength(10, 5, nil, true); got2 != nil {
		t.Fatalf("invalid range should return nil, got %v", got2)
	}
}