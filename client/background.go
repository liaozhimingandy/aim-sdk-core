package client

import (
	"context"
	"time"

	"aim/aim-sdk-core/core"
	"aim/aim-sdk-core/pkg/ccontext"
)

// SetBackgroundStatus 通知 SDK 应用当前处于前台还是后台。
// 前台固定 120s 心跳，后台保持 10 分钟 120s 后按 120→180→240→300s 自适应拉长；
// 状态切换会立即重置心跳档位并唤醒服务端同步/本地心跳。
func (c *Client) SetBackgroundStatus(ctx context.Context, isBackground bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return core.IsContextError(ctx, err)
	}
	if err := c.ensureInitialized(); err != nil {
		return err
	}
	if c.imRuntime == nil {
		return ErrNotInitialized
	}
	// 注入的最小 IMRuntime（测试或第三方）没有该可选能力时按无操作处理。
	if rt, ok := c.imRuntime.(interface {
		SetBackgroundStatus(context.Context, bool) error
	}); ok {
		return rt.SetBackgroundStatus(ctx, isBackground)
	}
	return nil
}

func (r *legacyIMRuntime) SetBackgroundStatus(ctx context.Context, isBackground bool) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return core.IsContextError(ctx, err)
		}
	}
	mgr := r.getMgr()
	if mgr == nil {
		return ErrNotInitialized
	}
	// 先同步更新本地心跳状态，保证生命周期回调不等待网络。
	mgr.SetBackgroundStatus(isBackground)
	base := mgr.Context()
	if base == nil {
		base = context.Background()
	}
	// 服务端背景状态通知与回前台补同步走 best-effort，断网时由重连 URL 的
	// isBackground 参数与连接同步流程兜底，不能阻塞平台生命周期回调。
	go func() {
		reqCtx, cancel := context.WithTimeout(base, 5*time.Second)
		defer cancel()
		reqCtx = ccontext.WithOperationID(reqCtx, r.opID)
		_ = mgr.SetAppBackgroundStatus(reqCtx, isBackground)
	}()
	return nil
}
