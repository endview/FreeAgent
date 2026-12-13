package harness

import (
	"errors"
	"testing"
)

func TestMemberPeerControl(t *testing.T) {
	ctx := t.Context()
	a := mailboxCore(t, EchoModel{})
	b := mailboxCore(t, EchoModel{})
	config := b.Config()
	config.Models["review"] = config.Models["default"]
	b.core.setConfig(config)
	if err := WriteConfig(b.DataDir(), config); err != nil {
		t.Fatal(err)
	}
	chat, err := a.NewConversation(ctx, "control")
	if err != nil {
		t.Fatal(err)
	}
	if a.MayManagePeer(ctx, chat.ID) == nil {
		t.Fatal("missing Full gate")
	}
	q := PeerModelRequest{Target: b.CoreID(), Source: a.CoreID(), Action: "models", Chat: chat.ID}
	if _, err = b.PeerModel(ctx, q); !errors.Is(err, ErrPermissionDenied) {
		t.Fatal(err)
	}
	q.Action = "grant"
	grant, err := b.PeerModel(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	q.Revision = grant.Revision
	q.Action = "plan"
	q.Model = "review"
	plan, err := b.PeerModel(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Code == "" || plan.Operation == "" || b.Config().DefaultModel != "default" {
		t.Fatal("invalid preview")
	}
	revoke := PeerModelRequest{Target: b.CoreID(), Action: "grant", Revision: q.Revision}
	revoked, err := b.PeerModel(ctx, revoke)
	if err != nil {
		t.Fatal(err)
	}
	q.Action = "confirm"
	q.Code = plan.Code
	q.Operation = plan.Operation
	if _, err = b.PeerModel(ctx, q); err == nil {
		t.Fatal("stale authorization")
	}
	q.Action = "grant"
	q.Revision = revoked.Revision
	grant, err = b.PeerModel(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	q.Revision = grant.Revision
	q.Action = "plan"
	plan, err = b.PeerModel(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	q.Action = "confirm"
	q.Code = plan.Code
	q.Operation = plan.Operation
	out, err := b.PeerModel(ctx, q)
	if err != nil || !out.Applied || a.Config().DefaultModel != "default" || b.Config().DefaultModel != "review" {
		t.Fatal("peer readback", err)
	}
}
