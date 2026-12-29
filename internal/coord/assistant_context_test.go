package coord

import (
	"strings"
	"testing"
)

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
	if got := roomContext(posts, room, "a", true, true, 50); len(got) > 64<<10 || strings.Contains(got, "other") || strings.Count(got, "alpha:") != 7 {
		t.Fatal("context trim", len(got))
	}
}
