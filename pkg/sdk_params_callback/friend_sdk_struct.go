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

package sdk_params_callback

import (
	"aim/aim-sdk-core/pkg/db/model_struct"
	"github.com/aim-im/aim-protocol/wrapperspb"
)

type ProcessFriendApplicationParams struct {
	ToUserID  string `json:"toUserID" validate:"required"`
	HandleMsg string `json:"handleMsg"`
}

type SearchFriendsParam struct {
	KeywordList      []string `json:"keywordList"`
	IsSearchUserID   bool     `json:"isSearchUserID"`
	IsSearchNickname bool     `json:"isSearchNickname"`
	IsSearchRemark   bool     `json:"isSearchRemark"`
}

type SearchFriendItem struct {
	model_struct.LocalFriend
	Relationship int `json:"relationship"`
}

type SetFriendRemarkParams struct {
	ToUserID string `json:"toUserID" validate:"required"`
	Remark   string `json:"remark" validate:"required"`
}
type SetFriendPinParams struct {
	ToUserIDs []string              `json:"toUserIDs" validate:"required"`
	IsPinned  *wrapperspb.BoolValue `json:"isPinned" validate:"required"`
}

type GetFriendApplicationListAsRecipientReq struct {
	HandleResults []int32 `json:"handleResults"`
	Offset        int32   `json:"offset"`
	Count         int32   `json:"count"`
}

type GetFriendApplicationListAsApplicantReq struct {
	Offset int32 `json:"offset"`
	Count  int32 `json:"count"`
}

type GetSelfUnhandledApplyCountReq struct {
	Time int64 `json:"time"`
}

// GetStrangerMsgRequestsReq 拉取陌生人消息请求的参数，statuses 为空表示全部状态。
type GetStrangerMsgRequestsReq struct {
	Statuses []int32 `json:"statuses"`
}

// RespondStrangerMsgRequestReq 处理陌生人消息请求的参数，handleResult：1 接受、2 拒绝、3 屏蔽。
type RespondStrangerMsgRequestReq struct {
	FromUserID   string `json:"fromUserID" validate:"required"`
	HandleResult int32  `json:"handleResult" validate:"required"`
}

// StrangerMsgRequest 是返回给客户端的陌生人消息请求条目。
type StrangerMsgRequest struct {
	FromUserID string `json:"fromUserID"`
	ToUserID   string `json:"toUserID"`
	Status     int32  `json:"status"`
	MsgCount   int32  `json:"msgCount"`
	CreateTime int64  `json:"createTime"`
	UpdateTime int64  `json:"updateTime"`
}
