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

import (
	"github.com/aim-im/aim-core-sdk/v3/aim_sdk_callback"
)

func SetGroupListener(listener aim_sdk_callback.OnGroupListener) {
	listenerCall(UserForSDK.SetGroupListener, listener)
}

func SetConversationListener(listener aim_sdk_callback.OnConversationListener) {
	listenerCall(UserForSDK.SetConversationListener, listener)
}

func SetAdvancedMsgListener(listener aim_sdk_callback.OnAdvancedMsgListener) {
	listenerCall(UserForSDK.SetAdvancedMsgListener, listener)
}

func SetBatchMsgListener(listener aim_sdk_callback.OnBatchMsgListener) {
	listenerCall(UserForSDK.SetBatchMsgListener, listener)
}

func SetUserListener(listener aim_sdk_callback.OnUserListener) {
	listenerCall(UserForSDK.SetUserListener, listener)

}

func SetFriendListener(listener aim_sdk_callback.OnFriendshipListener) {
	listenerCall(UserForSDK.SetFriendshipListener, listener)
}

func SetCustomBusinessListener(listener aim_sdk_callback.OnCustomBusinessListener) {
	listenerCall(UserForSDK.SetCustomBusinessListener, listener)
}

func SetMessageKvInfoListener(listener aim_sdk_callback.OnMessageKvInfoListener) {
	listenerCall(UserForSDK.SetMessageKvInfoListener, listener)
}
