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

//go:build cgo

// Package main builds the AIM SDK C ABI shared library. It is intentionally a
// thin transport layer: all business logic stays in the Go aim_sdk package.
package main

/*
#include <stdlib.h>

typedef void (*aim_event_cb)(const char* event_json, void* user_data);
typedef void (*aim_result_cb)(int code, const char* data, const char* err_msg, void* user_data);

static void aim_call_event(void* cb, const char* event_json, void* user_data) {
	if (cb != NULL) {
		((aim_event_cb)cb)(event_json, user_data);
	}
}

static void aim_call_result(void* cb, int code, const char* data, const char* err_msg, void* user_data) {
	if (cb != NULL) {
		((aim_result_cb)cb)(code, data, err_msg, user_data);
	}
}
*/
import "C"

import (
	"encoding/json"
	"fmt"
	"sync"
	"unsafe"

	"github.com/aim-im/aim-core-sdk/v3/aim_sdk"
	"github.com/aim-im/aim-core-sdk/v3/aim_sdk_callback"
	"github.com/aim-im/aim-core-sdk/v3/version"
)

func main() {}

var (
	callbackMu sync.RWMutex
	eventCB    unsafe.Pointer
	eventData  unsafe.Pointer
)

//export aim_sdk_version
func aim_sdk_version() *C.char {
	return C.CString(version.Version)
}

//export aim_sdk_free_string
func aim_sdk_free_string(value *C.char) {
	if value != nil {
		C.free(unsafe.Pointer(value))
	}
}

//export aim_sdk_set_event_callback
func aim_sdk_set_event_callback(cb unsafe.Pointer, userData unsafe.Pointer) {
	callbackMu.Lock()
	eventCB = cb
	eventData = userData
	callbackMu.Unlock()
}

func emitRaw(event, raw string) {
	callbackMu.RLock()
	cb, ud := eventCB, eventData
	callbackMu.RUnlock()
	if cb == nil {
		return
	}

	var data any = json.RawMessage("null")
	if raw != "" {
		if json.Valid([]byte(raw)) {
			data = json.RawMessage(raw)
		} else {
			data = raw
		}
	}
	payload, err := json.Marshal(struct {
		Event string `json:"event"`
		Data  any    `json:"data"`
	}{Event: event, Data: data})
	if err != nil {
		return
	}
	cPayload := C.CString(string(payload))
	defer C.free(unsafe.Pointer(cPayload))
	C.aim_call_event(cb, cPayload, ud)
}

func emitValue(event string, value any) {
	raw, err := json.Marshal(value)
	if err != nil {
		return
	}
	emitRaw(event, string(raw))
}

type resultBridge struct {
	cb unsafe.Pointer
	ud unsafe.Pointer
}

func (b resultBridge) OnSuccess(data string) {
	if b.cb == nil {
		return
	}
	cData := C.CString(data)
	defer C.free(unsafe.Pointer(cData))
	C.aim_call_result(b.cb, 0, cData, nil, b.ud)
}

func (b resultBridge) OnError(errCode int32, errMsg string) {
	if b.cb == nil {
		return
	}
	cMsg := C.CString(errMsg)
	defer C.free(unsafe.Pointer(cMsg))
	C.aim_call_result(b.cb, C.int(errCode), nil, cMsg, b.ud)
}

func (b resultBridge) OnProgress(progress int) {
	emitValue("OnSendMessageProgress", progress)
}

//export aim_sdk_init
func aim_sdk_init(configJSON, operationID *C.char) C.int {
	if configJSON == nil || operationID == nil {
		return -1
	}
	ok := aim_sdk.InitSDK(eventSink, C.GoString(operationID), C.GoString(configJSON))
	if !ok {
		return -2
	}
	aim_sdk.SetGroupListener(eventSink)
	aim_sdk.SetConversationListener(eventSink)
	aim_sdk.SetAdvancedMsgListener(eventSink)
	aim_sdk.SetBatchMsgListener(eventSink)
	aim_sdk.SetUserListener(eventSink)
	aim_sdk.SetFriendListener(eventSink)
	aim_sdk.SetCustomBusinessListener(eventSink)
	aim_sdk.SetMessageKvInfoListener(eventSink)
	return 0
}

//export aim_sdk_uninit
func aim_sdk_uninit(operationID *C.char) {
	if operationID == nil {
		return
	}
	defer func() { _ = recover() }()
	aim_sdk.UnInitSDK(C.GoString(operationID))
}

//export aim_sdk_login
func aim_sdk_login(userID, token, operationID *C.char, cb unsafe.Pointer, userData unsafe.Pointer) (code C.int) {
	if userID == nil || token == nil || operationID == nil {
		return -1
	}
	defer func() {
		if r := recover(); r != nil {
			resultBridge{cb: cb, ud: userData}.OnError(-1, fmt.Sprintf("panic: %v", r))
			code = -2
		}
	}()
	aim_sdk.Login(resultBridge{cb: cb, ud: userData}, C.GoString(operationID), C.GoString(userID), C.GoString(token))
	return 0
}

//export aim_sdk_logout
func aim_sdk_logout(operationID *C.char, cb unsafe.Pointer, userData unsafe.Pointer) (code C.int) {
	if operationID == nil {
		return -1
	}
	defer func() {
		if r := recover(); r != nil {
			resultBridge{cb: cb, ud: userData}.OnError(-1, fmt.Sprintf("panic: %v", r))
			code = -2
		}
	}()
	aim_sdk.Logout(resultBridge{cb: cb, ud: userData}, C.GoString(operationID))
	return 0
}

//export aim_sdk_call
func aim_sdk_call(method, argsJSON, operationID *C.char, cb unsafe.Pointer, userData unsafe.Pointer) C.int {
	if method == nil || operationID == nil {
		return -1
	}
	name := C.GoString(method)
	args := "{}"
	if argsJSON != nil {
		args = C.GoString(argsJSON)
	}
	op := C.GoString(operationID)
	bridge := resultBridge{cb: cb, ud: userData}

	if aim_sdk.MethodKind(name) == "async" {
		go func() {
			defer func() {
				if r := recover(); r != nil {
					bridge.OnError(-1, fmt.Sprintf("panic: %v", r))
				}
			}()
			_, _ = aim_sdk.Invoke(bridge, op, name, args)
		}()
		return 0
	}

	go func() {
		defer func() {
			if r := recover(); r != nil {
				bridge.OnError(-1, fmt.Sprintf("panic: %v", r))
			}
		}()
		result, err := aim_sdk.Invoke(bridge, op, name, args)
		if err != nil {
			bridge.OnError(-1, err.Error())
			return
		}
		bridge.OnSuccess(result)
	}()
	return 0
}

//export aim_sdk_get_login_status
func aim_sdk_get_login_status(operationID *C.char) C.int {
	if operationID == nil {
		return 0
	}
	defer func() { _ = recover() }()
	return C.int(aim_sdk.GetLoginStatus(C.GoString(operationID)))
}

//export aim_sdk_get_login_user_id
func aim_sdk_get_login_user_id() *C.char {
	defer func() { _ = recover() }()
	return C.CString(aim_sdk.GetLoginUserID())
}

type eventSinkType struct{}

var eventSink = &eventSinkType{}

func (eventSinkType) OnConnecting() { emitRaw("OnConnecting", "") }
func (eventSinkType) OnConnectSuccess() {
	emitRaw("OnConnectSuccess", "")
}
func (eventSinkType) OnConnectFailed(errCode int32, errMsg string) {
	emitValue("OnConnectFailed", map[string]any{"errCode": errCode, "errMsg": errMsg})
}
func (eventSinkType) OnKickedOffline() { emitRaw("OnKickedOffline", "") }
func (eventSinkType) OnUserTokenExpired() {
	emitRaw("OnUserTokenExpired", "")
}
func (eventSinkType) OnUserTokenInvalid(errMsg string) {
	emitValue("OnUserTokenInvalid", map[string]any{"errMsg": errMsg})
}

func (eventSinkType) OnJoinedGroupAdded(groupInfo string) {
	emitRaw("OnJoinedGroupAdded", groupInfo)
}
func (eventSinkType) OnJoinedGroupDeleted(groupInfo string) {
	emitRaw("OnJoinedGroupDeleted", groupInfo)
}
func (eventSinkType) OnGroupMemberAdded(groupMemberInfo string) {
	emitRaw("OnGroupMemberAdded", groupMemberInfo)
}
func (eventSinkType) OnGroupMemberDeleted(groupMemberInfo string) {
	emitRaw("OnGroupMemberDeleted", groupMemberInfo)
}
func (eventSinkType) OnGroupApplicationAdded(groupApplication string) {
	emitRaw("OnGroupApplicationAdded", groupApplication)
}
func (eventSinkType) OnGroupApplicationDeleted(groupApplication string) {
	emitRaw("OnGroupApplicationDeleted", groupApplication)
}
func (eventSinkType) OnGroupInfoChanged(groupInfo string) {
	emitRaw("OnGroupInfoChanged", groupInfo)
}
func (eventSinkType) OnGroupDismissed(groupInfo string) {
	emitRaw("OnGroupDismissed", groupInfo)
}
func (eventSinkType) OnGroupMemberInfoChanged(groupMemberInfo string) {
	emitRaw("OnGroupMemberInfoChanged", groupMemberInfo)
}
func (eventSinkType) OnGroupApplicationAccepted(groupApplication string) {
	emitRaw("OnGroupApplicationAccepted", groupApplication)
}
func (eventSinkType) OnGroupApplicationRejected(groupApplication string) {
	emitRaw("OnGroupApplicationRejected", groupApplication)
}

func (eventSinkType) OnFriendApplicationAdded(friendApplication string) {
	emitRaw("OnFriendApplicationAdded", friendApplication)
}
func (eventSinkType) OnFriendApplicationDeleted(friendApplication string) {
	emitRaw("OnFriendApplicationDeleted", friendApplication)
}
func (eventSinkType) OnFriendApplicationAccepted(friendApplication string) {
	emitRaw("OnFriendApplicationAccepted", friendApplication)
}
func (eventSinkType) OnFriendApplicationRejected(friendApplication string) {
	emitRaw("OnFriendApplicationRejected", friendApplication)
}
func (eventSinkType) OnFriendAdded(friendInfo string) {
	emitRaw("OnFriendAdded", friendInfo)
}
func (eventSinkType) OnFriendDeleted(friendInfo string) {
	emitRaw("OnFriendDeleted", friendInfo)
}
func (eventSinkType) OnFriendInfoChanged(friendInfo string) {
	emitRaw("OnFriendInfoChanged", friendInfo)
}
func (eventSinkType) OnBlackAdded(blackInfo string) {
	emitRaw("OnBlackAdded", blackInfo)
}
func (eventSinkType) OnBlackDeleted(blackInfo string) {
	emitRaw("OnBlackDeleted", blackInfo)
}

func (eventSinkType) OnSyncServerStart(reinstalled bool) {
	emitValue("OnSyncServerStart", reinstalled)
}
func (eventSinkType) OnSyncServerFinish(reinstalled bool) {
	emitValue("OnSyncServerFinish", reinstalled)
}
func (eventSinkType) OnSyncServerProgress(progress int) {
	emitValue("OnSyncServerProgress", progress)
}
func (eventSinkType) OnSyncServerFailed(reinstalled bool) {
	emitValue("OnSyncServerFailed", reinstalled)
}
func (eventSinkType) OnNewConversation(conversationList string) {
	emitRaw("OnNewConversation", conversationList)
}
func (eventSinkType) OnConversationChanged(conversationList string) {
	emitRaw("OnConversationChanged", conversationList)
}
func (eventSinkType) OnTotalUnreadMessageCountChanged(totalUnreadCount int32) {
	emitValue("OnTotalUnreadMessageCountChanged", totalUnreadCount)
}
func (eventSinkType) OnConversationUserInputStatusChanged(change string) {
	emitRaw("OnConversationUserInputStatusChanged", change)
}

func (eventSinkType) OnRecvNewMessage(message string) {
	emitRaw("OnRecvNewMessage", message)
}
func (eventSinkType) OnRecvC2CReadReceipt(msgReceiptList string) {
	emitRaw("OnRecvC2CReadReceipt", msgReceiptList)
}
func (eventSinkType) OnNewRecvMessageRevoked(messageRevoked string) {
	emitRaw("OnNewRecvMessageRevoked", messageRevoked)
}
func (eventSinkType) OnRecvOfflineNewMessage(message string) {
	emitRaw("OnRecvOfflineNewMessage", message)
}
func (eventSinkType) OnMsgDeleted(message string) {
	emitRaw("OnMsgDeleted", message)
}
func (eventSinkType) OnRecvOnlineOnlyMessage(message string) {
	emitRaw("OnRecvOnlineOnlyMessage", message)
}

func (eventSinkType) OnRecvNewMessages(messageList string) {
	emitRaw("OnRecvNewMessages", messageList)
}
func (eventSinkType) OnRecvOfflineNewMessages(messageList string) {
	emitRaw("OnRecvOfflineNewMessages", messageList)
}

func (eventSinkType) OnSelfInfoUpdated(userInfo string) {
	emitRaw("OnSelfInfoUpdated", userInfo)
}
func (eventSinkType) OnUserStatusChanged(userOnlineStatus string) {
	emitRaw("OnUserStatusChanged", userOnlineStatus)
}
func (eventSinkType) OnUserCommandAdd(userCommand string) {
	emitRaw("OnUserCommandAdd", userCommand)
}
func (eventSinkType) OnUserCommandDelete(userCommand string) {
	emitRaw("OnUserCommandDelete", userCommand)
}
func (eventSinkType) OnUserCommandUpdate(userCommand string) {
	emitRaw("OnUserCommandUpdate", userCommand)
}

func (eventSinkType) OnRecvCustomBusinessMessage(businessMessage string) {
	emitRaw("OnRecvCustomBusinessMessage", businessMessage)
}
func (eventSinkType) OnMessageKvInfoChanged(messageChangedList string) {
	emitRaw("OnMessageKvInfoChanged", messageChangedList)
}

var _ aim_sdk_callback.OnConnListener = eventSink
var _ aim_sdk_callback.OnGroupListener = eventSink
var _ aim_sdk_callback.OnFriendshipListener = eventSink
var _ aim_sdk_callback.OnConversationListener = eventSink
var _ aim_sdk_callback.OnAdvancedMsgListener = eventSink
var _ aim_sdk_callback.OnBatchMsgListener = eventSink
var _ aim_sdk_callback.OnUserListener = eventSink
var _ aim_sdk_callback.OnCustomBusinessListener = eventSink
var _ aim_sdk_callback.OnMessageKvInfoListener = eventSink
