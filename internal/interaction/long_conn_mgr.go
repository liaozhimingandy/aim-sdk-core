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
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/url"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aim-im/aim-tools/mcontext"
	"github.com/golang/protobuf/proto"
	"github.com/gorilla/websocket"

	"aim/aim-sdk-core/aim_sdk_callback"
	"aim/aim-sdk-core/pkg/ccontext"
	"aim/aim-sdk-core/pkg/common"
	"aim/aim-sdk-core/pkg/constant"
	"aim/aim-sdk-core/pkg/sdkerrs"
	"aim/aim-sdk-core/pkg/utils"

	"github.com/aim-im/aim-protocol/sdkws"
	"github.com/aim-im/aim-tools/errs"
	"github.com/aim-im/aim-tools/log"
)

const (
	// Time allowed to write a message to the peer.
	writeWait = 10 * time.Second

	// 客户端心跳：前台固定 120s；后台保持 10 分钟 120s 后，
	// 每档连续成功 3 次按 120→180→240→300s 逐级探测，失败或重连立即回退到 120s。
	heartbeatBaseInterval     = 120 * time.Second
	heartbeatBackgroundGrace  = 10 * time.Minute
	heartbeatStepDuration     = 60 * time.Second
	heartbeatMaxInterval      = 300 * time.Second
	heartbeatSuccessToUpgrade = 3
	heartbeatJitterPercent    = 10
	// 发出 Ping 后等待服务端 Pong 的上限；超时视为心跳失败并触发重连。
	heartbeatAckTimeout = 20 * time.Second

	// 客户端读超时。必须覆盖最大心跳间隔（300s × 1.1 抖动 = 330s）并留余量；
	// 服务端 msggateway 的原生端读超时与此保持一致（360s）。
	pongWait = 360 * time.Second

	// Maximum message size allowed from peer.
	maxMessageSize = 1024 * 1024

	// AIM server read limit, must stay identical to the server's
	// msggateway.maxMessageSize (internal/msggateway/constant.go). Both sides
	// used to disagree (1 MiB vs 50 KiB), which made a 60 KB text frame travel
	// out normally and then get the connection closed with 1009. The server was
	// raised to 1 MiB on 2026-12-15 so the two values match again.
	maxServerFrameSize = 1024 * 1024

	sendAndWaitTime  = time.Second * 10
	sendChainMaxWait = 3 * time.Second
)

const (
	DefaultNotConnect = iota
	Closed            = iota + 1
	Connecting
	Connected
)

var (
	ErrChanClosed                = errors.New("send channel closed")
	ErrConnClosed                = errors.New("conn has closed")
	ErrNotSupportMessageProtocol = errors.New("not support message protocol")
	ErrClientClosed              = errors.New("client actively close the connection")
	ErrPanic                     = errors.New("panic error")
)

type LongConnMgr struct {
	//conn status mutex
	w          sync.Mutex
	connStatus int
	// The long connection,can be set tcp or websocket.
	conn       LongConn
	listener   aim_sdk_callback.OnConnListener
	userOnline func(map[string][]int32)
	// Buffered channel of outbound messages.
	send               chan Message
	sendClosed         chan struct{}
	sendCloseOnce      sync.Once
	sendMu             sync.Mutex
	sendStopped        bool
	pushMsgAndMaxSeqCh chan common.Cmd2Value
	conversationCh     chan common.Cmd2Value
	loginMgrCh         chan common.Cmd2Value
	closedErr          error
	closedErrMu        sync.Mutex
	ctx                context.Context
	IsCompression      bool
	Syncer             *WsRespAsyn
	encoder            Encoder
	compressor         Compressor
	reconnectStrategy  ReconnectStrategy

	mutex           sync.Mutex
	IsBackground    bool
	backgroundSince time.Time
	heartbeatLevel  int
	heartbeatOK     int
	pongCh          chan struct{}
	heartbeatWake   chan struct{}
	// write conn lock
	connWrite *sync.Mutex

	sub *subscription

	mb *MessageBatcher
}

type Message struct {
	Message GeneralWsReq
	Resp    chan *GeneralWsResp
	Order   *ccontext.SendOrderInfo
	Ctx     context.Context
}

type laneState struct {
	laneType ccontext.SendOrderLane
	expected int64
	pending  map[int64]Message
	timer    *time.Timer
	active   bool
}

func newLaneState(lane ccontext.SendOrderLane) *laneState {
	return &laneState{
		laneType: lane,
		expected: 1,
		pending:  make(map[int64]Message),
	}
}

func NewLongConnMgr(ctx context.Context, listener aim_sdk_callback.OnConnListener, userOnline func(map[string][]int32), pushMsgAndMaxSeqCh, loginMgrCh chan common.Cmd2Value) *LongConnMgr {
	l := &LongConnMgr{
		listener:           listener,
		userOnline:         userOnline,
		pushMsgAndMaxSeqCh: pushMsgAndMaxSeqCh,
		loginMgrCh:         loginMgrCh,
		IsCompression:      true,
		Syncer:             NewWsRespAsyn(),
		encoder:            NewGobEncoder(),
		compressor:         NewGzipCompressor(),
		reconnectStrategy:  NewExponentialRetry(),
		sub:                newSubscription(),
		pongCh:             make(chan struct{}, 1),
		heartbeatWake:      make(chan struct{}, 1),
	}
	l.send = make(chan Message, 10)
	l.sendClosed = make(chan struct{})
	l.conn = NewWebSocket(WebSocket)
	l.connWrite = new(sync.Mutex)
	l.ctx = ctx
	l.mb = NewMessageBatcher(l.doBatch)
	return l
}

func (c *LongConnMgr) RegisterSendOrder(lane ccontext.SendOrderLane, seq int64, deadline time.Time) {
	// no-op after simplification
}

// SetTLSConfig applies the configured root CA bundle to the websocket dialer.
// It is safe to call before Run/Dial; nil restores the system root pool.
func (c *LongConnMgr) SetTLSConfig(cfg *tls.Config) {
	if d, ok := c.conn.(interface{ SetTLSConfig(*tls.Config) }); ok {
		d.SetTLSConfig(cfg)
	}
}

func (c *LongConnMgr) setClosedErr(err error) {
	c.closedErrMu.Lock()
	c.closedErr = err
	c.closedErrMu.Unlock()
}

func (c *LongConnMgr) getClosedErr() error {
	c.closedErrMu.Lock()
	defer c.closedErrMu.Unlock()
	return c.closedErr
}

func (c *LongConnMgr) Run(ctx context.Context) {
	go c.readPump(ctx)
	go c.writePump(ctx)
	go c.heartbeat(ctx)
}

func (c *LongConnMgr) SendReqWaitResp(ctx context.Context, m proto.Message, reqIdentifier int, resp proto.Message) error {
	data, err := proto.Marshal(m)
	if err != nil {
		return sdkerrs.ErrArgs
	}
	orderInfo, _ := ccontext.GetSendOrderInfo(ctx)
	msg := Message{
		Message: GeneralWsReq{
			ReqIdentifier: reqIdentifier,
			SendID:        ccontext.Info(ctx).UserID(),
			OperationID:   ccontext.Info(ctx).OperationID(),
			Data:          data,
		},
		Resp:  make(chan *GeneralWsResp, 1),
		Order: orderInfo,
		Ctx:   ctx,
	}
	c.sendMu.Lock()
	if c.sendStopped {
		c.sendMu.Unlock()
		return ErrClientClosed
	}
	select {
	case c.send <- msg:
		c.sendMu.Unlock()
	case <-c.sendClosed:
		c.sendMu.Unlock()
		return ErrClientClosed
	case <-ctx.Done():
		c.sendMu.Unlock()
		return sdkerrs.ErrCtxDeadline
	}
	log.ZDebug(ctx, "send message to send channel success", "msg", m, "reqIdentifier", reqIdentifier)
	select {
	case <-ctx.Done():
		return sdkerrs.ErrCtxDeadline
	case v, ok := <-msg.Resp:
		if !ok {
			return errors.New("response channel closed")
		}
		if v.ErrCode != 0 {
			return errs.NewCodeError(v.ErrCode, v.ErrMsg)
		}
		if err := proto.Unmarshal(v.Data, resp); err != nil {
			return sdkerrs.ErrArgs
		}
		return nil
	}
}

// readPump pumps messages from the websocket connection to the hub.
//
// The application runs readPump in a per-connection goroutine. The application
// ensures that there is at most one reader on a connection by executing all
// reads from this goroutine.

func (c *LongConnMgr) readPump(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			err := fmt.Sprintf("panic: %+v\n%s", r, debug.Stack())

			log.ZWarn(ctx, "readPump panic", nil, "panic info", err)
		}
	}()

	log.ZDebug(ctx, "readPump start", "goroutine ID:", getGoroutineID())
	defer func() {
		_ = c.close()
		log.ZWarn(c.ctx, "readPump closed", c.getClosedErr())
	}()
	connNum := 0
	for {
		select {
		case <-ctx.Done():
			c.setClosedErr(ctx.Err())
			log.ZInfo(c.ctx, "readPump done, sdk logout.....")
			return
		default:
		}
		ctx = ccontext.WithOperationID(ctx, utils.OperationIDGenerator())
		needRecon, err := c.reConn(ctx, &connNum)
		if !needRecon {
			c.setClosedErr(err)
			return
		}
		if err != nil {
			log.ZWarn(c.ctx, "reConn", err)
			time.Sleep(c.reconnectStrategy.GetSleepInterval())
			continue
		}
		c.conn.SetReadLimit(maxMessageSize)
		_ = c.conn.SetReadDeadline(pongWait)
		messageType, message, err := c.conn.ReadMessage()
		if err != nil {
			log.ZError(c.ctx, "readMessage err", err, "goroutine ID:", getGoroutineID())
			_ = c.close()
			if ext, ok := c.listener.(aim_sdk_callback.OnConnExtendedListener); ok {
				ext.OnDisconnected(sdkerrs.NetworkError, err.Error())
			}
			c.sub.onConnClosed(err)
			continue
		}
		switch messageType {
		case MessageBinary:
			if err := c.handleMessage(message); err != nil {
				if isRecoverableFrameError(err) {
					log.ZWarn(c.ctx, "skip recoverable websocket frame", err)
					continue
				}
				c.setClosedErr(err)
				return
			}
		case MessageText:
			// Native AIM server sends binary frames. A stray text frame must not
			// permanently stop the reconnect loop.
			log.ZWarn(c.ctx, "skip unsupported text websocket frame", nil)
			continue
		case CloseMessage:
			c.setClosedErr(ErrClientClosed)
			_ = c.close()
			continue
		default:
			log.ZWarn(c.ctx, "skip unknown websocket message type", nil, "messageType", messageType)
			continue
		}
	}
}

// writePump pumps messages from the hub to the websocket connection.
//
// A goroutine running writePump is started for each connection. The
// application ensures that there is at most one writer to a connection by
// executing all writes from this goroutine.
func (c *LongConnMgr) writePump(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			err := fmt.Sprintf("panic: %+v\n%s", r, debug.Stack())

			log.ZWarn(ctx, "writePump panic", nil, "panic info", err)
		}
	}()

	log.ZDebug(ctx, "writePump start", "goroutine ID:", getGoroutineID())

	defer func() {
		c.stopSend()
		c.mb.Close()
		c.close()
	}()
	textLane := newLaneState(ccontext.SendOrderLaneText)
	mediaLane := newLaneState(ccontext.SendOrderLaneMedia)
	for {
		var textTimer <-chan time.Time
		if textLane.active && textLane.timer != nil {
			textTimer = textLane.timer.C
		}
		var mediaTimer <-chan time.Time
		if mediaLane.active && mediaLane.timer != nil {
			mediaTimer = mediaLane.timer.C
		}
		select {
		case <-ctx.Done():
			c.setClosedErr(ctx.Err())
			log.ZInfo(c.ctx, "writePump done, sdk logout.....")
			return
		case <-c.sendClosed:
			c.setClosedErr(ErrClientClosed)
			return
		case message, ok := <-c.send:
			if !ok {
				// The hub closed the channel.
				_ = c.conn.SetWriteDeadline(writeWait)
				err := c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				if err != nil {
					log.ZError(c.ctx, "send close message error", err)
				}
				c.setClosedErr(ErrChanClosed)
				return
			}
			c.processIncomingMessage(textLane, mediaLane, message)
		case <-textTimer:
			c.handleLaneTimeout(textLane)
		case <-mediaTimer:
			c.handleLaneTimeout(mediaLane)
		}
	}
}

func (c *LongConnMgr) processIncomingMessage(textLane, mediaLane *laneState, message Message) {
	if message.Order == nil || !message.Order.Ordered {
		c.dispatchMessage(message)
		return
	}
	lane := laneByType(message.Order.Lane, textLane, mediaLane)
	if lane == nil {
		c.dispatchMessage(message)
		return
	}
	if message.Order.Seq < lane.expected {
		c.dispatchMessage(message)
		return
	}
	if message.Order.Seq == lane.expected {
		lane.stopTimer()
		c.dispatchMessage(message)
		lane.expected++
		c.flushLane(lane)
		return
	}
	lane.pending[message.Order.Seq] = message
	if lane.hasGap() {
		lane.startTimer()
	}
}

func (c *LongConnMgr) handleLaneTimeout(lane *laneState) {
	if lane == nil {
		return
	}
	lane.stopTimer()
	lane.expected++
	for !c.flushLane(lane) {
		lane.expected++
		log.ZDebug(c.ctx, "not flushed, add expected seq")
	}
}

func (c *LongConnMgr) flushLane(lane *laneState) bool {
	var flushed bool
	for {
		msg, ok := lane.pending[lane.expected]
		if !ok {
			break
		}
		flushed = true
		delete(lane.pending, lane.expected)
		lane.stopTimer()
		c.dispatchMessage(msg)
		lane.expected++
	}
	if lane.hasGap() {
		lane.startTimer()
	} else {
		lane.stopTimer()
		flushed = true // prevent dead loop
	}
	return flushed
}

func laneByType(laneType ccontext.SendOrderLane, textLane, mediaLane *laneState) *laneState {
	switch laneType {
	case ccontext.SendOrderLaneText:
		return textLane
	case ccontext.SendOrderLaneMedia:
		return mediaLane
	default:
		return nil
	}
}

func (c *LongConnMgr) dispatchMessage(message Message) {
	log.ZDebug(c.ctx, "writePump recv message", "reqIdentifier", message.Message.ReqIdentifier,
		"operationID", message.Message.OperationID, "sendID", message.Message.SendID)

	// A request cancelled while queued must not be written. Its caller has
	// already stopped waiting, and writing it would only add server-side work.
	if message.Ctx != nil {
		select {
		case <-message.Ctx.Done():
			c.notifyMessageResp(message, sdkerrs.ErrCtxDeadline)
			return
		default:
		}
	}

	// The writer only writes. Waiting for a response is moved to a per-request
	// goroutine, so a slow response can never block heartbeat or later messages.
	tempChan, err := c.writeBinaryMsgAndNotRetry(&message.Message)
	if err != nil {
		c.setClosedErr(err)
		_ = c.close()
		c.notifyMessageResp(message, err)
		return
	}
	go c.waitMessageResp(message, tempChan)
}

func (c *LongConnMgr) waitMessageResp(message Message, tempChan chan *GeneralWsResp) {
	ctx := message.Ctx
	if ctx == nil {
		ctx = c.ctx
	}
	timer := time.NewTimer(sendAndWaitTime)
	defer timer.Stop()
	defer c.Syncer.DelCh(message.Message.MsgIncr)

	select {
	case resp, ok := <-tempChan:
		if !ok || resp == nil {
			c.notifyMessageResp(message, sdkerrs.ErrNetwork.WrapMsg("response channel closed"))
			return
		}
		if message.Resp != nil {
			_ = c.Syncer.notifyCh(message.Resp, resp, 1)
		}
	case <-timer.C:
		c.notifyMessageResp(message, sdkerrs.ErrNetworkTimeOut)
	case <-ctx.Done():
		c.notifyMessageResp(message, sdkerrs.ErrCtxDeadline)
	}
}

func (c *LongConnMgr) notifyMessageResp(message Message, cause error) {
	if message.Resp == nil {
		return
	}
	resp := &GeneralWsResp{
		ReqIdentifier: message.Message.ReqIdentifier,
		OperationID:   message.Message.OperationID,
	}
	if cause != nil {
		if code, ok := errs.Unwrap(cause).(errs.CodeError); ok {
			resp.ErrCode = code.Code()
			resp.ErrMsg = code.Msg()
		} else {
			resp.ErrCode = int(sdkerrs.NetworkError)
			resp.ErrMsg = cause.Error()
			log.ZError(c.ctx, "send binary message failed", cause, "reqIdentifier", message.Message.ReqIdentifier)
		}
	}
	_ = c.Syncer.notifyCh(message.Resp, resp, 1)
}

func (c *LongConnMgr) heartbeat(ctx context.Context) {
	// Supervise the heartbeat loop: a recovered panic must not leave the
	// connection without heartbeats until the process restarts.
	for {
		if ctx.Err() != nil {
			return
		}
		c.heartbeatLoop(ctx)
		if ctx.Err() != nil {
			return
		}
		log.ZWarn(ctx, "heartbeat restarting after unexpected exit", nil)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

func (c *LongConnMgr) heartbeatLoop(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			err := fmt.Sprintf("panic: %+v\n%s", r, debug.Stack())
			log.ZWarn(ctx, "heartbeat panic", nil, "panic info", err)
		}
	}()

	log.ZDebug(ctx, "heartbeat start", "goroutine ID:", getGoroutineID())
	timer := time.NewTimer(c.nextHeartbeatDelay())
	defer func() {
		timer.Stop()
		log.ZWarn(c.ctx, "heartbeat closed", nil, "heartbeat", "heartbeat done sdk logout.....")
	}()

	for {
		select {
		case <-ctx.Done():
			log.ZInfo(ctx, "heartbeat done sdk logout.....")
			return
		case <-c.heartbeatWake:
			// 切前后台、重连成功时重置定时器；若连接已就绪立即补发一次心跳，
			// 让回前台/亮屏后的链路尽快得到确认并触发后续同步。
			resetHeartbeatTimer(timer, c.nextHeartbeatDelay())
			if c.IsConnected() {
				c.heartbeatOnce(ctx)
				resetHeartbeatTimer(timer, c.nextHeartbeatDelay())
			}
		case <-timer.C:
			c.heartbeatOnce(ctx)
			resetHeartbeatTimer(timer, c.nextHeartbeatDelay())
		}
	}
}

func (c *LongConnMgr) heartbeatOnce(ctx context.Context) {
	if !c.IsConnected() {
		return
	}
	c.drainPong()
	interval := c.currentHeartbeatInterval()
	log.ZInfo(ctx, "sendPingMessage", "goroutine ID:", getGoroutineID(), "interval", interval.String())
	if err := c.sendPingMessage(ctx); err != nil {
		c.onHeartbeatFailure()
		return
	}
	timer := time.NewTimer(heartbeatAckTimeout)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return
	case <-c.pongCh:
		c.onHeartbeatSuccess(ctx)
	case <-timer.C:
		log.ZWarn(ctx, "heartbeat pong timeout", nil, "timeout", heartbeatAckTimeout.String(), "interval", interval.String())
		c.onHeartbeatFailure()
		_ = c.close()
	}
}

func (c *LongConnMgr) sendPingMessage(ctx context.Context) error {
	c.connWrite.Lock()
	defer c.connWrite.Unlock()
	opid := utils.OperationIDGenerator()
	log.ZDebug(ctx, "ping Message Started", "goroutine ID:", getGoroutineID(), "opid", opid)
	if !c.IsConnected() {
		log.ZDebug(ctx, "ping Message skipped, connection", "connStatus", c.GetConnectionStatus(), "goroutine ID:", getGoroutineID(), "opid", opid)
		return nil
	}
	if err := c.conn.SetWriteDeadline(writeWait); err != nil {
		log.ZWarn(ctx, "ping Message set deadline failed", err, "goroutine ID:", getGoroutineID(), "opid", opid)
		c.setClosedErr(err)
		_ = c.close()
		return err
	}
	if err := c.conn.WriteMessage(PingMessage, []byte(opid)); err != nil {
		log.ZWarn(ctx, "ping Message failed", err, "goroutine ID:", getGoroutineID(), "opid", opid)
		c.setClosedErr(err)
		_ = c.close()
		return err
	}
	return nil
}

func (c *LongConnMgr) drainPong() {
	for {
		select {
		case <-c.pongCh:
			continue
		default:
			return
		}
	}
}

func (c *LongConnMgr) signalHeartbeatWake() {
	select {
	case c.heartbeatWake <- struct{}{}:
	default:
	}
}

func resetHeartbeatTimer(timer *time.Timer, delay time.Duration) {
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	timer.Reset(delay)
}

func (c *LongConnMgr) heartbeatBaseIntervalLocked(now time.Time) time.Duration {
	if !c.IsBackground || c.backgroundSince.IsZero() || now.Sub(c.backgroundSince) < heartbeatBackgroundGrace {
		return heartbeatBaseInterval
	}
	interval := heartbeatBaseInterval + time.Duration(c.heartbeatLevel)*heartbeatStepDuration
	if interval > heartbeatMaxInterval {
		return heartbeatMaxInterval
	}
	return interval
}

func (c *LongConnMgr) currentHeartbeatInterval() time.Duration {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.heartbeatBaseIntervalLocked(time.Now())
}

func (c *LongConnMgr) nextHeartbeatDelay() time.Duration {
	base := c.currentHeartbeatInterval()
	jitter := (rand.Float64()*2 - 1) * (float64(heartbeatJitterPercent) / 100.0)
	delay := time.Duration(float64(base) * (1 + jitter))
	if delay <= 0 {
		return base
	}
	return delay
}

func (c *LongConnMgr) onHeartbeatSuccess(ctx context.Context) {
	c.mutex.Lock()
	now := time.Now()
	level := c.heartbeatLevel
	if !c.IsBackground || c.backgroundSince.IsZero() || now.Sub(c.backgroundSince) < heartbeatBackgroundGrace {
		c.heartbeatLevel = 0
		c.heartbeatOK = 0
		level = 0
	} else {
		c.heartbeatOK++
		if c.heartbeatOK >= heartbeatSuccessToUpgrade {
			c.heartbeatOK = 0
			if c.heartbeatLevel < int((heartbeatMaxInterval-heartbeatBaseInterval)/heartbeatStepDuration) {
				c.heartbeatLevel++
				level = c.heartbeatLevel
			}
		}
	}
	interval := c.heartbeatBaseIntervalLocked(now)
	c.mutex.Unlock()
	log.ZInfo(ctx, "heartbeat pong received", "level", level, "nextInterval", interval.String())
}

func (c *LongConnMgr) onHeartbeatFailure() {
	c.mutex.Lock()
	c.heartbeatLevel = 0
	c.heartbeatOK = 0
	if c.IsBackground {
		c.backgroundSince = time.Now()
	}
	c.mutex.Unlock()
}

func (c *LongConnMgr) onConnectionEstablished() {
	c.mutex.Lock()
	c.heartbeatLevel = 0
	c.heartbeatOK = 0
	if c.IsBackground {
		c.backgroundSince = time.Now()
	}
	c.mutex.Unlock()
	c.signalHeartbeatWake()
}

func (l *laneState) stopTimer() {
	if l.timer == nil {
		return
	}
	if !l.timer.Stop() {
		select {
		case <-l.timer.C:
		default:
		}
	}
	l.active = false
}

func (l *laneState) startTimer() {
	if l.active {
		return
	}
	delay := sendChainMaxWait
	if l.timer == nil {
		l.timer = time.NewTimer(delay)
	} else {
		if !l.timer.Stop() {
			select {
			case <-l.timer.C:
			default:
			}
		}
		l.timer.Reset(delay)
	}
	l.active = true
}

func (l *laneState) hasGap() bool {
	if len(l.pending) == 0 {
		return false
	}
	if _, ok := l.pending[l.expected]; ok {
		return false
	}
	return true
}

func redactURLToken(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "<invalid websocket url>"
	}
	query := parsed.Query()
	if query.Get("token") != "" {
		query.Set("token", "***")
		parsed.RawQuery = query.Encode()
	}
	return parsed.String()
}

func getGoroutineID() int64 {
	buf := make([]byte, 64)
	buf = buf[:runtime.Stack(buf, false)]
	idField := strings.Fields(strings.TrimPrefix(string(buf), "goroutine "))[0]
	id, err := strconv.ParseInt(idField, 10, 64)
	if err != nil {
		return 0
	}
	return id
}

func (c *LongConnMgr) writeBinaryMsgAndNotRetry(msg *GeneralWsReq) (chan *GeneralWsResp, error) {
	msgIncr, tempChan := c.Syncer.AddCh(msg.SendID)
	msg.MsgIncr = msgIncr
	if err := c.writeBinaryMsg(*msg); err != nil {
		c.Syncer.DelCh(msgIncr)
		return nil, err
	}
	return tempChan, nil
}

func (c *LongConnMgr) writeBinaryMsg(req GeneralWsReq) error {
	c.connWrite.Lock()
	defer c.connWrite.Unlock()
	return c.writeBinaryMsgNoLock(req)
}

func (c *LongConnMgr) writeSubInfo(subscribeUserID, unsubscribeUserID []string, lock bool) error {
	opID := utils.OperationIDGenerator()
	sCtx := ccontext.WithOperationID(c.ctx, opID)
	log.ZInfo(sCtx, "writeSubInfo start", "goroutine ID:", getGoroutineID())
	subReq := sdkws.SubUserOnlineStatus{
		SubscribeUserID:   subscribeUserID,
		UnsubscribeUserID: unsubscribeUserID,
	}
	data, err := proto.Marshal(&subReq)
	if err != nil {
		log.ZError(sCtx, "proto.Marshal", err)
		return err
	}
	req := GeneralWsReq{
		ReqIdentifier: constant.WsSubUserOnlineStatus,
		SendID:        ccontext.Info(sCtx).UserID(),
		OperationID:   opID,
		MsgIncr:       utils.OperationIDGenerator(),
		Data:          data,
	}
	if lock {
		return c.writeBinaryMsg(req)
	} else {
		return c.writeBinaryMsgNoLock(req)
	}
}

func (c *LongConnMgr) writeBinaryMsgNoLock(req GeneralWsReq) error {
	encodeBuf, err := c.encoder.Encode(req)
	if err != nil {
		return err
	}
	if c.GetConnectionStatus() != Connected {
		return sdkerrs.ErrNetwork.WrapMsg("connection closed,re conning...")
	}
	_ = c.conn.SetWriteDeadline(writeWait)
	if c.IsCompression {
		resultBuf, compressErr := c.compressor.CompressWithPool(encodeBuf)
		if compressErr != nil {
			return compressErr
		}
		if len(resultBuf) > maxServerFrameSize {
			return sdkerrs.ErrSdkInternal.WrapMsg(fmt.Sprintf("websocket frame exceeds server limit: %d > %d", len(resultBuf), maxServerFrameSize))
		}
		return c.conn.WriteMessage(MessageBinary, resultBuf)
	} else {
		if len(encodeBuf) > maxServerFrameSize {
			return sdkerrs.ErrSdkInternal.WrapMsg(fmt.Sprintf("websocket frame exceeds server limit: %d > %d", len(encodeBuf), maxServerFrameSize))
		}
		return c.conn.WriteMessage(MessageBinary, encodeBuf)
	}
}

func (c *LongConnMgr) stopSend() {
	// Close the signal before taking the lock: a sender may be holding sendMu
	// while blocked on a full channel, and must be able to observe the signal.
	c.sendCloseOnce.Do(func() {
		close(c.sendClosed)
	})
	c.sendMu.Lock()
	defer c.sendMu.Unlock()
	if c.sendStopped {
		return
	}
	c.sendStopped = true
	// Fail every request that was already queued but will never be written.
	for {
		select {
		case message := <-c.send:
			c.notifyMessageResp(message, ErrClientClosed)
		default:
			return
		}
	}
}

func (c *LongConnMgr) close() error {
	c.w.Lock()
	defer c.w.Unlock()
	if c.connStatus == Closed || c.connStatus == Connecting || c.connStatus == DefaultNotConnect {
		return nil
	}
	c.connStatus = Closed
	log.ZWarn(c.ctx, "conn closed", c.getClosedErr())
	return c.conn.Close()
}

func isRecoverableFrameError(err error) bool {
	if err == nil {
		return false
	}
	if err == sdkerrs.ErrMsgDeCompression || err == sdkerrs.ErrMsgDecodeBinaryWs ||
		err == sdkerrs.ErrMsgBinaryTypeNotSupport {
		return true
	}
	if code, ok := errs.Unwrap(err).(errs.CodeError); ok {
		switch code.Code() {
		case sdkerrs.MsgDeCompressionError,
			sdkerrs.MsgDecodeBinaryWsError,
			sdkerrs.MsgBinaryTypeNotSupportError:
			return true
		}
	}
	return false
}

func (c *LongConnMgr) handleMessage(message []byte) error {
	if c.IsCompression {
		var decompressErr error
		message, decompressErr = c.compressor.DecompressWithPool(message)
		if decompressErr != nil {
			log.ZError(c.ctx, "DeCompress failed", decompressErr, message)
			return sdkerrs.ErrMsgDeCompression
		}
	}
	var wsResp GeneralWsResp
	err := c.encoder.Decode(message, &wsResp)
	if err != nil {
		log.ZError(c.ctx, "decodeBinaryWs err", err, "message", message)
		return sdkerrs.ErrMsgDecodeBinaryWs
	}
	ctx := context.WithValue(c.ctx, "operationID", wsResp.OperationID)
	log.ZInfo(ctx, "recv msg", "errCode", wsResp.ErrCode, "errMsg", wsResp.ErrMsg,
		"reqIdentifier", wsResp.ReqIdentifier)
	switch wsResp.ReqIdentifier {
	case constant.PushMsg:
		if err = c.doPushMsg(ctx, wsResp); err != nil {
			log.ZError(ctx, "doWSPushMsg failed", err, "wsResp", wsResp)
		}
	case constant.LogoutMsg:
		if err := c.Syncer.NotifyResp(ctx, wsResp); err != nil {
			log.ZError(ctx, "notifyResp failed", err, "wsResp", wsResp)
		}
		c.mb.Close()
		return sdkerrs.ErrLoginOut
	case constant.KickOnlineMsg:
		log.ZDebug(ctx, "socket receive client kicked offline")
		c.mb.Close()
		err = errs.ErrTokenKicked.WrapMsg("socket receive client kicked offline")
		ccontext.GetApiErrCodeCallback(ctx).OnError(ctx, err)
		return err
	case constant.GetNewestSeq:
		fallthrough
	case constant.PullMsgByRange:
		fallthrough
	case constant.PullMsgBySeqList:
		fallthrough
	case constant.GetConvMaxReadSeq:
		fallthrough
	case constant.PullConvLastMessage:
		fallthrough
	case constant.SendMsg:
		fallthrough
	case constant.SendSignalMsg:
		fallthrough
	case constant.SetBackgroundStatus:
		if err := c.Syncer.NotifyResp(ctx, wsResp); err != nil {
			log.ZError(ctx, "notifyResp failed", err, "reqIdentifier", wsResp.ReqIdentifier, "errCode",
				wsResp.ErrCode, "errMsg", wsResp.ErrMsg, "msgIncr", wsResp.MsgIncr, "operationID", wsResp.OperationID)
		}
	case constant.WsSubUserOnlineStatus:
		if err := c.handlerUserOnlineChange(ctx, wsResp); err != nil {
			log.ZError(ctx, "handlerUserOnlineChange failed", err, "wsResp", wsResp)
		}
	default:
		return sdkerrs.ErrMsgBinaryTypeNotSupport
	}
	return nil
}

func (c *LongConnMgr) handlerUserOnlineChange(ctx context.Context, wsResp GeneralWsResp) error {
	if wsResp.ErrCode != 0 {
		return errs.New("handlerUserOnlineChange failed")
	}
	var tips sdkws.SubUserOnlineStatusTips
	if err := proto.Unmarshal(wsResp.Data, &tips); err != nil {
		return err
	}
	log.ZDebug(ctx, "handlerUserOnlineChange", "tips", &tips)
	c.callbackUserOnlineChange(c.sub.setUserState(tips.Subscribers))
	return nil
}

func (c *LongConnMgr) GetUserOnlinePlatformIDs(ctx context.Context, userIDs []string) (map[string][]int32, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Second*5)
	defer cancel()
	exist, wait, subUserIDs, unsubUserIDs := c.sub.getUserOnline(userIDs)
	if len(subUserIDs)+len(unsubUserIDs) > 0 {
		if err := c.writeSubInfo(subUserIDs, unsubUserIDs, true); err != nil {
			c.sub.writeFailed(wait, err)
			return nil, err
		}
	}
	for userID, statues := range wait {
		select {
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		case <-statues.Done():
			online, err := statues.Result()
			if err != nil {
				return nil, err
			}
			exist[userID] = online
		}
	}
	return exist, nil
}

func (c *LongConnMgr) UnsubscribeUserOnlinePlatformIDs(ctx context.Context, userIDs []string) error {
	if len(userIDs) > 0 {
		c.sub.unsubscribe(userIDs)
	}
	return nil
}

func (c *LongConnMgr) writeConnFirstSubMsg(ctx context.Context) error {
	userIDs := c.sub.getNewConnSubUserIDs()
	log.ZDebug(ctx, "writeConnFirstSubMsg getNewConnSubUserIDs", "userIDs", userIDs)
	if len(userIDs) == 0 {
		return nil
	}
	if err := c.writeSubInfo(userIDs, nil, false); err != nil {
		c.sub.onConnClosed(err)
		return err
	}
	return nil
}

func (c *LongConnMgr) callbackUserOnlineChange(users map[string][]int32) {
	log.ZDebug(c.ctx, "#### ===> callbackUserOnlineChange", "users", users)
	if len(users) == 0 {
		return
	}
	c.userOnline(users)
	//for userID, onlinePlatformIDs := range users {
	//	status := userPb.OnlineStatus{
	//		UserID:      userID,
	//		PlatformIDs: onlinePlatformIDs,
	//	}
	//	if len(status.PlatformIDs) == 0 {
	//		status.Status = constant.Offline
	//	} else {
	//		status.Status = constant.Online
	//	}
	//	c.userOnline.OnUserStatusChanged(utils.StructToJsonString(users))
	//}
}

func (c *LongConnMgr) IsConnected() bool {
	c.w.Lock()
	defer c.w.Unlock()
	if c.connStatus == Connected {
		return true
	}
	return false

}
func (c *LongConnMgr) GetConnectionStatus() int {
	c.w.Lock()
	defer c.w.Unlock()
	return c.connStatus
}

func (c *LongConnMgr) SetConnectionStatus(status int) {
	c.w.Lock()
	defer c.w.Unlock()
	c.connStatus = status
}

func (c *LongConnMgr) reConn(ctx context.Context, num *int) (needRecon bool, err error) {
	if c.IsConnected() {
		return true, nil
	}
	c.listener.OnConnecting()
	c.SetConnectionStatus(Connecting)
	url := fmt.Sprintf("%s?sendID=%s&token=%s&platformID=%d&operationID=%s&isBackground=%t&sdkType=go",
		ccontext.Info(ctx).WsAddr(), ccontext.Info(ctx).UserID(), ccontext.Info(ctx).Token(),
		ccontext.Info(ctx).PlatformID(), ccontext.Info(ctx).OperationID(), c.GetBackground())
	if c.IsCompression {
		url += fmt.Sprintf("&compression=%s", "gzip")
	}
	log.ZDebug(ctx, "conn start", "url", redactURLToken(url))
	// Dial must not hold connWrite. A slow or half-open handshake would otherwise
	// block every business write and every heartbeat for the whole handshake.
	resp, err := c.conn.Dial(url, nil)
	if err != nil {
		c.SetConnectionStatus(Closed)
		if resp != nil {
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				return true, err
			}
			log.ZInfo(ctx, "reConn resp", "body", string(body))
			var apiResp struct {
				ErrCode int    `json:"errCode"`
				ErrMsg  string `json:"errMsg"`
				ErrDlt  string `json:"errDlt"`
			}
			if err := json.Unmarshal(body, &apiResp); err != nil {
				return true, err
			}
			err = errs.NewCodeError(apiResp.ErrCode, apiResp.ErrMsg).WithDetail(apiResp.ErrDlt).Wrap()
			ccontext.GetApiErrCodeCallback(ctx).OnError(ctx, err)
			switch apiResp.ErrCode {
			case
				errs.TokenExpiredError,
				errs.TokenInvalidError,
				errs.TokenMalformedError,
				errs.TokenNotValidYetError,
				errs.TokenUnknownError,
				errs.TokenNotExistError,
				errs.TokenKickedError:
				return false, err
			default:
				return true, err
			}
		}
		c.listener.OnConnectFailed(sdkerrs.NetworkError, err.Error())
		return true, err
	}
	// Close() may be called while the handshake is in flight. Publish the new
	// socket only if the manager is still Connecting, and do that atomically so a
	// concurrent Close cannot be overwritten by a Connected state.
	c.w.Lock()
	if c.connStatus != Connecting {
		c.w.Unlock()
		_ = c.conn.Close()
		return true, ErrClientClosed
	}
	c.connStatus = Connected
	c.w.Unlock()

	// Publish the new connection and write the first subscription while holding
	// connWrite, so no business frame can race ahead of it. The lock is held only
	// for one bounded write, not for the handshake.
	c.connWrite.Lock()
	c.conn.SetPongHandler(c.pongHandler)
	c.conn.SetPingHandler(c.pingHandler)
	c.ctx = newContext(c.conn.LocalAddr())
	c.ctx = context.WithValue(ctx, "ConnContext", c.ctx)
	err = c.writeConnFirstSubMsg(ctx)
	c.connWrite.Unlock()
	if err != nil {
		log.ZError(ctx, "first write user online sub info error", err)
		ccontext.GetApiErrCodeCallback(ctx).OnError(ctx, err)
		c.listener.OnConnectFailed(sdkerrs.NetworkError, err.Error())
		_ = c.close()
		return true, err
	}
	c.listener.OnConnectSuccess()
	c.sub.onConnSuccess()
	*num++
	log.ZInfo(c.ctx, "long conn establish success", "localAddr", c.conn.LocalAddr(), "connNum", *num)
	c.reconnectStrategy.Reset()
	c.onConnectionEstablished()
	_ = common.TriggerCmdConnected(ctx, c.pushMsgAndMaxSeqCh)
	return true, nil
}

func (c *LongConnMgr) doBatch(ctxs []context.Context, msg *sdkws.PushMessages) {
	var ctx context.Context
	switch len(ctxs) {
	case 0:
		return
	case 1:
		ctx = ctxs[0]
	default:
		var buf bytes.Buffer
		buf.WriteString("Batch_")
		for _, v := range ctxs {
			operationID := mcontext.GetOperationID(v)
			if operationID != "" {
				buf.WriteString(operationID)
				buf.WriteString("$")
			}
		}
		data := buf.Bytes()
		data = data[:len(data)-1]
		ctx = mcontext.SetOperationID(ctxs[0], string(data))
	}
	if err := common.TriggerCmdPushMsg(ctx, msg, c.pushMsgAndMaxSeqCh); err != nil {
		log.ZError(ctx, "doBatch DispatchPushMsg", err, "msg", msg)
		// The push could not be handed to the local consumer. Do not silently
		// lose it: schedule a sequence-based sync so the gap is pulled again.
		go func() {
			if syncErr := common.TriggerCmdWakeUpDataSync(ctx, c.pushMsgAndMaxSeqCh); syncErr != nil {
				log.ZError(ctx, "doBatch recovery sync trigger failed", syncErr)
			}
		}()
	}
}

func (c *LongConnMgr) doPushMsg(ctx context.Context, wsResp GeneralWsResp) error {
	var msg sdkws.PushMessages
	err := proto.Unmarshal(wsResp.Data, &msg)
	if err != nil {
		return err
	}
	log.ZDebug(ctx, "recv push msg", "msgNum", len(msg.Msgs), "notificationNum", len(msg.NotificationMsgs), "msg", &msg)
	c.mb.Enqueue(ctx, &msg)
	return nil
}
func (c *LongConnMgr) Close(ctx context.Context) {
	c.w.Lock()
	prev := c.connStatus
	if prev == Closed || prev == DefaultNotConnect {
		c.w.Unlock()
		log.ZInfo(ctx, "conn already closed")
		return
	}
	c.connStatus = Closed
	c.w.Unlock()

	log.ZInfo(ctx, "network change conn close")
	c.setClosedErr(errors.New("closed by client network change"))
	if prev == Connected {
		if err := c.conn.Close(); err != nil {
			log.ZWarn(ctx, "actively close err", err)
		}
	}
}
func (c *LongConnMgr) GetBackground() bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.IsBackground
}
func (c *LongConnMgr) SetBackground(isBackground bool) {
	c.mutex.Lock()
	changed := c.IsBackground != isBackground
	c.IsBackground = isBackground
	if changed {
		c.heartbeatLevel = 0
		c.heartbeatOK = 0
		if isBackground {
			c.backgroundSince = time.Now()
		} else {
			c.backgroundSince = time.Time{}
		}
	}
	interval := c.heartbeatBaseIntervalLocked(time.Now())
	c.mutex.Unlock()
	if changed {
		ctx := c.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		log.ZInfo(ctx, "app background status changed", "isBackground", isBackground, "heartbeatInterval", interval.String())
		c.signalHeartbeatWake()
	}
}

// receive ping and send pong.
func (c *LongConnMgr) pingHandler(_ string) error {
	if err := c.conn.SetReadDeadline(pongWait); err != nil {
		return err
	}

	return c.writePongMsg()
}

// when client send pong.
func (c *LongConnMgr) pongHandler(appData string) error {
	log.ZDebug(c.ctx, "server Pong Message Received", "appData", appData)
	if err := c.conn.SetReadDeadline(pongWait); err != nil {
		return err
	}
	select {
	case c.pongCh <- struct{}{}:
	default:
	}
	return nil
}

func (c *LongConnMgr) writePongMsg() error {
	c.connWrite.Lock()
	defer c.connWrite.Unlock()

	err := c.conn.SetWriteDeadline(writeWait)
	if err != nil {
		return err
	}

	return c.conn.WriteMessage(PongMessage, nil)
}
