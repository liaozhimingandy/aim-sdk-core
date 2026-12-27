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

package aim_sdk

import "aim/aim-sdk-core/aim_sdk_callback"

// GetStrangerMsgPolicy 获取自己的陌生人消息策略。
// 回调数据为 int 值：0 仅好友、1 允许陌生人消息请求（限制连续发送）、2 所有人。
func GetStrangerMsgPolicy(callback aim_sdk_callback.Base, operationID string) {
	call(callback, operationID, UserForSDK.Relation().GetStrangerMsgPolicy)
}

// SetStrangerMsgPolicy 设置自己的陌生人消息策略，服务端即时生效。
// policy：0 仅好友、1 允许陌生人消息请求、2 所有人。
func SetStrangerMsgPolicy(callback aim_sdk_callback.Base, operationID string, policy int32) {
	call(callback, operationID, UserForSDK.Relation().SetStrangerMsgPolicy, policy)
}

// GetStrangerMsgRequests 拉取发给自己的陌生人消息请求。
// req 为 JSON：{"statuses":[1]}，statuses 为空表示全部状态。
func GetStrangerMsgRequests(callback aim_sdk_callback.Base, operationID string, req string) {
	call(callback, operationID, UserForSDK.Relation().GetStrangerMsgRequests, req)
}

// RespondStrangerMsgRequest 处理陌生人消息请求。
// req 为 JSON：{"fromUserID":"xxx","handleResult":1}，handleResult：1 接受、2 拒绝、3 屏蔽。
func RespondStrangerMsgRequest(callback aim_sdk_callback.Base, operationID string, req string) {
	call(callback, operationID, UserForSDK.Relation().RespondStrangerMsgRequest, req)
}
