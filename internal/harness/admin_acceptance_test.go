package harness

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestChatAdminGroupOriginalOnly(t *testing.T) {
	f := newTelegramAdminFixture(t)
	f.bind(t, 0)
	f.target.ChatID = "-123"
	f.target.ThreadID = "11"
	grantTelegramFixture(t, f.tasks, TelegramAccessChange{Target: f.target.group(), Kind: "group", Enabled: true, Members: []string{"telegram:user:7", "telegram:user:8"}})
	ctx := t.Context()
	r := f.submit(t, "set")
	if r.Run.StopReason != detachedProposalReason {
		t.Fatal("group handoff failed", r.Run.StopReason)
	}
	tools := controlTools{service: f.tasks.core, control: f.control, runID: r.Run.ID}
	if _, err := tools.adminDiagnostics(ctx, r.Run); err == nil {
		t.Fatal("group saw private diagnostics")
	}
	if err := f.tasks.channelSettingEligible(ctx, r.Run, ControlSetForeground, nil); err == nil {
		t.Fatal("group concurrency")
	}
	sess := newChannelSession(f.tasks, "telegram", func(_ context.Context, _ ChannelTarget, _ string, body string, buttons []channelButton) (string, error) {
		if len(buttons) > 0 && (!strings.Contains(body, "75%") || strings.Contains(body, "→")) {
			t.Fatal("unsafe group preview")
		}
		return "card", nil
	})
	sess.reset("1")
	if err := sess.Deliver(ctx, r); err != nil {
		t.Fatal(err)
	}
	e := channelEvent{Target: f.target, Kind: "group", Text: "确认", Person: "telegram:user:8", Message: "111", ReplyTo: "card", Trigger: true}
	if err := sess.replyAdminDecision(ctx, e, "not original"); err != nil {
		t.Fatal(err)
	}
	if autoCompactPercent(f.tasks.Config()) == 75 {
		t.Fatal("different user applied")
	}
	e.Person = "telegram:user:7"
	if err := sess.replyAdminDecision(ctx, e, "not original"); err != nil {
		t.Fatal(err)
	}
	if autoCompactPercent(f.tasks.Config()) != 75 || f.calls != 1 {
		t.Fatal("original approval failed", f.calls)
	}
}

func TestChatAdminCombinedAndDiagnostics(t *testing.T) {
	f := newTelegramAdminFixture(t)
	f.bind(t, 0)
	f.args["max_output_tokens"] = 3500
	r := f.submit(t, "combined")
	ctx := t.Context()
	op := f.operation(t)
	cap, err := f.control.IssueInteractiveCapability(ctx, f.chat, "chat-ui")
	if err != nil {
		t.Fatal(err)
	}
	card, err := f.control.RenderConfirmation(ctx, op.ID, f.chat, "chat-ui")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.control.ConfirmControlChange(ctx, op.ID, controlAuth(cap, f.chat, "chat-ui", card.Code)); err != nil {
		t.Fatal(err)
	}
	if f.tasks.Config().MaxOutputTokens != 3500 || autoCompactPercent(f.tasks.Config()) != 75 {
		t.Fatal("partial apply")
	}
	tools := controlTools{service: f.tasks.core, control: f.control, runID: r.Run.ID}
	diag, err := tools.readState(ctx, controlStateQuery{Domain: "diagnostics"})
	if err != nil || !strings.Contains(diag.Content, "restore_proposal") || strings.Contains(diag.Content, "fixture-admin") {
		t.Fatal("unsafe or missing diagnostics", err)
	}
	var views struct {
		Recent []struct {
			Restore struct {
				Args map[string]any `json:"arguments"`
			} `json:"restore_proposal"`
		} `json:"recent_here"`
	}
	if json.Unmarshal([]byte(diag.Content), &views) != nil || len(views.Recent) != 1 || len(views.Recent[0].Restore.Args) != 2 {
		t.Fatal("missing protected values")
	}
	f.args = views.Recent[0].Restore.Args
	f.submit(t, "restore")
	if f.operation(t).Status != ControlPending || f.tasks.Config().MaxOutputTokens != 3500 {
		t.Fatal("restore applied without confirmation")
	}
}
