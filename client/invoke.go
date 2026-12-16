package client

import (
	"context"

	"aim/aim-sdk-core/aim_sdk"
	"aim/aim-sdk-core/aim_sdk_callback"
)

// InvokeRunner 是实例级 Invoke 调度器。签名与 aim_sdk.Invoke 的业务参数一致，
// operationID 由 Client 自己提供，便于宿主把它路由到自己的运行时（例如把遗留
// 方法表转发给本 Client 的独立 LoginMgr 或自建分发表），而不共享 aim_sdk 的
// 128 项全局注册表。
//
// 默认实现（未注入时）直接调用 aim_sdk.Invoke，行为、错误文案与旧调用方完全一致。
type InvokeRunner func(ctx context.Context, method, argsJSON string, cb aim_sdk_callback.SendMsgCallBack) (string, error)

func (c *Client) invoke(ctx context.Context, method, argsJSON string, cb aim_sdk_callback.SendMsgCallBack) (string, error) {
	if c.invokeRunner != nil {
		return c.invokeRunner(ctx, method, argsJSON, cb)
	}
	return aim_sdk.Invoke(cb, c.opID, method, argsJSON)
}
