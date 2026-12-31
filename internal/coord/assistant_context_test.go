package coord

import (
	"fmt"
	"strings"
	"testing"
)

func TestRoomBriefWindow(t *testing.T) {
	s := fixture(t)
	ctx := t.Context()
	tx, err := s.Mailbox.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	room := Record{ID: "group-room-brief"}
	for i := range 55 {
		m := Post{Room: room.ID, Kind: "human", Text: fmt.Sprintf("part%d", i), Targets: []string{"B"}, Recipients: []Recipient{{ID: "alpha"}}}
		switch i {
		case 0:
			m.Text = "EARLY: 只选本地来源"
			m.Material = &MaterialRef{Name: "需求.md", Version: 2}
		case 1:
			m.Text = "OTHER"
			m.Recipients = []Recipient{{ID: "beta"}}
			m.Targets = []string{"C"}
		}
		rec := Record{ID: fmt.Sprintf("brief-%d", i), Owner: "A", Kind: "post"}
		if err := save(ctx, tx, &rec, m); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		mode, id                  string
		core, brief, early, other bool
	}{
		{"shared", "B", true, true, true, true},
		{"shared", "alpha", false, true, true, true},
		{"shared", "alpha", false, false, false, false},
		{"private", "alpha", false, true, true, false},
		{"private", "B", true, true, true, false},
		{"single", "alpha", false, true, false, false},
	} {
		r := Room{Defaults: ReplyDefaults{Context: tc.mode}}
		p, e := contextWindow(ctx, tx, room, 0, r, tc.id, tc.core, true, tc.brief, 50, 4096)
		if e != nil {
			t.Fatal(e)
		}
		if strings.Contains(p.History, "EARLY") != tc.early || strings.Contains(p.History, "需求.md v2") != tc.early || strings.Contains(p.History, "OTHER") != tc.other || (p.Usage.Brief > 0) != tc.early || len(p.History) > 4096 || p.Usage.Bytes != len(p.History) || strings.Contains(p.History, "part54") != (tc.mode != "single") {
			t.Errorf("window %+v: %+v", tc, p.Usage)
		}
	}
}

func TestAssistantContextScope(t *testing.T) {
	a := Assistant{ID: "a", Name: "alpha", Options: MemberOptions{History: 2}}
	b := Assistant{ID: "b", Name: "beta"}
	posts := []GroupPost{{Kind: "human", Owner: "h", Recipients: []Recipient{{ID: "a"}}, Text: "request"}, {Author: &a, Text: "reply"}, {Author: &b, Text: "other"}}
	g := Recipient{ID: "a"}
	room := Room{}
	if assistantContext(posts, room, a, g) != "" {
		t.Fatal("implicit consent")
	}
	g.History = true
	if got := assistantContext(posts, room, a, g); got != "用户@h: request\nalpha: reply\n" {
		t.Fatal(got)
	}
	if assistantContext(posts, room, b, g) != "" {
		t.Fatal("wrong recipient")
	}
	legacy := a
	legacy.Options.History = 0
	if !strings.Contains(assistantContext(posts, room, legacy, g), "alpha: reply") {
		t.Fatal("missing history should inherit after grant")
	}
	legacy.Options.HistoryOff = true
	if assistantContext(posts, room, legacy, g) != "" {
		t.Fatal("explicit opt-out overridden")
	}
	g.AllHistory = true
	if got := assistantContext(posts, room, a, g); got != "alpha: reply\nbeta: other\n" {
		t.Fatal(got)
	}
	posts[2].Text = strings.Repeat("测", 5000)
	if got := assistantContext(posts, room, a, g); !strings.Contains(got, posts[2].Text) {
		t.Fatal("wide context missing")
	}
	room.Defaults.Context = "private"
	if strings.Contains(assistantContext(posts, room, a, g), "beta:") {
		t.Fatal("private leak")
	}
	room.Defaults.Context = "single"
	if assistantContext(posts, room, a, g) != "" {
		t.Fatal("single leak")
	}
	for i := 0; i < 60; i++ {
		posts = append(posts, GroupPost{Author: &a, Text: strings.Repeat("测", 3000)})
	}
	room.Defaults.Context = "shared"
	if got := roomContext(posts, room, "a", true, true, 50); len(got) > MaxRoomContext || strings.Contains(got, "other") || strings.Count(got, "alpha:") < 28 || !strings.Contains(got, "阶段摘录") {
		t.Fatal("context trim", len(got))
	}
}
