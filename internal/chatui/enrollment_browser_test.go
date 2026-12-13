package chatui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/endview/freeagent/internal/apppaths"
	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/handoff"
	"github.com/endview/freeagent/internal/harness"
	"github.com/endview/freeagent/internal/instancehost"
	"github.com/endview/freeagent/internal/mailbox"
	"github.com/endview/freeagent/internal/postgres"
	"github.com/endview/freeagent/internal/publicweb"
)

// The named member runs the built CLI, with its own real managed PostgreSQL.
// Neither an existing user data directory nor a model endpoint is used.
func TestPublicEnrollmentRealBrowser(t *testing.T) {
	exe := os.Getenv("FREEAGENT_TEST_ENROLLMENT_CLI")
	if exe == "" {
		t.Skip("requires isolated CLI build")
	}
	t.Setenv(postgres.ServiceFileEnv, "")
	runPublicBrowser(t, "browser-enrollment.cjs", nil, func(f *publicFixture) {
		ctx := t.Context()
		must := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		rt := instancehost.Runtime{Executable: exe}
		id := f.ui.tasks.CoreID()
		secret, err := handoff.NewSecret()
		must(err)
		published, err := handoff.Publish(f.ui.data, handoff.EngineInfo{CoreID: id, Workspace: f.ui.work, Origin: f.ui.http.URL, Generation: secret[:16], OwnerKind: "interactive", PID: os.Getpid()}, secret, f.ui.server.token)
		must(err)
		t.Cleanup(func() { _ = published.Close() })
		f.ui.server.SetGeneration(published.Info.Generation)
		m := &instancehost.Manager{CoreID: id, Backend: rt, Authority: func() (string, string, error) {
			account, epoch, unlock, e := publicweb.LockAdministrator(f.ui.data)
			if unlock != nil {
				unlock()
			}
			return account, epoch, e
		}}
		root := filepath.Join(t.TempDir(), "workspace")
		must(m.Configure(ctx, instancehost.Settings{WorkspaceRoot: root, PublicEnabled: true}, 0))
		f.ui.server.SetHostManagement(m)
		group, err := rt.InitMailbox(ctx, "devteam")
		must(err)
		dir, err := apppaths.InstanceDirectory("mailbox-devteam")
		must(err)
		box, err := mailbox.Open(ctx, dir)
		must(err)
		t.Cleanup(func() { _ = box.Close() })
		mux := http.NewServeMux()
		mux.Handle("/coordination", &coord.Server{Mailbox: box})
		mux.Handle("/", box)
		service := httptest.NewServer(mux)
		t.Cleanup(service.Close)
		raw, err := json.Marshal(mailbox.Discovery{CoordID: group, Origin: service.URL, Generation: secret[:12]})
		must(err)
		must(os.WriteFile(filepath.Join(dir, "mailbox-discovery.json"), raw, 0600))
		must(harness.PairMailbox(ctx, f.ui.data, dir, "local"))
		must(rt.Create(ctx, "existing", filepath.Join(root, "existing")))
		old, err := apppaths.FindInstance("existing")
		must(err)
		source, found, err := apppaths.InstanceForData(f.ui.data)
		must(err)
		if !found || source.CoreID != id {
			t.Fatal("unregistered test host")
		}
		owner, err := instancehost.Client(ctx, source)
		must(err)
		var current coord.GroupView
		must(owner.Coordinate(ctx, coord.Command{Action: "group.get"}, &current))
		if current.Self != id || current.State != "unconfigured" || current.GroupID != group {
			t.Fatal("expected paired host with no room")
		}
		grant := instancehost.RoomAccess{Enabled: true, Mailbox: "devteam", ModelID: "echo", Limit: 3, Existing: []string{old.CoreID}}
		if err = m.SetRoomAccess(ctx, grant, instancehost.Actor{}); err == nil {
			t.Fatal("first room not explicitly authorized")
		}
		grant.FirstRoom = true
		must(m.SetRoomAccess(ctx, grant, instancehost.Actor{}))
		t.Cleanup(func() {
			for _, name := range []string{"dd", "existing"} {
				if item, err := apppaths.FindInstance(name); err == nil && item.Named {
					stop, cancel := context.WithTimeout(context.Background(), 40*time.Second)
					if err = rt.Stop(stop, name); err != nil {
						t.Log("isolated member stop:", err)
					}
					cancel()
				}
			}
		})
	})
}
