package harness

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/endview/freeagent/internal/channelwire"
)

func TestChatAdminOneUse(t *testing.T) {
	for _, c := range []struct{ source, app, url, person, chat string }{
		{"telegram", "1", "https://api.telegram.org", "telegram:user:7", "7"},
		{"lark", "cli_demo", "https://open.feishu.cn", "lark:cli_demo:t:open:person", "oc_demo"},
		{"qq", "10001", "https://api.sgroup.qq.com", "qq:10001:c2c:contact", "c2c:contact"},
		{"weixin", "bot@im.bot", "https://ilinkai.weixin.qq.com", "weixin:bot@im.bot:person@im.wechat", "person@im.wechat"},
	} {
		t.Run(c.source, func(t *testing.T) {
			ctx := t.Context()
			calls := 0
			core, _, _ := testHarness(t, modelFunc(func(_ context.Context, req ModelRequest, _ func(string)) (ModelResponse, error) {
				calls++
				if calls == 1 {
					return ModelResponse{ToolCalls: []ToolCall{makeCall("read", controlReadTool, map[string]string{"domain": "runtime"})}}, nil
				}
				var seen struct {
					Available  []string       `json:"available_operations"`
					Foreground foregroundView `json:"foreground"`
				}
				for _, m := range req.Messages {
					if m.Role == "tool" && json.Unmarshal([]byte(m.Content), &seen) != nil {
						t.Fatal("malformed discovery")
					}
				}
				if calls != 2 || !slices.Contains(seen.Available, ControlSetForeground) || seen.Foreground.Concurrent != 4 || seen.Foreground.ModelLimit != 8 {
					t.Fatalf("wrong discovery: %v, %+v", seen.Available, seen.Foreground)
				}
				return ModelResponse{ToolCalls: []ToolCall{makeCall("setting", controlPlanTool, map[string]any{"kind": ControlSetForeground, "arguments": map[string]int{"concurrent": 8}})}}, nil
			}))
			core.controlToolsActive = true
			tasks := NewTaskService(core)
			tasks.SetAdministratorGuard(func() (AdministratorEpoch, func(), error) {
				return AdministratorEpoch{AccountID: "fixture-admin", Epoch: "generation"}, func() {}, nil
			})
			key, err := tasks.ChannelKeys().Add(KeyInput{Name: "Bot", Protocol: c.source, BaseURL: c.url, Source: KeySourceSaved, Secret: []byte("1:fixture-only-token")})
			if err != nil {
				t.Fatal(err)
			}
			core.Config.Channels.Connections = []channelwire.Connection{{ID: "demo", Source: c.source, ApplicationID: c.app, Credential: key.ID, Enabled: true}}
			b, err := newTestChannelBridge(tasks, "http://127.0.0.1:1", "test", nil)
			if err != nil {
				t.Fatal(err)
			}
			defer b.Close()
			manage := func(action string, rev int64) ChannelAdminView {
				v, err := tasks.ChannelAdministrator(ctx, "demo", action, rev)
				if err != nil {
					t.Fatal(action, err)
				}
				return v
			}
			first := manage("issue", 0)
			code := manage("issue", 0).Code
			if code == "" || first.Code == code {
				t.Fatal("reissue did not rotate")
			}
			target := channelwire.Target{Source: c.source, ApplicationID: c.app, ChatID: c.chat}
			input := func(id, text, kind string) {
				t.Helper()
				e := channelwire.Event{ID: id, Message: id, Person: c.person, Kind: kind, Target: target, Text: text, Trigger: true}
				if err := b.Inbound(ctx, "demo", e); err != nil {
					t.Fatalf("inbound %s: %v", id, err)
				}
				state, err := b.InputReceipt(ctx, "demo", id)
				if err != nil || !(channelwire.Acceptance{Received: true, Disposition: state}).Ackable() {
					t.Fatalf("ack %s: %s, %v", id, state, err)
				}
			}
			input("greeting", "hello", "private")
			input("old", "/su "+first.Code, "private")
			input("group", "/su "+code, "group")
			if manage("", 0).State != "unbound" {
				t.Fatal("invalid redemption")
			}
			for range 2 {
				input("redeem", "/admin "+code, "private")
			}
			state := manage("", 0)
			if state.State != "active" || state.Revision != 1 || state.Code != "" {
				t.Fatalf("wrong binding %s %d", state.State, state.Revision)
			}
			space, err := tasks.ChannelSpace(ctx, ChannelTarget(target))
			if err != nil {
				t.Fatal(err)
			}
			perm, err := tasks.SpacePermission(ctx, space.ID)
			if err != nil || perm.Mode != PermissionNone {
				t.Fatal("binding raised permission", err)
			}
			input("identity", "/whoami", "private")
			in, err := tasks.ReceiveChannelText(ctx, ChannelMessageSource{ChannelTarget: ChannelTarget(target), PersonID: c.person, MessageID: "proposal", Purpose: "request"}, "把当前 Core 最大任务并发设置为 8")
			if err != nil {
				t.Fatal(err)
			}
			r, err := tasks.SubmitChannel(ctx, in)
			if err != nil || r.Run.StopReason != detachedProposalReason {
				t.Fatal("missing handoff", r.Run.Status, r.Run.StopReason, err)
			}
			control, err := tasks.Control()
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := control.pendingAdmin(ctx, ChannelTarget(target), c.person); !ok {
				t.Fatal("proposal not found")
			}
			input("text-confirm", "确认", "private")
			input("text-cancel", "取消", "private")
			if calls != 2 || tasks.ForegroundLimits().Concurrent != 4 {
				t.Fatal("ambiguous decision executed or called the model")
			}
			if c.source == "lark" {
				var token string
				s := newChannelSession(tasks, c.source, func(_ context.Context, _ ChannelTarget, _ string, _ string, buttons []channelButton) (string, error) {
					if len(buttons) != 2 {
						t.Fatalf("Lark card missing: %d buttons", len(buttons))
					}
					token = buttons[0].Token
					return "card", nil
				})
				s.reset(c.app)
				if err := s.Deliver(ctx, r); err != nil {
					t.Fatal(err)
				}
				event := channelEvent{Target: ChannelTarget(target), Callback: token, CallbackMessage: "card", Person: "lark:cli_demo:t:open:other"}
				if s.callback(ctx, event) == nil {
					t.Fatal("wrong operator accepted")
				}
				event.Person = c.person
				var feedback string
				if err := s.callback(WithChannelFeedback(ctx, &feedback), event); err != nil || tasks.ForegroundLimits().Concurrent != 8 || !strings.Contains(feedback, "已生效") {
					t.Fatal("Lark decision", feedback, err)
				}
			}
			if c.source == "qq" || c.source == "weixin" {
				op, _ := control.pendingAdmin(ctx, ChannelTarget(target), c.person)
				recent := false
				web := WithPublicAdministrator(ctx, "public:test", "192.0.2.15", "fixture-admin", func(check bool) (func(), error) { recent = recent || check; return func() {}, nil })
				if _, err := tasks.SaveForegroundLimits(web, tasks.ForegroundLimits()); !errors.Is(err, ErrPermissionDenied) {
					t.Fatal("direct public write", err)
				}
				cap, err := control.IssueInteractiveCapability(web, op.ConversationID, "public:test")
				if err != nil {
					t.Fatal(err)
				}
				card, err := control.RenderConfirmation(web, op.ID, op.ConversationID, "public:test")
				if err != nil {
					t.Fatal(err)
				}
				res, err := control.ConfirmControlChange(web, op.ID, controlAuth(cap, op.ConversationID, "public:test", card.Code))
				if err != nil || !recent || res.NextRunRequired || res.Result != "applied_immediately" || tasks.ForegroundLimits().Concurrent != 8 {
					t.Fatal("web handoff failed", recent, res.Result, err)
				}
			}
			if manage("pause", 1).State != "paused" {
				t.Fatal("not paused")
			}
			if _, ok := control.pendingAdmin(ctx, ChannelTarget(target), c.person); ok {
				t.Fatal("paused user still has pending proposal")
			}
			input("off", "/su off", "private")
			input("used", "/su "+code, "private")
			if v := manage("", 0); v.State != "unbound" || v.Revision != 3 {
				t.Fatal("rebound with used code")
			}
			var raw, created, runs int
			if err := core.Store.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM fa.meta WHERE strpos(value,$1)>0 OR strpos(value,$2)>0),(SELECT count(*) FROM fa.conversations WHERE space_id=$3),(SELECT count(*) FROM fa.runs WHERE conversation_id=$4)`, code, first.Code, space.ID, space.DefaultConversationID).Scan(&raw, &created, &runs); err != nil || raw != 0 || created != 1 || runs != 1 || calls != 2 {
				t.Fatal("secret, duplicate chat or model dispatch", raw, created, runs, err)
			}
		})
	}
}

func TestChatAdminInviteBoundaries(t *testing.T) {
	ctx := t.Context()
	core, _, _ := testHarness(t, EchoModel{})
	tasks := NewTaskService(core)
	identity := AdministratorEpoch{AccountID: "fixture", Epoch: "1"}
	tasks.SetAdministratorGuard(func() (AdministratorEpoch, func(), error) { return identity, func() {}, nil })
	core.Config.Channels.Connections = []channelwire.Connection{
		{ID: "first", Source: "qq", ApplicationID: "111", Enabled: true},
		{ID: "other", Source: "qq", ApplicationID: "222", Enabled: true},
	}
	target := ChannelTarget{Source: "qq", ApplicationID: "111", ChatID: "c2c:first"}
	first := "qq:111:c2c:first"
	issue := func() string {
		invite, err := tasks.ChannelAdministrator(ctx, "first", "issue", 0)
		if err != nil || invite.Code == "" {
			t.Fatal(err)
		}
		return invite.Code
	}
	reject := func(code string) {
		t.Helper()
		if err := tasks.redeemAdmin(ctx, target, first, code); !errors.Is(err, ErrPermissionDenied) {
			t.Fatal("expected rejection", err)
		}
	}
	original := issue()
	other := target
	other.ApplicationID = "222"
	if err := tasks.redeemAdmin(ctx, other, "qq:222:c2c:first", original); !errors.Is(err, ErrPermissionDenied) {
		t.Fatal("wrong bot", err)
	}
	for range 5 {
		reject("incorrect")
	}
	reject(original)
	expired := issue()
	if _, err := core.Store.db.ExecContext(ctx, `UPDATE fa.meta SET value=jsonb_set(document,'{Expires}','"2000-01-01T00:00:00Z"'::jsonb)::text WHERE key=$1`, adminBindingKey(target)+"/invite"); err != nil {
		t.Fatal(err)
	}
	reject(expired)
	old := issue()
	identity.Epoch = "2"
	reject(old)
	shared := issue()
	results := make(chan error, 2)
	for _, chat := range []string{"c2c:first", "c2c:second"} {
		go func() {
			dest := target
			dest.ChatID = chat
			results <- tasks.redeemAdmin(ctx, dest, "qq:111:"+chat, shared)
		}()
	}
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, ErrPermissionDenied) || b == nil && errors.Is(a, ErrPermissionDenied)) {
		t.Fatal("one success expected", a, b)
	}
	if _, err := tasks.ChannelAdministrator(ctx, "first", "revoke", 0); !errors.Is(err, ErrControlStaleRevision) {
		t.Fatal("stale revoke", err)
	}
	if _, ok := adminUser(ChannelTarget{Source: "lark", ApplicationID: "cli_fixture:t1", ChatID: "oc"}, "lark:cli_fixture:t2:open:p"); ok {
		t.Fatal("cross-tenant user")
	}
}

func TestChatAdminForegroundDecision(t *testing.T) {
	f := newTelegramAdminFixture(t)
	ctx := t.Context()
	f.bind(t, 0)
	f.kind = ControlSetForeground
	s := newChannelSession(f.tasks, "telegram", func(_ context.Context, _ ChannelTarget, _ string, body string, buttons []channelButton) (string, error) {
		if len(buttons) != 2 || !strings.Contains(body, "最大任务并发") {
			t.Fatalf("unexpected preview: %q", body)
		}
		return "card", nil
	})
	s.reset("1")
	propose := func(id string, n int) channelEvent {
		f.args = map[string]any{"concurrent": n}
		r := f.submit(t, id)
		if err := s.Deliver(ctx, r); err != nil {
			t.Fatal(err)
		}
		op, ok := f.control.pendingAdmin(ctx, f.target, "telegram:user:7")
		if !ok {
			t.Fatal("missing pending operation")
		}
		for token, card := range s.callbacks {
			if card.Approved && card.Confirmation.ControlOperationID == op.ID {
				return channelEvent{Target: f.target, Person: "telegram:user:7", Callback: token, CallbackMessage: "card"}
			}
		}
		t.Fatal("no card")
		return channelEvent{}
	}
	first := propose("one", 5)
	next := propose("two", 8)
	ops, err := f.control.ListControlOperations(ctx)
	byID := map[string]ControlOperation{}
	for _, op := range ops {
		byID[op.ID] = op
	}
	old := byID[s.callbacks[first.Callback].Confirmation.ControlOperationID]
	current := byID[s.callbacks[next.Callback].Confirmation.ControlOperationID]
	if err != nil || old.Status != ControlStale || old.ErrorCode != "superseded" || current.Status != ControlPending {
		t.Fatal("history did not replace old pending proposal", err)
	}
	_ = s.callback(ctx, first)
	if f.tasks.ForegroundLimits().Concurrent != 4 {
		t.Fatal("superseded decision applied")
	}
	var feedback string
	if err := s.callback(WithChannelFeedback(ctx, &feedback), next); err != nil {
		t.Fatal(err)
	}
	l := f.tasks.ForegroundLimits()
	if l.Concurrent != 8 || l.ModelConcurrent != 0 || l.modelLimit() != 16 || l.Waiting != 64 || l.Minutes != 30 || !strings.Contains(feedback, "已生效") {
		t.Fatal(l, feedback)
	}
	l.ModelConcurrent = 6
	if _, err := f.tasks.SaveForegroundLimits(ctx, l); err != nil {
		t.Fatal(err)
	}
	manual := propose("three", 9)
	if err := s.callback(ctx, manual); err != nil {
		t.Fatal(err)
	}
	if got := f.tasks.ForegroundLimits(); got.Concurrent != 9 || got.modelLimit() != 6 || f.calls != 3 {
		t.Fatal(got, f.calls)
	}
	stale := propose("four", 10)
	l = f.tasks.ForegroundLimits()
	l.Waiting = 101
	if _, err := f.tasks.SaveForegroundLimits(ctx, l); err != nil {
		t.Fatal(err)
	}
	_ = s.callback(ctx, stale)
	if got := f.tasks.ForegroundLimits(); got.Concurrent != 9 || got.Waiting != 101 {
		t.Fatal("stale proposal overwrote queue", got)
	}
	reopenHarness(t, f.tasks.core)
	if got := NewTaskService(f.tasks.core).ForegroundLimits(); got.Concurrent != 9 || got.modelLimit() != 6 || got.Waiting != 101 {
		t.Fatal("restart lost limits", got)
	}
}
