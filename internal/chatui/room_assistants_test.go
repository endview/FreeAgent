package chatui

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/harness"
	"github.com/endview/freeagent/internal/roomcli"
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
	t.Setenv("CODEX_HOME", t.TempDir())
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
		if os.Args[1] == "auth" {
			if os.Getenv("ANTHROPIC_API_KEY") != "" {
				return 4
			}
			switch os.Args[2] {
			case "login":
				if os.Args[3] != "--claudeai" {
					return 5
				}
				fmt.Println("https://claude.ai/oauth/authorize?fixture")
				time.Sleep(200 * time.Millisecond)
				return 0
			case "status":
				fmt.Println(`{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty","email":"private-fixture@example.invalid","subscriptionType":"pro"}`)
				return 0
			}
		}
		if os.Args[1] == "--help" {
			if os.Getenv("ANTHROPIC_API_KEY") != "" {
				return 2
			}
			fmt.Println("--bare --safe-mode --tools --disallowedTools --strict-mcp-config --no-session-persistence --disable-slash-commands")
			return 0
		}
		argv := strings.Join(os.Args, " ")
		search := strings.Contains(argv, "--tools WebSearch --disallowedTools mcp__*") && strings.Contains(argv, "--allowedTools WebSearch") && strings.Contains(argv, "--permission-mode dontAsk")
		if !search && !strings.Contains(argv, "--tools  --disallowedTools mcp__*") || strings.Contains(argv, "case-42") {
			return 3
		}
		input, _ := io.ReadAll(os.Stdin)
		personal := strings.Contains(strings.Join(os.Args, " "), "--safe-mode")
		if personal && (os.Getenv("ANTHROPIC_API_KEY") != "" || !strings.Contains(strings.Join(os.Args, " "), "--permission-mode dontAsk")) {
			return 4
		}
		if !personal && os.Getenv("ANTHROPIC_API_KEY") != "fixture-only-no-real-key" {
			return 5
		}
		if strings.Contains(string(input), "slow-turn") {
			time.Sleep(30 * time.Second)
		}
		if strings.Contains(string(input), "unshared-attachment-body") || strings.Contains(string(input), "以下是用户选定的参考资料") && strings.Contains(string(input), "case-42") {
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
		case "account/login/start":
			if !strings.Contains(lines.Text(), "chatgptDeviceCode") {
				return 6
			}
			fmt.Println(`{"id":2,"result":{"type":"chatgptDeviceCode","loginId":"internal","verificationUrl":"https://auth.openai.com/codex/device","userCode":"DEMO-ONLY"}}`)
			time.Sleep(200 * time.Millisecond)
			fmt.Println(`{"method":"account/login/completed","params":{"loginId":"internal","success":true}}`)
		case "initialize":
			fmt.Println(`{"id":1,"result":{}}`)
		case "account/read":
			fmt.Println(`{"id":2,"result":{"userId":"fixture","account":{"type":"chatgpt"}}}`)
		case "thread/start":
			if !strings.Contains(lines.Text(), `"dynamicTools":[]`) {
				return 4
			}
			fmt.Println(`{"id":3,"result":{"thread":{"id":"t"},"isolatedDynamicTools":true,"modelProvider":"openai"}}`)
		case "model/list":
			fmt.Printf("{\"id\":%d,\"result\":{\"data\":[{\"id\":\"gpt-test\",\"model\":\"gpt-test\",\"supportedReasoningEfforts\":[{\"reasoningEffort\":\"high\"}]}]}}\n", req.ID)
		case "turn/start":
			if strings.Contains(lines.Text(), "gpt-test") && !strings.Contains(lines.Text(), `"effort":"high"`) {
				return 7
			}
			if !strings.Contains(lines.Text(), "case-42") {
				return 4
			}
			fmt.Println(`{"id":4,"result":{"turn":{"id":"turn"}}}`)
			if strings.Contains(strings.Join(os.Args, " "), "features.image_generation=true") {
				if !strings.Contains(lines.Text(), "生图验收") || !strings.Contains(strings.Join(os.Args, " "), `web_search="disabled"`) {
					return 15
				}
				im := image.NewRGBA(image.Rect(0, 0, 512, 320))
				for y := range 320 {
					for x := range 512 {
						im.SetRGBA(x, y, color.RGBA{uint8(x / 2), uint8(60 + y/2), 150, 255})
					}
				}
				var buf bytes.Buffer
				if png.Encode(&buf, im) != nil {
					return 16
				}
				fmt.Printf(`{"method":"item/completed","params":{"threadId":"t","turnId":"turn","item":{"type":"imageGeneration","status":"completed","result":"%s"}}}`+"\n", base64.StdEncoding.EncodeToString(buf.Bytes()))
				fmt.Println(`{"method":"turn/completed","params":{"threadId":"t","turn":{"id":"turn","status":"completed"}}}`)
				continue
			}
			fmt.Println(`{"method":"item/completed","params":{"threadId":"t","turnId":"turn","item":{"type":"reasoning","text":"SHOULD_NOT_LEAK"}}}`)
			answer := "Codex received case-42"
			if strings.Contains(lines.Text(), "本条讨论消息：\\nnative-test") {
				if !strings.Contains(strings.Join(os.Args, " "), `web_search="live"`) {
					return 13
				}
				fmt.Println(`{"method":"item/completed","params":{"threadId":"t","turnId":"turn","item":{"type":"webSearch"}}}`)
				answer = "已核对官方资料：[Codex CLI](https://developers.openai.com/codex/cli/)"
			}
			if strings.Contains(lines.Text(), "work-bridge") {
				if !strings.Contains(lines.Text(), "file_read") || strings.Contains(lines.Text(), "control_propose") {
					return 10
				}
				answer = `{"tool":"file_read","arguments":{"path":"report.txt"}}`
				if strings.Contains(lines.Text(), "read-verified") {
					answer = "work-result-verified"
				}
			}
			msg, _ := json.Marshal(answer)
			fmt.Printf(`{"method":"item/completed","params":{"threadId":"t","turnId":"turn","item":{"type":"agentMessage","phase":"final_answer","text":%s}}}`+"\n", msg)
			fmt.Println(`{"method":"turn/completed","params":{"threadId":"t","turn":{"id":"turn","status":"completed"}}}`)
		}
	}
	return 0
}
func TestRoomWorkApproval(t *testing.T) {
	t.Run("local", func(t *testing.T) { checkRoomWorkApproval(t, false, false) })
	t.Run("web", func(t *testing.T) { checkRoomWorkApproval(t, true, false) })
	t.Run("pause", func(t *testing.T) { checkRoomWorkApproval(t, true, true) })
}

func checkRoomWorkApproval(t *testing.T, remote, pause bool) {
	f := newPublicFixture(t, nil)
	f.login(t)
	pairGroupFixture(t, f)
	installReviewFixtures(t)
	ui := f.ui
	if err := os.WriteFile(filepath.Join(ui.work, "report.txt"), []byte("read-verified"), 0600); err != nil {
		t.Fatal(err)
	}
	headers := map[string]string{"X-FreeAgent-Client": "room-browser"}
	code := f.request(t, "PUT", "/api/group-room/admin/assistants", strings.NewReader(`{"confirmed":true,"web":true,"assistants":[{"kind":"codex","name":"Review","web":true,"options":{"work":true}}]}`), headers)
	if code.Code != 200 {
		t.Fatal("save", code.Code, code.Body.String())
	}
	var g coord.GroupView
	if json.Unmarshal(code.Body.Bytes(), &g) != nil || len(g.Assistants) != 1 {
		t.Fatal("no seat")
	}
	chat := ui.create(t)
	request := func(t *testing.T, method, path string, data any) (int, []byte) {
		if !remote {
			return ui.request(t, method, path, data)
		}
		w := f.request(t, method, path, strings.NewReader(string(mustJSONTest(data))), headers)
		return w.Code, w.Body.Bytes()
	}
	q := harness.RoomWorkRequest{Group: g.GroupID, Revision: g.Revision, Chat: chat, Key: "work-1", Prompt: "work-bridge case-42", Seat: g.Assistants[0].ID}
	if code, _ := request(t, "POST", "/api/group-room/work", q); code == 202 {
		t.Fatal("missing consent")
	}
	q.Confirmed = true
	q.Revision++
	if code, _ := request(t, "POST", "/api/group-room/work", q); code == 202 {
		t.Fatal("stale work")
	}
	q.Revision--
	if code, body := request(t, "POST", "/api/group-room/work", q); code != 202 {
		t.Fatalf("start %d %s", code, body)
	}
	v := ui.settled(t, chat)
	if len(v.Turns) != 1 || v.Turns[0].State != "awaiting_approval" || strings.Contains(string(mustJSONTest(v)), "read-verified") {
		t.Fatalf("before approval %+v", v.Turns)
	}
	n, raw := request(t, "POST", "/api/chats/"+chat+"/preview", map[string]any{})
	var confirmation harness.Confirmation
	if n != 200 || json.Unmarshal(raw, &confirmation) != nil || !strings.Contains(confirmation.Preview, "Review") {
		t.Fatalf("preview %d %s", n, raw)
	}
	if pause {
		if _, e := ui.tasks.GroupRoom(t.Context(), "pause", harness.GroupRoomRequest{GroupID: g.GroupID, Revision: g.Revision, Paused: true}); e != nil {
			t.Fatal(e)
		}
	}
	n, raw = request(t, "POST", "/api/chats/"+chat+"/confirm", map[string]any{"confirmation": confirmation, "approved": true})
	if pause {
		v = ui.settled(t, chat)
		if strings.Contains(string(mustJSONTest(v)), "read-verified") || v.Turns[0].State == "completed" {
			t.Fatal("approval ignored room pause")
		}
		return
	}
	if n != 202 {
		t.Fatalf("approval %d %s", n, raw)
	}
	v = ui.settled(t, chat)
	if v.Turns[0].State != "completed" || !strings.Contains(string(mustJSONTest(v)), "work-result-verified") {
		t.Fatalf("after approval %+v", v.Turns)
	}
	n, raw = ui.request(t, "GET", "/api/group-room/posts?group_id="+g.GroupID, nil)
	if n != 200 || strings.Contains(string(raw), "work-result-verified") {
		t.Fatal("room privacy", n)
	}
}

func TestRoomAdministratorFirstAssistant(t *testing.T) {
	f := newPublicFixture(t, nil)
	path := "/api/group-room/admin/assistants"
	headers := map[string]string{"X-FreeAgent-Client": "room-browser"}
	if w := f.request(t, "POST", path, strings.NewReader(`{"kind":"codex"}`), headers); w.Code != 401 {
		t.Fatal(w.Code)
	}
	f.login(t)
	group := pairGroupFixture(t, f)
	installReviewFixtures(t)
	stop, err := f.ui.tasks.StartMailbox(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	if w := f.request(t, "POST", path, strings.NewReader(`{"kind":"codex"}`), map[string]string{"X-FreeAgent-Client": "room-browser", "X-FreeAgent-CSRF": ""}); w.Code != 403 {
		t.Fatal("CSRF", w.Code)
	}
	for _, kind := range []string{"codex", "claude"} {
		w := f.request(t, "POST", path, strings.NewReader(`{"kind":"`+kind+`"}`), headers)
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"ready":true`) {
			t.Fatal("probe", kind, w.Code)
		}
	}
	save := func(web bool) int {
		raw, _ := json.Marshal(map[string]any{"confirmed": true, "web": web, "assistants": []coord.Assistant{{Kind: "codex", Name: "Review", Web: true}}})
		return f.request(t, "PUT", path, strings.NewReader(string(raw)), headers).Code
	}
	if save(false) == 200 {
		t.Fatal("implicit room publication")
	}
	if code := save(true); code != 200 {
		t.Fatal("create", code)
	}
	w := f.request(t, "GET", "/api/group-room", nil, nil)
	var g coord.GroupView
	if json.Unmarshal(w.Body.Bytes(), &g) != nil || g.GroupID != group || !g.Web || len(g.Assistants) != 1 || g.Assistants[0].Paused || len(g.Paired) != 0 {
		t.Fatal("unusable first room", w.Code)
	}
	if save(true) == 200 {
		t.Fatal("stale replay")
	}
	renewPath := path + "/reauthorize"
	req := map[string]any{"group_id": group, "revision": g.Revision, "seat": g.Assistants[0].ID}
	renew := func(method string, want int) harness.AssistantRenewResult {
		t.Helper()
		raw, _ := json.Marshal(req)
		w := f.request(t, method, renewPath, strings.NewReader(string(raw)), headers)
		if w.Code != want || strings.Contains(w.Body.String(), "Fingerprint") {
			t.Fatal("renew", w.Code)
		}
		var result harness.AssistantRenewResult
		if want == 200 && json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatal("bad response")
		}
		return result
	}
	if w := f.request(t, "POST", "/api/group-room/assistants/reauthorize", strings.NewReader("{}"), headers); w.Code != 404 {
		t.Fatal("public local route", w.Code)
	}
	p := renew("POST", 200)
	installReviewFixtures(t)
	req["confirmed"], req["preview"] = true, p.Preview
	renew("PUT", 409)
	delete(req, "confirmed")
	delete(req, "preview")
	p = renew("POST", 200)
	if !p.Changed || p.Preview == "" {
		t.Fatal("missing binary change")
	}
	req["confirmed"], req["preview"] = true, p.Preview
	renew("PUT", 200)
	w = f.request(t, "GET", "/api/group-room", nil, nil)
	var after coord.GroupView
	if json.Unmarshal(w.Body.Bytes(), &after) != nil || len(after.Assistants) != 1 || after.Assistants[0] != g.Assistants[0] || after.Revision != g.Revision {
		t.Fatal("changed roster")
	}
}

func TestAssistantRoomTwoCLIsAndPublicBoundary(t *testing.T) {
	f := newPublicFixture(t, nil)
	f.login(t)
	for _, action := range []string{"status", "start", "poll", "cancel", "disconnect"} {
		w := f.request(t, "POST", "/api/group-room/assistants/account", strings.NewReader(`{"kind":"codex","action":"`+action+`"}`), nil)
		if w.Code != 404 {
			t.Fatalf("public account %s: %d", action, w.Code)
		}
	}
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

func TestAssistantPersonalBindings(t *testing.T) {
	f := newPublicFixture(t, nil)
	group := pairGroupFixture(t, f)
	installReviewFixtures(t)
	tasks := f.ui.tasks
	ctx := t.Context()
	manage := func(kind, action, id string) roomcli.Challenge {
		t.Helper()
		v, err := tasks.AssistantLogin(ctx, ctx, "owner-page", roomcli.AccountRequest{Action: action, Kind: kind, ID: id})
		if err != nil {
			t.Fatal(kind, action, err)
		}
		return v
	}
	signIn := func(kind string) {
		s := manage(kind, "start", "")
		for limit := time.Now().Add(10 * time.Second); s.State == "waiting" && time.Now().Before(limit); {
			time.Sleep(100 * time.Millisecond)
			if manage(kind, "poll", s.ID).State == "saved" {
				return
			}
		}
		if s.State != "saved" {
			t.Fatal("login timeout")
		}
	}
	signIn("codex")
	signIn("claude")
	start, err := tasks.StartMailbox(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(start)
	seats := []coord.Assistant{{Name: "Writer", Kind: "claude", Web: true}, {Name: "Review", Kind: "codex"}}
	save := func(rev int64, want int) coord.GroupView {
		t.Helper()
		code, raw := f.ui.request(t, "PUT", "/api/group-room/assistants", map[string]any{"revision": rev, "group_id": group, "assistants": seats, "cli_accounts": map[string]bool{"codex": true, "claude": true}, "confirmed": true})
		if code != want || strings.Contains(string(raw), "private-fixture") {
			t.Fatal("save", code)
		}
		var v coord.GroupView
		if want == 200 && json.Unmarshal(raw, &v) != nil {
			t.Fatal("group")
		}
		return v
	}
	save(0, 403)
	seats[0].Web = false
	g := save(0, 200)
	seats = g.Assistants
	seats[1].Web = true
	save(g.Revision, 403)
	seats[1].Web = false
	send := func(id, expected string) {
		code, _ := f.ui.request(t, "POST", "/api/group-room/posts", map[string]any{"group_id": group, "request_id": id, "text": "hello", "revision": g.Revision, "recipients": []coord.Recipient{{ID: seats[0].ID}}, "confirmed": true})
		if code != 200 {
			t.Fatal("send", code)
		}
		for limit := time.Now().Add(12 * time.Second); time.Now().Before(limit); {
			_, raw := f.ui.request(t, "GET", "/api/group-room/posts?group_id="+group, nil)
			var h coord.GroupHistory
			if json.Unmarshal(raw, &h) != nil || strings.Contains(string(raw), "private-fixture") {
				t.Fatal("bad history")
			}
			for _, p := range h.Posts {
				if p.ID == "group-post-"+id && p.Progress[seats[0].ID] == expected {
					return
				}
			}
			time.Sleep(120 * time.Millisecond)
		}
		t.Fatal("missing", expected)
	}
	send("first", "sent")
	installReviewFixtures(t)
	send("upgraded", "authorization_changed")
	q := harness.AssistantRenewRequest{Group: group, Seat: seats[0].ID, Revision: g.Revision}
	p, err := tasks.RenewAssistant(ctx, "owner-page", q)
	if err != nil || !p.Changed || p.Preview == "" || p.Login != "claude" {
		t.Fatal("missing preview", err)
	}
	q.Confirmed, q.Preview = true, p.Preview
	if _, err = tasks.RenewAssistant(ctx, "other-page", q); err == nil {
		t.Fatal("cross-page confirmation")
	}
	if _, err = tasks.RenewAssistant(ctx, "owner-page", q); err != nil {
		t.Fatal(err)
	}
	if _, err = tasks.RenewAssistant(ctx, "owner-page", q); err == nil {
		t.Fatal("replay")
	}
	send("renewed", "sent")
	manage("claude", "disconnect", "")
	signIn("claude")
	send("stale", "authorization_changed")
	manage("claude", "disconnect", "")
	manage("codex", "disconnect", "")
}
