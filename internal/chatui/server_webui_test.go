package chatui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/endview/freeagent/internal/publicweb"
)

func TestInstalledWebUI(t *testing.T) {
	ui := setupUI(t, nil)
	if err := ui.server.ConfigureWebUI("on"); err == nil {
		t.Fatal("accepted missing account")
	}
	const password = "only-a-fixture-for-webui"
	if _, e := publicweb.InitAccount(ui.data, "admin", []byte(password)); e != nil {
		t.Fatal(e)
	}
	if e := ui.server.ConfigureWebUI("on"); e != nil {
		t.Fatal(e)
	}
	var token, detect, csrf string
	request := func(method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "http://127.0.0.1:18765/"+path, strings.NewReader(body))
		req.Header.Set("Origin", "http://127.0.0.1:18765")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-FreeAgent-WebUI", "1")
		req.Header.Set(webSession, token)
		req.Header.Set(webChallenge, detect)
		req.Header.Set("X-FreeAgent-CSRF", csrf)
		w := httptest.NewRecorder()
		ui.server.ServeHTTP(w, req)
		if w.Code != want || w.Header().Get("Set-Cookie") != "" || strings.Contains(w.Body.String(), ui.server.token) {
			t.Fatalf("unexpected response %s: %d", path, w.Code)
		}
		return w
	}
	if !strings.Contains(request("GET", "", "", 200).Body.String(), "freeagent-webui") {
		t.Fatal("missing login marker")
	}
	request("GET", "api/settings", "", 401)
	detect = request("GET", "api/public/session", "", 200).Header().Get(webChallenge)
	request("POST", "api/public/login", `{"username":"admin","password":"wrong"}`, 401)
	detect = request("GET", "api/public/session", "", 200).Header().Get(webChallenge)
	reply := request("POST", "api/public/login", `{"username":"admin","password":"`+password+`"}`, 200)
	token = reply.Header().Get(webSession)
	var view struct{ CSRF string }
	if json.Unmarshal(reply.Body.Bytes(), &view) != nil || view.CSRF == "" || token == "" || token == ui.server.token {
		t.Fatal("no session")
	}
	request("POST", "api/connect", "{}", 403)
	csrf = view.CSRF
	request("POST", "api/connect", "{}", 200)
	request("GET", "api/settings", "", 200)
	request("POST", "api/attach/handoff", "{}", 404)
	request("POST", "api/group-room/assistants/account", "{}", 404)
	request("POST", "api/public/logout", "{}", 200)
	request("GET", "api/settings", "", 401)
}

func TestDisabledWebUI(t *testing.T) {
	ui := setupUI(t, nil)
	if e := ui.server.ConfigureWebUI("off"); e != nil {
		t.Fatal(e)
	}
	for _, path := range []string{"/", "/index.html", "/assets/app.js", "/api/public/session"} {
		r := httptest.NewRequest("GET", ui.http.URL+path, nil)
		r.Header.Set("X-FreeAgent-WebUI", "1")
		w := httptest.NewRecorder()
		ui.server.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound {
			t.Fatal(path, w.Code)
		}
	}
	if code, _ := ui.request(t, "GET", "/api/settings", nil); code != 200 {
		t.Fatal(code)
	}
}

func TestInstalledWebUIBrowser(t *testing.T) {
	if os.Getenv("FREEAGENT_PUBLIC_SEARCH_BROWSER") != "1" {
		t.Skip("requires Chrome and Playwright")
	}
	ui := setupUI(t, nil)
	if _, e := publicweb.InitAccount(ui.data, "admin", []byte("only-a-fixture-for-webui")); e != nil {
		t.Fatal(e)
	}
	if e := ui.server.ConfigureWebUI("on"); e != nil {
		t.Fatal(e)
	}
	command := exec.CommandContext(t.Context(), "node", "scripts/browser-server-install.cjs")
	command.Env = append(os.Environ(), "FREEAGENT_TEST_LOCAL_ORIGIN="+ui.http.URL)
	if output, e := command.CombinedOutput(); e != nil {
		t.Fatalf("browser: %v %s", e, output)
	}
}
