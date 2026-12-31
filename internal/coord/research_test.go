package coord

import (
	"crypto/rand"
	"encoding/json"
	"github.com/endview/freeagent/internal/mailbox"
	"strings"
	"testing"
)

func TestRoomResearchHandoff(t *testing.T) {
	s := fixture(t)
	ctx := t.Context()
	gid := s.Mailbox.CoordID
	call := func(who string, c Command) any {
		t.Helper()
		v, e := s.Command(ctx, who, c)
		if e != nil {
			t.Fatalf("%s: %v", c.Action, e)
		}
		return v
	}
	seats := []Assistant{}
	for _, k := range []string{"codex", "claude", "agy"} {
		seats = append(seats, Assistant{ID: "ext-" + strings.Repeat(k[:1]+k[1:2], 16), Kind: k, Name: k, Materials: true, Web: true, Options: MemberOptions{History: 50}})
	}
	call("A", Command{Action: "group.configure", Target: gid, Members: []string{"B"}, Enabled: true})
	g := call("A", Command{Action: "group.assistants", Target: gid, Revision: 1, Assistants: seats}).(GroupView)
	if g.Defaults.Context != "shared" {
		t.Fatal("new room must default to shared")
	}
	send := func(id string, n int, previous string, write bool) Command {
		t.Helper()
		a := seats[n]
		c := Command{Action: "group.web.assistant.send", ID: id, Target: gid, Text: "research " + id, Revision: g.Revision, MaterialID: previous, Recipients: []Recipient{{ID: a.ID, History: true, AllHistory: true, Library: true, NativeSearch: true, Share: previous != ""}}}
		if write {
			c.Document = &DocumentIntent{Name: "research.md", Previous: previous}
		}
		r := call("A", c).(Record)
		return Command{Action: "group.assistant.check", Target: gid, ID: a.ID, Parent: r.ID, Hash: ReviewHash(c), Revision: g.Revision}
	}
	reply := func(c Command, text string) Post {
		t.Helper()
		c.Action = "group.assistant.reply"
		c.Text = text
		c.UsedTools = []string{"native_search"}
		r := call("A", c).(Record)
		var p Post
		if json.Unmarshal(r.Body, &p) != nil {
			t.Fatal("reply")
		}
		if call("A", c).(Record).Sequence != r.Sequence {
			t.Fatal("duplicate")
		}
		return p
	}
	x, y := rand.Text(), rand.Text()
	body := "# findings\n" + x + " https://example.org/news" + strings.Repeat("文档", 3200)
	v1 := reply(send("first", 0, "", true), body).Material
	if v1 == nil || v1.Version != 1 || v1.Author != "codex" {
		t.Fatal("missing initial document")
	}
	a := send("second", 1, v1.ID, true)
	b := send("concurrent", 2, v1.ID, true)
	input := call("A", a).(ReviewInput)
	if input.Material == nil || input.Material.Text != body || !strings.Contains(input.History, "codex: # findings") {
		t.Fatal("Claude lost shared findings")
	}
	v2 := reply(a, y+"\n"+input.Material.Text).Material
	if v2 == nil || v2.Version != 2 || v2.Previous != v1.ID {
		t.Fatal("version")
	}
	conflict := reply(b, "concurrent answer")
	if conflict.Material != nil || !strings.Contains(conflict.Text, "未覆盖") {
		t.Fatal("stale revision silently replaced")
	}
	third := send("third", 2, "", false)
	check := call("A", third).(ReviewInput)
	if !strings.Contains(check.History, "claude:") || !strings.Contains(check.History, y) || check.Material != nil {
		t.Fatal("context or unexpected attachment")
	}
	third.Action = "group.assistant.library"
	third.Text = y
	if !strings.Contains(string(encode(call("A", third))), v2.ID) {
		t.Fatal("search")
	}
	third.Text = ""
	third.MaterialID = v2.ID
	if !strings.Contains(call("A", third).(RoomMaterial).Text, y) {
		t.Fatal("Antigravity lost v2")
	}
	a.Action = "group.assistant.library"
	a.MaterialID = v2.ID
	if _, e := s.Command(ctx, "A", a); !mailbox.Is(e, "forbidden") {
		t.Fatal("later document leaked", e)
	}
	core := call("A", Command{Action: "group.send", Target: gid, ID: "core", Revision: g.Revision, Targets: []string{"B"}, UseRoomTools: true, Library: true, Text: "verify"}).(Record)
	h := call("B", Command{Action: "group.context", Target: gid, ID: core.ID, Revision: g.Revision}).(string)
	if !strings.Contains(h, "codex:") || !strings.Contains(h, y) {
		t.Fatal("Core context")
	}
	longReq := send("large", 0, "", false)
	longReq.Action = "group.assistant.reply"
	sentinel := rand.Text()
	longReq.Answer = []byte(strings.Repeat("完整原文。", 6000) + sentinel)
	call("A", longReq)
	review := send("after", 1, "", false)
	packet := call("A", review).(ReviewInput)
	if !strings.Contains(packet.History, sentinel) || packet.Usage.Bytes <= 64<<10 || packet.Usage.Trimmed {
		t.Fatal("received preview instead of full answer", packet.Usage)
	}
	third.Action = "group.assistant.check"
	if strings.Contains(call("A", third).(ReviewInput).History, sentinel) {
		t.Fatal("later post leaked into earlier snapshot")
	}
	tool := Command{Action: "group.tool.library", Target: s.groupRoomID(), ID: core.ID, Revision: g.Revision, MaterialID: v2.ID}
	if !strings.Contains(call("B", tool).(RoomMaterial).Text, y) {
		t.Fatal("Core lookup")
	}
	if _, e := s.Command(ctx, "C", tool); !mailbox.Is(e, "forbidden") {
		t.Fatal("outsider")
	}
	if strings.Contains(call("B", Command{Action: "group.material", Target: gid, ID: v1.ID}).(RoomMaterial).Text, y) {
		t.Fatal("prior version changed")
	}
	if page := call("A", Command{Action: "group.materials", Target: gid}).(MaterialPage); len(page.Items) != 1 || page.Items[0].ID != v2.ID {
		t.Fatal("history listed as duplicates")
	}
	call("A", Command{Action: "group.pause", Target: gid, Revision: g.Revision, Enabled: true})
	if _, e := s.Command(ctx, "A", third); e == nil {
		t.Fatal("revoked access")
	}
}
