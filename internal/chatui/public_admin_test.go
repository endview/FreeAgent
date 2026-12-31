package chatui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/endview/freeagent/internal/channelwire"
	"github.com/endview/freeagent/internal/harness"
	"github.com/endview/freeagent/internal/publicweb"
)

func TestChatAdminPublicWeb(t *testing.T) {
	f := newPublicFixture(t, nil)
	tasks := f.ui.tasks
	key, err := tasks.ChannelKeys().Add(harness.KeyInput{Name: "fixture", Protocol: "qq", BaseURL: "https://api.sgroup.qq.com", Source: harness.KeySourceSaved, Secret: []byte("synthetic-fixture")})
	if err != nil {
		t.Fatal(err)
	}
	c := channelwire.Connection{ID: "qq-demo", Source: "qq", ApplicationID: "10002", Credential: key.ID, Enabled: true}
	if err := tasks.ConfigureChannels(t.Context(), harness.ChannelsConfig{Connections: []channelwire.Connection{c}}); err != nil {
		t.Fatal(err)
	}
	const path = "/api/channels/admin-binding"
	const issue = `{"connection":"qq-demo","action":"issue","expected_revision":0}`
	if w := f.request(t, "POST", path, strings.NewReader(issue), nil); w.Code/100 == 2 {
		t.Fatal("unauthenticated issue")
	}
	f.login(t)
	if w := f.request(t, "POST", path, strings.NewReader(issue), map[string]string{"X-FreeAgent-CSRF": ""}); w.Code/100 == 2 {
		t.Fatal("missing csrf accepted")
	}
	w := f.request(t, "POST", path, strings.NewReader(issue), nil)
	var view harness.ChannelAdminView
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &view) != nil || view.Code == "" || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("issue failed", w.Code)
	}
	w = f.request(t, "GET", path+"?connection=qq-demo", nil, nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), view.Code) {
		t.Fatal("binding state revealed code", w.Code)
	}
}

func TestPublicAdministratorRoutesAndSessionRevocation(t *testing.T) {
	first := newPublicFixture(t, nil)
	first.login(t)
	if w := first.request(t, "POST", "/api/admin-account", strings.NewReader("{}"), nil); w.Code != 404 {
		t.Fatal("local account mutation exposed publicly", w.Code)
	}
	second := &publicFixture{ui: first.ui, server: first.server}
	second.login(t)
	w := second.request(t, "GET", "/api/public/account", nil, nil)
	var state struct{ Sessions []publicweb.SessionView }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &state) != nil || len(state.Sessions) != 2 {
		t.Fatal("session list unavailable", w.Code)
	}
	for _, s := range state.Sessions {
		if s.Current {
			w := first.request(t, "POST", "/api/public/revoke-session", strings.NewReader(fmt.Sprintf(`{"id":%q}`, s.ID)), nil)
			if w.Code != 200 {
				t.Fatal(w.Code, w.Body.String())
			}
		}
	}
	if w := second.request(t, "POST", "/api/public/reauthenticate", strings.NewReader("{}"), nil); w.Code != 401 {
		t.Fatal("revoked session authenticated", w.Code)
	}
}

func TestPublicAdministratorSpaceAndEntryLimits(t *testing.T) {
	f := newPublicFixture(t, harness.EchoModel{})
	f.login(t)
	chat := f.ui.create(t)
	patch := "/api/conversations/" + chat + "/permission"
	setLimit := func(mode harness.PermissionMode) {
		t.Helper()
		c := f.ui.tasks.Config().PublicWeb
		c.MaxPermission = mode
		if w := f.request(t, "PUT", "/api/public-settings", bytes.NewReader(mustJSONTest(c)), nil); w.Code != 200 {
			t.Fatal("ceiling save failed", w.Code, w.Body.String())
		}
	}
	setLimit(harness.PermissionAsk)
	if _, err := f.ui.tasks.ConfigureRuntimePolicy(t.Context(), "", func(c *harness.Config) error {
		c.Execution.PermissionMode = harness.PermissionFull
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	body := `{"mode":"full","confirmed":true}`
	if w := f.request(t, "PATCH", patch, strings.NewReader(body), map[string]string{"X-FreeAgent-CSRF": ""}); w.Code != 403 {
		t.Fatal("missing CSRF", w.Code)
	}
	if w := f.request(t, "PATCH", patch, strings.NewReader(`{"mode":"full"}`), nil); w.Code/100 == 2 {
		t.Fatal("missing explicit Full confirmation")
	}
	if w := f.request(t, "PATCH", patch, strings.NewReader(body), nil); w.Code != 200 {
		t.Fatal("space mode save failed", w.Code, w.Body.String())
	}
	for _, mode := range []harness.PermissionMode{harness.PermissionAsk, harness.PermissionFull} {
		if mode == harness.PermissionFull {
			setLimit(mode)
		}
		if p, err := f.ui.tasks.SelectedPermission(t.Context(), chat); err != nil || p.Mode != harness.PermissionFull {
			t.Fatal("space lost its saved mode", p.Mode, err)
		}
		submit := mustJSONTest(map[string]string{"prompt": "check", "request_key": "check-" + string(mode)})
		if w := f.request(t, "POST", "/api/chats/"+chat+"/submit", bytes.NewReader(submit), nil); w.Code != 202 {
			t.Fatal("submit failed", w.Code, w.Body.String())
		}
		f.ui.server.wg.Wait()
		run, err := f.ui.tasks.Latest(t.Context(), chat)
		if err != nil || run.Status != "completed" || run.Permission == nil || run.Permission.Mode != mode ||
			run.Permission.SpaceLimit != harness.PermissionFull || run.Permission.RemoteLimit != mode {
			t.Fatal("wrong next Run permission", mode, run.Permission, err)
		}
	}
}

func TestPublicFullAccessReviewGuards(t *testing.T) {
	f := newPublicFixture(t, harness.EchoModel{})
	f.login(t)
	if _, err := f.ui.tasks.ConfigureRuntimePolicy(t.Context(), "", func(c *harness.Config) error {
		c.PublicWeb.MaxPermission = harness.PermissionAsk
		c.LocalWeb = harness.InitialWorkspaceConfig(c.Workspace).LocalWeb
		c.LocalWeb.MaxPermission = harness.PermissionNone
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	review := harness.FullAccessReview{SpaceID: harness.LocalSpaceID, Space: harness.PermissionAsk, Core: harness.PermissionAsk,
		Entrance: harness.NetworkPassword, Limit: harness.PermissionAsk, SpaceRevision: 1, CoreRevision: 1, EntryRevision: 1}
	save := func(r harness.FullAccessReview, confirmed bool) int {
		body := mustJSONTest(map[string]any{"kind": "space.set_permission", "arguments": map[string]string{"space_id": r.SpaceID, "mode": "full"}, "confirmed": confirmed, "full_access": r})
		return f.request(t, "POST", "/api/spaces", bytes.NewReader(body), nil).Code
	}
	if save(review, false)/100 == 2 {
		t.Fatal("unconfirmed review accepted")
	}
	for _, change := range []func(*harness.FullAccessReview){
		func(r *harness.FullAccessReview) { r.SpaceRevision++ },
		func(r *harness.FullAccessReview) { r.CoreRevision++ },
		func(r *harness.FullAccessReview) { r.EntryRevision++ },
		func(r *harness.FullAccessReview) { r.Entrance = harness.LocalPassword },
		func(r *harness.FullAccessReview) { r.Limit = harness.PermissionFull },
	} {
		r := review
		change(&r)
		if save(r, true)/100 == 2 {
			t.Fatal("accepted mismatched review", r)
		}
	}
	p, err := f.ui.tasks.SpacePermission(t.Context(), review.SpaceID)
	c := f.ui.tasks.Config()
	if err != nil || p.Mode != review.Space || c.CorePermissionLimit() != review.Core || c.PublicWeb.MaxPermission != review.Limit {
		t.Fatal("rejected review changed permissions", err)
	}
	if code := save(review, true); code != 200 {
		t.Fatal("valid review rejected", code)
	}
	c = f.ui.tasks.Config()
	p, err = f.ui.tasks.SpacePermission(t.Context(), review.SpaceID)
	if err != nil || p.Mode != harness.PermissionFull || c.CorePermissionLimit() != harness.PermissionFull || c.PublicWeb.MaxPermission != harness.PermissionFull ||
		c.LocalWebPolicy().MaxPermission != harness.PermissionNone {
		t.Fatal("incorrect scope after review", p.Mode, c.CorePermissionLimit(), c.PublicWeb.MaxPermission, c.LocalWebPolicy().MaxPermission, err)
	}
	if save(review, true) != 409 {
		t.Fatal("old confirmation replayed")
	}
}

func TestPublicCredentialWritesDoNotReturnSecret(t *testing.T) {
	f := newPublicFixture(t, nil)
	f.login(t)
	for _, item := range []struct{ path, payload, secret string }{
		{"/api/keys", `{"name":"fixture model","protocol":"openai-compatible","base_url":"https://model.example.test/v1","source":"saved","key":"fixture-provider-only-123456"}`, "fixture-provider-only-123456"},
		{"/api/channels/credentials", `{"name":"fixture bot","protocol":"telegram","base_url":"https://api.telegram.org","source":"saved","secret":"123456789:fixture-not-real-token"}`, "123456789:fixture-not-real-token"},
		{"/api/channels/credentials", `{"name":"cli_fixture","protocol":"lark","base_url":"https://open.feishu.cn","source":"saved","secret":"synthetic-lark-secret"}`, "synthetic-lark-secret"},
	} {
		if w := f.request(t, "POST", item.path, strings.NewReader(item.payload), map[string]string{"X-FreeAgent-CSRF": ""}); w.Code != 403 {
			t.Fatal("credential write bypassed CSRF", item.path, w.Code)
		}
		w := f.request(t, "POST", item.path, strings.NewReader(item.payload), nil)
		if w.Code/100 != 2 || strings.Contains(w.Body.String(), item.secret) {
			t.Fatal("credential write failed or leaked", item.path, w.Code, w.Body.String())
		}
		w = f.request(t, "GET", item.path, nil, nil)
		if w.Code != 200 || strings.Contains(w.Body.String(), item.secret) {
			t.Fatal("credential readback failed or leaked", item.path, w.Code)
		}
	}
}

func TestPublicLarkCredentialOriginAndRotation(t *testing.T) {
	f := newPublicFixture(t, nil)
	f.login(t)
	const path = "/api/channels/credentials"
	const origin = "https://open.larksuite.com"
	post := func(id, url, source string, remove, ok bool) {
		t.Helper()
		body := map[string]any{"id": id, "name": "cli_fixture", "protocol": "lark", "base_url": url, "source": source, "remove": remove}
		if !remove {
			body["secret"] = "lark-synthetic-only"
		}
		if source == "env" {
			body["env_name"] = "LARK_FIXTURE"
		}
		w := f.request(t, "POST", path, bytes.NewReader(mustJSONTest(body)), nil)
		if (w.Code/100 == 2) != ok || strings.Contains(w.Body.String(), "lark-synthetic-only") {
			t.Fatalf("unexpected credential result: %d", w.Code)
		}
	}
	for _, url := range []string{"https://open.feishu.cn.example.org", "http://127.0.0.1:8080", "https://open.larksuite.com/extra", "https://open.feishu.cn@evil.invalid"} {
		post("", url, "saved", false, false)
	}
	post("", origin, "env", false, false)
	post("", origin, "saved", false, true)
	k, err := f.ui.tasks.ChannelKeys().Find("cli_fixture")
	if err != nil || k.BaseURL != origin {
		t.Fatal("missing stored Lark credential", err)
	}
	post(k.ID, "https://open.feishu.cn", "saved", false, false)
	post(k.ID, origin, "saved", false, true)
	post(k.ID, "", "", true, true)
}

func TestPublicCredentialDraftRevisionPreventsOverwritingRotation(t *testing.T) {
	first := newPublicFixture(t, nil)
	first.login(t)
	second := &publicFixture{ui: first.ui, server: first.server}
	second.login(t)
	for _, tc := range []struct {
		name, write, read, protocol, endpoint, secretField, firstValue, secondValue string
	}{
		{"model", "/api/keys", "/api/keys", "openai-compatible", "https://model.example.test/v1", "key", "fixture-only-key-one", "fixture-only-key-two"},
		{"bot", "/api/channels/credentials", "/api/channels/credentials?revision=1", "telegram", "https://api.telegram.org", "secret", "123456789:fixture-only-one", "123456789:fixture-only-two"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			type snapshot struct {
				Profiles []struct{ ID, Name string }
				Revision uint64
			}
			read := func(f *publicFixture) snapshot {
				w := f.request(t, "GET", tc.read, nil, nil)
				var s snapshot
				if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &s) != nil || s.Revision == 0 ||
					strings.Contains(w.Body.String(), tc.firstValue) || strings.Contains(w.Body.String(), tc.secondValue) {
					t.Fatal("invalid or unsafe settings readback", w.Code)
				}
				return s
			}
			s := read(first)
			payload := map[string]any{"name": tc.name, "protocol": tc.protocol, "base_url": tc.endpoint, "source": "saved",
				tc.secretField: tc.firstValue, "expected_revision": s.Revision}
			post := func(f *publicFixture, path string) (int, string) {
				raw, err := json.Marshal(payload)
				if err != nil {
					t.Fatal(err)
				}
				w := f.request(t, "POST", path, bytes.NewReader(raw), nil)
				return w.Code, w.Body.String()
			}
			if code, _ := post(first, tc.write); code/100 != 2 {
				t.Fatal("initial credential save failed", code)
			}
			s = read(second)
			if len(s.Profiles) != 1 || s.Profiles[0].Name != tc.name {
				t.Fatal("initial credential did not round-trip")
			}
			id := s.Profiles[0].ID
			path := tc.write
			if tc.name == "bot" {
				payload["id"] = id
			} else {
				path += "/" + id + "/update"
			}
			payload["expected_revision"], payload[tc.secretField] = s.Revision, tc.secondValue
			if code, body := post(first, path); code/100 != 2 || strings.Contains(body, tc.secondValue) {
				t.Fatal("rotation failed or exposed secret", code)
			}
			payload["name"], payload[tc.secretField] = "old draft", tc.firstValue
			if code, body := post(second, path); code != 409 || !strings.Contains(body, "control_stale") {
				t.Fatal("old draft was not rejected", code)
			}
			after := read(second)
			if after.Revision != s.Revision+1 || after.Profiles[0].Name != tc.name {
				t.Fatal("stale draft changed the saved profile")
			}
		})
	}
}

func TestPublicMCPImportQueuesLocalDecisionWithoutStartingProcess(t *testing.T) {
	f := newPublicFixture(t, nil)
	f.login(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	candidate := harness.MCPServerConfig{Command: exe, Args: []string{"-test.run=^TestAdminMCPProcessFixture$", "freeagent-mcp-fixture"}, Cwd: work}
	raw, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"fixture": candidate}})
	if err != nil {
		t.Fatal(err)
	}
	w := f.request(t, "POST", "/api/mcp/import", bytes.NewReader(raw), nil)
	id := regexp.MustCompile("control confirm --operation ([a-f0-9]+)").FindStringSubmatch(w.Body.String())
	if len(id) != 2 || !strings.Contains(w.Body.String(), "local_confirmation_required") {
		t.Fatal("import did not return the pending local proposal", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(work, "spawned")); !os.IsNotExist(err) {
		t.Fatal("candidate process ran before approval")
	}
	if _, exists := f.ui.tasks.Config().MCPServers["fixture"]; exists {
		t.Fatal("remote import committed configuration")
	}
	w = f.request(t, "GET", "/api/control/confirmation?operation_id="+id[1], nil, nil)
	if w.Code/100 == 2 {
		t.Fatal("remote user obtained local confirmation code")
	}
	control, err := f.ui.tasks.Control()
	if err != nil {
		t.Fatal(err)
	}
	operations, err := control.ListControlOperations(t.Context())
	if err != nil || len(operations) == 0 {
		t.Fatal("local UI could not read pending proposal", err)
	}
	operation := operations[len(operations)-1]
	if operation.ID != id[1] || !operation.LocalApproval || operation.Status != harness.ControlPending || operation.RequestEntry != "public_web" {
		t.Fatal("local proposal did not retain its identity or entry", operation)
	}
	local, err := control.RenderConfirmation(t.Context(), id[1], "", "cli")
	if err != nil || !strings.Contains(local.Preview, "freeagent-mcp-fixture") || strings.Contains(operation.Preview, "freeagent-mcp-fixture") {
		t.Fatal("local launch review is missing or written to the public journal", err)
	}
	capability, err := control.IssueInteractiveCapability(t.Context(), "", "cli")
	if err != nil {
		t.Fatal(err)
	}
	_, err = control.RejectControlChange(t.Context(), id[1], harness.ControlAuthorization{Source: harness.ControlUserDirect, Principal: "cli", Capability: capability})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAdminMCPProcessFixture(t *testing.T) {
	for _, arg := range os.Args {
		if arg == "freeagent-mcp-fixture" {
			if err := os.WriteFile("spawned", []byte("fixture"), 0600); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
}
