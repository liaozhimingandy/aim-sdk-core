package client

import (
	"context"

	"aim/aim-sdk-core/aim_sdk"
	"aim/aim-sdk-core/pkg/api"
)

// 公开用户名（user_name）相关方法。
//
// 设计约定（见 AIM_USERNAME_STANDARD.md）：
//   - user_id / account_id 由服务端维护，客户端不参与生成；
//   - user_name 可空，空串表示未设置；唯一性完全由服务端与数据库约束保证，
//     SDK 不实现第二套唯一性规则；
//   - 用户名只用于展示与精确搜索，不是认证凭证、不是权限凭证。
//
// 这些方法都要求已登录，且只作用于当前登录用户（设置）或公开信息（查询）。

// requireUser 返回已就绪的 LoginMgr 与操作上下文。
func (i *IM) requireUser(ctx context.Context) (*aim_sdk.LoginMgr, context.Context, context.CancelFunc, error) {
	return i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.User() != nil })
}

// GetMyUserName 获取当前登录用户自己的用户名。
func (i *IM) GetMyUserName(ctx context.Context) (string, error) {
	_, opCtx, cancel, err := i.requireUser(ctx)
	if err != nil {
		return "", err
	}
	defer cancel()

	info, err := api.GetMyUserName(opCtx)
	if err != nil {
		return "", mapLegacyError(err)
	}
	if info == nil {
		return marshalLegacyJSON(map[string]interface{}{"userName": "", "set": false})
	}
	// 无论服务端是否设置过用户名，都向平台返回统一结构，平台据 set 决定空状态。
	return marshalLegacyJSON(map[string]interface{}{
		"userID":   info.UserID,
		"userName": info.UserName,
		"set":      info.Set && info.UserName != "",
	})
}

// SetMyUserName 设置或修改当前登录用户的用户名。userName 传空串表示清除。
// 失败时（格式非法、重名、保留字）原用户名保持不变，错误信息来自服务端。
func (i *IM) SetMyUserName(ctx context.Context, userName string) (string, error) {
	_, opCtx, cancel, err := i.requireUser(ctx)
	if err != nil {
		return "", err
	}
	defer cancel()

	resp, err := api.SetMyUserName(opCtx, userName)
	if err != nil {
		return "", mapLegacyError(err)
	}
	out := map[string]interface{}{"userName": "", "normalized": ""}
	if resp != nil {
		out["userName"] = resp.UserName
		out["normalized"] = resp.Normalized
	}
	return marshalLegacyJSON(out)
}

// CheckUserName 检查用户名是否可用（交互辅助）。返回 available/reason/normalized。
func (i *IM) CheckUserName(ctx context.Context, userName string) (string, error) {
	_, opCtx, cancel, err := i.requireUser(ctx)
	if err != nil {
		return "", err
	}
	defer cancel()

	res, err := api.CheckUserName(opCtx, userName)
	if err != nil {
		return "", mapLegacyError(err)
	}
	out := map[string]interface{}{"available": false, "reason": "", "normalized": ""}
	if res != nil {
		out["available"] = res.Available
		out["reason"] = res.Reason
		out["normalized"] = res.Normalized
	}
	return marshalLegacyJSON(out)
}

// SearchUserByUserName 按用户名精确搜索用户，只返回公开资料。
func (i *IM) SearchUserByUserName(ctx context.Context, userName string) (string, error) {
	_, opCtx, cancel, err := i.requireUser(ctx)
	if err != nil {
		return "", err
	}
	defer cancel()

	res, err := api.SearchByUserName(opCtx, userName)
	if err != nil {
		return "", mapLegacyError(err)
	}
	out := map[string]interface{}{"found": false}
	if res != nil && res.Found && res.User != nil {
		out["found"] = true
		out["user"] = map[string]interface{}{
			"userID":   res.User.UserID,
			"nickname": res.User.Nickname,
			"faceURL":  res.User.FaceURL,
			"ex":       res.User.Ex,
			"userName": res.User.UserName,
		}
	}
	return marshalLegacyJSON(out)
}
