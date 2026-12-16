package aim_sdk

import (
	"errors"

	"aim/aim-sdk-core/pkg/sdkerrs"
	"github.com/aim-im/aim-tools/errs"
)

// Delegate 是从遗留包级 API 到统一 Client 实现的“可选桥”。
//
// 设计约束：
//   - 只有显式接入（LoginMgr.SetDelegate）才会生效，未接入时遗留行为完全不变；
//   - 每个方法都返回 ok，ok=false 表示委托方此刻不拥有该状态，调用方必须继续
//     走原有遗留实现，避免“新客户端未登录却覆盖遗留已登录状态”这类不一致；
//   - 该类型与 SetDelegate/Delegate 都是类型/方法，不新增包级导出函数，因此
//     140 个遗留 API 签名与 128 项 Invoke 注册表契约保持不变。
type Delegate interface {
	// LoginStatus 返回统一客户端的登录状态；ok=false 表示交由遗留实现处理。
	LoginStatus(operationID string) (status int, ok bool)
	// LoginUserID 返回统一客户端当前登录用户；ok=false 表示交由遗留实现处理。
	LoginUserID() (userID string, ok bool)
	// SendMessage 用统一客户端发送消息，返回与遗留回调一致的 JSON；
	// ok=false 表示交由遗留实现处理。
	SendMessage(operationID, message, recvID, groupID, offlinePushInfo string, isOnlineOnly bool) (result string, ok bool, err error)
	// HistoryMessages 用统一客户端拉取历史消息（paramsJSON 为遗留参数 JSON）。
	HistoryMessages(operationID, paramsJSON string) (result string, ok bool, err error)
	// Conversations 用统一客户端读取会话列表。
	Conversations(operationID string) (result string, ok bool, err error)
}

// SetDelegate 把委托挂到当前 LoginMgr 实例上。传 nil 表示卸载。
// 同一实例重复设置会覆盖上一次的委托。
func (u *LoginMgr) SetDelegate(d Delegate) {
	if u == nil {
		return
	}
	u.delegateMu.Lock()
	u.delegate = d
	u.delegateMu.Unlock()
}

// Delegate 返回当前挂在实例上的委托；未接入时为 nil。
func (u *LoginMgr) Delegate() Delegate {
	if u == nil {
		return nil
	}
	u.delegateMu.RLock()
	defer u.delegateMu.RUnlock()
	return u.delegate
}

// legacyDelegate 返回遗留默认实例上挂的委托；SDK 未初始化或未接入时返回 nil。
func legacyDelegate() Delegate {
	if UserForSDK == nil {
		return nil
	}
	return UserForSDK.Delegate()
}

// delegateErrorCode 把委托实现返回的错误映射为遗留回调使用的错误码与错误信息。
func delegateErrorCode(err error) (int32, string) {
	if err == nil {
		return sdkerrs.UnknownCode, "unknown error"
	}
	var withCode interface{ ErrorCode() int32 }
	if errors.As(err, &withCode) {
		return withCode.ErrorCode(), err.Error()
	}
	var ce errs.CodeError
	if errors.As(err, &ce) {
		return int32(ce.Code()), ce.Msg()
	}
	return sdkerrs.UnknownCode, err.Error()
}
