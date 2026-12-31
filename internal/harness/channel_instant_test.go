package harness

import (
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
			code, _, err := b.PairCode(c.source, c.source)
			if err != nil {
				t.Fatal(err)
			}
			event := channelwire.Event{ID: "pair", Message: "pair", Person: c.source + ":" + c.app + ":" + c.target, Kind: "private", Target: channelwire.Target{Source: c.source, ApplicationID: c.app, ChatID: c.target}, Text: "/pair " + code, Trigger: true}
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
			if err != nil || perm.Mode != PermissionNone {
				t.Fatalf("permission %s %v", perm.Mode, err)
			}
			ops, err := b.Outbox(ctx, c.source)
			if err != nil || len(ops) != 1 || ops[0].Reply != "pair" || ops[0].Target != event.Target {
				t.Fatalf("passive acknowledgement: %d, %v", len(ops), err)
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
