package roomcli

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGoogleCallback(t *testing.T) {
	const link = "https://accounts.google.com/o/oauth2/auth?code_challenge=challenge&redirect_uri=https%3A%2F%2Fantigravity.google%2Foauth-callback&code_challenge_method=S256&state=first&response_type=code&client_id=abc"
	if googleLink(link) != "first" {
		t.Fatal("valid CLI URL rejected")
	}
	for _, l := range []string{link + "&state=other", strings.Replace(link, "accounts.google.com", "elsewhere.invalid", 1), strings.Replace(link, "S256", "none", 1), strings.Replace(link, "antigravity.google", "other.invalid", 1)} {
		if googleLink(l) != "" {
			t.Fatal("unexpected redirect allowed")
		}
	}
	valid := googleCallback + "?state=first&code=4%2Fsynthetic"
	if googleCode(valid, "first") != "4/synthetic" || googleCode("4/synthetic", "first") != "4/synthetic" {
		t.Fatal("callback")
	}
	for _, s := range []string{valid + "&state=second", valid + "&code=second", valid + "&error=denied", strings.Replace(valid, "first", "second", 1), "answer\ncommand", "https://other.invalid/?code=anything"} {
		if googleCode(s, "first") != "" {
			t.Fatal("accepted invalid callback")
		}
	}
}

func TestGoogleCachedLoginDoesNotRequestAPIKey(t *testing.T) {
	const hello = `{"id":1,"result":{"agentInfo":{"name":"Antigravity ACP Server"},"protocolVersion":1,"authMethods":[{"id":"oauth-personal"},{"id":"gemini-api-key"}]}}
`
	for _, tc := range []struct {
		response string
		want     error
	}{
		{`{"id":2,"result":{"sessionId":"fresh"}}`, nil},
		{`{"id":2,"error":{"code":-32000}}`, ErrLogin},
	} {
		var sent sink
		w := wire{in: &sent, out: bufio.NewScanner(strings.NewReader(hello + tc.response))}
		if _, e := w.acp("", "/work", "antigravity", ""); !errors.Is(e, tc.want) || strings.Contains(sent.String(), "authenticate") || strings.Contains(sent.String(), "session/prompt") {
			t.Fatal("implicit login or model call")
		}
	}
}

func TestInstalledGoogleLogin(t *testing.T) {
	if os.Getenv("FREEAGENT_TEST_GOOGLE_LOGIN") != "1" {
		t.Skip("real CLI, isolated home and no network required")
	}
	g := &Google{Root: filepath.Join(t.TempDir(), "dedicated")}
	ctx := t.Context()
	for _, action := range []string{"cancel", "finish"} {
		var a GoogleResult
		var e error
		for start := time.Now(); time.Since(start) < 6*time.Second; {
			a, e = g.Manage(ctx, ctx, "local", GoogleRequest{Action: "start"})
			if e != ErrGoogleBusy {
				break
			}
			time.Sleep(30 * time.Millisecond)
		}
		if e != nil || googleLink(a.URL) == "" || a.ID == "" {
			t.Fatal("real CLI login start", e)
		}
		req := GoogleRequest{Action: action, ID: a.ID, Code: "4/synthetic-for-offline-test"}
		if _, err := g.Manage(ctx, ctx, "other", req); err != ErrGoogleExpired {
			t.Fatal("another window accepted")
		}
		_, e = g.Manage(ctx, ctx, "local", req)
		if action == "cancel" && e != nil || action == "finish" && e == nil || g.connected() {
			t.Fatal("false authentication", action, e)
		}
		if _, e = g.Manage(ctx, ctx, "local", req); e != ErrGoogleExpired {
			t.Fatal("replay")
		}
	}
}
