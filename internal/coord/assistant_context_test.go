package coord

import (
	"strings"
	"testing"
)

func TestAssistantContextScope(t *testing.T) {
	a := Assistant{ID: "a", Name: "alpha", Options: MemberOptions{History: 2}}
	b := Assistant{ID: "b", Name: "beta"}
	posts := []GroupPost{{Kind: "user", Recipients: []Recipient{{ID: "a"}}, Text: "request"}, {Author: &a, Text: "reply"}, {Author: &b, Text: "other"}}
	g := Recipient{ID: "a"}
	if assistantContext(posts, a, g) != "" {
		t.Fatal("implicit consent")
	}
	g.History = true
	if got := assistantContext(posts, a, g); got != "user: request\nalpha: reply\n" {
		t.Fatal(got)
	}
	if assistantContext(posts, b, g) != "" {
		t.Fatal("wrong recipient")
	}
	g.AllHistory = true
	if got := assistantContext(posts, a, g); got != "alpha: reply\nbeta: other\n" {
		t.Fatal(got)
	}
	posts[2].Text = strings.Repeat("测", 5000)
	if got := assistantContext(posts, a, g); len([]rune(got)) != 4096 || strings.ContainsRune(got, '�') {
		t.Fatal("truncated mid-rune")
	}
}
