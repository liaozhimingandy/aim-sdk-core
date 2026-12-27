package api

import (
	"context"
	"net/url"

	"aim/aim-sdk-core/pkg/network"
)

// 公开用户名（user_name）API。请求方法、路径与 JSON 字段与 aim-server
// internal/api/user_name.go 保持一致：
//
//	GET  /user/user_name               获取自己的用户名
//	POST /user/set_user_name           设置/修改自己的用户名（空串表示清除）
//	GET  /user/check_user_name         用户名可用性检查（交互辅助）
//	GET  /user/search_by_user_name     按用户名精确搜索用户
//
// 约定：user_id 一律由 Server 从 Token 解析，SDK 不传他人身份；
// 用户名不是认证凭证，也不作为数据库关联键。

// UserNameInfo 对应 Server getUserNameResp（字段名与 JSON 一致）。
type UserNameInfo struct {
	UserID   string `json:"userID"`
	UserName string `json:"userName"`
	// Set 为 false 表示该用户没有设置用户名。
	Set bool `json:"set"`
}

// UserNameCheckResult 对应 Server checkUserNameResp。
type UserNameCheckResult struct {
	Available  bool   `json:"available"`
	Reason     string `json:"reason"`
	Normalized string `json:"normalized"`
}

// UserNameSearchResult 对应 Server getUserByUserNameResp。
type UserNameSearchResult struct {
	Found bool           `json:"found"`
	User  *UserNameUInfo `json:"user,omitempty"`
}

// UserNameUInfo 只包含用户名搜索返回的公开字段。
type UserNameUInfo struct {
	UserID   string `json:"userID"`
	Nickname string `json:"nickname"`
	FaceURL  string `json:"faceURL"`
	Ex       string `json:"ex"`
	UserName string `json:"userName"`
}

type setUserNameReq struct {
	// Server 侧 JSON tag 为 user_name（snake_case），此处必须一致。
	UserName string `json:"user_name"`
}

type setUserNameResp struct {
	UserName   string `json:"userName"`
	Normalized string `json:"normalized"`
}

// GetMyUserName 获取当前登录用户的用户名（GET /user/user_name）。
func GetMyUserName(ctx context.Context) (*UserNameInfo, error) {
	return network.CallApiGet[UserNameInfo](ctx, "/user/user_name")
}

// SetMyUserName 设置或修改当前登录用户的用户名（POST /user/set_user_name）。
// userName 传空串表示清除用户名（释放该用户名）。
func SetMyUserName(ctx context.Context, userName string) (*setUserNameResp, error) {
	var resp setUserNameResp
	if err := network.ApiPost(ctx, "/user/set_user_name", &setUserNameReq{UserName: userName}, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// CheckUserName 检查用户名是否可用（GET /user/check_user_name）。
// 仅作交互辅助，最终以 SetMyUserName 的数据库唯一约束为准。
func CheckUserName(ctx context.Context, userName string) (*UserNameCheckResult, error) {
	q := url.Values{}
	q.Set("user_name", userName)
	return network.CallApiGet[UserNameCheckResult](ctx, "/user/check_user_name?"+q.Encode())
}

// SearchByUserName 按用户名精确搜索用户（GET /user/search_by_user_name）。
// 只返回公开字段，不做模糊扫描。
func SearchByUserName(ctx context.Context, userName string) (*UserNameSearchResult, error) {
	q := url.Values{}
	q.Set("user_name", userName)
	return network.CallApiGet[UserNameSearchResult](ctx, "/user/search_by_user_name?"+q.Encode())
}
