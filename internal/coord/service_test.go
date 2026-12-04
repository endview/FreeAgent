package coord

import (
	"context"
	"encoding/json"
	"github.com/endview/freeagent/internal/mailbox"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T) *Server {
	t.Helper()
	data := filepath.Join(t.TempDir(), "coord")
	if _, err := mailbox.Init(t.Context(), data); err != nil {
		t.Fatal(err)
	}
	m, err := mailbox.Open(t.Context(), data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	if err = Install(t.Context(), data); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"A", "B", "C"} {
		if err = mailbox.RegisterMember(t.Context(), data, id, "synthetic-member-token-with-at-least-32-characters-"+id, "local", false); err != nil {
			t.Fatal(err)
		}
	}
	return &Server{Mailbox: m}
}
func command(t *testing.T, s *Server, core string, c Command) Record {
	t.Helper()
	v, err := s.Command(t.Context(), core, c)
	if err != nil {
		t.Fatal(c.Action, err)
	}
	r, ok := v.(Record)
	if !ok {
		t.Fatal("expected record")
	}
	return r
}
func TestPublishedDocumentsAndRoomBoundaries(t *testing.T) {
	s := fixture(t)
	r := command(t, s, "A", Command{Action: "document.publish", ID: "report", Title: "report", Text: "version one", Members: []string{"B"}})
	command(t, s, "B", Command{Action: "document.read", ID: r.ID, Revision: 1})
	if _, err := s.Command(t.Context(), "C", Command{Action: "document.read", ID: r.ID}); !mailbox.Is(err, "forbidden") {
		t.Fatal(err)
	}
	if _, err := s.Command(t.Context(), "A", Command{Action: "document.publish", ID: r.ID, Revision: 0}); !mailbox.Is(err, "stale_revision") {
		t.Fatal(err)
	}
	command(t, s, "A", Command{Action: "document.revoke", ID: r.ID, Revision: r.Revision})
	if _, err := s.Command(t.Context(), "B", Command{Action: "document.read", ID: r.ID, Revision: 1}); !mailbox.Is(err, "forbidden") {
		t.Fatal(err)
	}
	room := command(t, s, "A", Command{Action: "room.save", ID: "review", Title: "review", Members: []string{"B"}})
	post := Command{Action: "post.append", ID: "hello", Target: room.ID, Text: "review this", Targets: []string{"B"}}
	first := command(t, s, "A", post)
	again := command(t, s, "A", post)
	if first.Sequence != again.Sequence {
		t.Fatal("duplicate room post")
	}
	if _, err := s.Command(t.Context(), "C", Command{Action: "post.list", ID: room.ID}); !mailbox.Is(err, "forbidden") {
		t.Fatal(err)
	}
	command(t, s, "B", Command{Action: "post.append", ID: "answer", Target: room.ID, Parent: first.ID, Text: "B's answer"})
	command(t, s, "A", Command{Action: "room.pause", ID: room.ID, Revision: room.Revision, Enabled: true})
	if _, err := s.Command(t.Context(), "B", Command{Action: "post.append", ID: "late", Target: room.ID, Parent: first.ID, Text: "late"}); !mailbox.Is(err, "forbidden") {
		t.Fatal(err)
	}
}
func TestSchedulerPermanentAssignmentAndWriteApproval(t *testing.T) {
	s := fixture(t)
	command(t, s, "B", Command{Action: "profile.set", Enabled: true})
	job := command(t, s, "A", Command{Action: "job.create", ID: "job-one", Instructions: "review report", ConversationID: "local-session"})
	for i := 0; i < 2; i++ {
		if err := s.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	batch, err := s.Mailbox.Fetch(t.Context(), "B", 0, 0, 64, false)
	if err != nil || len(batch.Messages) != 1 {
		t.Fatal(batch, err)
	}
	var body struct {
		Request string `json:"request_key"`
	}
	_ = json.Unmarshal(batch.Messages[0].Body, &body)
	if body.Request != "job-"+job.ID {
		t.Fatal(body)
	}
	w := command(t, s, "A", Command{Action: "write.request", ID: "write-one", Target: "B", Tool: "file_create", Arguments: json.RawMessage(`{"path":"result.txt","content":"approved"}`)})
	w = command(t, s, "B", Command{Action: "write.preview", ID: w.ID, Text: "exact target/content", Hash: "exact-preview"})
	if _, err = s.Command(t.Context(), "C", Command{Action: "write.approve", ID: w.ID, Revision: w.Revision, Hash: "exact-preview"}); !mailbox.Is(err, "forbidden") {
		t.Fatal(err)
	}
	if _, err = s.Command(t.Context(), "A", Command{Action: "write.approve", ID: w.ID, Revision: w.Revision, Hash: "changed"}); !mailbox.Is(err, "forbidden") {
		t.Fatal(err)
	}
	approved := command(t, s, "A", Command{Action: "write.approve", ID: w.ID, Revision: w.Revision, Hash: "exact-preview"})
	command(t, s, "A", Command{Action: "write.approve", ID: w.ID, Revision: w.Revision, Hash: "exact-preview"})
	command(t, s, "B", Command{Action: "write.result", ID: approved.ID, State: "unknown", Result: json.RawMessage(`{"completion_known":false}`)})
	if _, err = s.Command(t.Context(), "A", Command{Action: "write.approve", ID: w.ID, Revision: approved.Revision, Hash: "exact-preview"}); !mailbox.Is(err, "forbidden") {
		t.Fatal(err)
	}
}
