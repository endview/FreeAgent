package harness

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/mailbox"
)

// Exercise the member HTTP interface and the real B-side file executor in an
// isolated workspace. Drive the worker explicitly to control preview timing.
func TestDev1RemoteFileVersionAndReplay(t *testing.T) {
	ctx := t.Context()
	a, b := mailboxCore(t, EchoModel{}), mailboxCore(t, EchoModel{})
	data := filepath.Join(t.TempDir(), "coord")
	if _, err := mailbox.Init(ctx, data); err != nil {
		t.Fatal(err)
	}
	m, err := mailbox.Open(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	if err = coord.Install(ctx, data); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/coordination", &coord.Server{Mailbox: m})
	mux.Handle("/", m)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	if err = os.WriteFile(filepath.Join(data, "mailbox-discovery.json"), mustJSON(mailbox.Discovery{CoordID: m.CoordID, Origin: server.URL}), 0600); err != nil {
		t.Fatal(err)
	}
	for _, core := range []*TaskService{a, b} {
		if err = PairMailbox(ctx, core.DataDir(), data, "local"); err != nil {
			t.Fatal(err)
		}
	}
	space, err := b.NewSpace(ctx, "file acceptance", SpaceSourceLocal, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = b.SetSpacePermission(ctx, space.ID, PermissionAsk, false); err != nil {
		t.Fatal(err)
	}
	dir := b.Config().Workspace
	if err = os.WriteFile(filepath.Join(dir, "sample.txt"), []byte("preflight sample"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = b.MailboxConfigure(ctx, MailboxSettings{Enabled: true, SpaceID: space.ID, Directory: dir, Sample: "sample.txt"}); err != nil {
		t.Fatal(err)
	}
	if _, err = b.CoordinationCommand(ctx, coord.Command{Action: "configure", Enabled: true, Target: space.ID, Arguments: json.RawMessage(`{"writes":true}`)}); err != nil {
		t.Fatal(err)
	}
	ac, err := a.mailboxClient(ctx)
	if err != nil {
		t.Fatal(err)
	}
	bc, err := b.mailboxClient(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, tool string
		drift      bool
	}{
		{"edit", "file_edit", false}, {"delete", "file_delete", false}, {"stale-edit", "file_edit", true}, {"stale-delete", "file_delete", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			id := "qa-" + tc.name
			name := id + ".txt"
			path := filepath.Join(dir, name)
			put := func(s string) {
				t.Helper()
				if e := os.WriteFile(path, []byte(s), 0600); e != nil {
					t.Fatal(e)
				}
			}
			wantFile := func(want string) {
				t.Helper()
				raw, e := os.ReadFile(path)
				if e != nil || string(raw) != want {
					t.Fatalf("unexpected file content after %s: %v", tc.name, e)
				}
			}
			work := func() {
				t.Helper()
				if e := b.workCoordinationWrites(ctx, bc); e != nil {
					t.Fatal(e)
				}
			}
			status := func() (coord.Record, coord.Write) {
				t.Helper()
				var list []coord.Record
				if e := ac.Coordinate(ctx, coord.Command{Action: "write.list"}, &list); e != nil {
					t.Fatal(e)
				}
				for _, r := range list {
					if r.ID == id {
						var w coord.Write
						if e := json.Unmarshal(r.Body, &w); e != nil {
							t.Fatal(e)
						}
						return r, w
					}
				}
				t.Fatal("request missing")
				return coord.Record{}, coord.Write{}
			}
			put("before\n")
			args := map[string]string{"path": name, "expected_sha256": contentHash([]byte("before\n"))}
			if tc.tool == "file_edit" {
				args["old_text"], args["new_text"] = "before", "after"
			}
			request := coord.Command{Action: "write.request", ID: id, Target: b.CoreID(), Tool: tc.tool, Arguments: mustJSON(args)}
			if _, e := a.CoordinationCommand(ctx, request); e != nil {
				t.Fatal(e)
			}
			work()
			r, w := status()
			if w.State != "awaiting_approval" || w.Hash == "" {
				t.Fatal("missing exact preview", w.State)
			}
			wantFile("before\n")
			if tc.drift {
				put("local change\n")
			}
			if _, e := a.CoordinationCommand(ctx, coord.Command{Action: "write.approve", ID: id, Revision: r.Revision, Hash: w.Hash}); e != nil {
				t.Fatal(e)
			}
			work()
			work()
			r, w = status()
			switch {
			case tc.drift:
				if w.State != "failed" {
					t.Fatalf("stale file: %s", w.State)
				}
				wantFile("local change\n")
			case tc.tool == "file_edit":
				if w.State != "completed" {
					t.Fatalf("edit: %s", w.State)
				}
				wantFile("after\n")
			default:
				if w.State != "completed" {
					t.Fatalf("delete: %s", w.State)
				}
				if _, e := os.Stat(path); !errors.Is(e, os.ErrNotExist) {
					t.Fatal("file was not deleted", e)
				}
			}
			// A second edit/delete on the original bytes would be observable.
			put("before\n")
			if _, e := a.CoordinationCommand(ctx, request); e != nil {
				t.Fatal(e)
			}
			work()
			work()
			again, terminal := status()
			if again.Revision != r.Revision || terminal.State != w.State {
				t.Fatal("replay changed final record")
			}
			wantFile("before\n")
			var runs, dispatches int
			if e := b.core.Store.db.QueryRowContext(ctx, `SELECT count(*) FROM fa.runs WHERE request_key=$1`, "remote-write-"+id).Scan(&runs); e != nil {
				t.Fatal(e)
			}
			if e := b.core.Store.db.QueryRowContext(ctx, `SELECT count(*) FROM fa.attempts a JOIN fa.runs r ON r.id=a.run_id WHERE r.request_key=$1 AND a.kind='tool' AND a.status IN ('finished','dispatched','unknown')`, "remote-write-"+id).Scan(&dispatches); e != nil {
				t.Fatal(e)
			}
			want := 1
			if tc.drift {
				want = 0
			}
			if runs != want || dispatches != want {
				t.Fatalf("want %d runs/tool attempts, got %d/%d", want, runs, dispatches)
			}
		})
	}
}
