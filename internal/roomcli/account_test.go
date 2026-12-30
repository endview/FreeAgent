package roomcli

import (
	"bufio"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestDeviceAuthorization(t *testing.T) {
	const flow = `{"id":1,"result":{}}
{"id":2,"result":{"type":"chatgptDeviceCode","loginId":"one","verificationUrl":"https://auth.openai.com/codex/device","userCode":"DEMO-ONLY"}}
{"method":"account/login/completed","params":{"loginId":"one","success":true}}
`
	for _, tc := range []struct {
		name, in string
		want     error
		show     bool
	}{
		{"success", flow, nil, true},
		{"other", strings.Replace(flow, "one", "two", 1), ErrLogin, true},
		{"rejected", strings.Replace(flow, "true", "false", 1), ErrLogin, true},
		{"url", strings.Replace(flow, "auth.openai.com", "invalid.local", 1), ErrProtocol, false},
		{"bad-code", strings.Replace(flow, "DEMO-ONLY", "<invalid>", 1), ErrProtocol, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sent sink
			ch := make(chan Challenge, 1)
			w := wire{in: &sent, out: bufio.NewScanner(strings.NewReader(tc.in))}
			e := w.deviceAuth(ch)
			if !errors.Is(e, tc.want) || tc.show != (len(ch) == 1) || strings.Contains(sent.String(), "DEMO-ONLY") {
				t.Fatal("device challenge check failed", e)
			}
			if tc.show {
				(*w.cancel.Load())()
				if !strings.Contains(sent.String(), "account/login/cancel") {
					t.Fatal("missing cancellation")
				}
			}
		})
	}
}
func TestAccountScope(t *testing.T) {
	g := &Account{Root: filepath.Join(t.TempDir(), "profile"), Kind: Codex}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	g.attempt = &attempt{client: "first", id: "session", cancel: cancel, done: make(chan struct{})}
	for _, id := range []string{"other", "session"} {
		if _, e := g.Manage(ctx, ctx, "other", AccountRequest{Kind: Codex, Action: "cancel", ID: id}); e != ErrAccountExpired || ctx.Err() != nil {
			t.Fatal("cross-client cancellation")
		}
	}
	if _, e := g.Manage(ctx, ctx, "first", AccountRequest{Kind: Codex, Action: "cancel", ID: "session"}); e != nil || ctx.Err() == nil {
		t.Fatal("cancel failed")
	}
	dir := g.directory()
	if os.MkdirAll(filepath.Join(dir, "home"), 0700) != nil {
		t.Fatal("profile")
	}
	if os.WriteFile(filepath.Join(dir, "binding"), []byte("prior:"+strings.Repeat("a", 48)), 0600) != nil {
		t.Fatal("binding")
	}
	var p profile
	if g.attach(&p, "new") != ErrChanged {
		t.Fatal("binary changed")
	}
	if _, e := g.Manage(t.Context(), t.Context(), "first", AccountRequest{Kind: Codex, Action: "disconnect"}); e != nil || g.exists() {
		t.Fatal("disconnect")
	}
}

func TestInstalledAccountChallenge(t *testing.T) {
	kind := os.Getenv("FREEAGENT_TEST_ACCOUNT_CHALLENGE")
	if kind != Codex && kind != Claude {
		t.Skip("opt-in official CLI challenge only")
	}
	a := Account{Root: filepath.Join(t.TempDir(), "account"), Kind: kind}
	ctx := t.Context()
	s, err := a.Manage(ctx, ctx, "page", AccountRequest{Kind: kind, Action: "start"})
	if err != nil || s.URL == "" || s.ID == "" || s.State != "waiting" {
		t.Fatal("no official challenge", err)
	}
	if kind == Claude && runtime.GOOS == "linux" && s.CallbackPort == 0 {
		t.Error("missing CLI callback port")
	}
	if _, err = a.Manage(ctx, ctx, "page", AccountRequest{Kind: kind, Action: "cancel", ID: s.ID}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-a.attempt.done:
	case <-time.After(5 * time.Second):
		t.Fatal("CLI did not exit")
	}
	if a.exists() {
		t.Fatal("cancelled login persisted")
	}
}
