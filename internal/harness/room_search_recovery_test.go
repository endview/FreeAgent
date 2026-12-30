package harness

import (
	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/mailbox"
	"github.com/endview/freeagent/internal/roomcli"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func roomReviewFixture(t *testing.T, timeout int) (*TaskService, reviewJob) {
	t.Helper()
	ctx := t.Context()
	a := mailboxCore(t, EchoModel{})
	dir := filepath.Join(t.TempDir(), "room")
	if _, e := mailbox.Init(ctx, dir); e != nil {
		t.Fatal(e)
	}
	box, e := mailbox.Open(ctx, dir)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { box.Close() })
	if e = coord.Install(ctx, dir); e != nil {
		t.Fatal(e)
	}
	shared := &coord.Server{Mailbox: box}
	mux := http.NewServeMux()
	mux.Handle("/coordination", shared)
	mux.Handle("/", box)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	if e = os.WriteFile(filepath.Join(dir, "mailbox-discovery.json"), mustJSON(mailbox.Discovery{CoordID: box.CoordID, Origin: srv.URL}), 0600); e != nil {
		t.Fatal(e)
	}
	if e = PairMailbox(ctx, a.DataDir(), dir, "local"); e != nil {
		t.Fatal(e)
	}
	seat := coord.Assistant{ID: "ext-" + strings.Repeat("b", 32), Name: "Antigravity", Kind: "agy", Web: true}
	seat.Options.Timeout = timeout
	if _, e = shared.Command(ctx, a.CoreID(), coord.Command{Action: "group.assistants", Target: box.CoordID, Assistants: []coord.Assistant{seat}, Enabled: true}); e != nil {
		t.Fatal(e)
	}
	c := coord.Command{Action: "group.assistant.send", Target: box.CoordID, ID: "test", Revision: 1, Text: "check", Recipients: []coord.Recipient{{ID: seat.ID, NativeSearch: true}}}
	row, e := shared.Command(ctx, a.CoreID(), c)
	if e != nil {
		t.Fatal(e)
	}
	return a, reviewJob{Group: box.CoordID, Parent: row.(coord.Record).ID, Seat: seat.ID, Revision: 1, State: "queued", Kind: "agy", Hash: coord.ReviewHash(c), Created: time.Now().Unix()}
}

func TestRoomSearchRecovery(t *testing.T) {
	ctx := t.Context()
	a, j := roomReviewFixture(t, 0)
	j.State = "running"
	j.RemindAtMS = time.Now().Add(-time.Minute).UnixMilli()
	j.Search = &roomcli.SearchProgress{Completed: 25, Failed: 1}
	for i := 0; i < 25; i++ {
		j.Search.Excerpts = append(j.Search.Excerpts, "test-only evidence")
	}
	if e := metaWrite(ctx, a.core.Store.db, j.key(), j); e != nil {
		t.Fatal(e)
	}
	stop, e := a.StartMailbox(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer stop()
	q := GroupRoomRequest{GroupID: j.Group, Revision: 1, MemberID: j.Seat, RequestID: j.Parent}
	for deadline := time.Now().Add(time.Second * 4); ; time.Sleep(30 * time.Millisecond) {
		v, e := a.GroupRoom(ctx, "posts", q)
		if e != nil {
			t.Fatal(e)
		}
		h := v.(coord.GroupHistory)
		if len(h.Posts) != 1 || strings.Contains(string(mustJSON(h)), "test-only evidence") {
			t.Fatal("leaked search text or replayed turn")
		}
		p := h.Posts[0]
		if p.Progress[j.Seat] == "interrupted" && !p.Overdue[j.Seat] && p.Search[j.Seat].Saved == 25 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("missing progress", p.Progress, p.Search)
		}
	}
	v, e := a.GroupRoom(ctx, "assistant.search", q)
	if e != nil || len(v.(*roomcli.SearchProgress).Excerpts) != 25 {
		t.Fatal("recovery failed", e)
	}
	q.Paused = true
	if _, e = a.GroupRoom(ctx, "pause", q); e != nil {
		t.Fatal(e)
	}
	if _, e = a.GroupRoom(ctx, "assistant.search", q); e == nil {
		t.Fatal("stale grant read")
	}
}
