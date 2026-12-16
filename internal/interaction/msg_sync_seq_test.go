// Copyright © 2023 OpenIM SDK. All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package interaction

import (
	"sync"
	"testing"

	"github.com/aim-im/aim-protocol/sdkws"
)

func newTestSyncer() *MsgSyncer {
	return &MsgSyncer{syncedMaxSeqs: make(map[string]int64, 8)}
}

func pullMsgsOf(seqs ...int64) *sdkws.PullMsgs {
	res := &sdkws.PullMsgs{}
	for _, seq := range seqs {
		res.Msgs = append(res.Msgs, &sdkws.MsgData{Seq: seq})
	}
	return res
}

// 拉取结果完整时应推进到区间末尾。
func TestAdvanceSyncedSeqByPullFullRange(t *testing.T) {
	s := newTestSyncer()
	s.advanceSyncedSeqByPull(map[string][2]int64{"si_1": {11, 13}}, map[string]*sdkws.PullMsgs{
		"si_1": pullMsgsOf(11, 12, 13),
	}, nil)
	if got, _ := s.getSyncedMaxSeq("si_1"); got != 13 {
		t.Fatalf("want 13, got %d", got)
	}
}

// 服务端因单次条数限制截断返回时，水位只能推进到实际收到的最后一条，不能直接跳到区间末尾。
func TestAdvanceSyncedSeqByPullTruncated(t *testing.T) {
	s := newTestSyncer()
	s.advanceSyncedSeqByPull(map[string][2]int64{"si_1": {1, 100}}, map[string]*sdkws.PullMsgs{
		"si_1": pullMsgsOf(1, 2, 3, 4, 5),
	}, nil)
	if got, _ := s.getSyncedMaxSeq("si_1"); got != 5 {
		t.Fatalf("want 5, got %d", got)
	}
	// 下一轮从 6 开始继续补拉，不应跳过 6..100。
	if got, _ := s.getSyncedMaxSeq("si_1"); got+1 != 6 {
		t.Fatalf("next begin should be 6, got %d", got+1)
	}
}

// 一条消息都没收到时水位保持不变，避免误判为已同步。
func TestAdvanceSyncedSeqByPullEmpty(t *testing.T) {
	s := newTestSyncer()
	s.setSyncedMaxSeq("si_1", 7)
	s.advanceSyncedSeqByPull(map[string][2]int64{"si_1": {8, 20}}, map[string]*sdkws.PullMsgs{}, nil)
	if got, _ := s.getSyncedMaxSeq("si_1"); got != 7 {
		t.Fatalf("want 7, got %d", got)
	}
	// nil map value 不应 panic
	s.advanceSyncedSeqByPull(map[string][2]int64{"si_1": {8, 20}}, map[string]*sdkws.PullMsgs{"si_1": nil}, nil)
	if got, _ := s.getSyncedMaxSeq("si_1"); got != 7 {
		t.Fatalf("want 7 after nil value, got %d", got)
	}
}

// 普通消息为空时，通知消息的水位同样要推进，避免通知被反复拉取。
func TestAdvanceSyncedSeqByPullNotification(t *testing.T) {
	s := newTestSyncer()
	convID := "n_si_1"
	s.advanceSyncedSeqByPull(map[string][2]int64{convID: {21, 22}}, nil, map[string]*sdkws.PullMsgs{
		convID: pullMsgsOf(21, 22),
	})
	if got, _ := s.getSyncedMaxSeq(convID); got != 22 {
		t.Fatalf("want 22, got %d", got)
	}
}

// 水位只能单调前进，乱序回调不能造成回退。
func TestSetSyncedMaxSeqMonotonic(t *testing.T) {
	s := newTestSyncer()
	s.setSyncedMaxSeq("si_1", 10)
	s.setSyncedMaxSeq("si_1", 4)
	if got, _ := s.getSyncedMaxSeq("si_1"); got != 10 {
		t.Fatalf("want 10, got %d", got)
	}
}

// 并发读写同步水位不得触发 data race（配合 -race 运行）。
func TestSyncedMaxSeqConcurrentAccess(t *testing.T) {
	s := newTestSyncer()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func(base int64) {
			defer wg.Done()
			for j := int64(1); j <= 200; j++ {
				s.setSyncedMaxSeq("si_1", base*1000+j)
			}
		}(int64(i))
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				_, _ = s.getSyncedMaxSeq("si_1")
				_ = s.snapshotSyncedMaxSeqs()
			}
		}()
	}
	wg.Wait()
	if got, _ := s.getSyncedMaxSeq("si_1"); got != 7200 {
		t.Fatalf("want 7200, got %d", got)
	}
}
