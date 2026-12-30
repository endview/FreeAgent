package harness

import (
	"context"
	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/roomcli"
	"strings"
	"testing"
)

func TestRoomOrganizeAndFullReply(t *testing.T) {
	ctx := t.Context()
	a, old := roomReviewFixture(t, 0)
	db := a.core.Store.db
	old.State = "repeated_output"
	old.Search = &roomcli.SearchProgress{Completed: 68, Partial: "normal draft", Sample: "BAD-SAMPLE"}
	for i := 0; i < 68; i++ {
		old.Search.Excerpts = append(old.Search.Excerpts, "saved item")
	}
	if err := metaWrite(ctx, db, old.key(), old); err != nil {
		t.Fatal(err)
	}
	if err := metaWrite(ctx, db, profileKey(old.Group, old.Seat), assistantPin{Kind: old.Kind}); err != nil {
		t.Fatal(err)
	}
	q := GroupRoomRequest{GroupID: old.Group, Revision: old.Revision, MemberID: old.Seat, RequestID: "recover", SourcePost: old.Parent}
	if _, e := a.GroupRoom(ctx, "assistant.organize", q); e == nil {
		t.Fatal("missing consent")
	}
	q.Confirmed = true
	if _, e := a.GroupRoom(ctx, "assistant.organize", q); e != nil {
		t.Fatal(e)
	}
	j := reviewJob{Group: old.Group, Seat: old.Seat, Parent: "group-post-recover"}
	if e := metaRead(ctx, db, j.key(), &j); e != nil {
		t.Fatal(e)
	}
	client, e := a.mailboxClient(ctx)
	if e != nil {
		t.Fatal(e)
	}
	var input coord.ReviewInput
	if e = client.Coordinate(ctx, j.command("check"), &input); e != nil || input.NativeSearch || input.Query != "" || input.Library || input.History != "" {
		t.Fatal("unexpected grant", e)
	}
	expected := strings.Repeat("你我他", 70000) + "完整结尾"
	calls := 0
	a.core.Store.assist.driver = promptDriver(func(p string) string {
		calls++
		if !strings.Contains(p, "normal draft") || strings.Contains(p, "BAD-SAMPLE") || strings.Count(p, "saved item") != 68 || !strings.Contains(p, "check") {
			t.Error("recovery prompt")
		}
		return expected
	})
	a.runReview(ctx, j)
	if _, e = a.GroupRoom(ctx, "assistant.organize", q); e != nil {
		t.Fatal(e)
	}
	if e = metaRead(ctx, db, j.key(), &j); e != nil || j.State != "sent" || calls != 1 {
		t.Fatal(e, j.State, calls)
	}
	history, e := a.GroupRoom(ctx, "posts", q)
	if e != nil {
		t.Fatal(e)
	}
	posts := history.(coord.GroupHistory).Posts
	if len(posts) != 3 || posts[0].Search[j.Seat].Saved != 68 || !posts[0].Search[j.Seat].Partial || !posts[0].Search[j.Seat].Sample {
		t.Fatal("snapshot missing", len(posts))
	}
	last := posts[2]
	if len(last.Text) > 2048 || last.AnswerBytes != len(expected) {
		t.Fatal("invalid preview")
	}
	read := GroupRoomRequest{GroupID: j.Group, RequestID: last.ID, Revision: j.Revision}
	full, e := a.GroupRoom(ctx, "answer", read)
	if e != nil || full.(coord.AnswerPart).Text != expected {
		t.Fatal("long reply lost", e)
	}
	read.Revision++
	if _, e = a.GroupRoom(ctx, "answer", read); e == nil {
		t.Fatal("stale revision")
	}
	q.Paused = true
	if _, e = a.GroupRoom(ctx, "pause", q); e != nil {
		t.Fatal(e)
	}
	if _, e = a.GroupRoom(ctx, "assistant.organize", q); e == nil {
		t.Fatal("revoked access")
	}
}

type promptDriver func(string) string

func (d promptDriver) Probe(context.Context, string) roomcli.Status          { return roomcli.Status{} }
func (d promptDriver) Run(_ context.Context, _, _, p string) (string, error) { return d(p), nil }
