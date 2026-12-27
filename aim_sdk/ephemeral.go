package aim_sdk

import (
	"context"
	"encoding/json"
	"errors"

	"aim/aim-sdk-core/aim_sdk_callback"
	"aim/aim-sdk-core/pkg/ccontext"
	"aim/aim-sdk-core/pkg/ephemeral"
	"aim/aim-sdk-core/pkg/sdkerrs"

	"github.com/aim-im/aim-tools/errs"
	"github.com/aim-im/aim-tools/log"
)

// 消息生命周期（阅后即焚 / 一次性查看）的公共 API。
//
// 设计约束（对端上很重要）：
//   - 端上不需要、也不允许自己拼 ex JSON 或自己算 expire_at：发送意图用
//     SendEphemeralMessage 表达，最终快照一律由服务端确认。
//   - 一次性查看的正文只通过回调返回一次，SDK 不落库、不打日志。
//   - 事件统一走 OnEphemeralListener（与既有 listener 注册机制一致）。

// SetEphemeralListener 注册生命周期事件回调。传 nil 表示取消注册。
func SetEphemeralListener(listener aim_sdk_callback.OnEphemeralListener) {
	UserForSDK.SetEphemeralListener(listener)
	if conv := UserForSDK.Conversation(); conv != nil {
		conv.SetEphemeralListener(func() ephemeral.Listener {
			return ephemeralListenerAdapter{listener: UserForSDK.EphemeralListener()}
		})
	}
}

// ephemeralListenerAdapter 把平台端接口适配成 pkg/ephemeral.Listener。
type ephemeralListenerAdapter struct {
	listener aim_sdk_callback.OnEphemeralListener
}

func (a ephemeralListenerAdapter) OnEphemeralEvent(eventJSON string) {
	if a.listener == nil {
		return
	}
	a.listener.OnEphemeralEvent(eventJSON)
}

// GetEphemeralPolicy 读取会话级阅后即焚策略（服务端为准，断网时回落到本地缓存）。
func GetEphemeralPolicy(callback aim_sdk_callback.Base, operationID string, conversationID string) {
	call(callback, operationID, UserForSDK.Conversation().GetEphemeralPolicy, conversationID)
}

// SetEphemeralPolicy 修改会话级策略。
// mode: none / after_send / after_read；durationSeconds 必须命中服务端白名单
// （after_send: 86400/604800/2592000；after_read: 5/30/60/300）。
func SetEphemeralPolicy(callback aim_sdk_callback.Base, operationID string, conversationID string, mode string, durationSeconds int32) {
	call(callback, operationID, UserForSDK.Conversation().SetEphemeralPolicy, conversationID, mode, durationSeconds)
}

// ReportEphemeralRead 上报「用户真实看到」的消息（after_read 首次阅读开始计时）。
//
// 说明：正常的消息已读流程（MarkConversationMessageAsRead）内部已经会自动上报，
// 端上只有在「不进会话已读但仍算看到」的场景（例如通知栏展开预览）才需要单独调用。
// messageIDsJSON 是 JSON 数组字符串，如 ["msg1","msg2"]。
func ReportEphemeralRead(callback aim_sdk_callback.Base, operationID string, conversationID string, messageIDsJSON string) {
	call(callback, operationID, UserForSDK.Conversation().ReportEphemeralRead, conversationID, messageIDsJSON)
}

// ReconcileEphemeral 主动向服务端对齐指定消息的生命周期状态（重连/冷启动/多设备）。
func ReconcileEphemeral(callback aim_sdk_callback.Base, operationID string, conversationID string, messageIDsJSON string) {
	call(callback, operationID, UserForSDK.Conversation().ReconcileEphemeral, conversationID, messageIDsJSON)
}

// GetMessageLifecycle 查询单条消息的生命周期视图（倒计时、是否可看、是否已清除）。
func GetMessageLifecycle(callback aim_sdk_callback.Base, operationID string, conversationID string, messageID string) {
	call(callback, operationID, UserForSDK.Conversation().GetMessageLifecycle, conversationID, messageID)
}

// GetViewOnceStatus 查询一次性查看状态（发送方看「已打开/未打开」，接收方看是否还能打开）。
func GetViewOnceStatus(callback aim_sdk_callback.Base, operationID string, conversationID string, messageID string) {
	call(callback, operationID, UserForSDK.Conversation().GetViewOnceStatus, conversationID, messageID)
}

// OpenViewOnce 向服务端申请一次性查看授权，成功后通过 OnSuccess 返回一次正文。
//
// 安全说明：
//   - 授权由服务端裁决，重复打开 / 已过期 / 无权限都会失败（错误码原样透出）；
//   - 正文只在本次回调里出现一次，SDK 不写本地库、不写日志、不进缓存；
//   - 失败就是失败，不会用占位符或缓存内容冒充成功。
func OpenViewOnce(callback aim_sdk_callback.Base, operationID string, conversationID string, messageID string) {
	if callback == nil {
		log.ZWarn(context.Background(), "callback is nil", nil)
		return
	}
	if operationID == "" {
		callback.OnError(sdkerrs.ArgsError, sdkerrs.ErrArgs.WrapMsg("operationID is empty").Error())
		return
	}
	if err := CheckResourceLoad(UserForSDK, "OpenViewOnce"); err != nil {
		callback.OnError(sdkerrs.ResourceLoadNotCompleteError, "resource load error: "+err.Error())
		return
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				callback.OnError(sdkerrs.SdkInternalError, "recover from panic in OpenViewOnce")
			}
		}()
		ctx := ccontext.WithOperationID(UserForSDK.Context(), operationID)
		// 刻意不走 call()：call() 会把返回值打进日志，一次性正文绝不能进日志。
		res, err := UserForSDK.Conversation().OpenViewOnce(ctx, conversationID, messageID)
		if err != nil {
			var code errs.CodeError
			if errors.As(err, &code) {
				callback.OnError(int32(code.Code()), code.Error())
				return
			}
			callback.OnError(sdkerrs.UnknownCode, err.Error())
			return
		}
		b, mErr := json.Marshal(res)
		if mErr != nil {
			callback.OnError(sdkerrs.SdkInternalError, "marshal view-once result failed")
			return
		}
		callback.OnSuccess(string(b))
	}()
}

// SendEphemeralMessage 发送一条带生命周期意图的消息。
//
// message 是既有 Create*Message 系列生成的 MsgStruct JSON；mode/durationSeconds 表达
// 「我想要阅后即焚」，SDK 负责把它写进 ex.lifecycle_request，服务端确认后会用权威快照
// 覆盖（客户端永远不能决定 expire_at）。
func SendEphemeralMessage(callback aim_sdk_callback.SendMsgCallBack, operationID string, message, recvID, groupID, offlinePushInfo string, isOnlineOnly bool, mode string, durationSeconds int32) {
	patched, err := patchLifecycleRequest(message, mode, durationSeconds)
	if err != nil {
		if callback != nil {
			callback.OnError(sdkerrs.ArgsError, err.Error())
		}
		return
	}
	messageCall(callback, operationID, UserForSDK.Conversation().SendMessage, patched, recvID, groupID, offlinePushInfo, isOnlineOnly)
}

// patchLifecycleRequest 把发送意图写进消息 ex，保留 ex 里已有的其它键。
func patchLifecycleRequest(messageJSON, mode string, durationSeconds int32) (string, error) {
	req, err := ephemeral.SendRequest{Mode: mode, DurationSeconds: durationSeconds}.Normalize()
	if err != nil {
		return "", err
	}
	if req.Mode == ephemeral.ModeNone {
		// 「不阅后即焚」等价于普通消息发送，不做任何 ex 改写。
		return messageJSON, nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(messageJSON), &obj); err != nil {
		return "", sdkerrs.ErrArgs.WrapMsg("message is not valid JSON")
	}
	var ex string
	if raw, ok := obj["ex"]; ok && len(raw) > 0 {
		// ex 历史上有两种形态：字符串（正常）或对象（某些端直接塞对象）。
		var asString string
		if err := json.Unmarshal(raw, &asString); err == nil {
			ex = asString
		} else {
			var asObject map[string]any
			if err := json.Unmarshal(raw, &asObject); err == nil {
				if b, mErr := json.Marshal(asObject); mErr == nil {
					ex = string(b)
				}
			}
		}
	}
	newEx, err := ephemeral.MergeSendRequestIntoEx(ex, req)
	if err != nil {
		return "", sdkerrs.ErrSdkInternal.WrapMsg("merge lifecycle request failed")
	}
	rawEx, err := json.Marshal(newEx)
	if err != nil {
		return "", sdkerrs.ErrSdkInternal.WrapMsg("marshal lifecycle request failed")
	}
	obj["ex"] = rawEx
	out, err := json.Marshal(obj)
	if err != nil {
		return "", sdkerrs.ErrSdkInternal.WrapMsg("marshal message failed")
	}
	return string(out), nil
}
