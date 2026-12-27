package client

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"aim/aim-sdk-core/core"

	pbofficial "github.com/aim-im/aim-protocol/official"
)

// 官方账号 SDK 测试分两类：
//  1. 协议兼容：Server 返回的 snake_case JSON 必须能无损解码为 SDK 结构（五端同一套字段）；
//  2. 入参校验：SDK 在发请求前就拒绝空参数，错误码统一为 1951，避免把无效请求打到服务端。

func TestOfficialAccountProtocolDecode(t *testing.T) {
	// 直接取自 Server /official/account/detail 的响应字段（snake_case + 毫秒时间戳）。
	raw := `{
		"official_account_id":"oa_aim_team","username":"aim_team","name":"AIM 团队",
		"avatar_url":"","description":"AIM 官方账号","category":"PLATFORM",
		"verification_status":"VERIFIED","account_status":"ACTIVE","follower_count":12,
		"post_count":3,"recommended":true,"im_user_id":"u_aim_team","followed":true,
		"owner_type":"PLATFORM","owner_name":"AIM","capabilities":{"post":true,"broadcast":true},
		"verified_at":1767000000000,"verification_expires_at":0,
		"my_role":"OWNER","my_permissions":["account.read","post.publish"],
		"notify_policy":{"post":true,"marketing":false},"created_at":1767000000000
	}`
	var detail pbofficial.AccountDetail
	if err := json.Unmarshal([]byte(raw), &detail); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if detail.OfficialAccountID != "oa_aim_team" || !detail.Followed || detail.MyRole != "OWNER" {
		t.Fatalf("unexpected detail: %+v", detail)
	}
	if !detail.Capabilities["broadcast"] {
		t.Fatal("capabilities lost in decode")
	}
	if detail.NotifyPolicy["marketing"] {
		t.Fatal("notify policy decoded incorrectly")
	}
}

func TestOfficialPostDecodeKeepsMediaRefs(t *testing.T) {
	raw := `{"post_id":"p_1","official_account_id":"oa_1","title":"t","body":"b",
		"content_type":"IMAGE","media":[{"asset_id":"a1","object_key":"oa/1.png","type":"image","width":10,"height":20}],
		"visibility":"FOLLOWERS","status":"PUBLISHED","publish_at":1767000000000}`
	var post pbofficial.Post
	if err := json.Unmarshal([]byte(raw), &post); err != nil {
		t.Fatalf("decode post: %v", err)
	}
	if len(post.Media) != 1 || post.Media[0].ObjectKey != "oa/1.png" {
		t.Fatalf("media refs lost: %+v", post.Media)
	}
}

func TestOfficialSDKRejectsEmptyArgs(t *testing.T) {
	ctx := context.Background()
	im := &IM{}
	cases := []struct {
		name string
		err  error
	}{
		{"GetOfficialAccount", func() error { _, err := im.GetOfficialAccount(ctx, &pbofficial.GetAccountReq{}); return err }()},
		{"ResolveOfficialIdentity", func() error { _, err := im.ResolveOfficialIdentity(ctx, "  "); return err }()},
		{"FollowOfficialAccount", func() error { _, err := im.FollowOfficialAccount(ctx, ""); return err }()},
		{"OpenOfficialConversation", func() error { _, err := im.OpenOfficialConversation(ctx, ""); return err }()},
		{"GetOfficialPost", func() error { _, err := im.GetOfficialPost(ctx, ""); return err }()},
		{"SendOfficialMessage", func() error {
			_, err := im.SendOfficialMessage(ctx, &pbofficial.SendOfficialMessageReq{OfficialAccountID: "oa_1"})
			return err
		}()},
	}
	for _, tc := range cases {
		var ce *core.Error
		if !asCoreError(tc.err, &ce) {
			t.Fatalf("%s: expected *core.Error, got %v", tc.name, tc.err)
		}
		if ce.Code != CodeOfficialInvalidArgument {
			t.Fatalf("%s: code = %d, want %d", tc.name, ce.Code, CodeOfficialInvalidArgument)
		}
		if !strings.Contains(ce.Message, "official:") {
			t.Fatalf("%s: unexpected message %q", tc.name, ce.Message)
		}
	}
}

func asCoreError(err error, target **core.Error) bool {
	if err == nil {
		return false
	}
	ce, ok := err.(*core.Error)
	if ok {
		*target = ce
	}
	return ok
}