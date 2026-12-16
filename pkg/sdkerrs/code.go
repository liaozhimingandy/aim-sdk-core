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

package sdkerrs

// Common error codes
const (
	NetworkError             = 10000
	NetworkTimeoutError      = 10001
	ArgsError                = 10002 // Invalid input parameters
	CtxDeadlineExceededError = 10003 // Context deadline exceeded

	ResourceLoadNotCompleteError = 10004 // Resource initialization incomplete
	UnknownCode                  = 10005 // Unrecognized code
	SdkInternalError             = 10006 // SDK internal error

	NoUpdateError = 10007 // No updates available

	UserIDNotFoundError = 10100 // UserID not found or not registered
	LoginOutError       = 10101 // User has logged out
	LoginRepeatError    = 10102 // User logged in repeatedly

	// Message-related errors
	FileNotFoundError             = 10200 // Record not found
	MsgDeCompressionError         = 10201 // Message decompression failed
	MsgDecodeBinaryWsError        = 10202 // Message decoding failed
	MsgBinaryTypeNotSupportError  = 10203 // Message type not supported
	MsgRepeatError                = 10204 // Message repeated
	MsgContentTypeNotSupportError = 10205 // Message content type not supported
	MsgHasNoSeqError              = 10206 // Message does not have a sequence number
	MsgHasDeletedError            = 10207 // Message has been deleted

	// Conversation-related errors
	NotSupportOptError  = 10301 // Operation not supported
	NotSupportTypeError = 10302 // Type not supported
	UnreadCountError    = 10303 // Unread count is zero

	// Group-related errors
	GroupIDNotFoundError = 10400 // GroupID not found
	GroupTypeErr         = 10401 // Invalid group type
)

// 服务端消息权限错误码，取值与 aim-server pkg/common/servererrs 一一对应。
//
// 这几个码由服务端返回，SDK 只用于识别和做友好提示（见 relation.IsStrangerMsgPolicyErr），
// 不会在本地用这些值构造错误，因此不放进上面的 SDK 自有错误码区间。
const (
	BlockedByPeerError              = 1302 // 被对方拉黑
	NotPeersFriendError             = 1303 // 接收者只接收好友消息
	StrangerMsgRequestPendingError  = 1405 // 陌生人消息请求待处理，已限制继续发送
	StrangerMsgRequestRejectedError = 1406 // 陌生人消息请求已被拒绝
)
