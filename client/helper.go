package client

import (
	"context"
	"errors"
	"time"

	"aim/aim-sdk-core/aim_sdk_callback"
)

// sdkError 把既有 SDK 的 (errCode, errMsg) 变成 error，同时保留原始错误码，
// 方便上层按 1507（token 失效）之类的既有错误码分支。
type sdkError struct {
	Code int32
	Msg  string
}

func (e *sdkError) Error() string { return e.Msg }

// ErrorCode 返回 AIM 既有错误码，调用方可用 sdkerrs 常量比对。
func (e *sdkError) ErrorCode() int32 { return e.Code }

// AIM Server 的 token 错误码（与服务端 pkg/common/servererrs 一致）。
const (
	codeTokenExpired  int32 = 1501
	codeTokenInvalid  int32 = 1502
	codeTokenNotExist int32 = 1507
)

func IsTokenInvalid(err error) bool {
	var se *sdkError
	if errors.As(err, &se) {
		return se.Code == codeTokenInvalid || se.Code == codeTokenExpired || se.Code == codeTokenNotExist
	}
	return false
}

type callResult struct {
	data    string
	errCode int32
	errMsg  string
}

// syncCallback 把异步回调收敛成同步结果；不依赖 aim_sdk.call 的内部实现。
type syncCallback struct {
	ch chan callResult
}

func (s *syncCallback) OnError(errCode int32, errMsg string) {
	select {
	case s.ch <- callResult{errCode: errCode, errMsg: errMsg}:
	default:
	}
}

func (s *syncCallback) OnSuccess(data string) {
	select {
	case s.ch <- callResult{data: data}:
	default:
	}
}

// syncCallTimeout 是门面同步调用的上限：SDK 内部已有网络超时，
// 这里只是兜底，避免调用方被卡死。
const syncCallTimeout = 30 * time.Second

// syncCall 执行一次既有 SDK 调用并等待其回调结果。
// run 必须是「发起一次调用」的函数，回调只会被触发一次。
func syncCall(run func(cb aim_sdk_callback.Base)) (string, error) {
	return syncCallWithTimeout(syncCallTimeout, run)
}

func syncCallWithTimeout(timeout time.Duration, run func(cb aim_sdk_callback.Base)) (string, error) {
	cb := &syncCallback{ch: make(chan callResult, 1)}
	run(cb)
	select {
	case res := <-cb.ch:
		if res.errCode != 0 {
			return "", &sdkError{Code: res.errCode, Msg: res.errMsg}
		}
		return res.data, nil
	case <-time.After(timeout):
		return "", context.DeadlineExceeded
	}
}

func syncCallWithContext(ctx context.Context, timeout time.Duration, run func(cb aim_sdk_callback.Base)) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	cb := &syncCallback{ch: make(chan callResult, 1)}
	run(cb)
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case res := <-cb.ch:
		if res.errCode != 0 {
			return "", &sdkError{Code: res.errCode, Msg: res.errMsg}
		}
		return res.data, nil
	case <-ctx.Done():
		return "", ctx.Err()
	case <-timer.C:
		return "", context.DeadlineExceeded
	}
}

// sendCallback 同时满足 SendMsgCallBack（Base + OnProgress）。
// 进度只用于 UI 展示，门面同步调用忽略它。
type sendCallback struct{ *syncCallback }

func (s *sendCallback) OnProgress(int) {}

func syncSendCall(run func(cb aim_sdk_callback.SendMsgCallBack)) (string, error) {
	inner := &syncCallback{ch: make(chan callResult, 1)}
	run(&sendCallback{inner})
	select {
	case res := <-inner.ch:
		if res.errCode != 0 {
			return "", &sdkError{Code: res.errCode, Msg: res.errMsg}
		}
		return res.data, nil
	case <-time.After(syncCallTimeout):
		return "", context.DeadlineExceeded
	}
}
