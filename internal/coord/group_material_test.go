package coord

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/endview/freeagent/internal/mailbox"
)

func TestRoomScopedSharedSources(t *testing.T) {
	s := fixture(t)
	ctx := t.Context()
	gid := s.Mailbox.CoordID
	call := func(core string, c Command) any {
		t.Helper()
		v, e := s.Command(ctx, core, c)
		if e != nil {
			t.Fatalf("%s: %v", c.Action, e)
		}
		return v
	}
	deny := func(core string, c Command, code string) {
		t.Helper()
		_, e := s.Command(ctx, core, c)
		if !mailbox.Is(e, code) {
			t.Fatalf("%s: want %s, got %v", c.Action, code, e)
		}
	}
	config := Command{Action: "group.configure", Target: gid, Members: []string{"B"}, Enabled: true}
	call("A", config)
	call("A", Command{Action: "group.web.send", ID: "earlier", Target: gid, Revision: 1, Text: "先前的验收记录"})
	material := &MaterialInput{Name: "报告.md", Text: "第十七批：可核验。"}
	post := Command{Action: "group.web.send", ID: "source-one", Target: gid, Revision: 1, Upload: material, Text: "请核对", Targets: []string{"B"}, UseRoomTools: true}
	p := call("A", post).(Record)
	if again := call("A", post).(Record); again.Sequence != p.Sequence {
		t.Fatal("duplicated post")
	}
	var body Post
	if json.Unmarshal(p.Body, &body) != nil || body.Material == nil || !body.UseTools || body.RoomRevision != 1 {
		t.Fatal("source was not bound to post")
	}
	ls := Command{Action: "group.web.materials", Target: gid}
	page := call("B", ls).(MaterialPage)
	if len(page.Items) != 1 || page.Items[0] != *body.Material {
		t.Fatal("unexpected material catalogue")
	}
	read := Command{Action: "group.web.material", Target: gid, ID: body.Material.ID}
	if v := call("B", read).(RoomMaterial); v.Text != material.Text {
		t.Fatal("bad material")
	}
	deny("C", ls, "forbidden")
	deny("C", read, "forbidden")
	bad := post
	bad.ID = "invalid-source"
	bad.Targets = []string{"C"}
	deny("A", bad, "forbidden")
	bad.Targets = post.Targets
	bad.Upload = &MaterialInput{Name: "oversize", Text: strings.Repeat("x", MaxMaterialBytes+1)}
	deny("A", bad, "invalid_material")
	bad.Upload = &MaterialInput{Name: "../private", Text: "sample"}
	deny("A", bad, "invalid_material")
	bad = post
	bad.Upload = &MaterialInput{Name: material.Name, Text: "different contents"}
	deny("A", bad, "conflict")
	if len(call("A", ls).(MaterialPage).Items) != 1 {
		t.Fatal("failed post published material")
	}
	private := command(t, s, "B", Command{Action: "document.publish", ID: "private-document", Title: "private", Text: "private sentinel"})
	ref := post
	ref.ID = "again"
	ref.Upload = nil
	ref.MaterialID = private.ID
	deny("A", ref, "forbidden")
	ref.MaterialID = body.Material.ID
	call("A", ref)
	read.ID = private.ID
	deny("B", read, "forbidden")
	tool := Command{Action: "group.tool.read", Target: s.groupRoomID(), ID: p.ID, Revision: 1}
	deny("A", tool, "forbidden")
	deny("C", tool, "forbidden")
	if !strings.Contains(string(encode(call("B", tool))), material.Text) {
		t.Fatal("selected source missing")
	}
	tool.Action = "group.tool.search"
	tool.Text = "先前的验收记录"
	if !strings.Contains(string(encode(call("B", tool))), tool.Text) {
		t.Fatal("missing evidence from earlier post")
	}
	tool.Text = post.Text
	if strings.Contains(string(encode(call("B", tool))), tool.Text) {
		t.Fatal("the current mention or a later post was used as historical evidence")
	}
	tool.Text = "private sentinel"
	if strings.Contains(string(encode(call("B", tool))), "private sentinel") {
		t.Fatal("private evidence in room search")
	}
	tool.Text = "十七"
	if !strings.Contains(string(encode(call("B", tool))), material.Name) {
		t.Fatal("missing source attribution")
	}
	plain := Command{Action: "group.web.send", Target: gid, Revision: 1, ID: "plain", Text: "no tools", Targets: []string{"B"}}
	tool.ID = call("A", plain).(Record).ID
	deny("B", tool, "forbidden")
	tool.ID = p.ID
	webTool := tool
	webTool.Action = "group.web.tool.read"
	webTool.Target = gid
	deny("B", webTool, "forbidden")
	late := Command{Action: "post.append", ID: "bot-answer", Target: s.groupRoomID(), Parent: p.ID, Revision: 1, UsedTools: []string{"room_material_read"}}
	reply := call("B", late).(Record)
	var b Post
	_ = json.Unmarshal(reply.Body, &b)
	if !slices.Equal(b.UsedTools, late.UsedTools) {
		t.Fatal("missing evidence")
	}
	config.Revision = 1
	config.Members = []string{"B", "C"}
	call("A", config)
	deny("B", tool, "stale_revision")
	late.ID = "late"
	deny("B", late, "stale_revision")
	config.Revision = 2
	config.Enabled = false
	call("A", config)
	deny("B", ls, "forbidden")
}
