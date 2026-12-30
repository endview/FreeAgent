package coord

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/endview/freeagent/internal/mailbox"
)

func TestGroupReminderBounds(t *testing.T) {
	a := Assistant{ID: "ext-11111111111111111111111111111111", Kind: "codex", Name: "Codex"}
	for seconds, want := range map[int]bool{-1: false, 0: true, 29: false, 30: true, 600: true, 3600: true, 3601: false} {
		a.Options.Timeout = seconds
		if validAssistants(Room{}, []Assistant{a}) != want {
			t.Errorf("unexpected validation for %ds", seconds)
		}
	}
}

func TestGroupCoreLongAnswer(t *testing.T) {
	s := fixture(t)
	ctx := t.Context()
	gid := s.Mailbox.CoordID
	if _, err := s.Command(ctx, "A", Command{Action: "group.configure", Target: gid, Members: []string{"B"}, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	parent := command(t, s, "A", Command{Action: "group.send", Target: gid, ID: "question", Revision: 1, Text: "question", Targets: []string{"B"}})
	body := strings.Repeat("中文报告\n", 5000) + "尾部"
	write := Command{Action: "post.append", ID: "long-answer", Parent: parent.ID, Target: s.groupRoomID(), Revision: 1, Answer: []byte(body)}
	for i := 0; i < 2; i++ {
		if _, err := s.Command(ctx, "B", write); err != nil {
			t.Fatal(err)
		}
	}
	read := Command{Action: "group.web.answer", ID: write.ID, Target: gid, Revision: 1}
	if _, err := s.Command(ctx, "C", read); !mailbox.Is(err, "forbidden") {
		t.Fatal("nonmember access", err)
	}
	write.Answer = []byte(strings.Replace(body, "尾部", "不同", 1))
	if _, err := s.Command(ctx, "B", write); !mailbox.Is(err, "conflict") {
		t.Fatal("changed reply", err)
	}
	full, err := s.Command(ctx, "A", read)
	if err != nil || full.(AnswerPart).Text != body {
		t.Fatal("wrong body", err)
	}
}

func TestGroupReplyDefaults(t *testing.T) {
	s := fixture(t)
	ctx := t.Context()
	gid := s.Mailbox.CoordID
	call := func(c Command) GroupView {
		t.Helper()
		v, e := s.Command(ctx, "A", c)
		if e != nil {
			t.Fatal(e)
		}
		return v.(GroupView)
	}
	v := call(Command{Action: "group.configure", Target: gid, Members: []string{"B"}, Enabled: true})
	a := Assistant{ID: "ext-11111111111111111111111111111111", Kind: "codex", Name: "Codex", Web: true}
	v = call(Command{Action: "group.assistants", Target: gid, Revision: v.Revision, Assistants: []Assistant{a}})
	set := Command{Action: "group.web.defaults", Target: gid, Revision: v.Revision, Defaults: &ReplyDefaults{Member: a.ID}}
	if _, e := s.Command(ctx, "B", set); !mailbox.Is(e, "forbidden") {
		t.Fatal(e)
	}
	v = call(set)
	if v.Defaults.Member != a.ID || v.Defaults.Revision != 1 {
		t.Fatal(v.Defaults)
	}
	if _, e := s.Command(ctx, "A", set); !mailbox.Is(e, "stale_revision") {
		t.Fatal(e)
	}
	v = call(Command{Action: "group.web.avatar", Target: gid, Revision: v.Revision, ID: a.ID, Title: "gpt"})
	if v.Assistants[0].Avatar != "gpt" || v.Revision != set.Revision || v.Defaults.Member != a.ID {
		t.Fatal("avatar altered routing")
	}
	a = v.Assistants[0]
	a.Paused = true
	v = call(Command{Action: "group.assistants", Target: gid, Revision: v.Revision, AvatarRevision: v.AvatarRevision, Assistants: []Assistant{a}})
	if v.Defaults.Member != "" || v.Defaults.Revision != 2 {
		t.Fatal("paused member retained")
	}
}

func TestGroupMemberRename(t *testing.T) {
	s := fixture(t)
	ctx := t.Context()
	gid := s.Mailbox.CoordID
	call := func(core string, c Command) GroupView {
		t.Helper()
		v, e := s.Command(ctx, core, c)
		if e != nil {
			t.Fatal(e)
		}
		return v.(GroupView)
	}
	deny := func(core string, c Command, code string) {
		t.Helper()
		_, err := s.Command(ctx, core, c)
		if !mailbox.Is(err, code) {
			t.Fatalf("expected %s, got %v", code, err)
		}
	}
	cfg := Command{Action: "group.configure", Target: gid, Members: []string{"B"}}
	call("A", cfg)
	avatar := Command{Action: "group.web.avatar", Target: gid, ID: "B", Title: "deepseek", Revision: 1}
	deny("A", avatar, "forbidden")
	n := Command{Action: "group.web.rename", Target: gid, ID: "B", Title: "核对员", Revision: 1}
	deny("A", n, "forbidden")
	cfg.Enabled = true
	cfg.Revision = 1
	call("A", cfg)
	n.Revision = 2
	avatar.Revision = 2
	deny("B", avatar, "forbidden")
	avatar.Title = "https://example.invalid/image"
	deny("A", avatar, "invalid_avatar")
	avatar.Title = "deepseek"
	if av := call("A", avatar); av.MemberAvatars["B"] != "deepseek" || av.AvatarRevision != 1 || av.Revision != 2 || av.NamesRevision != 0 {
		t.Fatal(av)
	}
	deny("A", avatar, "stale_revision")
	deny("B", n, "forbidden")
	deny("C", n, "forbidden")
	bad := n
	bad.ID = "C"
	deny("A", bad, "forbidden")
	for _, name := range []string{"A", "a"} {
		bad = n
		bad.Title = name
		deny("A", bad, "duplicate_member_name")
	}
	for _, name := range []string{"含 空格", "@", strings.Repeat("字", 33)} {
		bad = n
		bad.Title = name
		deny("A", bad, "invalid_member_name")
	}
	v := call("A", n)
	if v.Revision != 2 || v.NamesRevision != 1 || v.MemberNames["B"] != "核对员" {
		t.Fatal(v)
	}
	deny("A", n, "stale_revision")
	v = call("B", Command{Action: "group.web.get"})
	if v.MemberNames["B"] != "核对员" || v.MemberAvatars["B"] != "deepseek" || !slices.Contains(v.Members, "B") {
		t.Fatal(v)
	}
	bad = n
	bad.ID = "A"
	bad.NamesRevision = 1
	deny("A", bad, "duplicate_member_name")
	n.NamesRevision = 1
	n.Title = ""
	v = call("A", n)
	if _, ok := v.MemberNames["B"]; ok || v.NamesRevision != 2 {
		t.Fatal(v)
	}
	n.Title = "Review"
	n.NamesRevision = 2
	call("A", n)
	cfg.Revision = 2
	cfg.Members = []string{"C"}
	call("A", cfg)
	if v = call("C", Command{Action: "group.web.get"}); v.MemberNames["B"] != "" || v.MemberAvatars["B"] != "" {
		t.Fatal("removed name still visible")
	}
}

func TestDefaultRoomAudienceAndReplay(t *testing.T) {
	s := fixture(t)
	groupID := s.Mailbox.CoordID
	call := func(core string, c Command) any {
		t.Helper()
		v, err := s.Command(t.Context(), core, c)
		if err != nil {
			t.Fatal(c.Action, err)
		}
		return v
	}
	denied := func(core string, c Command, code string) {
		t.Helper()
		_, err := s.Command(t.Context(), core, c)
		if !mailbox.Is(err, code) {
			t.Fatalf("%s: want %s, got %v", c.Action, code, err)
		}
	}
	read := func(core string) GroupView { return call(core, Command{Action: "group.web.get"}).(GroupView) }
	local := call("A", Command{Action: "group.get"}).(GroupView)
	if local.State != "unconfigured" || !slices.Equal(local.Paired, []string{"A", "B", "C"}) {
		t.Fatal(local)
	}
	private := command(t, s, "A", Command{Action: "room.save", ID: "private-room", Members: []string{"B"}})
	command(t, s, "A", Command{Action: "post.append", ID: "private-note", Target: private.ID, Text: "private evidence"})
	denied("A", Command{Action: "room.save", ID: s.groupRoomID()}, "forbidden")
	config := Command{Action: "group.configure", Target: groupID, Members: []string{"B"}}
	v := call("A", config).(GroupView)
	if v.Revision != 1 || read("A").State != "unavailable" {
		t.Fatal("group was published implicitly")
	}
	denied("A", Command{Action: "group.web.posts", Target: groupID}, "forbidden")
	config.Enabled, config.Revision = true, 1
	call("A", config)
	if a, b := read("A"), read("B"); a.Revision != 2 || a.GroupID != b.GroupID || a.GroupID != groupID || !slices.Equal(b.Members, []string{"A", "B"}) || b.Paired != nil {
		t.Fatal(a, b)
	}
	if c := read("C"); c.State != "unavailable" || c.Owner != "" || c.Members != nil || c.GroupID != "" {
		t.Fatal("nonmember got room metadata", c)
	}
	denied("B", Command{Action: "group.web.configure", Target: groupID, Revision: 2}, "forbidden")
	denied("B", Command{Action: "group.web.pause", Target: groupID, Revision: 2, Enabled: true}, "forbidden")
	denied("B", Command{Action: "group.web.posts", Target: private.ID}, "stale_revision")
	post := Command{Action: "group.web.send", Target: groupID, ID: "one", Revision: 2, Text: "hello", Targets: []string{"A"}}
	denied("C", post, "forbidden")
	p := call("B", post).(Record)
	if again := call("B", post).(Record); again.Sequence != p.Sequence {
		t.Fatal("replayed message")
	}
	other := post
	other.Targets = []string{"C"}
	denied("B", other, "forbidden")
	other = post
	other.Text = "different"
	denied("B", other, "conflict")
	readPosts := Command{Action: "group.web.posts", Target: groupID}
	h := call("A", readPosts).(GroupHistory)
	if len(h.Posts) != 1 || h.Posts[0].Text != "hello" || h.Posts[0].Kind != "human" {
		t.Fatal(h)
	}
	for i := range 53 {
		next := post
		next.ID = fmt.Sprintf("page-%d", i)
		call("A", next)
	}
	h = call("B", readPosts).(GroupHistory)
	if len(h.Posts) != 50 || !h.More || h.Posts[0].Sequence >= h.Posts[49].Sequence {
		t.Fatal("latest page")
	}
	readPosts.After = h.Posts[0].Sequence
	old := call("B", readPosts).(GroupHistory)
	if old.More || len(old.Posts) != 4 || old.Posts[0].Sequence != p.Sequence {
		t.Fatal("earlier page")
	}
	pause := Command{Action: "group.web.pause", Target: groupID, Revision: 2, Enabled: true}
	call("A", pause)
	post.Revision = 3
	denied("B", post, "stale_revision")
	pause.Enabled, pause.Revision = false, 3
	call("A", pause)
	config.Members, config.Revision = []string{"C"}, 4
	call("A", config)
	denied("B", readPosts, "forbidden")
	post.Revision = 4
	denied("A", post, "stale_revision")
	config.Enabled, config.Revision = false, 5
	call("A", config)
	if read("C").State != "unavailable" {
		t.Fatal("sharing not revoked")
	}
	denied("A", readPosts, "forbidden")
	config.Revision = 6
	config.Members = []string{"unpaired"}
	denied("A", config, "invalid_members")
}
