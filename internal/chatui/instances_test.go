package chatui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/endview/freeagent/internal/instancehost"
	"github.com/endview/freeagent/internal/publicweb"
)

type hostBackend struct {
	core  string
	calls int
}

func (f *hostBackend) List(context.Context) ([]instancehost.View, error) {
	return []instancehost.View{{Name: "default", CoreID: f.core, State: "running"}, {Name: "review", CoreID: "review", Named: true, State: "stopped", Revision: "synthetic"}}, nil
}
func (f *hostBackend) Create(context.Context, string, string) error { f.calls++; return nil }
func (f *hostBackend) Start(context.Context, string) error          { f.calls++; return nil }
func (f *hostBackend) Stop(context.Context, string) error           { f.calls++; return nil }
func (f *hostBackend) Entry(context.Context, string) (string, error) {
	return "http://127.0.0.1:12345/#key=synthetic-only-launch-secret", nil
}
func TestHostHTTPPublicScopeAndSameRequestApproval(t *testing.T) {
	root := t.TempDir()
	t.Setenv("APPDATA", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	f := newPublicFixture(t, nil)
	backend := &hostBackend{core: f.ui.tasks.CoreID()}
	m := &instancehost.Manager{CoreID: backend.core, Backend: backend, Authority: func() (string, string, error) {
		id, epoch, release, err := publicweb.LockAdministrator(f.ui.data)
		if release != nil {
			release()
		}
		return id, epoch, err
	}}
	f.ui.server.SetHostManagement(m)
	if w := f.request(t, "GET", "/api/instances", nil, nil); w.Code != 401 {
		t.Fatal("unauthenticated host access", w.Code)
	}
	f.login(t)
	w := f.request(t, "GET", "/api/instances", nil, nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), "review") {
		t.Fatal("unconfigured public enumeration", w.Code, w.Body.String())
	}
	if err := m.Configure(t.Context(), instancehost.Settings{WorkspaceRoot: filepath.Join(t.TempDir(), "workspaces"), PublicEnabled: true, PublicNames: []string{"review"}}, 0); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"entry", "configure", "approve", "reject", "wizard.preview", "wizard.step"} {
		w = f.request(t, "POST", "/api/instances", strings.NewReader(`{"action":"`+action+`"}`), nil)
		if w.Code != 403 || strings.Contains(w.Body.String(), "synthetic-only-launch-secret") {
			t.Fatal("public mutation or secret", action, w.Code, w.Body.String())
		}
	}
	for _, operation := range []string{"disable", "pair", "mailbox.init", "mailbox.start"} {
		raw, _ := json.Marshal(instancehost.Command{Action: "preview", Operation: operation, Target: "review", RequestKey: "public-denial-" + operation})
		w = f.request(t, "POST", "/api/instances", strings.NewReader(string(raw)), nil)
		if w.Code != 403 || backend.calls != 0 {
			t.Fatal("public operation admitted", operation, w.Code)
		}
	}
	for _, path := range []string{"/api/attach/core-setup", "/api/attach/mailbox", "/api/remote/core-setup", "/api/remote/mailbox"} {
		for _, action := range []string{"copy-provider", "pair", "configure", "disable.prepare", "send_batch"} {
			w = f.request(t, "POST", path, strings.NewReader(`{"action":"`+action+`"}`), nil)
			if w.Code < 400 || backend.calls != 0 {
				t.Fatal("public attach operation admitted", path, action, w.Code)
			}
		}
	}
	payload := `{"action":"preview","request_key":"public-host-request","operation":"start","target":"review"}`
	if w = f.request(t, "POST", "/api/instances", strings.NewReader(payload), map[string]string{"X-FreeAgent-CSRF": ""}); w.Code != 403 {
		t.Fatal("CSRF bypass")
	}
	w = f.request(t, "POST", "/api/instances", strings.NewReader(payload), nil)
	var request instancehost.Request
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &request) != nil || request.ID == "" {
		t.Fatal(w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "workspace") || request.Epoch != "" {
		t.Fatal("public private fields", w.Body.String())
	}
	submit := instancehost.Command{Action: "submit", ID: request.ID, Hash: request.Hash, Revision: request.Revision}
	raw, _ := json.Marshal(submit)
	w = f.request(t, "POST", "/api/instances", strings.NewReader(string(raw)), nil)
	if w.Code != 200 || backend.calls != 0 {
		t.Fatal("proposal executed", w.Code, backend.calls)
	}
	submit.Action = "approve"
	code, result := f.ui.request(t, "POST", "/api/instances", submit)
	if code != 200 || backend.calls != 1 {
		t.Fatal("local approval", code, string(result), backend.calls)
	}
	code, _ = f.ui.request(t, "POST", "/api/instances", submit)
	if code != 200 || backend.calls != 1 {
		t.Fatal("duplicate local approval", code, backend.calls)
	}
	// Attach-only credentials cannot invoke the new interactive host surface.
	r := httptest.NewRequest(http.MethodGet, f.ui.http.URL+"/api/instances", nil)
	r.Header.Set("Origin", f.ui.http.URL)
	r.Header.Set("X-FreeAgent-Attach", f.ui.server.attachToken)
	r.Header.Set("X-FreeAgent-Key", "")
	// Test fixtures share the initial two secrets, but only this header is supplied.
	rec := httptest.NewRecorder()
	f.ui.server.ServeHTTP(rec, r)
	if rec.Code != 403 {
		t.Fatal("attach-only host access", rec.Code)
	}
}
