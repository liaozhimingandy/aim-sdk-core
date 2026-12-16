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

package relation

import (
	"context"
	"errors"

	"aim/aim-sdk-core/pkg/api"
	sdk "aim/aim-sdk-core/pkg/sdk_params_callback"
	"aim/aim-sdk-core/pkg/sdkerrs"
	"github.com/aim-im/aim-protocol/constant"
	"github.com/aim-im/aim-protocol/privacy"
	"github.com/aim-im/aim-tools/errs"
)


// GetStrangerMsgPolicy 获取当前登录用户的陌生人消息策略。
// 返回值：0 仅好友，1 允许陌生人消息请求（限制条数），2 所有人。
func (r *Relation) GetStrangerMsgPolicy(ctx context.Context) (int32, error) {
	resp, err := api.GetStrangerMsgPolicy.Invoke(ctx, &privacy.GetStrangerMsgPolicyReq{UserID: r.loginUserID})
	if err != nil {
		return 0, err
	}
	return resp.GetPolicy(), nil
}

// SetStrangerMsgPolicy 设置当前登录用户的陌生人消息策略，服务端即时生效。
func (r *Relation) SetStrangerMsgPolicy(ctx context.Context, policy int32) error {
	if !IsValidStrangerMsgPolicy(policy) {
		return sdkerrs.ErrArgs.WrapMsg("invalid stranger message policy")
	}
	return api.SetStrangerMsgPolicy.Execute(ctx, &privacy.SetStrangerMsgPolicyReq{
		UserID: r.loginUserID,
		Policy: policy,
	})
}

// GetStrangerMsgRequests 拉取发给当前用户的陌生人消息请求，statuses 为空表示全部状态。
func (r *Relation) GetStrangerMsgRequests(ctx context.Context, req *sdk.GetStrangerMsgRequestsReq) ([]*privacy.StrangerMsgRequestInfo, error) {
	resp, err := api.GetStrangerMsgRequests.Invoke(ctx, &privacy.GetStrangerMsgRequestsReq{
		UserID:   r.loginUserID,
		Statuses: req.Statuses,
	})
	if err != nil {
		return nil, err
	}
	return resp.GetRequests(), nil
}

// RespondStrangerMsgRequest 处理一条陌生人消息请求：1 接受，2 拒绝，3 屏蔽。
// 返回处理后的请求状态；选择屏蔽时会同时把对方加入黑名单。
func (r *Relation) RespondStrangerMsgRequest(ctx context.Context, req *sdk.RespondStrangerMsgRequestReq) (int32, error) {
	if req.FromUserID == "" {
		return 0, sdkerrs.ErrArgs.WrapMsg("fromUserID is empty")
	}
	if !IsValidStrangerMsgHandleResult(req.HandleResult) {
		return 0, sdkerrs.ErrArgs.WrapMsg("invalid handle result")
	}
	resp, err := api.RespondStrangerMsgRequest.Invoke(ctx, &privacy.RespondStrangerMsgRequestReq{
		FromUserID:   req.FromUserID,
		ToUserID:     r.loginUserID,
		HandleResult: req.HandleResult,
	})
	if err != nil {
		return 0, err
	}
	return resp.GetStatus(), nil
}

// IsValidStrangerMsgPolicy 校验策略取值是否落在服务端支持的三档内。
func IsValidStrangerMsgPolicy(policy int32) bool {
	switch policy {
	case constant.StrangerMsgPolicyFriendsOnly, constant.StrangerMsgPolicyRequest, constant.StrangerMsgPolicyEveryone:
		return true
	default:
		return false
	}
}

// IsValidStrangerMsgHandleResult 校验请求处理动作是否合法。
func IsValidStrangerMsgHandleResult(handleResult int32) bool {
	switch handleResult {
	case constant.StrangerMsgRequestHandleAccept, constant.StrangerMsgRequestHandleReject, constant.StrangerMsgRequestHandleBlock:
		return true
	default:
		return false
	}
}

// IsStrangerMsgPolicyErr 判断错误是否由接收者的陌生人消息策略导致。
// 调用方可以据此把失败提示成“对方设置了隐私权限”，而不是笼统的发送失败。
func IsStrangerMsgPolicyErr(err error) bool {
	if err == nil {
		return false
	}
	var codeErr errs.CodeError
	if errors.As(err, &codeErr) {
		switch codeErr.Code() {
		case sdkerrs.BlockedByPeerError, sdkerrs.NotPeersFriendError,
			sdkerrs.StrangerMsgRequestPendingError, sdkerrs.StrangerMsgRequestRejectedError:
			return true
		}
	}
	return false
}