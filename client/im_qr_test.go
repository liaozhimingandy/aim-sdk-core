package client

import (
	"context"
	"errors"
	"strings"
	"testing"

	"aim/aim-sdk-core/core"
	"aim/aim-sdk-core/qr"

	pbqr "github.com/aim-im/aim-protocol/qr"
	"github.com/aim-im/aim-tools/errs"
)

func TestMapQRErrorPreservesServerCode(t *testing.T) {
	for code := int32(qr.CodeInviteNotFound); code <= qr.CodeInviteGroupMemberBanned; code++ {
		err := mapQRError(errs.NewCodeError(int(code), "InviteError").WithDetail("detail"))
		var ce *core.Error
		if !errors.As(err, &ce) {
			t.Fatalf("code %d: want *core.Error, got %T", code, err)
		}
		if ce.Code != code {
			t.Fatalf("code = %d, want %d", ce.Code, code)
		}
		if !strings.Contains(ce.Message, "InviteError") || !strings.Contains(ce.Message, "detail") {
			t.Fatalf("message lost: %q", ce.Message)
		}
		if ce.Kind != core.ErrorKind(qr.InviteErrorKind(code)) {
			t.Fatalf("kind = %q, want %q", ce.Kind, qr.InviteErrorKind(code))
		}
	}
}

func TestResolveInviteRejectsInvalidLinkBeforeNetwork(t *testing.T) {
	var im IM
	_, err := im.ResolveInvite(context.Background(), "https://evil.example.com/invite/AbCdEfGhIjKlMnOpQrStUvWxYz0123456789_-AbCdx")
	var ce *core.Error
	if !errors.As(err, &ce) {
		t.Fatalf("want *core.Error, got %T: %v", err, err)
	}
	if ce.Code != qr.CodeInvalidInviteArgument {
		t.Fatalf("code = %d, want %d", ce.Code, qr.CodeInvalidInviteArgument)
	}
}

func TestQRConversions(t *testing.T) {
	inv := inviteFromPB(&pbqr.InviteCode{
		Id: 12, InviteType: qr.InviteTypeGroup, CreatorUserId: "u1", TargetId: "g1",
		ExpireAt: 100, UsageLimit: 5, UsageCount: 2, ApprovalRequired: true,
		Status: qr.InviteStatusActive, CreatedAt: 1, UpdatedAt: 2,
	})
	if inv == nil || inv.InviteTypeName != "group" || inv.StatusName != "active" {
		t.Fatalf("unexpected invite conversion: %+v", inv)
	}
	created, err := createInviteResultFromPB(&pbqr.CreateInviteResult{
		Token: "tok", Uri: "/invite/tok", Invite: &pbqr.InviteCode{Id: 1}, Reused: true, RevokedOld: 2,
	})
	if err != nil || created.Token != "tok" || created.URI != "/invite/tok" || !created.Reused || created.RevokedOld != 2 {
		t.Fatalf("unexpected create conversion: %+v, err=%v", created, err)
	}
	resolved, err := resolveInviteResultFromPB(&pbqr.ResolveInviteResult{
		InviteType: qr.InviteTypeGroup,
		Group:      &pbqr.GroupProfile{GroupId: "g1", GroupName: "G"},
		ExpireAt:   100, UsageLimit: 5, RemainingUses: 4,
	})
	if err != nil || resolved.TargetID != "g1" || resolved.InviteStatus != qr.InviteStatusActive || resolved.Group == nil {
		t.Fatalf("unexpected resolve conversion: %+v, err=%v", resolved, err)
	}
}
