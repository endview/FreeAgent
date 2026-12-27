package chatui

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/endview/freeagent/internal/coord"
)

func installReviewFixtures(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	src, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"codex", "claude"} {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		dst := filepath.Join(dir, name)
		in, e := os.Open(src)
		if e != nil {
			t.Fatal(e)
		}
		out, e := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = io.Copy(out, in); e != nil {
			t.Fatal(e)
		}
		in.Close()
		out.Close()
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("ANTHROPIC_API_KEY", "fixture-only-no-real-key")
	t.Setenv("FREEAGENT_PRIVATE_TEST_DATA", "must-not-be-copied")
}

func assistantFixture(kind string) int {
	if os.Getenv("FREEAGENT_PRIVATE_TEST_DATA") != "" {
		return 2
	}
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		if os.Getenv("ANTHROPIC_API_KEY") != "" {
			return 2
		}
		fmt.Println("2.1.358")
		return 0
	}
	if kind == "claude" {
		if os.Args[1] == "--help" {
			if os.Getenv("ANTHROPIC_API_KEY") != "" {
				return 2
			}
			fmt.Println("--bare --tools --disallowedTools --strict-mcp-config --no-session-persistence --disable-slash-commands")
			return 0
		}
		if !strings.Contains(strings.Join(os.Args, " "), "--tools  --disallowedTools mcp__*") || strings.Contains(strings.Join(os.Args, " "), "case-42") {
			return 3
		}
		input, _ := io.ReadAll(os.Stdin)
		if os.Getenv("ANTHROPIC_API_KEY") != "fixture-only-no-real-key" {
			return 5
		}
		if strings.Contains(string(input), "slow-turn") {
			time.Sleep(30 * time.Second)
		}
		if strings.Contains(string(input), "case-42") {
			return 4
		}
		fmt.Println(`{"type":"result","subtype":"success","result":"Claude received text only","is_error":false}`)
		return 0
	}
	lines := bufio.NewScanner(os.Stdin)
	for lines.Scan() {
		var req struct {
			Method string
			ID     int
		}
		if json.Unmarshal(lines.Bytes(), &req) != nil {
			return 4
		}
		switch req.Method {
		case "initialize":
			fmt.Println(`{"id":1,"result":{}}`)
		case "account/read":
			fmt.Println(`{"id":2,"result":{"userId":"fixture","account":{"type":"chatgpt"}}}`)
		case "thread/start":
			if !strings.Contains(lines.Text(), `"dynamicTools":[]`) {
				return 4
			}
			fmt.Println(`{"id":3,"result":{"thread":{"id":"t"},"isolatedDynamicTools":true,"modelProvider":"openai"}}`)
		case "turn/start":
			if !strings.Contains(lines.Text(), "case-42") {
				return 4
			}
			fmt.Println(`{"id":4,"result":{"turn":{"id":"turn"}}}`)
			fmt.Println(`{"method":"item/completed","params":{"threadId":"t","turnId":"turn","item":{"type":"reasoning","text":"SHOULD_NOT_LEAK"}}}`)
			fmt.Println(`{"method":"item/completed","params":{"threadId":"t","turnId":"turn","item":{"type":"agentMessage","phase":"final_answer","text":"Codex received case-42"}}}`)
			fmt.Println(`{"method":"turn/completed","params":{"threadId":"t","turn":{"id":"turn","status":"completed"}}}`)
		}
	}
	return 0
}
func TestAssistantRoomTwoCLIsAndPublicBoundary(t *testing.T) {
	f := newPublicFixture(t, nil)
	f.login(t)
	for _, action := range []string{"start", "finish", "cancel", "disconnect", "status"} {
		w := f.request(t, "POST", "/api/group-room/assistants/google", strings.NewReader(`{"action":"`+action+`"}`), nil)
		if w.Code != 404 {
			t.Fatalf("public %s: %d", action, w.Code)
		}
	}
	group := pairGroupFixture(t, f)
	installReviewFixtures(t)
	stop, e := f.ui.tasks.StartMailbox(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(stop)
	local := func(path, method string, data any) []byte {
		t.Helper()
		code, raw := f.ui.request(t, method, "/api/group-room/"+path, data)
		if code != 200 {
			t.Fatal(path, code, string(raw))
		}
		return raw
	}
	seats := []coord.Assistant{{Kind: "codex", Name: "Review", Materials: true, Web: true}, {Kind: "claude", Name: "Writer"}}
	var g coord.GroupView
	save := func() {
		raw := local("assistants", "PUT", map[string]any{"group_id": group, "assistants": seats, "confirmed": true, "revision": g.Revision, "names_revision": g.NamesRevision, "avatar_revision": g.AvatarRevision})
		if json.Unmarshal(raw, &g) != nil || len(g.Assistants) != 2 {
			t.Fatal(string(raw))
		}
		seats = g.Assistants
	}
	save()
	if w := f.request(t, "PUT", "/api/group-room/assistants", strings.NewReader("{}"), nil); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if e := json.Unmarshal(local("settings", "PUT", map[string]any{"group_id": group, "members": []string{}, "web": true, "revision": g.Revision}), &g); e != nil {
		t.Fatal(e)
	}
	body := map[string]any{"group_id": group, "revision": g.Revision, "text": "review", "request_id": "test-1", "upload": map[string]string{"name": "sample.txt", "text": "case-42"}, "recipients": []coord.Recipient{{ID: seats[0].ID, Share: true}, {ID: seats[1].ID}}}
	public := func(want int) {
		t.Helper()
		raw, _ := json.Marshal(body)
		w := f.request(t, "POST", "/api/group-room/posts", strings.NewReader(string(raw)), nil)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	public(403)
	body["confirmed"] = true
	public(403)
	seats[1].Web = true
	save()
	body["revision"] = g.Revision
	public(200)
	public(200)
	body["text"] = "same id, different content"
	public(409)
	wait := func(parent, seat, want string) coord.GroupHistory {
		t.Helper()
		var h coord.GroupHistory
		for start := time.Now(); time.Since(start) < 20*time.Second; {
			raw := local("posts?group_id="+group, "GET", nil)
			if json.Unmarshal(raw, &h) != nil || strings.Contains(string(raw), "SHOULD_NOT_LEAK") {
				t.Fatal("invalid reply")
			}
			for _, p := range h.Posts {
				if p.ID == parent && p.Progress[seat] == want {
					return h
				}
			}
			time.Sleep(time.Millisecond * 120)
		}
		t.Fatalf("want %s: %+v", want, h)
		return h
	}
	parent := "group-post-test-1"
	wait(parent, seats[0].ID, "sent")
	h := wait(parent, seats[1].ID, "sent")
	if len(h.Posts) != 3 {
		t.Fatalf("duplicate: %+v", h)
	}
	seen := map[string]string{}
	for _, p := range h.Posts[1:] {
		if p.Author == nil || p.Parent != parent || len(p.Targets) != 0 {
			t.Fatal(p)
		}
		seen[p.Author.Kind] = p.Text
	}
	if seen["codex"] != "Codex received case-42" || seen["claude"] != "Claude received text only" {
		t.Fatal(seen)
	}
	body["request_id"] = "slow"
	body["text"] = "slow-turn"
	body["recipients"] = []coord.Recipient{{ID: seats[1].ID}}
	public(200)
	wait("group-post-slow", seats[1].ID, "running")
	local("assistant-stop", "POST", map[string]any{"group_id": group, "revision": g.Revision, "parent": "group-post-slow", "seat": seats[1].ID})
	wait("group-post-slow", seats[1].ID, "stopped")
	body["request_id"] = "restart"
	public(200)
	wait("group-post-restart", seats[1].ID, "running")
	stop()
	restarted, e := f.ui.tasks.StartMailbox(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(restarted)
	wait("group-post-restart", seats[1].ID, "unknown")
	public(200)
	wait("group-post-restart", seats[1].ID, "unknown")
	body["request_id"] = "revoke"
	public(200)
	wait("group-post-revoke", seats[1].ID, "running")
	rev := g.Revision
	seats[1].Name = "Writer2"
	save()
	if g.Revision != rev || g.NamesRevision == 0 {
		t.Fatal("display changed authorization")
	}
	wait("group-post-revoke", seats[1].ID, "running")
	body["request_id"] = "next"
	public(200)
	wait("group-post-next", seats[1].ID, "queued")
	seats[1].Web = false
	save()
	wait("group-post-next", seats[1].ID, "revoked")
	wait("group-post-revoke", seats[1].ID, "revoked")
	body["revision"] = g.Revision
	body["request_id"] = "not-authorized"
	public(403)
}
