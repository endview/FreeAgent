package harness

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestMemberPeerEntryAndAuthority(t *testing.T) {
	ctx := t.Context()
	a, b := mailboxCore(t, EchoModel{}), mailboxCore(t, EchoModel{})
	a.core.Config.Execution.PermissionMode = PermissionFull
	chat, err := a.NewConversation(ctx, "admin matrix")
	if err != nil {
		t.Fatal(err)
	}
	q := PeerModelRequest{Source: a.CoreID(), Target: b.CoreID(), Chat: chat.ID, Action: "models"}
	for _, granted := range []bool{false, true} {
		if granted {
			grant := q
			grant.Action = "grant"
			if _, err = b.PeerModel(ctx, grant); err != nil {
				t.Fatal(err)
			}
		}
		for _, mode := range []PermissionMode{PermissionAsk, PermissionFull} {
			if err = a.SetSpacePermission(ctx, LocalSpaceID, mode, true); err != nil {
				t.Fatal(err)
			}
			entryErr := a.MayManagePeer(ctx, chat.ID)
			_, targetErr := b.PeerModel(ctx, q)
			if (entryErr == nil) != (mode == PermissionFull) || (targetErr == nil) != granted {
				t.Fatalf("mode=%s granted=%t source=%v target=%v", mode, granted, entryErr, targetErr)
			}
			public := WithPublicEntry(ctx, "synthetic", "127.0.0.1")
			if a.MayManagePeer(public, chat.ID) == nil {
				t.Fatal("remote entry inherited local Full")
			}
			if _, err = b.PeerModel(public, q); err == nil {
				t.Fatal("remote caller used target's local grant")
			}
		}
	}
	q.Source = "another-core"
	if _, err = b.PeerModel(ctx, q); err == nil {
		t.Fatal("unrelated Core inherited a grant")
	}
}

func TestMemberArchiveDoesNotTransferAuthority(t *testing.T) {
	ctx := t.Context()
	const private = "private-chat-4198"
	const shared = "shared-reference-4198"
	var calls int
	a := mailboxCore(t, modelFunc(func(_ context.Context, q ModelRequest, _ func(string)) (ModelResponse, error) {
		calls++
		text := string(mustJSON(q.Messages))
		if calls > 1 && (strings.Contains(text, private) || !strings.Contains(text, shared)) {
			t.Error("wrong context audience")
		}
		return ModelResponse{Content: "ok"}, nil
	}))
	old, err := a.NewConversation(ctx, "old")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.Submit(ctx, old.ID, "first", private); err != nil {
		t.Fatal(err)
	}
	r := changeMember(t, a, MemberCommand{Action: "save", Member: MemberProfile{Name: "dd", Directory: "public"}})
	dd := r.Members[0]
	v, err := a.MemberCommand(ctx, MemberCommand{Action: "open", Member: dd})
	if err != nil {
		t.Fatal(err)
	}
	chat := v.(Conversation)
	bound := a.core.runCopy()
	if err = bound.bindMember(ctx, chat.ID); err != nil {
		t.Fatal(err)
	}
	if err = bound.checkMember(); err != nil {
		t.Fatal(err)
	}
	if _, err = a.Submit(ctx, chat.ID, "read", shared); err != nil {
		t.Fatal(err)
	}
	edit := MemberCommand{Action: "save", Revision: r.Revision, Member: dd}
	edit.Member.Directory = "."
	proposal, err := a.MemberCommand(ctx, edit)
	if err != nil {
		t.Fatal(err)
	}
	edit.Digest = proposal.(map[string]any)["digest"].(string)
	dd.Archived = true
	r = changeMember(t, a, MemberCommand{Action: "save", Revision: r.Revision, Member: dd})
	if !errors.Is(bound.checkMember(), ErrPermissionRevoked) {
		t.Fatal("archived snapshot retained authority")
	}
	r = changeMember(t, a, MemberCommand{Action: "save", Revision: r.Revision, Member: MemberProfile{Name: "dd"}})
	if r.Members[1].ID == dd.ID {
		t.Fatal("reused archived identity")
	}
	if _, err = a.MemberCommand(ctx, edit); !errors.Is(err, ErrControlStaleRevision) {
		t.Fatal("stale proposal", err)
	}
	if _, err = a.Submit(ctx, chat.ID, "stale", private); !errors.Is(err, ErrPermissionRevoked) {
		t.Fatal("archived member ran", err)
	}
	if calls != 2 {
		t.Fatal("extra model calls")
	}
}
