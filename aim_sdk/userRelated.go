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

package aim_sdk

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	"unsafe"

	"aim/aim-sdk-core/internal/flagconst"
	"aim/aim-sdk-core/internal/third/file"

	"aim/aim-sdk-core/internal/relation"

	"aim/aim-sdk-core/aim_sdk_callback"
	"aim/aim-sdk-core/core"
	conv "aim/aim-sdk-core/internal/conversation_msg"
	"aim/aim-sdk-core/internal/group"
	"aim/aim-sdk-core/internal/interaction"
	"aim/aim-sdk-core/internal/third"
	"aim/aim-sdk-core/internal/user"
	"aim/aim-sdk-core/pkg/ccontext"
	"aim/aim-sdk-core/pkg/common"
	"aim/aim-sdk-core/pkg/constant"
	"aim/aim-sdk-core/pkg/db"
	"aim/aim-sdk-core/pkg/db/db_interface"
	"aim/aim-sdk-core/pkg/db/model_struct"
	"aim/aim-sdk-core/pkg/ephemeral"
	"aim/aim-sdk-core/pkg/sdkerrs"
	"aim/aim-sdk-core/sdk_struct"
	"github.com/aim-im/aim-protocol/push"
	"github.com/aim-im/aim-protocol/sdkws"
	"github.com/aim-im/aim-tools/errs"
	"github.com/aim-im/aim-tools/log"
	"github.com/aim-im/aim-tools/utils/jsonutil"
)

const (
	LogoutStatus = iota + 1
	Logging
	Logged
)

const (
	LogoutTips = "js sdk socket close"
)

var (
	// UserForSDK Client-independent user class
	UserForSDK *LoginMgr
)

// CheckResourceLoad checks the SDK is resource load status.
func CheckResourceLoad(uSDK *LoginMgr, funcName string) error {
	if uSDK == nil {
		return errs.New("SDK not initialized,userForSDK is nil", "funcName", funcName).Wrap()
	}

	if funcName == "" {
		return nil
	}

	parts := strings.Split(funcName, ".")
	shortFuncName := parts[len(parts)-1]
	if shortFuncName == "Login-fm" || shortFuncName == "Log-fm" {
		return nil
	}

	if uSDK.getLoginStatus(context.Background()) != Logged {
		return errs.New("SDK not logged in", "funcName", funcName).Wrap()
	}

	return nil
}

type LoginMgr struct {
	relation     *relation.Relation
	group        *group.Group
	conversation *conv.Conversation
	user         *user.User
	file         *file.File

	db           db_interface.DataBase
	longConnMgr  *interaction.LongConnMgr
	msgSyncer    *interaction.MsgSyncer
	third        *third.Third
	token        string
	loginUserID  string
	connListener aim_sdk_callback.OnConnListener

	justOnceFlag bool

	w           sync.Mutex
	loginStatus int

	groupListener        aim_sdk_callback.OnGroupListener
	friendshipListener   aim_sdk_callback.OnFriendshipListener
	conversationListener aim_sdk_callback.OnConversationListener
	advancedMsgListener  aim_sdk_callback.OnAdvancedMsgListener
	batchMsgListener     aim_sdk_callback.OnBatchMsgListener
	userListener         aim_sdk_callback.OnUserListener
	signalingListener    aim_sdk_callback.OnSignalingListener
	businessListener     aim_sdk_callback.OnCustomBusinessListener
	msgKvListener        aim_sdk_callback.OnMessageKvInfoListener
	ephemeralListener    aim_sdk_callback.OnEphemeralListener

	conversationCh chan common.Cmd2Value
	cmdWsCh        chan common.Cmd2Value
	msgSyncerCh    chan common.Cmd2Value
	loginMgrCh     chan common.Cmd2Value

	ctx       context.Context
	cancel    context.CancelFunc
	tlsConfig *tls.Config
	info      *ccontext.GlobalConfig
	id2MinSeq map[string]int64

	// delegate 是可选的统一 Client 桥（见 delegate.go）。未设置时遗留 API 行为不变。
	delegate   Delegate
	delegateMu sync.RWMutex
}

func (u *LoginMgr) GroupListener() aim_sdk_callback.OnGroupListener {
	return u.groupListener
}

func (u *LoginMgr) FriendshipListener() aim_sdk_callback.OnFriendshipListener {
	return u.friendshipListener
}

func (u *LoginMgr) ConversationListener() aim_sdk_callback.OnConversationListener {
	return u.conversationListener
}

func (u *LoginMgr) AdvancedMsgListener() aim_sdk_callback.OnAdvancedMsgListener {
	return u.advancedMsgListener
}

func (u *LoginMgr) BatchMsgListener() aim_sdk_callback.OnBatchMsgListener {
	return u.batchMsgListener
}

func (u *LoginMgr) UserListener() aim_sdk_callback.OnUserListener {
	return u.userListener
}

func (u *LoginMgr) SignalingListener() aim_sdk_callback.OnSignalingListener {
	return u.signalingListener
}

func (u *LoginMgr) BusinessListener() aim_sdk_callback.OnCustomBusinessListener {
	return u.businessListener
}

func (u *LoginMgr) MsgKvListener() aim_sdk_callback.OnMessageKvInfoListener {
	return u.msgKvListener
}

func (u *LoginMgr) Exit() {
	u.cancel()
}

func (u *LoginMgr) GetToken() string {
	return u.token
}

func (u *LoginMgr) Third() *third.Third {
	return u.third
}

func (u *LoginMgr) ImConfig() sdk_struct.IMConfig {
	return sdk_struct.IMConfig{
		PlatformID:           u.info.PlatformID,
		ApiAddr:              u.info.ApiAddr,
		WsAddr:               u.info.WsAddr,
		DataDir:              u.info.DataDir,
		LogLevel:             u.info.LogLevel,
		IsExternalExtensions: u.info.IsExternalExtensions,
	}
}

func (u *LoginMgr) Conversation() *conv.Conversation {
	return u.conversation
}

func (u *LoginMgr) User() *user.User {
	return u.user
}

func (u *LoginMgr) File() *file.File {
	return u.file
}

func (u *LoginMgr) Group() *group.Group {
	return u.group
}

func (u *LoginMgr) Relation() *relation.Relation {
	return u.relation
}

func (u *LoginMgr) SetConversationListener(conversationListener aim_sdk_callback.OnConversationListener) {
	u.conversationListener = conversationListener
}

func (u *LoginMgr) SetAdvancedMsgListener(advancedMsgListener aim_sdk_callback.OnAdvancedMsgListener) {
	u.advancedMsgListener = advancedMsgListener
}

func (u *LoginMgr) SetMessageKvInfoListener(messageKvInfoListener aim_sdk_callback.OnMessageKvInfoListener) {
	u.msgKvListener = messageKvInfoListener
}

func (u *LoginMgr) SetBatchMsgListener(batchMsgListener aim_sdk_callback.OnBatchMsgListener) {
	u.batchMsgListener = batchMsgListener
}

func (u *LoginMgr) SetFriendshipListener(friendshipListener aim_sdk_callback.OnFriendshipListener) {
	u.friendshipListener = friendshipListener
}

func (u *LoginMgr) SetGroupListener(groupListener aim_sdk_callback.OnGroupListener) {
	u.groupListener = groupListener
}

func (u *LoginMgr) SetUserListener(userListener aim_sdk_callback.OnUserListener) {
	u.userListener = userListener
}

func (u *LoginMgr) SetCustomBusinessListener(listener aim_sdk_callback.OnCustomBusinessListener) {
	u.businessListener = listener
}

// SetEphemeralListener 注册消息生命周期事件回调（与其它 listener 同一套注册机制）。
func (u *LoginMgr) SetEphemeralListener(listener aim_sdk_callback.OnEphemeralListener) {
	u.ephemeralListener = listener
}

// EphemeralListener 返回当前注册的生命周期监听器（可能为 nil）。
func (u *LoginMgr) EphemeralListener() aim_sdk_callback.OnEphemeralListener {
	return u.ephemeralListener
}
func (u *LoginMgr) GetLoginUserID() string {
	return u.loginUserID
}

// maskUserID keeps diagnostic correlation without writing the full user id to
// logs. Short ids are fully masked.
func maskUserID(userID string) string {
	if userID == "" {
		return ""
	}
	if len(userID) <= 4 {
		return "****"
	}
	return userID[:2] + "****" + userID[len(userID)-2:]
}
func (u *LoginMgr) logoutListener(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			err := fmt.Sprintf("panic: %+v\n%s", r, debug.Stack())

			log.ZWarn(ctx, "logoutListener panic", nil, "panic info", err)
		}
	}()

	for {
		select {
		case <-u.loginMgrCh:
			log.ZDebug(ctx, "logoutListener exit")
			err := u.logout(ctx, true)
			if err != nil {
				log.ZError(ctx, "logout error", err)
			}
		case <-ctx.Done():
			log.ZInfo(ctx, "logoutListener done sdk logout.....")
			return
		}
	}

}

func NewLoginMgr() *LoginMgr {
	return &LoginMgr{
		info: &ccontext.GlobalConfig{},
	}
}
func (u *LoginMgr) getLoginStatus(_ context.Context) int {
	u.w.Lock()
	defer u.w.Unlock()
	return u.loginStatus
}
func (u *LoginMgr) setLoginStatus(status int) {
	u.w.Lock()
	defer u.w.Unlock()
	u.loginStatus = status
}
func (u *LoginMgr) checkSendingMessage(ctx context.Context) {
	sendingMessages, err := u.db.GetAllSendingMessages(ctx)
	if err != nil {
		log.ZError(ctx, "GetAllSendingMessages failed", err)
	}
	for _, message := range sendingMessages {
		if err := u.handlerSendingMsg(ctx, message); err != nil {
			log.ZError(ctx, "handlerSendingMsg failed", err, "message", message)
		}
		if err := u.db.DeleteSendingMessage(ctx, message.ConversationID, message.ClientMsgID); err != nil {
			log.ZError(ctx, "DeleteSendingMessage failed", err, "conversationID", message.ConversationID, "clientMsgID", message.ClientMsgID)
		}
	}
}

func (u *LoginMgr) handlerSendingMsg(ctx context.Context, sendingMsg *model_struct.LocalSendingMessages) error {
	tableMessage, err := u.db.GetMessage(ctx, sendingMsg.ConversationID, sendingMsg.ClientMsgID)
	if err != nil {
		return err
	}
	if tableMessage.Status != constant.MsgStatusSending {
		return nil
	}
	err = u.db.UpdateMessage(ctx, sendingMsg.ConversationID, &model_struct.LocalChatLog{ClientMsgID: sendingMsg.ClientMsgID, Status: constant.MsgStatusSendFailed})
	if err != nil {
		return err
	}
	conversation, err := u.db.GetConversation(ctx, sendingMsg.ConversationID)
	if err != nil {
		return err
	}
	latestMsg := &sdk_struct.MsgStruct{}
	if err := json.Unmarshal([]byte(conversation.LatestMsg), &latestMsg); err != nil {
		return err
	}
	if latestMsg.ClientMsgID == sendingMsg.ClientMsgID {
		latestMsg.Status = constant.MsgStatusSendFailed
		conversation.LatestMsg = jsonutil.StructToJsonString(latestMsg)
		return u.db.UpdateConversation(ctx, conversation)
	}
	return nil
}

func (u *LoginMgr) login(ctx context.Context, userID, token string) error {
	if u.getLoginStatus(ctx) == Logged {
		return sdkerrs.ErrLoginRepeat
	}
	u.setLoginStatus(Logging)
	log.ZDebug(ctx, "login start... ", "userIDMasked", maskUserID(userID))
	t1 := time.Now()

	u.info.UserID = userID
	u.info.Token = token
	u.token = token
	u.loginUserID = userID
	var err error
	u.db, err = db.NewDataBase(ctx, userID, u.info.DataDir, int(u.info.LogLevel))
	if err != nil {
		return sdkerrs.ErrSdkInternal.WrapMsg("init database " + err.Error())
	}
	u.checkSendingMessage(ctx)
	log.ZDebug(ctx, "NewDataBase ok", "userIDMasked", maskUserID(userID), "login cost time", time.Since(t1))
	u.user = user.NewUser(u.db, u.loginUserID, u.conversationCh)
	u.file = file.NewFile(u.db, u.loginUserID)
	// Media parts are PUT to presigned object-storage URLs, which may be served
	// by the same private CA as the API; hand the CA bundle to the upload client.
	u.file.SetTLSCAPem(u.info.TLSCAPem)
	u.relation = relation.NewFriend(u.loginUserID, u.db, u.user, u.conversationCh)

	u.group = group.NewGroup(u.loginUserID, u.db, u.conversationCh)
	u.third = third.NewThird(u.info.PlatformID, u.loginUserID, u.info.SystemType, u.info.LogFilePath, u.file)
	log.ZDebug(ctx, "forcedSynchronization success...", "login cost time: ", time.Since(t1))

	u.msgSyncer, _ = interaction.NewMsgSyncer(ctx, u.conversationCh, u.msgSyncerCh, u.loginUserID, u.longConnMgr, u.db, 0)
	u.conversation = conv.NewConversation(ctx, u.longConnMgr, u.db, u.conversationCh, u.msgSyncerCh,
		u.relation, u.group, u.user, u.file)
	u.setListener(ctx)

	// 生命周期后台清理：登录后启动（批量扫描 + 冷启动补偿），登出时随 ctx 取消退出。
	u.conversation.StartEphemeral(ctx)

	u.run(ctx)
	u.setLoginStatus(Logged)
	log.ZDebug(ctx, "login success...", "login cost time: ", time.Since(t1))
	return nil
}

func (u *LoginMgr) setListener(ctx context.Context) {
	setListener(ctx, &u.userListener, u.UserListener, u.user.SetListener, newEmptyUserListener)
	setListener(ctx, &u.friendshipListener, u.FriendshipListener, u.relation.SetListener, newEmptyFriendshipListener)
	setListener(ctx, &u.groupListener, u.GroupListener, u.group.SetGroupListener, newEmptyGroupListener)
	setListener(ctx, &u.conversationListener, u.ConversationListener, u.conversation.SetConversationListener, newEmptyConversationListener)
	setListener(ctx, &u.advancedMsgListener, u.AdvancedMsgListener, u.conversation.SetMsgListener, newEmptyAdvancedMsgListener)
	setListener(ctx, &u.batchMsgListener, u.BatchMsgListener, u.conversation.SetBatchMsgListener, nil)
	setListener(ctx, &u.businessListener, u.BusinessListener, u.conversation.SetBusinessListener, newEmptyCustomBusinessListener)
	if u.ephemeralListener != nil {
		// 只有端上真的注册了生命周期监听器才注入，避免无谓的回调开销。
		u.conversation.SetEphemeralListener(func() ephemeral.Listener {
			return ephemeralListenerAdapter{listener: u.ephemeralListener}
		})
	}
}

func setListener[T any](ctx context.Context, listener *T, getter func() T, setFunc func(listener func() T), newFunc func(context.Context) T) {
	if *(*unsafe.Pointer)(unsafe.Pointer(listener)) == nil && newFunc != nil {
		*listener = newFunc(ctx)
	}
	setFunc(getter)
}

func (u *LoginMgr) run(ctx context.Context) {
	u.longConnMgr.Run(ctx)
	go u.msgSyncer.DoListener(ctx)
	go common.DoListener(u.ctx, u.conversation)
	go u.logoutListener(ctx)
}

func (u *LoginMgr) InitSDK(config sdk_struct.IMConfig, listener aim_sdk_callback.OnConnListener) bool {
	if listener == nil {
		return false
	}
	tlsCfg, err := core.NewTLSConfig(config.TLSCAPem)
	if err != nil {
		return false
	}
	u.info = &ccontext.GlobalConfig{}
	u.info.IMConfig = config
	u.connListener = listener
	u.tlsConfig = tlsCfg
	u.initResources()
	return true
}

func (u *LoginMgr) Context() context.Context {
	return u.ctx
}

func (u *LoginMgr) initResources() {
	ctx := ccontext.WithInfo(context.Background(), u.info)
	u.ctx, u.cancel = context.WithCancel(ctx)
	var convChanLen int
	if flagconst.TestMode {
		convChanLen = 100000
	} else {
		convChanLen = 1000
	}
	u.conversationCh = make(chan common.Cmd2Value, convChanLen)
	u.msgSyncerCh = make(chan common.Cmd2Value, 1000)
	u.loginMgrCh = make(chan common.Cmd2Value, 1)
	u.longConnMgr = interaction.NewLongConnMgr(u.ctx, u.connListener, u.userOnlineStatusChange, u.msgSyncerCh, u.loginMgrCh)
	u.longConnMgr.SetTLSConfig(u.tlsConfig)
	u.ctx = ccontext.WithApiErrCode(u.ctx, &apiErrCallback{loginMgrCh: u.loginMgrCh, listener: u.connListener})
	u.setLoginStatus(LogoutStatus)
}

func (u *LoginMgr) userOnlineStatusChange(users map[string][]int32) {
	u.User().UserOnlineStatusChange(users)
}

func (u *LoginMgr) UnInitSDK() {
	if u.getLoginStatus(context.Background()) == Logged {
		fmt.Println("sdk not logout, please logout first")
		return
	}
	u.info = nil
	u.setLoginStatus(0)
}

// token error recycle recourse, kicked not recycle
func (u *LoginMgr) logout(ctx context.Context, isTokenValid bool) error {
	if ccontext.Info(ctx).OperationID() == LogoutTips {
		isTokenValid = true
	}
	if !isTokenValid {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		err := u.longConnMgr.SendReqWaitResp(ctx, &push.DelUserPushTokenReq{UserID: u.info.UserID, PlatformID: u.info.PlatformID}, constant.LogoutMsg, &push.DelUserPushTokenResp{})
		if err != nil {
			log.ZWarn(ctx, "TriggerCmdLogout server recycle resources failed...", err)
		} else {
			log.ZDebug(ctx, "TriggerCmdLogout server recycle resources success...")
		}
	}
	u.Exit()
	err := u.db.Close(u.ctx)
	if err != nil {
		log.ZWarn(ctx, "TriggerCmdLogout db recycle resources failed...", err)
	}
	// user object must be rest  when user logout
	u.initResources()
	log.ZDebug(ctx, "TriggerCmdLogout client success...",
		"isTokenValid", isTokenValid)
	return nil
}

func (u *LoginMgr) SetBackgroundStatus(isBackground bool) {
	if u.longConnMgr != nil {
		u.longConnMgr.SetBackground(isBackground)
	}
}

func (u *LoginMgr) setAppBackgroundStatus(ctx context.Context, isBackground bool) error {
	u.SetBackgroundStatus(isBackground)
	if !isBackground {
		// Wake-up sync must not depend on the best-effort WS notification
		// succeeding. If the socket is down, the connection sync will reconcile
		// the same range later.
		_ = common.TriggerCmdWakeUpDataSync(ctx, u.msgSyncerCh)
	}

	var resp sdkws.SetAppBackgroundStatusResp
	return u.longConnMgr.SendReqWaitResp(ctx, &sdkws.SetAppBackgroundStatusReq{UserID: u.loginUserID, IsBackground: isBackground}, constant.SetBackgroundStatus, &resp)
}

func (u *LoginMgr) LongConnMgr() *interaction.LongConnMgr {
	return u.longConnMgr
}
