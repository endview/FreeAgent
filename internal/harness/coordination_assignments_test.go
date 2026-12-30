package harness

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/mailbox"
)

func TestNamedCorePlanApprovalAndSummary(t *testing.T) {
	ctx := t.Context()
	var requests []ModelRequest
	a := mailboxCore(t, modelFunc(func(_ context.Context, req ModelRequest, _ func(string)) (ModelResponse, error) {
		requests = append(requests, req)
		return ModelResponse{Content: "answer"}, nil
	}))
	chat, err := a.NewConversation(ctx, "plan")
	if err != nil {
		t.Fatal(err)
	}
	run, err := a.Submit(ctx, chat.ID, "base", "start")
	if err != nil {
		t.Fatal(err)
	}
	control, err := NewControlService(a)
	if err != nil {
		t.Fatal(err)
	}
	tools := &controlTools{service: a.core, control: control, runID: run.Run.ID, attemptID: "test-named"}
	models, err := tools.readState(ctx, controlStateQuery{Domain: "models"})
	if err != nil || !strings.Contains(models.Content, "model_scope") {
		t.Fatal("model scopes", err)
	}
	if _, err := tools.readDelegates(ctx); err == nil {
		t.Fatal("discovery without coordination")
	}
	if _, err := a.CoordinationCommand(ctx, coord.Command{Action: "configure", Enabled: true, Arguments: mustJSON(map[string]any{})}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.DataDir(), "mailbox.json"), mustJSON(mailboxPair{CoordID: "test", KeyID: "local-test"}), 0600); err != nil {
		t.Fatal(err)
	}
	db := a.core.Store.db
	members := []mailbox.Member{{CoreID: "member-b", ModelSource: "local"}, {CoreID: "member-c", ModelSource: "official"}}
	setMembers := func(m []mailbox.Member) {
		if err := metaWrite(ctx, db, "mailbox/members", m); err != nil {
			t.Fatal(err)
		}
	}
	setMembers(members)
	denied := a.core.runCopy()
	denied.permission = &PermissionSelection{Mode: PermissionNone}
	if _, err := (&controlTools{service: &denied, runID: run.Run.ID}).readDelegates(ctx); !errors.Is(err, ErrPermissionDenied) {
		t.Fatal("discovery without tool permission", err)
	}
	found, err := tools.readState(ctx, controlStateQuery{Domain: "delegates"})
	if err != nil || !strings.Contains(found.Content, "member-b") || strings.Contains(found.Content, "local-test") {
		t.Fatal("discovery", err)
	}
	b := map[string]any{"target": "member-b", "instructions": "logic", "materials": "B-only"}
	c := map[string]any{"target": "member-c", "instructions": "tests", "materials": "C-only"}
	prep := func(args any) (PreparedTool, error) {
		return tools.prepareCoordination(ctx, makeCall("propose", "delegate_core_task", args))
	}
	for _, bad := range []any{[]any{}, []any{b, b}, []any{b, c, c}, []any{map[string]string{"target": "member-b", "instructions": "check"}}, []any{map[string]string{"target": "other", "instructions": "check", "materials": "none"}}} {
		if _, err := prep(map[string]any{"assignments": bad}); err == nil {
			t.Fatal("bad assignment accepted")
		}
	}
	proposal, err := prep(map[string]any{"assignments": []any{b, c}})
	if err != nil || !proposal.userConfirmation || len(proposal.Items) != 2 || !strings.Contains(proposal.Preview, "B-only") || !strings.Contains(proposal.Preview, "C-only") {
		t.Fatal("preview", err)
	}
	if !proposal.Reject().IsError {
		t.Fatal("not rejected")
	}
	commit := func() error {
		tx, e := db.BeginTx(ctx, nil)
		if e != nil {
			return e
		}
		defer tx.Rollback()
		if _, e = proposal.executeTransaction(ctx, tx); e != nil {
			return e
		}
		return tx.Commit()
	}
	setMembers([]mailbox.Member{members[0], {CoreID: "member-c-recreated", ModelSource: members[1].ModelSource}})
	if err := commit(); !errors.Is(err, ErrPermissionRevoked) {
		t.Fatal("member replaced", err)
	}
	if out, err := a.MailboxOutgoing(ctx, chat.ID); err != nil || len(out) != 0 {
		t.Fatal("partial export", err)
	}
	setMembers(members)
	for range 2 {
		if err = commit(); err != nil {
			t.Fatal(err)
		}
	}
	out, err := a.MailboxOutgoing(ctx, chat.ID)
	if err != nil || len(out) != 2 || out[0].Task.Materials != "B-only" || out[1].Task.Materials != "C-only" || out[0].PlanID == "" || out[0].PlanID != out[1].PlanID {
		t.Fatal("lost bindings", err)
	}
	for i, item := range out {
		item.Result = &MailboxResult{RequestKey: item.RequestKey, State: "completed", Text: []string{"logic-receipt", "tests-receipt"}[i]}
		if err := metaWrite(ctx, db, mailboxOutgoingPrefix+item.RequestKey, item); err != nil {
			t.Fatal(err)
		}
	}
	cmd := MailboxCommand{Action: "summarize_plan", PlanID: out[0].PlanID, ConversationID: chat.ID, Received: []string{"unrelated"}}
	if _, err := a.MailboxCommand(ctx, cmd); err == nil {
		t.Fatal("foreign result accepted")
	}
	cmd.Received = []string{out[0].RequestKey}
	for range 2 {
		if _, err := a.MailboxCommand(ctx, cmd); err != nil {
			t.Fatal(err)
		}
	}
	if len(requests) != 2 || len(requests[1].Tools) > 0 {
		t.Fatal("summary repeated or exposed tools", len(requests))
	}
	text := string(mustJSON(requests[1].Messages))
	if !strings.Contains(text, "logic-receipt") || strings.Contains(text, "tests-receipt") || !strings.Contains(text, "member-c") {
		t.Fatal("unexpected evidence")
	}
	cmd.Received = append(cmd.Received, out[1].RequestKey)
	if _, err := a.MailboxCommand(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 3 || len(requests[2].Tools) > 0 || !strings.Contains(string(mustJSON(requests[2].Messages)), "tests-receipt") {
		t.Fatal("complete summary")
	}
}
