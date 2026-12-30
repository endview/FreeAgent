package instancehost

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/endview/freeagent/internal/apppaths"
)

type fakeBackend struct {
	rows  []View
	calls int
	fault bool
}

func (f *fakeBackend) List(context.Context) ([]View, error) { return append([]View{}, f.rows...), nil }
func (f *fakeBackend) Create(_ context.Context, n, w string) error {
	f.calls++
	if f.fault {
		return errors.New("synthetic failure")
	}
	f.rows = append(f.rows, View{Name: n, CoreID: n, Named: true, State: "stopped", Revision: n})
	return nil
}
func (f *fakeBackend) Start(_ context.Context, n string) error {
	f.calls++
	for i := range f.rows {
		if f.rows[i].Name == n {
			f.rows[i].State = "running"
			f.rows[i].Revision += "new"
		}
	}
	return nil
}
func (f *fakeBackend) Stop(context.Context, string) error            { f.calls++; return nil }
func (f *fakeBackend) Entry(context.Context, string) (string, error) { return "not used", nil }
func hostFixture(t *testing.T) (*Manager, *fakeBackend) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("APPDATA", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	f := &fakeBackend{rows: []View{{Name: "default", CoreID: "host", State: "running", Revision: "one"}, {Name: "review", CoreID: "review", Named: true, State: "stopped", Revision: "two"}}}
	m := &Manager{CoreID: "host", Backend: f, Authority: func() (string, string, error) { return "admin", "epoch", nil }}
	if err := m.Configure(t.Context(), Settings{WorkspaceRoot: filepath.Join(t.TempDir(), "workspaces"), PublicEnabled: true, PublicNames: []string{"review"}}, 0); err != nil {
		t.Fatal(err)
	}
	return m, f
}
func command(r Request, action string) Command {
	return Command{Action: action, ID: r.ID, Hash: r.Hash, Revision: r.Revision}
}

func TestHostAvatar(t *testing.T) {
	m, _ := hostFixture(t)
	ctx := t.Context()
	id := "doubao"
	c := Command{Action: "avatar", ID: "review", Target: "review", AvatarID: &id}
	if err := m.Rename(ctx, c, Actor{Public: true}); err == nil {
		t.Fatal("unauthenticated")
	}
	if err := m.Rename(ctx, c, Actor{}); err != nil {
		t.Fatal(err)
	}
	if err := m.Rename(ctx, c, Actor{}); err == nil {
		t.Fatal("stale avatar accepted")
	}
	n := "reviewer"
	if err := m.Rename(ctx, Command{Target: c.Target, ID: c.ID, DisplayName: &n}, Actor{}); err != nil {
		t.Fatal(err)
	}
	s, err := m.Snapshot(ctx, Actor{})
	if err != nil || s.Instances[1].AvatarID != id || s.Instances[1].AvatarRevision != 1 {
		t.Fatal(err, s)
	}
	c.Revision = 1
	id = "../unsafe"
	if err = m.Rename(ctx, c, Actor{}); err == nil {
		t.Fatal("invalid avatar")
	}
	id = ""
	if err = m.Rename(ctx, c, Actor{}); err != nil {
		t.Fatal(err)
	}
}

func TestHostMemberDisplayName(t *testing.T) {
	m, f := hostFixture(t)
	ctx := t.Context()
	a := Actor{Public: true, AccountID: "admin", Epoch: "epoch"}
	name := "分析员"
	c := Command{ID: "review", Target: "review", DisplayName: &name}
	if err := m.Rename(ctx, c, a); err != nil {
		t.Fatal(err)
	}
	fresh := *m
	s, err := fresh.Snapshot(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if v := s.Instances[1]; v.DisplayName != name || v.CoreID != "review" || v.Name != "review" || v.NameRevision != 1 || v.State != "stopped" || f.calls != 0 {
		t.Fatal(v)
	}
	if err = m.Rename(ctx, c, a); err == nil {
		t.Fatal("stale name accepted")
	}
	c.Revision = 1
	name = "Default"
	if err = m.Rename(ctx, c, a); err == nil {
		t.Fatal("instance name stolen")
	}
	name = ""
	if err = m.Rename(ctx, c, Actor{}); err != nil {
		t.Fatal(err)
	}
	f.rows = append(f.rows, View{Name: "hidden", CoreID: "private", Named: true})
	c.Target, c.ID, c.Revision = "hidden", "private", 0
	if err = m.Rename(ctx, c, a); err == nil {
		t.Fatal("hidden instance editable")
	}
	c.Target, c.ID, c.Revision = "review", "other", 0
	if err = m.Rename(ctx, c, Actor{}); err == nil {
		t.Fatal("mismatched identity")
	}
}
func TestHostRequestPersistenceReplayAndAuthority(t *testing.T) {
	m, f := hostFixture(t)
	a := Actor{Public: true, AccountID: "admin", Epoch: "epoch"}
	c := Command{RequestKey: "create-test-1", Operation: "create", Target: "research"}
	r, err := m.Preview(t.Context(), c, a)
	if err != nil {
		t.Fatal(err)
	}
	if r.Workspace != "" || r.Epoch != "" {
		t.Fatal("public projection exposed private fields")
	}
	r, err = m.Decide(t.Context(), command(r, "submit"), a)
	if err != nil || r.Status != "pending" || f.calls != 0 {
		t.Fatal(r, err)
	}
	// A new manager instance reads the exact pending request after reload/restart.
	fresh := *m
	s, err := fresh.Snapshot(t.Context(), Actor{})
	if err != nil || len(s.Requests) != 1 {
		t.Fatal(err, s)
	}
	r = s.Requests[0]
	wrong := command(r, "approve")
	wrong.Hash = "different"
	if _, err = fresh.Decide(t.Context(), wrong, a); err == nil {
		t.Fatal("wrong preview accepted")
	}
	approved, err := fresh.Decide(t.Context(), command(r, "approve"), a)
	if err != nil || approved.Status != "done" || approved.Workspace != "" || approved.AccountID != "" || approved.Epoch != "" ||
		len(f.rows) != 3 || f.rows[2].Name != c.Target || f.rows[2].State != "stopped" {
		t.Fatal("public confirmation after reload", approved, err, f.rows)
	}
	if _, err = m.Decide(t.Context(), command(r, "approve"), Actor{}); err != nil || f.calls != 1 {
		t.Fatal("duplicate execution", err, f.calls)
	}
	if inspected, e := m.Inspect(r.ID, a); e != nil || inspected.Status != "done" || inspected.Epoch != "" {
		t.Fatal("public result query", inspected, e)
	}
	if _, e := m.Inspect(r.ID, Actor{Public: true, AccountID: "another", Epoch: "epoch"}); e == nil {
		t.Fatal("foreign requester saw result")
	}
	c.Target = "another"
	if _, err = m.Preview(t.Context(), c, a); err == nil {
		t.Fatal("same key different content")
	}
}

func TestHostPublicCreateApprovalRequiresOriginalPendingRequest(t *testing.T) {
	for _, tt := range []struct{ scenario, want string }{
		{"preview", "not_submitted"},
		{"local", "not_found"},
		{"identity", "not_found"},
		{"epoch", "not_found"},
		{"digest", "stale_revision"},
		{"revision", "stale_revision"},
		{"host_policy", "stale_revision"},
		{"workspace", "stale_revision"},
		{"expiry", ""},
		{"start", "stale_revision"},
		{"stop", "stale_revision"},
	} {
		t.Run(tt.scenario, func(t *testing.T) {
			m, f := hostFixture(t)
			a := Actor{Public: true, AccountID: "admin", Epoch: "epoch"}
			issuer := a
			c := Command{RequestKey: "public-approval-test", Operation: "create", Target: "research"}
			switch tt.scenario {
			case "local":
				issuer = Actor{}
			case "start", "stop":
				c.Operation, c.Target = tt.scenario, "review"
				if c.Operation == "stop" {
					f.rows[1].State = "running"
				}
			}
			r, err := m.Preview(t.Context(), c, issuer)
			if err != nil {
				t.Fatal(err)
			}
			if tt.scenario != "preview" && tt.scenario != "local" {
				r, err = m.Decide(t.Context(), command(r, "submit"), a)
				if err != nil || r.Status != "pending" {
					t.Fatal(r, err)
				}
			}
			decision := command(r, "approve")
			// Authorization must consult the saved operation, not the body.
			decision.Operation = "create"
			switch tt.scenario {
			case "identity":
				a.AccountID = "different"
			case "epoch":
				a.Epoch = "rotated"
			case "digest":
				decision.Hash = "different"
			case "revision":
				decision.Revision++
			case "host_policy", "workspace", "expiry":
				j, path, release, err := m.load()
				if err != nil {
					t.Fatal(err)
				}
				if tt.scenario == "expiry" {
					j.Requests[0].Expires = time.Now().Add(-time.Second)
					err = save(path, j)
				}
				release()
				if err != nil {
					t.Fatal(err)
				}
				switch tt.scenario {
				case "host_policy":
					settings := j.Settings
					settings.PublicEnabled = false
					if err := m.Configure(t.Context(), settings, r.Revision); err != nil {
						t.Fatal(err)
					}
				case "workspace":
					dir := j.Settings.WorkspaceRoot
					if err := os.Rename(dir, dir+"-former"); err != nil {
						t.Fatal(err)
					}
					if err := os.Mkdir(dir, 0700); err != nil {
						t.Fatal(err)
					}
				}
			}
			result, err := m.Decide(t.Context(), decision, a)
			if tt.want == "" {
				if err != nil || result.Status != "expired" {
					t.Fatal(result, err)
				}
			} else {
				var failure *Failure
				if !errors.As(err, &failure) || failure.Code != tt.want {
					t.Fatalf("want %s, got %v", tt.want, err)
				}
			}
			if f.calls != 0 {
				t.Fatal("invalid confirmation executed", f.calls)
			}
		})
	}
}
func TestHostScopeStaleRotationAndUncertainResult(t *testing.T) {
	for _, scenario := range []string{"hidden", "default", "stale", "rotation", "failure", "reject"} {
		t.Run(scenario, func(t *testing.T) {
			m, f := hostFixture(t)
			a := Actor{Public: true, AccountID: "admin", Epoch: "epoch"}
			switch scenario {
			case "hidden":
				f.rows = append(f.rows, View{Name: "private", CoreID: "private", Named: true})
				s, err := m.Snapshot(t.Context(), a)
				if err != nil || len(s.Instances) != 2 {
					t.Fatal(err, s)
				}
				if _, err = m.Preview(t.Context(), Command{RequestKey: "hidden-test", Operation: "start", Target: "private"}, a); err == nil {
					t.Fatal("hidden target admitted")
				}
				return
			case "default":
				if _, err := m.Preview(t.Context(), Command{RequestKey: "default-test", Operation: "stop", Target: "default"}, a); err == nil {
					t.Fatal("host self-stop")
				}
				return
			}
			r, err := m.Preview(t.Context(), Command{RequestKey: "state-test", Operation: "start", Target: "review"}, a)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = m.Decide(t.Context(), command(r, "submit"), a); err != nil {
				t.Fatal(err)
			}
			if scenario == "stale" {
				f.rows[1].Revision = "changed"
			}
			if scenario == "rotation" {
				m.Authority = func() (string, string, error) { return "admin", "new-epoch", nil }
			}
			if scenario == "reject" {
				if _, err = m.Decide(t.Context(), command(r, "reject"), Actor{}); err != nil || f.calls != 0 {
					t.Fatal(err)
				}
				return
			}
			if scenario == "failure" {
				// Commit failure after execution marker: re-submit/restart never executes again.
				f.fault = true
				r.Operation = "create"
				r, err = m.Preview(t.Context(), Command{RequestKey: "fault-test", Operation: "create", Target: "fault"}, Actor{})
				if err != nil {
					t.Fatal(err)
				}
				v, err := m.Decide(t.Context(), command(r, "submit"), Actor{})
				if err != nil || v.Status != "unverified" {
					t.Fatal(err, v)
				}
				if _, err = m.Decide(t.Context(), command(r, "submit"), Actor{}); err != nil || f.calls != 1 {
					t.Fatal(err, f.calls)
				}
				return
			}
			if _, err = m.Decide(t.Context(), command(r, "approve"), Actor{}); err == nil || f.calls != 0 {
				t.Fatal("changed state executed", err)
			}
		})
	}
}
func TestHostConcurrentApprovalExactlyOnce(t *testing.T) {
	m, f := hostFixture(t)
	r, err := m.Preview(t.Context(), Command{RequestKey: "parallel-test", Operation: "create", Target: "parallel"}, Actor{})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := m.Decide(t.Context(), command(r, "submit"), Actor{}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if f.calls != 1 {
		t.Fatal(f.calls)
	}
}
func TestHostConfigurationIsExplicitAndRevisioned(t *testing.T) {
	m, _ := hostFixture(t)
	if err := m.Configure(t.Context(), Settings{WorkspaceRoot: t.TempDir()}, 0); err == nil {
		t.Fatal("stale policy overwrite")
	}
	// Root and journal must be protected by the existing application-private root.
	root, err := apppaths.InstanceRoot()
	if err != nil {
		t.Fatal(err)
	}
	if root == "" {
		t.Fatal("missing private root")
	}
	if err := m.Configure(t.Context(), Settings{WorkspaceRoot: root}, 1); err == nil {
		t.Fatal("private workspace root allowed")
	}
}

type fakePairBackend struct {
	*fakeBackend
	boxID  string
	paired int
}

type lifecycleFixture struct {
	*fakeBackend
	box              Mailbox
	created, started int
}

func (f *lifecycleFixture) InspectMailbox(name string) (Mailbox, error) {
	if f.box.CoreID == "" {
		return Mailbox{Name: name, State: "absent"}, nil
	}
	return f.box, nil
}
func (f *lifecycleFixture) InitMailbox(_ context.Context, name string) (string, error) {
	f.created++
	f.box = Mailbox{Name: name, CoreID: "box-1", State: "stopped"}
	return f.box.CoreID, nil
}
func (f *lifecycleFixture) StartMailbox(_ context.Context, name, id string) (int, error) {
	f.started++
	f.box.State = "running"
	return 1, nil
}
func TestHostMailboxLifecycleLocalOnlyAndReplay(t *testing.T) {
	m, base := hostFixture(t)
	f := &lifecycleFixture{fakeBackend: base}
	m.Backend = f
	for _, op := range []string{"mailbox.init", "mailbox.start"} {
		c := Command{Operation: op, Target: "review", RequestKey: "test_" + op[8:]}
		if _, err := m.Preview(t.Context(), c, Actor{Public: true}); err == nil {
			t.Fatal("public mailbox management", op)
		}
		req, err := m.Preview(t.Context(), c, Actor{})
		if err != nil {
			t.Fatal(err)
		}
		if op == "mailbox.start" {
			f.box.CoreID = "replacement"
			if _, e := m.Decide(t.Context(), command(req, "submit"), Actor{}); e == nil || f.started != 0 {
				t.Fatal("replaced mailbox started")
			}
			f.box.CoreID = "box-1"
		}
		for range 2 {
			res, e := m.Decide(t.Context(), command(req, "submit"), Actor{})
			if e != nil || res.Status != "done" {
				t.Fatal(res, e)
			}
		}
		c.RequestKey += "-again"
		if _, err = m.Preview(t.Context(), c, Actor{}); err == nil {
			t.Fatal("accepted duplicate action", op)
		}
	}
	if f.created != 1 || f.started != 1 {
		t.Fatal("replayed", f.created, f.started)
	}
}

func (f *fakePairBackend) Mailboxes() ([]Mailbox, error) {
	return []Mailbox{{Name: "review", CoreID: f.boxID}}, nil
}
func (f *fakePairBackend) Pair(context.Context, string, string, string) error { f.paired++; return nil }
func TestHostPairLocalExactIdentityAndNoReplay(t *testing.T) {
	m, base := hostFixture(t)
	backend := &fakePairBackend{fakeBackend: base, boxID: "mailbox-v1"}
	m.Backend = backend
	c := Command{RequestKey: "pair-request", Operation: "pair", Target: "default", Mailbox: "review", ModelSource: "official"}
	if _, err := m.Preview(t.Context(), c, Actor{Public: true}); err == nil {
		t.Fatal("public pairing accepted")
	}
	r, err := m.Preview(t.Context(), c, Actor{})
	if err != nil {
		t.Fatal(err)
	}
	backend.boxID = "replaced"
	if _, err = m.Decide(t.Context(), command(r, "submit"), Actor{}); err == nil || backend.paired != 0 {
		t.Fatal("replaced mailbox paired", err)
	}
	backend.boxID = "mailbox-v1"
	if _, err = m.Decide(t.Context(), command(r, "submit"), Actor{}); err != nil {
		t.Fatal(err)
	}
	if _, err = m.Decide(t.Context(), command(r, "submit"), Actor{}); err != nil || backend.paired != 1 {
		t.Fatal("pair replay", err, backend.paired)
	}
}

func TestHostExpiryAndInterruptedJournalNeverExecutes(t *testing.T) {
	m, f := hostFixture(t)
	r, err := m.Preview(t.Context(), Command{RequestKey: "expired-request", Operation: "start", Target: "review"}, Actor{})
	if err != nil {
		t.Fatal(err)
	}
	j, path, release, err := m.load()
	if err != nil {
		t.Fatal(err)
	}
	j.Requests[0].Expires = time.Now().Add(-time.Second)
	err = save(path, j)
	release()
	if err != nil {
		t.Fatal(err)
	}
	result, err := m.Decide(t.Context(), command(r, "submit"), Actor{})
	if err != nil || result.Status != "expired" || f.calls != 0 {
		t.Fatal(result, err)
	}
	r, err = m.Preview(t.Context(), Command{RequestKey: "interrupted-request", Operation: "start", Target: "review"}, Actor{})
	if err != nil {
		t.Fatal(err)
	}
	j, path, release, err = m.load()
	if err != nil {
		t.Fatal(err)
	}
	j.Requests[1].Status = "executing"
	err = save(path, j)
	release()
	if err != nil {
		t.Fatal(err)
	}
	result, err = m.Decide(t.Context(), command(r, "submit"), Actor{})
	if err != nil || result.Status != "unverified" || f.calls != 0 {
		t.Fatal(result, err)
	}
}

func TestHostAuthorityGuardPrecedesJournalLock(t *testing.T) {
	m, _ := hostFixture(t)
	a := Actor{Public: true, AccountID: "admin", Epoch: "epoch"}
	r, err := m.Preview(t.Context(), Command{RequestKey: "lock-order-request", Operation: "start", Target: "review"}, a)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Decide(t.Context(), command(r, "submit"), a); err != nil {
		t.Fatal(err)
	}
	m.Authority = func() (string, string, error) {
		done := make(chan error, 1)
		go func() {
			release, err := apppaths.LockPrivateState("host-management")
			if release != nil {
				release()
			}
			done <- err
		}()
		select {
		case err := <-done:
			return "admin", "epoch", err
		case <-time.After(time.Second):
			return "", "", errors.New("authority evaluated under journal lock")
		}
	}
	if _, err = m.Decide(t.Context(), command(r, "approve"), Actor{}); err != nil {
		t.Fatal(err)
	}
}
