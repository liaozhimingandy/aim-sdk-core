package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"aim/aim-sdk-core/pkg/ccontext"
	"aim/aim-sdk-core/sdk_struct"

	pbqr "github.com/aim-im/aim-protocol/qr"
	"github.com/aim-im/aim-tools/errs"
)

func qrTestContext(apiURL string) context.Context {
	conf := &ccontext.GlobalConfig{
		IMConfig: sdk_struct.IMConfig{ApiAddr: apiURL},
		UserID:   "u-test",
		Token:    "tok-test",
	}
	ctx := ccontext.WithInfo(context.Background(), conf)
	return ccontext.WithOperationID(ctx, "op-qr-test")
}

func TestQRApiRoutesAndMethods(t *testing.T) {
	type call struct {
		method string
		path   string
		query  string
		body   map[string]any
		token  string
		opID   string
	}
	calls := make([]call, 0, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		calls = append(calls, call{
			method: r.Method,
			path:   r.URL.Path,
			query:  r.URL.RawQuery,
			body:   body,
			token:  r.Header.Get("token"),
			opID:   r.Header.Get("operationID"),
		})
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/qr/friend/create", "/qr/friend/refresh", "/qr/group/create":
			_, _ = w.Write([]byte(`{"errCode":0,"data":{"token":"tok","uri":"/invite/tok","invite":{"id":9,"invite_type":1,"creator_user_id":"u1","target_id":"u1","expire_at":0,"usage_limit":0,"usage_count":0,"approval_required":false,"status":1,"created_at":10,"updated_at":11},"reused":true,"revoked_old":0}}`))
		case "/qr/resolve":
			_, _ = w.Write([]byte(`{"errCode":0,"data":{"invite_type":2,"group":{"group_id":"g1","group_name":"G"},"approval_required":true,"expire_at":100,"usage_limit":5,"remaining_uses":4}}`))
		case "/qr/friend/accept":
			_, _ = w.Write([]byte(`{"errCode":0,"data":{"status":"pending","target_user_id":"u1","need_approval":true}}`))
		case "/qr/group/accept":
			_, _ = w.Write([]byte(`{"errCode":0,"data":{"status":"joined","group_id":"g1","need_approval":false}}`))
		case "/qr/revoke":
			_, _ = w.Write([]byte(`{"errCode":0,"data":{"revoked":true}}`))
		case "/qr/list":
			_, _ = w.Write([]byte(`{"errCode":0,"data":{"total":1,"list":[{"id":9,"invite_type":2,"creator_user_id":"u1","target_id":"g1","status":1}]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	ctx := qrTestContext(srv.URL)

	if _, err := CreateFriendInvite.Invoke(ctx, &pbqr.CreateFriendInviteReq{}); err != nil {
		t.Fatalf("create friend: %v", err)
	}
	if _, err := RefreshFriendInvite.Invoke(ctx, &pbqr.RefreshFriendInviteReq{}); err != nil {
		t.Fatalf("refresh friend: %v", err)
	}
	groupReq := &pbqr.CreateGroupInviteReq{GroupId: "g1", ExpireSeconds: 3600, UsageLimit: 5, ApprovalRequired: true}
	if _, err := CreateGroupInvite.Invoke(ctx, groupReq); err != nil {
		t.Fatalf("create group: %v", err)
	}
	if _, err := ResolveInvite.Invoke(ctx, &pbqr.ResolveInviteReq{Token: "tok"}); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if _, err := AcceptFriendInvite.Invoke(ctx, &pbqr.AcceptFriendInviteReq{Token: "tok", ReqMsg: "hi"}); err != nil {
		t.Fatalf("accept friend: %v", err)
	}
	if _, err := AcceptGroupInvite.Invoke(ctx, &pbqr.AcceptGroupInviteReq{Token: "tok"}); err != nil {
		t.Fatalf("accept group: %v", err)
	}
	if _, err := RevokeInvite.Invoke(ctx, &pbqr.RevokeInviteReq{Id: 9}); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, err := GetInviteList(ctx, &pbqr.GetInviteListReq{Page: 2, PageSize: 20, InviteType: 2, Status: 1}); err != nil {
		t.Fatalf("list: %v", err)
	}

	want := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/qr/friend/create"},
		{http.MethodPost, "/qr/friend/refresh"},
		{http.MethodPost, "/qr/group/create"},
		{http.MethodPost, "/qr/resolve"},
		{http.MethodPost, "/qr/friend/accept"},
		{http.MethodPost, "/qr/group/accept"},
		{http.MethodPost, "/qr/revoke"},
		{http.MethodGet, "/qr/list"},
	}
	if len(calls) != len(want) {
		t.Fatalf("got %d calls, want %d", len(calls), len(want))
	}
	for i, w := range want {
		if calls[i].method != w.method || calls[i].path != w.path {
			t.Fatalf("call %d = %s %s, want %s %s", i, calls[i].method, calls[i].path, w.method, w.path)
		}
		if calls[i].token != "tok-test" || calls[i].opID != "op-qr-test" {
			t.Fatalf("call %d missing auth headers: %+v", i, calls[i])
		}
	}
	if calls[2].body["group_id"] != "g1" || calls[2].body["expire_seconds"] != float64(3600) || calls[2].body["approval_required"] != true {
		t.Fatalf("unexpected group create body: %+v", calls[2].body)
	}
	if calls[7].query == "" || calls[7].body != nil {
		t.Fatalf("GET /qr/list must send query and no JSON body: %+v", calls[7])
	}
	if got := calls[7].query; got != "invite_type=2&page=2&page_size=20&status=1" {
		t.Fatalf("list query = %q", got)
	}
}

func TestQRApiPreservesServerErrorCodeAndMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"errCode":1902,"errMsg":"InviteExpired","errDlt":"invite expired"}`))
	}))
	defer srv.Close()

	_, err := ResolveInvite.Invoke(qrTestContext(srv.URL), &pbqr.ResolveInviteReq{Token: "tok"})
	if err == nil {
		t.Fatal("expected server error")
	}
	var ce errs.CodeError
	if !errors.As(err, &ce) {
		t.Fatalf("want errs.CodeError, got %T: %v", err, err)
	}
	if ce.Code() != 1902 || ce.Msg() != "InviteExpired" || ce.Detail() != "invite expired" {
		t.Fatalf("unexpected server error: code=%d msg=%q detail=%q", ce.Code(), ce.Msg(), ce.Detail())
	}
}
