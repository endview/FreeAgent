package chatui

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/endview/freeagent/internal/harness"
	"github.com/endview/freeagent/internal/publicweb"
)

// Exercise both password entry points. Only the Unix proxy boundary is simulated.
func contextSession(t *testing.T, ui *testUI, server *httptest.Server, local bool) func(*testing.T, string, string, []byte, int) []byte {
	t.Helper()
	client := server.Client()
	client.Jar, _ = cookiejar.New(nil)
	client.Timeout = 15 * time.Second
	var token, challenge, csrf string
	send := func(t *testing.T, method, path string, body []byte, want int) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, server.URL+"/api/"+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", server.URL)
		if local {
			req.Header.Set("X-FreeAgent-WebUI", "1")
			req.Header.Set(webSession, token)
			req.Header.Set(webChallenge, challenge)
		}
		if !strings.HasPrefix(path, "attachments?") {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("X-FreeAgent-CSRF", csrf)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want {
			t.Fatalf("%s %s: HTTP %d (%v)", method, path, res.StatusCode, err)
		}
		if method == "POST" {
			ui.server.wg.Wait()
		}
		if path == "public/session" {
			challenge = res.Header.Get(webChallenge)
		}
		if path == "public/login" {
			token = res.Header.Get(webSession)
		}
		return raw
	}
	send(t, "GET", "public/session", nil, 200)
	var login struct{ CSRF string }
	if json.Unmarshal(send(t, "POST", "public/login", mustJSONTest(map[string]string{"username": "admin", "password": "public fixture only password"}), 200), &login) != nil || login.CSRF == "" {
		t.Fatal("missing CSRF")
	}
	csrf = login.CSRF
	return send
}

func TestProjectContextPasswordEntrances(t *testing.T) {
	requests := make(chan harness.ModelRequest, 16)
	tls := httptest.NewUnstartedServer(nil)
	fixture := newPublicFixtureAt(t, fixtureModel(func(_ context.Context, r harness.ModelRequest, _ func(string)) (harness.ModelResponse, error) {
		requests <- r
		return harness.ModelResponse{Content: "Acknowledged."}, nil
	}), "https://"+tls.Listener.Addr().String())
	ui := fixture.ui
	if err := ui.server.ConfigureWebUI("on"); err != nil {
		t.Fatal(err)
	}
	tls.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-FreeAgent-Client-IP", "192.0.2.19")
		r.Header.Set("X-FreeAgent-Proxy-Proto", "https")
		fixture.server.ServeHTTP(w, r.WithContext(publicweb.ProxyConnectionContext(r.Context(), simulatedProxy{})))
	})
	tls.StartTLS()
	t.Cleanup(tls.Close)
	code, raw := ui.request(t, "POST", "/api/spaces", map[string]any{"kind": harness.ControlCreateSpace, "arguments": map[string]string{"title": "Project"}})
	var created harness.ControlResult
	var space harness.Space
	if code != 200 || json.Unmarshal(raw, &created) != nil || json.Unmarshal(created.Data, &space) != nil || space.ID == "" || space.Source != harness.SpaceSourceLocal {
		t.Fatalf("create project: %d", code)
	}
	for _, entry := range []struct {
		name   string
		server *httptest.Server
		local  bool
	}{{"local", ui.http, true}, {"https", tls, false}} {
		t.Run(entry.name, func(t *testing.T) {
			send := contextSession(t, ui, entry.server, entry.local)
			for _, area := range []struct{ name, id string }{{"default", harness.LocalSpaceID}, {"project", space.ID}} {
				for _, mode := range []harness.PermissionMode{harness.PermissionNone, harness.PermissionAsk} {
					t.Run(area.name+"/"+string(mode), func(t *testing.T) {
						if err := ui.tasks.SetSpacePermission(t.Context(), area.id, mode, true); err != nil {
							t.Fatal(err)
						}
						newChat := func() string {
							var chat harness.Conversation
							raw := send(t, "POST", "chats", mustJSONTest(map[string]string{"title": "Project context", "space_id": area.id}), 201)
							if json.Unmarshal(raw, &chat) != nil || chat.ID == "" {
								t.Fatal("no chat")
							}
							return chat.ID
						}
						turn := func(chat, prompt string, refs ...string) harness.ModelRequest {
							send(t, "POST", "chats/"+chat+"/submit", mustJSONTest(map[string]any{"prompt": prompt, "request_key": rand.Text(), "attachments": refs}), 202)
							select {
							case req := <-requests:
								return req
							case <-time.After(3 * time.Second):
								t.Fatal("model request missing")
							}
							return harness.ModelRequest{}
						}
						control, marker, text := rand.Text(), rand.Text(), "测试附件 "+rand.Text()
						turn(newChat(), control)
						chat := newChat()
						q := url.Values{"conversation_id": {chat}, "name": {"proof.txt"}, "request_key": {rand.Text()}}
						var ref harness.AttachmentRef
						if json.Unmarshal(send(t, "POST", "attachments?"+q.Encode(), []byte(text), 201), &ref) != nil || ref.ID == "" {
							t.Fatal("missing upload")
						}
						first := turn(chat, marker, ref.ID)
						next := turn(chat, "What was the marker?")
						for i, r := range []harness.ModelRequest{first, next} {
							var user, system string
							for _, msg := range r.Messages {
								switch msg.Role {
								case "user":
									user += msg.Content
								case "system":
									system += msg.Content
								}
							}
							if !strings.Contains(user, marker) || i == 0 && !strings.Contains(user, text) {
								t.Errorf("turn %d: history/input marker=%v, attachment=%v", i+1, strings.Contains(user, marker), strings.Contains(user, text))
							}
							if strings.Contains(string(mustJSONTest(r)), control) {
								t.Errorf("turn %d: another conversation reached the model", i+1)
							}
							if strings.Contains(system, "Reply to the current external chat") {
								t.Errorf("turn %d: external prompt in local space", i+1)
							}
							if mode == harness.PermissionNone {
								if !r.DenyOperations {
									t.Error("execution not denied")
								}
								for _, tool := range r.Tools {
									if tool.Name != "control_read_state" && tool.Name != "control_plan_change" {
										t.Errorf("unexpected tool %q", tool.Name)
									}
								}
							}
						}
						var state harness.ContextState
						want := "full"
						if mode == harness.PermissionNone {
							want = "public_text"
						}
						raw := send(t, "GET", "remote/context?conversation_id="+chat, nil, 200)
						entrance := harness.NetworkPassword
						if entry.local {
							entrance = harness.LocalPassword
						}
						page, err := ui.tasks.ManageConversations(t.Context(), harness.ManagementQuery{View: "active", Entry: entrance, SpaceID: area.id, Limit: 30})
						if err != nil {
							t.Fatal(err)
						}
						found := false
						for _, item := range page.Items {
							if item.ID == chat && item.LatestEntry == entrance {
								found = true
							}
						}
						if !found {
							t.Errorf("latest entry not visible in filter %s", entrance)
						}
						if json.Unmarshal(raw, &state) != nil || state.Scope != want {
							t.Errorf("context scope %q want %q", state.Scope, want)
						}
					})
				}
			}
		})
	}
}
