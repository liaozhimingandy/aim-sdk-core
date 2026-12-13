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
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"strings"
	"sync"

	"github.com/aim-im/aim-core-sdk/v3/pkg/common"
	"github.com/aim-im/aim-core-sdk/v3/pkg/constant"
	"github.com/aim-im/aim-core-sdk/v3/pkg/db/db_interface"
	"github.com/aim-im/aim-core-sdk/v3/pkg/db/model_struct"
	"github.com/aim-im/aim-core-sdk/v3/sdk_struct"
	"github.com/aim-im/aim-protocol/msg"
	"github.com/aim-im/aim-tools/errs"

	"github.com/aim-im/aim-protocol/sdkws"
	"github.com/aim-im/aim-tools/log"
)

const (
	connectPullNums = 10
	defaultPullNums = 10
	SplitPullMsgNum = 100

	pullMsgGoroutineLimit = 10

	// A single sync pass may need several rounds when the server truncates a
	// conversation range. Bound the loop so a malformed/unstable server response
	// can never keep the SDK spinning forever.
	maxSyncRounds       = 100
	maxSyncConvosPerReq = 50
)

// MsgSyncer is a central hub for message relay, responsible for sequential message gap pulling,
// handling network events, and managing app foreground and background events.
type MsgSyncer struct {
	loginUserID       string                // login user ID
	longConnMgr       *LongConnMgr          // long connection manager
	recvCh            chan common.Cmd2Value // channel for receiving push messages and the maximum SEQ number
	conversationCh    chan common.Cmd2Value // storage and session triggering
	syncedMaxSeqs     map[string]int64      // map of the maximum synced SEQ numbers for all group IDs
	syncedMaxSeqsLock sync.RWMutex          // syncedMaxSeqs map lock
	db                db_interface.DataBase // data store
	syncTimes         int                   // times of sync
	ctx               context.Context       // context
	reinstalled       bool                  //true if the app was uninstalled and reinstalled
	isSyncing         bool                  // indicates whether data is being synced
	pendingSync       bool                  // a trigger arrived while a sync was running
	isSyncingLock     sync.Mutex            // lock for syncing state
	pullFn            func(context.Context, map[string][2]int64, int64) (*sdkws.PullMessageBySeqsResp, error)
}

// NewMsgSyncer creates a new instance of the message synchronizer.
func NewMsgSyncer(ctx context.Context, conversationCh, recvCh chan common.Cmd2Value,
	loginUserID string, longConnMgr *LongConnMgr, db db_interface.DataBase, syncTimes int) (*MsgSyncer, error) {
	m := &MsgSyncer{
		loginUserID:    loginUserID,
		longConnMgr:    longConnMgr,
		recvCh:         recvCh,
		conversationCh: conversationCh,
		ctx:            ctx,
		syncedMaxSeqs:  make(map[string]int64),
		db:             db,
		syncTimes:      syncTimes,
	}
	if err := m.loadSeq(ctx); err != nil {
		log.ZError(ctx, "loadSeq err", err)
		return nil, err
	}
	return m, nil
}

// seq The db reads the data to the memory,set syncedMaxSeqs
func (m *MsgSyncer) loadSeq(ctx context.Context) error {
	conversationIDList, err := m.db.GetAllConversationIDList(ctx)
	if err != nil {
		log.ZError(ctx, "get conversation id list failed", err)
		return err
	}

	if len(conversationIDList) == 0 {
		version, err := m.db.GetAppSDKVersion(ctx)
		if err != nil && !errors.Is(err, errs.ErrRecordNotFound) {
			return err
		}
		if version == nil || !version.Installed {
			m.reinstalled = true
		}
	}

	// TODO With a large number of sessions(10w), this could potentially cause blocking and needs optimization.

	type SyncedSeq struct {
		ConversationID string
		MaxSyncedSeq   int64
		Err            error
	}

	partSize := 20
	currency := (len(conversationIDList)-1)/partSize + 1
	if len(conversationIDList) == 0 {
		currency = 0
	}
	var wg sync.WaitGroup
	resultMaps := make([]map[string]SyncedSeq, currency)

	for i := 0; i < currency; i++ {
		wg.Add(1)
		start := i * partSize
		end := start + partSize
		if i == currency-1 {
			end = len(conversationIDList)
		}

		resultMaps[i] = make(map[string]SyncedSeq)

		go func(i, start, end int) {
			defer wg.Done()
			for _, v := range conversationIDList[start:end] {
				maxSyncedSeq, err := m.db.CheckConversationNormalMsgSeq(ctx, v)
				resultMaps[i][v] = SyncedSeq{
					ConversationID: v,
					MaxSyncedSeq:   maxSyncedSeq,
					Err:            err,
				}
			}
		}(i, start, end)
	}

	wg.Wait()

	// merge map
	for _, resultMap := range resultMaps {
		for k, v := range resultMap {
			if v.Err != nil {
				log.ZError(ctx, "get group normal seq failed", errs.Wrap(v.Err), "conversationID", k)
				continue
			}
			m.setSyncedMaxSeq(k, v.MaxSyncedSeq)
		}
	}
	notificationSeqs, err := m.db.GetNotificationAllSeqs(ctx)
	if err != nil {
		log.ZError(ctx, "get notification seq failed", err)
		return err
	}
	for _, notificationSeq := range notificationSeqs {
		m.setSyncedMaxSeq(notificationSeq.ConversationID, notificationSeq.Seq)
	}
	log.ZDebug(ctx, "loadSeq", "syncedMaxSeqs", m.snapshotSyncedMaxSeqs())
	return nil
}

// getSyncedMaxSeq 返回指定会话本地已确认同步到的最大 Seq。
func (m *MsgSyncer) getSyncedMaxSeq(conversationID string) (int64, bool) {
	m.syncedMaxSeqsLock.RLock()
	defer m.syncedMaxSeqsLock.RUnlock()
	seq, ok := m.syncedMaxSeqs[conversationID]
	return seq, ok
}

// setSyncedMaxSeq 单调推进会话同步水位，任何情况下都不允许回退。
func (m *MsgSyncer) setSyncedMaxSeq(conversationID string, seq int64) {
	m.syncedMaxSeqsLock.Lock()
	defer m.syncedMaxSeqsLock.Unlock()
	if seq > m.syncedMaxSeqs[conversationID] {
		m.syncedMaxSeqs[conversationID] = seq
	}
}

// snapshotSyncedMaxSeqs 返回同步水位的副本，供日志与只读逻辑使用，避免数据竞争。
func (m *MsgSyncer) snapshotSyncedMaxSeqs() map[string]int64 {
	m.syncedMaxSeqsLock.RLock()
	defer m.syncedMaxSeqsLock.RUnlock()
	res := make(map[string]int64, len(m.syncedMaxSeqs))
	for k, v := range m.syncedMaxSeqs {
		res[k] = v
	}
	return res
}

// advanceSyncedSeqByPull 依据一次按 Seq 区间拉取的真实结果推进水位。
// 只推进到实际收到的最后一条消息（普通消息与通知消息一并计算），避免服务端因单次条数限制
// 截断返回时跳过中间消息；若本次一条消息都没收到，则保持水位不变，由下一轮同步重新拉取。
func (m *MsgSyncer) advanceSyncedSeqByPull(reqMap map[string][2]int64, msgs, notificationMsgs map[string]*sdkws.PullMsgs) {
	for conversationID, rng := range reqMap {
		lastSeq := int64(0)
		isEnd := false
		for _, pulled := range []map[string]*sdkws.PullMsgs{msgs, notificationMsgs} {
			pullMsgs, ok := pulled[conversationID]
			if !ok || pullMsgs == nil {
				continue
			}
			if pullMsgs.IsEnd {
				isEnd = true
			}
			for _, msg := range pullMsgs.Msgs {
				if msg != nil && msg.Seq > lastSeq {
					lastSeq = msg.Seq
				}
			}
		}
		if lastSeq >= rng[0] {
			m.setSyncedMaxSeq(conversationID, lastSeq)
		} else if isEnd {
			// The server explicitly marked this range as exhausted. There are no
			// messages to consume, but the range must not be pulled forever.
			m.setSyncedMaxSeq(conversationID, rng[1])
		}
	}
}

// DoListener Listen to the message pipe of the message synchronizer
// and process received and pushed messages
func (m *MsgSyncer) DoListener(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			err := fmt.Sprintf("panic: %+v\n%s", r, debug.Stack())

			log.ZWarn(ctx, "DoListener panic", nil, "panic info", err)
		}
	}()
	for {
		select {
		case cmd := <-m.recvCh:
			m.handlePushMsgAndEvent(cmd)
		case <-ctx.Done():
			log.ZInfo(m.ctx, "msg syncer done, sdk logout.....")
			return
		}
	}
}

// get seqs need sync interval
func (m *MsgSyncer) getSeqsNeedSync(syncedMaxSeq, maxSeq int64) []int64 {
	var seqs []int64
	for i := syncedMaxSeq + 1; i <= maxSeq; i++ {
		seqs = append(seqs, i)
	}
	return seqs
}

// recv msg from
func (m *MsgSyncer) handlePushMsgAndEvent(cmd common.Cmd2Value) {
	switch cmd.Cmd {
	case constant.CmdConnSuccesss:
		log.ZInfo(cmd.Ctx, "recv long conn mgr connected", "cmd", cmd.Cmd, "value", cmd.Value)
		if m.startSync() {
			go func() {
				defer m.finishSync()
				m.doConnected(m.ctx)
			}()
		} else {
			log.ZWarn(cmd.Ctx, "syncing, ignore connected event", nil, "cmd", cmd.Cmd, "value", cmd.Value)
		}
	case constant.CmdWakeUpDataSync:
		log.ZInfo(cmd.Ctx, "app wake up, start sync msgs", "cmd", cmd.Cmd, "value", cmd.Value)
		if m.startSync() {
			go func() {
				defer m.finishSync()
				m.doWakeupDataSync(m.ctx)
			}()
		} else {
			log.ZWarn(cmd.Ctx, "syncing, ignore wake up event", nil, "cmd", cmd.Cmd, "value", cmd.Value)

		}
	case constant.CmdIMMessageSync:
		log.ZInfo(cmd.Ctx, "manually trigger IM message synchronization", "cmd", cmd.Cmd, "value", cmd.Value)
		if m.startSync() {
			go func() {
				defer m.finishSync()
				m.doIMMessageSync(m.ctx)
			}()
		} else {
			log.ZWarn(cmd.Ctx, "syncing, ignore manual sync event", nil, "cmd", cmd.Cmd, "value", cmd.Value)
		}

	case constant.CmdPushMsg:
		m.doPushMsg(cmd.Ctx, cmd.Value.(*sdkws.PushMessages))
	}
}

func (m *MsgSyncer) compareSeqsAndBatchSync(ctx context.Context, maxSeqToSync map[string]int64, pullNums int64) (syncErr error) {
	needSyncSeqMap := make(map[string][2]int64)
	//when app reinstalled do not pull notifications messages.
	if m.reinstalled {
		notificationsSeqMap := make(map[string]int64)
		messagesSeqMap := make(map[string]int64)
		for conversationID, seq := range maxSeqToSync {
			if IsNotification(conversationID) {
				if seq != 0 { // seq is 0, no need to sync
					notificationsSeqMap[conversationID] = seq
				}
			} else {
				messagesSeqMap[conversationID] = seq
			}
		}

		var notificationSeqs []*model_struct.NotificationSeqs

		for conversationID, seq := range notificationsSeqMap {
			notificationSeqs = append(notificationSeqs, &model_struct.NotificationSeqs{
				ConversationID: conversationID,
				Seq:            seq,
			})
			m.setSyncedMaxSeq(conversationID, seq)
		}

		if len(notificationSeqs) > 0 {
			err := m.db.BatchInsertNotificationSeq(ctx, notificationSeqs)
			if err != nil {
				log.ZWarn(ctx, "BatchInsertNotificationSeq err", err)
			}
		}

		for conversationID, maxSeq := range messagesSeqMap {
			if syncedMaxSeq, ok := m.getSyncedMaxSeq(conversationID); ok {
				if maxSeq > syncedMaxSeq {
					needSyncSeqMap[conversationID] = [2]int64{syncedMaxSeq + 1, maxSeq}
				}
			} else {
				needSyncSeqMap[conversationID] = [2]int64{0, maxSeq}
			}
		}
		syncErr = m.syncAndTriggerReinstallMsgs(m.ctx, needSyncSeqMap, pullNums)
		if syncErr == nil {
			if err := m.db.SetAppSDKVersion(ctx, &model_struct.LocalAppSDKVersion{
				Installed: true,
			}); err != nil {
				log.ZError(ctx, "SetAppSDKVersion err", err)
				syncErr = err
			} else {
				m.reinstalled = false
			}
		}
		return syncErr
	}
	for conversationID, maxSeq := range maxSeqToSync {
		if syncedMaxSeq, ok := m.getSyncedMaxSeq(conversationID); ok {
			if maxSeq > syncedMaxSeq {
				needSyncSeqMap[conversationID] = [2]int64{syncedMaxSeq + 1, maxSeq}
			}
		} else {
			if maxSeq != 0 { // seq is 0, no need to sync
				needSyncSeqMap[conversationID] = [2]int64{0, maxSeq}
			}
		}
	}
	if err := m.syncAndTriggerMsgs(m.ctx, needSyncSeqMap, pullNums); err != nil {
		log.ZError(ctx, "syncAndTriggerMsgs failed", err)
		return err
	}
	return nil
}

// startSync claims the single sync slot. The caller must call finishSync when
// the actual work completes; using a fixed 5-second timer allowed overlapping
// syncs on slow networks and dropped wake-up events on fast ones.
func (m *MsgSyncer) startSync() bool {
	m.isSyncingLock.Lock()
	defer m.isSyncingLock.Unlock()
	if m.isSyncing {
		// Do not drop a reconnect/wake-up trigger that arrives while a slow sync
		// is still running. Re-run one connection sync when the current pass ends.
		m.pendingSync = true
		return false
	}
	m.isSyncing = true
	return true
}

func (m *MsgSyncer) finishSync() {
	m.isSyncingLock.Lock()
	m.isSyncing = false
	pending := m.pendingSync
	m.pendingSync = false
	m.isSyncingLock.Unlock()

	if pending {
		select {
		case <-m.ctx.Done():
			return
		default:
		}
		if err := common.TriggerCmdConnected(m.ctx, m.recvCh); err != nil {
			log.ZWarn(m.ctx, "re-run pending sync trigger failed", err)
		}
	}
}

func (m *MsgSyncer) doPushMsg(ctx context.Context, push *sdkws.PushMessages) {
	log.ZDebug(ctx, "push msgs", "push", push, "syncedMaxSeqs", m.snapshotSyncedMaxSeqs())
	if err := m.pushTriggerAndSync(ctx, push.Msgs, m.triggerConversation); err != nil {
		log.ZError(ctx, "push message trigger failed", err)
	}
	if err := m.pushTriggerAndSync(ctx, push.NotificationMsgs, m.triggerNotification); err != nil {
		log.ZError(ctx, "push notification trigger failed", err)
	}
}

func (m *MsgSyncer) pushTriggerAndSync(ctx context.Context, pushMessages map[string]*sdkws.PullMsgs,
	triggerFunc func(ctx context.Context, msgs map[string]*sdkws.PullMsgs) error) error {
	if len(pushMessages) == 0 {
		return nil
	}

	needSyncSeqMap := make(map[string][2]int64)
	res := make(map[string]*sdkws.PullMsgs)

	for conversationID, msgs := range pushMessages {
		var (
			lastSeq     int64
			storageMsgs []*sdkws.MsgData
		)

		for _, msg := range msgs.Msgs {
			if msg.Seq == 0 {
				if err := triggerFunc(ctx, map[string]*sdkws.PullMsgs{
					conversationID: {Msgs: []*sdkws.MsgData{msg}},
				}); err != nil {
					return err
				}
				continue
			}
			lastSeq = msg.Seq
			storageMsgs = append(storageMsgs, msg)
		}

		if len(storageMsgs) == 0 {
			continue
		}

		syncedMaxSeq, _ := m.getSyncedMaxSeq(conversationID)
		expectedLast := syncedMaxSeq + int64(len(storageMsgs))
		if lastSeq == expectedLast {
			log.ZDebug(ctx, "trigger msgs", "conversationID", conversationID, "msgs", storageMsgs)
			res[conversationID] = &sdkws.PullMsgs{Msgs: storageMsgs}
		} else if lastSeq > syncedMaxSeq {
			// must pull message when message type is notification
			needSyncSeqMap[conversationID] = [2]int64{
				syncedMaxSeq + 1,
				lastSeq,
			}
		}
	}

	if len(res) > 0 {
		if err := triggerFunc(ctx, res); err != nil {
			// The local consumer did not accept the batch. Do not advance the
			// watermark; schedule the exact range for the pull path instead.
			for conversationID, pulls := range res {
				syncedMaxSeq, _ := m.getSyncedMaxSeq(conversationID)
				last := lastSeqOfPull(pulls)
				if last <= syncedMaxSeq {
					continue
				}
				needSyncSeqMap[conversationID] = mergeSeqRange(
					needSyncSeqMap[conversationID], [2]int64{syncedMaxSeq + 1, last})
			}
		} else {
			for conversationID, pulls := range res {
				m.setSyncedMaxSeq(conversationID, lastSeqOfPull(pulls))
			}
		}
	}

	return m.syncAndTriggerMsgs(ctx, needSyncSeqMap, defaultPullNums)
}

func mergeSeqRange(current [2]int64, next [2]int64) [2]int64 {
	if current[0] == 0 && current[1] == 0 {
		return next
	}
	if next[0] < current[0] {
		current[0] = next[0]
	}
	if next[1] > current[1] {
		current[1] = next[1]
	}
	return current
}

// Called after successful reconnection to synchronize the latest message
func (m *MsgSyncer) doConnected(ctx context.Context) {
	reinstalled := m.reinstalled
	if reinstalled {
		common.TriggerCmdSyncFlag(m.ctx, constant.AppDataSyncStart, m.conversationCh)
	} else {
		common.TriggerCmdSyncFlag(m.ctx, constant.MsgSyncBegin, m.conversationCh)
	}
	var resp sdkws.GetMaxSeqResp
	if err := m.longConnMgr.SendReqWaitResp(m.ctx, &sdkws.GetMaxSeqReq{UserID: m.loginUserID}, constant.GetNewestSeq, &resp); err != nil {
		log.ZError(m.ctx, "get max seq error", err)
		common.TriggerCmdSyncFlag(m.ctx, constant.MsgSyncFailed, m.conversationCh)
		return
	} else {
		log.ZDebug(m.ctx, "get max seq success", "resp", resp.MaxSeqs)
	}
	if err := m.compareSeqsAndBatchSync(ctx, resp.MaxSeqs, connectPullNums); err != nil {
		log.ZError(m.ctx, "compareSeqsAndBatchSync failed", err)
		common.TriggerCmdSyncFlag(m.ctx, constant.MsgSyncFailed, m.conversationCh)
		return
	}
	if reinstalled {
		common.TriggerCmdSyncFlag(m.ctx, constant.AppDataSyncFinish, m.conversationCh)
	} else {
		common.TriggerCmdSyncFlag(m.ctx, constant.MsgSyncEnd, m.conversationCh)
	}
}

func (m *MsgSyncer) doWakeupDataSync(ctx context.Context) {
	common.TriggerCmdSyncData(ctx, m.conversationCh)
	var resp sdkws.GetMaxSeqResp
	if err := m.longConnMgr.SendReqWaitResp(m.ctx, &sdkws.GetMaxSeqReq{UserID: m.loginUserID}, constant.GetNewestSeq, &resp); err != nil {
		log.ZError(m.ctx, "get max seq error", err)
		return
	} else {
		log.ZDebug(m.ctx, "get max seq success", "resp", resp.MaxSeqs)
	}
	if err := m.compareSeqsAndBatchSync(ctx, resp.MaxSeqs, defaultPullNums); err != nil {
		log.ZError(m.ctx, "compareSeqsAndBatchSync failed", err)
	}
}

func (m *MsgSyncer) doIMMessageSync(ctx context.Context) {
	var resp sdkws.GetMaxSeqResp
	if err := m.longConnMgr.SendReqWaitResp(m.ctx, &sdkws.GetMaxSeqReq{UserID: m.loginUserID}, constant.GetNewestSeq, &resp); err != nil {
		log.ZError(m.ctx, "get max seq error", err)
		return
	} else {
		log.ZDebug(m.ctx, "get max seq success", "resp", resp.MaxSeqs)
	}
	if err := m.compareSeqsAndBatchSync(ctx, resp.MaxSeqs, defaultPullNums); err != nil {
		log.ZError(m.ctx, "compareSeqsAndBatchSync failed", err)
	}
}

func IsNotification(conversationID string) bool {
	return strings.HasPrefix(conversationID, "n_")
}

func (m *MsgSyncer) syncAndTriggerMsgs(ctx context.Context, seqMap map[string][2]int64, syncMsgNum int64) error {
	if len(seqMap) == 0 {
		log.ZDebug(ctx, "nothing to sync", "syncMsgNum", syncMsgNum)
		return nil
	}
	if syncMsgNum <= 0 {
		syncMsgNum = defaultPullNums
	}

	pending := make(map[string][2]int64, len(seqMap))
	for conversationID, rng := range seqMap {
		if rng[1] < rng[0] {
			continue
		}
		pending[conversationID] = rng
	}

	for round := 0; len(pending) > 0; round++ {
		if round >= maxSyncRounds {
			return fmt.Errorf("message sync exceeded %d rounds, remaining conversations: %d", maxSyncRounds, len(pending))
		}

		batch := make(map[string][2]int64, min(len(pending), maxSyncConvosPerReq))
		for conversationID, rng := range pending {
			batch[conversationID] = rng
			if len(batch) >= maxSyncConvosPerReq {
				break
			}
		}

		resp, err := m.pullMsgBySeqRange(ctx, batch, syncMsgNum)
		if err != nil {
			log.ZError(ctx, "syncMsgFromServer error", err, "batch", batch)
			return err
		}
		if err := m.triggerConversation(ctx, resp.Msgs); err != nil {
			return err
		}
		if err := m.triggerNotification(ctx, resp.NotificationMsgs); err != nil {
			return err
		}
		// Advance only after the local consumer accepted the batch. If the
		// trigger fails, the persisted watermark stays behind and the next sync
		// pass will pull the same range again.
		m.advanceSyncedSeqByPull(batch, resp.Msgs, resp.NotificationMsgs)

		for conversationID, rng := range batch {
			delete(pending, conversationID)
			pulls := pullForConversation(resp, conversationID)
			if pulls == nil || len(pulls.Msgs) == 0 {
				// No data returned (deleted range, empty conversation, or a
				// transient server omission). Break this range instead of retrying
				// it forever; the next push/connection will reconcile the gap.
				continue
			}
			lastSeq := lastSeqOfPull(pulls)
			if pulls.IsEnd || lastSeq >= rng[1] {
				continue
			}
			if lastSeq < rng[0] {
				continue
			}
			pending[conversationID] = [2]int64{lastSeq + 1, rng[1]}
		}
	}

	return nil
}

func pullForConversation(resp *sdkws.PullMessageBySeqsResp, conversationID string) *sdkws.PullMsgs {
	if resp == nil {
		return nil
	}
	if pulls, ok := resp.Msgs[conversationID]; ok && pulls != nil {
		return pulls
	}
	if pulls, ok := resp.NotificationMsgs[conversationID]; ok && pulls != nil {
		return pulls
	}
	return nil
}

func lastSeqOfPull(pulls *sdkws.PullMsgs) int64 {
	var last int64
	if pulls == nil {
		return last
	}
	for _, msg := range pulls.Msgs {
		if msg != nil && msg.Seq > last {
			last = msg.Seq
		}
	}
	return last
}

// Fragment synchronization message, seq refresh after successful trigger
func (m *MsgSyncer) syncAndTriggerReinstallMsgs(ctx context.Context, seqMap map[string][2]int64, syncMsgNum int64) error {
	if len(seqMap) > 0 {
		log.ZDebug(ctx, "current sync seqMap", "seqMap", seqMap)
		var (
			tempSeqMap = make(map[string][2]int64, 50)
			msgNum     = 0
			total      = len(seqMap)
		)

		for k, v := range seqMap {
			oneConversationSyncNum := min(v[1]-v[0]+1, syncMsgNum)
			tempSeqMap[k] = v
			if oneConversationSyncNum > 0 {
				// For regular conversations, ensure msgNum is the minimum of oneConversationSyncNum and syncMsgNum
				msgNum += int(min(oneConversationSyncNum, syncMsgNum))
			}
			if msgNum >= SplitPullMsgNum {
				resp, err := m.pullMsgBySeqRange(ctx, tempSeqMap, syncMsgNum)
				if err != nil {
					log.ZError(ctx, "syncMsgFromServer err", err, "tempSeqMap", tempSeqMap)
					return err
				}
				m.checkMessagesAndGetLastMessage(ctx, resp.Msgs)
				if err := m.triggerReinstallConversation(ctx, resp.Msgs, total); err != nil {
					return err
				}
				if err := m.triggerNotification(ctx, resp.NotificationMsgs); err != nil {
					return err
				}
				m.advanceSyncedSeqByPull(tempSeqMap, resp.Msgs, resp.NotificationMsgs)

				// renew
				tempSeqMap = make(map[string][2]int64, 50)
				msgNum = 0
			}
		}

		if len(tempSeqMap) > 0 && msgNum > 0 {
			resp, err := m.pullMsgBySeqRange(ctx, tempSeqMap, syncMsgNum)
			if err != nil {
				log.ZError(ctx, "syncMsgFromServer err", err, "seqMap", seqMap)
				return err
			}

			m.checkMessagesAndGetLastMessage(ctx, resp.Msgs)
			if err := m.triggerReinstallConversation(ctx, resp.Msgs, total); err != nil {
				return err
			}
			if err := m.triggerNotification(ctx, resp.NotificationMsgs); err != nil {
				return err
			}
			m.advanceSyncedSeqByPull(tempSeqMap, resp.Msgs, resp.NotificationMsgs)
		}
	} else {
		log.ZDebug(ctx, "noting conversation to sync", "syncMsgNum", syncMsgNum)
	}

	return nil
}
func (m *MsgSyncer) checkMessagesAndGetLastMessage(ctx context.Context, messages map[string]*sdkws.PullMsgs) {
	var conversationIDs []string

	for conversationID, message := range messages {
		if message == nil {
			continue
		}
		allInValid := true
		for _, data := range message.Msgs {
			if data != nil && data.Status < constant.MsgStatusHasDeleted {
				allInValid = false
				break
			}
		}
		if allInValid {
			conversationIDs = append(conversationIDs, conversationID)
		}
	}
	if len(conversationIDs) > 0 {
		resp, err := m.fetchLatestValidMessages(ctx, conversationIDs)
		if err != nil {
			log.ZError(ctx, "fetchLatestValidMessages", err, "conversationIDs", conversationIDs)
			return
		}
		for conversationID, message := range resp.Msgs {
			if message == nil {
				continue
			}
			messages[conversationID] = &sdkws.PullMsgs{Msgs: []*sdkws.MsgData{message}}
		}
	}

}

func (m *MsgSyncer) pullMsgBySeqRange(ctx context.Context, seqMap map[string][2]int64, syncMsgNum int64) (resp *sdkws.PullMessageBySeqsResp, err error) {
	log.ZDebug(ctx, "pullMsgBySeqRange", "seqMap", seqMap, "syncMsgNum", syncMsgNum)
	if m.pullFn != nil {
		return m.pullFn(ctx, seqMap, syncMsgNum)
	}

	req := sdkws.PullMessageBySeqsReq{UserID: m.loginUserID}
	for conversationID, seqs := range seqMap {
		req.SeqRanges = append(req.SeqRanges, &sdkws.SeqRange{
			ConversationID: conversationID,
			Begin:          seqs[0],
			End:            seqs[1],
			Num:            syncMsgNum,
		})
	}
	resp = &sdkws.PullMessageBySeqsResp{}
	if err := m.longConnMgr.SendReqWaitResp(ctx, &req, constant.PullMsgByRange, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (m *MsgSyncer) fetchLatestValidMessages(ctx context.Context, conversationID []string) (resp *msg.GetLastMessageResp, err error) {
	log.ZDebug(ctx, "fetchLatestValidMessages", "conversationID", conversationID)

	req := msg.GetLastMessageReq{
		UserID:          m.loginUserID,
		ConversationIDs: conversationID,
	}
	resp = &msg.GetLastMessageResp{}
	if err := m.longConnMgr.SendReqWaitResp(ctx, &req, constant.PullConvLastMessage, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// triggers a conversation with a new message.
func (m *MsgSyncer) triggerConversation(ctx context.Context, msgs map[string]*sdkws.PullMsgs) error {
	if len(msgs) > 0 {
		err := common.TriggerCmdNewMsgCome(ctx, sdk_struct.CmdNewMsgComeToConversation{Msgs: msgs}, m.conversationCh)
		if err != nil {
			log.ZError(ctx, "triggerCmdNewMsgCome err", err, "msgs", msgs)
		}
		log.ZDebug(ctx, "triggerConversation", "msgs", msgs)
		return err
	} else {
		log.ZDebug(ctx, "triggerConversation is nil", "msgs", msgs)
	}
	return nil
}

// triggers a conversation with a new message.
func (m *MsgSyncer) triggerReinstallConversation(ctx context.Context, msgs map[string]*sdkws.PullMsgs, total int) (err error) {
	if len(msgs) > 0 {
		err = common.TriggerCmdMsgSyncInReinstall(ctx, sdk_struct.CmdMsgSyncInReinstall{
			Msgs:  msgs,
			Total: total,
		}, m.conversationCh)
		if err != nil {
			log.ZError(ctx, "triggerCmdNewMsgCome err", err, "msgs", msgs)
		}
		log.ZDebug(ctx, "triggerConversation", "msgs", msgs)
		return err
	} else {
		log.ZDebug(ctx, "triggerConversation is nil", "msgs", msgs)
	}
	return nil
}

func (m *MsgSyncer) triggerNotification(ctx context.Context, msgs map[string]*sdkws.PullMsgs) error {
	if len(msgs) > 0 {
		return common.TriggerCmdNotification(ctx, sdk_struct.CmdNewMsgComeToConversation{Msgs: msgs}, m.conversationCh)
	}
	log.ZDebug(ctx, "triggerNotification is nil", "notifications", msgs)
	return nil
}
