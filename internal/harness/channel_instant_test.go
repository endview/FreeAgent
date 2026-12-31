package harness

import (
	"strings"
	"testing"

	"github.com/endview/freeagent/internal/channelwire"
)

func TestInstantChannelPairing(t *testing.T) {
	core, _, _ := testHarness(t, EchoModel{})
	tasks := NewTaskService(core)
	ctx := t.Context()
	cases := []struct{ source, base, app, target string }{
		{"weixin", "https://ilinkai.weixin.qq.com", "bot@im.bot", "person@im.wechat"},
		{"qq", "https://api.sgroup.qq.com", "10001", "c2c:contact"},
	}
	for _, c := range cases {
		k, e := tasks.ChannelKeys().Add(KeyInput{Name: c.source, BaseURL: c.base, Protocol: c.source, Source: "saved", Secret: []byte("fixture-placeholder")})
		if e != nil {
			t.Fatal(e)
		}
		core.Config.Channels.Connections = append(core.Config.Channels.Connections, channelwire.Connection{ID: c.source, Source: c.source, ApplicationID: c.app, Credential: k.ID, Enabled: true})
	}
	if err := core.Config.Channels.validate(); err != nil {
		t.Fatal(err)
	}
	b, e := newTestChannelBridge(tasks, "http://127.0.0.1:1", "fixture", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer b.Close()
	for _, c := range cases {
		t.Run(c.source, func(t *testing.T) {
			rev := b.Workers()[c.source]
			b.SetWorkerState(c.source, rev, "running")
			if err := b.Observe(c.source, channelwire.Observation{Stage: "poll_failed", Count: 1}); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(mustJSON(b.Status(c.source))), `"online":true`) {
				t.Fatal("Core heartbeat is not a platform connection")
			}
			if err := b.Observe(c.source, channelwire.Observation{Stage: "connected", Count: 1}); err != nil {
				t.Fatal(err)
			}
			b.SetWorkerState(c.source, rev+"stale", "backoff")
			if !strings.Contains(string(mustJSON(b.Status(c.source))), `"online":true`) {
				t.Fatal("stale exit invalidated fresh worker")
			}
			code, _, err := b.PairCode(c.source, c.source)
			if err != nil {
				t.Fatal(err)
			}
			event := channelwire.Event{ID: "pair", Message: "pair", Person: c.source + ":" + c.app + ":" + c.target, Kind: "private", Target: channelwire.Target{Source: c.source, ApplicationID: c.app, ChatID: c.target}, Text: "/pair " + code, Trigger: true}
			if c.source == "qq" {
				event.ID = "~qq." + strings.Repeat("c", 64)
				event.Message = event.ID
			}
			greeting := event
			greeting.ID, greeting.Message, greeting.Text = "first", "first", "hello"
			for range 2 {
				if err := b.Inbound(ctx, c.source, greeting); err != nil {
					t.Fatal(err)
				}
				disposition, err := b.InputReceipt(ctx, c.source, greeting.ID)
				if err != nil || disposition != "handled" || !(channelwire.Acceptance{Received: true, Disposition: disposition}).Ackable() {
					t.Fatalf("unpaired greeting blocked cursor: %q, %v", disposition, err)
				}
			}
			if _, err := tasks.ChannelSpace(ctx, ChannelTarget(event.Target)); err == nil {
				t.Fatal("greeting paired before code")
			}
			hints, err := b.Outbox(ctx, c.source)
			if err != nil || len(hints) != 1 || hints[0].Reply != greeting.Message || !strings.Contains(hints[0].Text, "/pair") {
				t.Fatalf("pairing hint: %d, %v", len(hints), err)
			}
			if err := b.Receipt(ctx, c.source, channelwire.Receipt{ID: hints[0].ID, Dispatch: hints[0].Dispatch, State: "sent", MessageID: "hint-reply"}); err != nil {
				t.Fatal(err)
			}
			// dev.15 left the input pending even after delivering the hint.
			key := channelInboundKey(c.source, greeting.ID)
			if _, err := core.Store.db.ExecContext(ctx, `UPDATE fa.meta SET value=jsonb_set(document,'{state}','"pending"')::text WHERE key=$1`, key); err != nil {
				t.Fatal(err)
			}
			if err := b.Inbound(ctx, c.source, greeting); err != nil {
				t.Fatal(err)
			}
			if state, err := b.InputReceipt(ctx, c.source, greeting.ID); err != nil || state != "handled" {
				t.Fatalf("old hint stuck: %s %v", state, err)
			}
			if ops, err := b.Outbox(ctx, c.source); err != nil || len(ops) != 0 {
				t.Fatalf("hint replayed: %d %v", len(ops), err)
			}
			for range 2 {
				if err = b.Inbound(ctx, c.source, event); err != nil {
					t.Fatal(err)
				}
			}
			space, err := tasks.ChannelSpace(ctx, ChannelTarget(event.Target))
			if err != nil || space.Source != c.source {
				t.Fatalf("space %s %v", space.Source, err)
			}
			perm, err := tasks.SpacePermission(ctx, space.ID)
			bindings, bindErr := tasks.ChannelBindings(ctx, c.source)
			if bindErr != nil || len(bindings[c.source]) != 1 || bindings[c.source][0].Chat != space.DefaultConversationID || bindings[c.source][0].Space != space.ID {
				t.Fatalf("wrong link: %v %v", bindings, bindErr)
			}
			if err != nil || perm.Mode != PermissionNone {
				t.Fatalf("permission %s %v", perm.Mode, err)
			}
			ops, err := b.Outbox(ctx, c.source)
			if err != nil || len(ops) != 1 || ops[0].Reply != event.Message || ops[0].Target != event.Target {
				t.Fatalf("passive acknowledgement: %d, %v", len(ops), err)
			}
			var conversations int
			if err := core.Store.db.QueryRowContext(ctx, "SELECT count(*) FROM fa.conversations WHERE space_id=$1", space.ID).Scan(&conversations); err != nil || conversations != 1 {
				t.Fatalf("pair should create one conversation, got %d (%v)", conversations, err)
			}
			event.Target.ChatID = "other"
			event.ID, event.Message = "again", "again"
			if err = b.Inbound(ctx, c.source, event); err != nil {
				t.Fatal(err)
			}
			if _, err = tasks.ChannelSpace(ctx, ChannelTarget(event.Target)); err == nil {
				t.Fatal("pairing code reused")
			}
		})
	}
}
