package aim_sdk

import "testing"

// 官方账号能力必须能从跨语言 Invoke 打开；漏注册会导致 Kotlin/Swift 调用报
// "unknown method"，且只有真机才会暴露，因此用测试钉住方法名。
func TestOfficialAccountMethodsRegistered(t *testing.T) {
	methods := []string{
		"ListOfficialAccounts", "GetOfficialAccount", "ResolveOfficialIdentity",
		"FollowOfficialAccount", "UnfollowOfficialAccount", "SetOfficialNotifyPolicy",
		"ListFollowedOfficialAccounts", "OpenOfficialConversation", "SendOfficialMessage",
		"GetOfficialFeed", "ListOfficialPosts", "GetOfficialPost", "CreateOfficialPost",
		"CreateOfficialBroadcast", "PreviewOfficialBroadcast", "StartOfficialBroadcast",
	}
	for _, m := range methods {
		if _, ok := invokeRegistry[m]; !ok {
			t.Fatalf("official account method %q is not registered in invokeRegistry", m)
		}
	}
}