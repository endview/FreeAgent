package chatui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/harness"
	"github.com/endview/freeagent/internal/mailbox"
)

func pairGroupFixture(t *testing.T, f *publicFixture) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "group")
	id, err := mailbox.Init(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	box, err := mailbox.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = box.Close() })
	if err = coord.Install(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/coordination", &coord.Server{Mailbox: box})
	mux.Handle("/", box)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	discovery, _ := json.Marshal(mailbox.Discovery{CoordID: id, Origin: server.URL})
	if err = os.WriteFile(filepath.Join(dir, "mailbox-discovery.json"), discovery, 0600); err != nil {
		t.Fatal(err)
	}
	if err = harness.PairMailbox(t.Context(), f.ui.data, dir, "local"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"review", "not-in-room"} {
		if err = mailbox.RegisterMember(t.Context(), dir, name, "isolated-test-member-secret-only-for-"+name, "local", false); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func TestPublicGroupRoomRealBrowser(t *testing.T) {
	var calls atomic.Int32
	model := fixtureModel(func(_ context.Context, r harness.ModelRequest, _ func(string)) (harness.ModelResponse, error) {
		calls.Add(1)
		if len(r.Tools) != 0 {
			if !r.DenyOperations || len(r.Tools) != 2 || r.Tools[0].Name != "room_search" || r.Tools[1].Name != "room_material_read" || len(r.Memory)+len(r.Extensions) != 0 {
				t.Error("unexpected room tool/secret surface")
			}
			stage := 0
			for _, m := range r.Messages {
				if m.Role != "tool" {
					continue
				}
				if !strings.Contains(m.Content, "case-42") {
					t.Error("tool source was not returned to model")
					break
				}
				stage++
			}
			if stage == 0 {
				return harness.ModelResponse{ToolCalls: []harness.ToolCall{{ID: "find-42", Name: "room_search", Arguments: json.RawMessage(`{"query":"case-42"}`)}}}, nil
			}
			if stage == 1 {
				return harness.ModelResponse{ToolCalls: []harness.ToolCall{{ID: "read-report", Name: "room_material_read", Arguments: json.RawMessage(`{}`)}}}, nil
			}
			return harness.ModelResponse{Content: "验收记录：case-42 已通过。"}, nil
		}
		return harness.ModelResponse{Content: "已收到讨论室点名。"}, nil
	})
	runPublicBrowser(t, "browser-public-group.cjs", model, func(f *publicFixture) {
		installReviewFixtures(t)
		pairGroupFixture(t, f)
		_, err := f.ui.tasks.NewSpace(t.Context(), "讨论室专用空间", harness.SpaceSourceLocal, "", "")
		if err != nil {
			t.Fatal(err)
		}
		stop, err := f.ui.tasks.StartMailbox(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(stop)
	})
	if calls.Load() != 4 {
		t.Fatalf("want one ordinary call plus a two-tool answer in three model calls, got %d", calls.Load())
	}
}

func TestRoomCoreContextAcrossPolls(t *testing.T) {
	question, answer := NewToken(), NewToken()
	inputs := make(chan string, 4)
	f := newPublicFixture(t, fixtureModel(func(_ context.Context, req harness.ModelRequest, _ func(string)) (harness.ModelResponse, error) {
		inputs <- string(mustJSONTest(req.Messages))
		return harness.ModelResponse{Content: answer}, nil
	}))
	f.login(t)
	id := pairGroupFixture(t, f)
	stop, e := f.ui.tasks.StartMailbox(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(stop)
	if code, _ := f.ui.request(t, "PUT", "/api/group-room/settings", map[string]any{"group_id": id, "members": []string{"review"}, "web": true, "start_replies": true}); code != 200 {
		t.Fatal(code)
	}
	send := func(key, msg string) string {
		body := mustJSONTest(map[string]any{"group_id": id, "revision": 1, "request_id": key, "text": msg, "targets": []string{f.ui.tasks.CoreID()}})
		w := f.request(t, "POST", "/api/group-room/posts", strings.NewReader(string(body)), nil)
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
		select {
		case raw := <-inputs:
			return raw
		case <-time.After(10 * time.Second):
			t.Fatal("no model request")
			return ""
		}
	}
	if !strings.Contains(send("first", question), question) {
		t.Fatal("missing first question")
	}
	for until := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatal("no persisted reply")
		}
		w := f.request(t, "GET", "/api/group-room/posts?group_id="+id, nil, nil)
		if strings.Contains(w.Body.String(), answer) {
			break
		}
	}
	second := send("next", "repeat the previous question and answer")
	if !strings.Contains(second, question) || !strings.Contains(second, answer) {
		t.Fatalf("second request: first question=%t, first answer=%t", strings.Contains(second, question), strings.Contains(second, answer))
	}
	for until := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatal("second reply not persisted")
		}
		if strings.Contains(f.request(t, "GET", "/api/group-room/posts?group_id="+id, nil, nil).Body.String(), `"parent":"group-post-next"`) {
			break
		}
	}
	stop()
	restarted, e := f.ui.tasks.StartMailbox(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(restarted)
	after := send("restart", "continue the discussion")
	if !strings.Contains(after, question) || !strings.Contains(after, answer) || !strings.Contains(after, "continue the discussion") {
		t.Fatal("worker restart lost history or replayed old request")
	}
}

func TestPublicRoomEnableSkipsOldMentions(t *testing.T) {
	var calls atomic.Int32
	f := newPublicFixture(t, fixtureModel(func(_ context.Context, req harness.ModelRequest, _ func(string)) (harness.ModelResponse, error) {
		calls.Add(1)
		return harness.ModelResponse{Content: "fresh-response"}, nil
	}))
	f.login(t)
	id := pairGroupFixture(t, f)
	stop, e := f.ui.tasks.StartMailbox(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(stop)
	if code, _ := f.ui.request(t, "PUT", "/api/group-room/settings", map[string]any{"group_id": id, "members": []string{"review"}, "web": true}); code != 200 {
		t.Fatal(code)
	}
	send := func(key string) {
		raw := mustJSONTest(map[string]any{"group_id": id, "revision": 1, "request_id": key, "text": key, "targets": []string{f.ui.tasks.CoreID()}})
		w := f.request(t, "POST", "/api/group-room/posts", strings.NewReader(string(raw)), nil)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	send("old-1")
	send("old-2")
	raw := mustJSONTest(harness.RoomReplyChange{GroupID: id, Revision: 1, Enabled: true, Tools: true})
	enable := func() int {
		return f.request(t, "PUT", "/api/group-room/replies", strings.NewReader(string(raw)), map[string]string{"X-FreeAgent-Client": "test"}).Code
	}
	if code := enable(); code != 200 {
		t.Fatal(code)
	}
	if code := enable(); code != 409 {
		t.Fatal("reused stale settings", code)
	}
	if _, e := os.Stat(filepath.Join(f.ui.data, "coordination.json")); !os.IsNotExist(e) {
		t.Fatal("room enabled global coordination")
	}
	raw = mustJSONTest(harness.RoomReplyChange{GroupID: id, Revision: 1, ReplyRevision: 1})
	if code := enable(); code != 200 {
		t.Fatal("disable", code)
	}
	send("while-disabled")
	raw = mustJSONTest(harness.RoomReplyChange{GroupID: id, Revision: 1, ReplyRevision: 2, Enabled: true, Tools: true})
	if code := enable(); code != 200 {
		t.Fatal("re-enable", code)
	}
	send("fresh")
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		w := f.request(t, "GET", "/api/group-room/posts?group_id="+id, nil, nil)
		if strings.Contains(w.Body.String(), "fresh-response") && strings.Contains(w.Body.String(), `"parent":"group-post-fresh"`) {
			if calls.Load() != 1 {
				t.Fatal("replayed previous mentions", calls.Load())
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("missing new reply", calls.Load())
}

func TestPublicGroupRoomBoundary(t *testing.T) {
	f := newPublicFixture(t, nil)
	if w := f.request(t, "GET", "/api/group-room", nil, nil); w.Code != 401 {
		t.Fatal(w.Code)
	}
	f.login(t)
	if w := f.request(t, "GET", "/api/group-room", nil, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "unpaired") {
		t.Fatal(w.Code)
	}
	group := pairGroupFixture(t, f)
	get := func() string {
		t.Helper()
		w := f.request(t, "GET", "/api/group-room", nil, nil)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	if v := get(); !strings.Contains(v, "unconfigured") || strings.Contains(v, group) {
		t.Fatal(v)
	}
	c := map[string]any{"group_id": group, "members": []string{"review"}, "web": true, "revision": 0}
	if code, raw := f.ui.request(t, "PUT", "/api/group-room/settings", c); code != 200 {
		t.Fatal(code, string(raw))
	}
	got := get()
	avatar, _ := json.Marshal(map[string]any{"group_id": group, "revision": 1, "member_id": "review", "avatar_id": "deepseek", "avatar_revision": 0})
	changeAvatar := func() int {
		return f.request(t, "PUT", "/api/group-room/member-avatar", strings.NewReader(string(avatar)), nil).Code
	}
	if code := changeAvatar(); code != 200 || !strings.Contains(get(), "deepseek") {
		t.Fatal("avatar not saved", code)
	}
	if code := changeAvatar(); code != 409 {
		t.Fatal("stale avatar", code)
	}
	if !strings.Contains(got, "ready") || strings.Contains(got, "not-in-room") || strings.Contains(got, "isolated-test-member-secret") || strings.Contains(got, "paired") {
		t.Fatal(got)
	}
	for _, path := range []string{"/api/group-room/settings", "/api/attach/coordination", "/api/remote/coordination"} {
		if w := f.request(t, "PUT", path, strings.NewReader("{}"), nil); w.Code != 404 {
			t.Fatal(path, w.Code)
		}
	}
	body := map[string]any{"group_id": group, "revision": 1, "request_id": "room-test", "text": "hello", "targets": []string{"review"}}
	raw, _ := json.Marshal(body)
	send := func(headers map[string]string) int {
		return f.request(t, "POST", "/api/group-room/posts", strings.NewReader(string(raw)), headers).Code
	}
	if code := send(map[string]string{"X-FreeAgent-CSRF": ""}); code != 403 {
		t.Fatal(code)
	}
	if code := send(nil); code != 200 {
		t.Fatal(code)
	}
	body["action"] = "configure"
	raw, _ = json.Marshal(body)
	if code := send(nil); code != 400 {
		t.Fatal(code)
	}
	c["web"] = false
	c["revision"] = 1
	if code, _ := f.ui.request(t, "PUT", "/api/group-room/settings", c); code != 200 {
		t.Fatal(code)
	}
	if code := changeAvatar(); code != 403 {
		t.Fatal("avatar allowed after revocation", code)
	}
	if w := f.request(t, "GET", "/api/group-room/posts?group_id="+group, nil, nil); w.Code != 403 || strings.Contains(w.Body.String(), "hello") {
		t.Fatal(w.Code)
	}
}
