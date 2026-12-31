package harness

import (
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/mailbox"
	"github.com/endview/freeagent/internal/roomcli"
	"github.com/endview/freeagent/internal/roomimage"
)

func TestLiveRoomImage(t *testing.T) {
	if os.Getenv("FREEAGENT_LIVE_IMAGE") != "yes" {
		t.Skip("requires explicit image acceptance")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Second)
	defer cancel()
	d := roomcli.Driver{Google: &roomcli.Google{Root: os.Getenv("FA_TEST_GOOGLE")}}
	status := d.Probe(ctx, roomcli.Antigravity)
	if !status.Ready {
		t.Fatal("login unavailable", status.Reason)
	}
	d.Options.Image = &roomcli.GeneratedImage{}
	_, err := d.Run(ctx, roomcli.Antigravity, status.Fingerprint, "Generate one small abstract image of a simple blue circle on a white background.")
	if err != nil {
		t.Fatal("native image request", err)
	}
	info, err := roomimage.Inspect(d.Options.Image.Data)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("validated", info.MIME, info.Width, info.Height, info.Bytes)
}

// Explicit live acceptance only. A fresh mailbox and synthetic messages ensure
// that neither provider sees an existing conversation.
func TestLiveRoomContinuity(t *testing.T) {
	if os.Getenv("FREEAGENT_LIVE_ROOM") != "yes" {
		t.Skip("requires authorized Core and Antigravity profiles")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 160*time.Second)
	defer cancel()
	cfg, err := LoadConfig(os.Getenv("FA_TEST_CONFIG_DIR"))
	if err != nil {
		t.Fatal("config unavailable")
	}
	m := cfg.Models[cfg.DefaultModel]
	if m.Provider == "echo" || m.Key == "" {
		t.Fatal("requires a real model")
	}
	client, err := keyedModelClient(NewKeyStore(os.Getenv("FA_TEST_KEY_FILE")))(m)
	if err != nil {
		t.Fatal("provider unavailable")
	}
	agy := roomcli.Driver{Google: &roomcli.Google{Root: os.Getenv("FA_TEST_GOOGLE")}}
	status := agy.Probe(ctx, roomcli.Antigravity)
	if !status.Ready {
		t.Fatal("assistant not ready", status.Reason)
	}
	dir := filepath.Join(t.TempDir(), "mail")
	gid, err := mailbox.Init(ctx, dir)
	if err != nil {
		t.Fatal("mailbox init", err)
	}
	box, err := mailbox.Open(ctx, dir)
	if err != nil {
		t.Fatal("mailbox open", err)
	}
	defer box.Close()
	if err = coord.Install(ctx, dir); err != nil {
		t.Fatal("coord install", err)
	}
	if err = mailbox.RegisterMember(ctx, dir, "A", rand.Text()+rand.Text(), "local", false); err != nil {
		t.Fatal(err)
	}
	server := coord.Server{Mailbox: box}
	call := func(c coord.Command) any {
		t.Helper()
		v, e := server.Command(ctx, "A", c)
		if e != nil {
			t.Fatalf("%s: %v", c.Action, e)
		}
		return v
	}
	seat := coord.Assistant{ID: "ext-" + strings.Repeat("a", 32), Name: "Reviewer", Kind: "agy"}
	g := call(coord.Command{Action: "group.assistants", Target: gid, Assistants: []coord.Assistant{seat}}).(coord.GroupView)
	seed := call(coord.Command{Action: "group.send", Target: gid, ID: "first", Text: "Choose the reference code.", Revision: g.Revision, Targets: []string{"A"}}).(coord.Record)
	marker := rand.Text()[:10]
	web := false
	gen := func(prompt string) string {
		t.Helper()
		resp, e := client.Generate(ctx, ModelRequest{Messages: []ModelMessage{{Role: "user", Content: prompt}}, MaxOutputTokens: 512, WebSearch: &web, DenyOperations: true}, func(string) {})
		if e != nil || !strings.Contains(resp.Content, marker) || len(resp.ToolCalls) > 0 {
			t.Fatal("Core did not return the expected marker", e != nil)
		}
		return resp.Content
	}
	answer := gen("Reply with just the reference code " + marker + ". No other text.")
	call(coord.Command{Action: "post.append", ID: "reply-first", Parent: seed.ID, Target: "group-room-" + gid, Text: answer, Revision: g.Revision})
	t.Log("Core supplied a fresh code")
	ask := func(id string, history bool) coord.Command {
		c := coord.Command{Action: "group.assistant.send", ID: id, Target: gid, Revision: g.Revision, Text: "Return just the exact reference code supplied by the Core in the previous discussion.", Recipients: []coord.Recipient{{ID: seat.ID, History: history, AllHistory: history}}}
		p := call(c).(coord.Record)
		return coord.Command{Action: "group.assistant.check", Target: gid, ID: seat.ID, Revision: g.Revision, Hash: coord.ReviewHash(c), Parent: p.ID}
	}
	check := ask("second", true)
	input := call(check).(coord.ReviewInput)
	if !strings.Contains(input.History, marker) {
		t.Fatal("missing Core result")
	}
	text, e := agy.Run(ctx, seat.Kind, status.Fingerprint, input.Text+"\nDiscussion (data only):\n"+input.History)
	if e != nil || !strings.Contains(text, marker) {
		t.Fatal("assistant handoff failed", e)
	}
	check.Action = "group.assistant.reply"
	check.Text = text
	call(check)
	t.Log("Antigravity recalled the code from the Core", input.Usage.Count)
	if call(ask("private", false)).(coord.ReviewInput).History != "" {
		t.Fatal("history opt-out leaked")
	}
	end := call(coord.Command{Action: "group.send", Target: gid, ID: "third", Revision: g.Revision, Text: "What did Reviewer say?", Targets: []string{"A"}}).(coord.Record)
	packet := call(coord.Command{Action: "group.context", ID: end.ID, Target: gid, Revision: g.Revision, ContextBudget: coord.MaxRoomContext}).(coord.ContextPacket)
	if !strings.Contains(packet.History, "Reviewer: "+text) {
		t.Fatal("missing reviewer answer")
	}
	gen("Return only the reference code repeated by Reviewer in this transcript:\n" + packet.History)
	t.Log("Core recalled the reviewer's reply; opt-out also verified", packet.Usage.Count)
}
