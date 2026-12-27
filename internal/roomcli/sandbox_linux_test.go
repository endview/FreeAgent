package roomcli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// Use this test binary as the ACP peer inside an actual bubblewrap process.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[0] == "/bin/agy" && os.Args[1] == "--version" {
		fmt.Println("1.6.2")
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "acp" && os.Args[0] == "/bin/agy" {
		os.Exit(sandboxPeer())
	}
	os.Exit(m.Run())
}
func sandboxPeer() int {
	google := os.Getenv("HOME") == "/profile"
	if dir, e := os.Getwd(); e != nil || dir != "/work" || (!google && os.Getenv("HOME") != "/tmp") {
		return 3
	}
	for _, path := range []string{"/bin/sh", "/root", "/home", "/mnt", "/etc/passwd", "/workspace", os.Getenv("SENTINEL_PATH")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			return 4
		}
	}
	if google {
		if os.Getenv("GEMINI_API_KEY") != "" || os.Getenv("GEMINI_HOME") != "/profile" {
			return 7
		}
		if slices.Contains(os.Args, "--login") {
			fmt.Println("https://accounts.google.com/o/oauth2/auth?redirect_uri=https%3A%2F%2Fantigravity.google%2Foauth-callback&code_challenge=challenge&code_challenge_method=S256&state=first&response_type=code&client_id=test")
			sc := bufio.NewScanner(os.Stdin)
			if !sc.Scan() || sc.Text() != "4/synthetic" {
				return 8
			}
			if os.WriteFile("/profile/fixture", []byte("signed in"), 0600) != nil {
				return 9
			}
			return 0
		}
		if _, err := os.Stat("/profile/fixture"); err != nil {
			return 10
		}
	} else if os.Getenv("GEMINI_API_KEY") != "not-a-real-key" {
		return 5
	}
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var req struct {
			Method string
			Params struct{ MethodID string }
		}
		if json.Unmarshal(sc.Bytes(), &req) != nil {
			return 1
		}
		switch req.Method {
		case "initialize":
			fmt.Println(`{"id":1,"result":{"agentInfo":{"name":"Antigravity ACP Server"},"protocolVersion":1,"authMethods":[{"id":"gemini-api-key"}]}}`)
		case "authenticate":
			if google {
				return 6
			}
			if req.Params.MethodID != "gemini-api-key" {
				return 2
			}
			fmt.Println(`{"id":4,"result":{}}`)
		case "session/new":
			fmt.Println(`{"id":2,"result":{"sessionId":"opaque"}}`)
		case "session/prompt":
			fmt.Println(`{"method":"session/update","params":{"sessionId":"opaque","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"sandbox-ok"}}}}`)
			fmt.Println(`{"id":3,"result":{"stopReason":"end_turn"}}`)
		default:
			return 1
		}
	}
	return 0
}

func TestGoogleSandboxLifecycle(t *testing.T) {
	if os.Getenv("FREEAGENT_TEST_GOOGLE_PEER") != "1" {
		t.Skip("requires isolated fake /bin/agy")
	}
	ctx := t.Context()
	root := filepath.Join(t.TempDir(), "google")
	login := func() Driver {
		g := &Google{Root: root}
		state, err := g.Manage(ctx, ctx, "page", GoogleRequest{Action: "start"})
		if err != nil {
			t.Fatal(err)
		}
		state, err = g.Manage(ctx, ctx, "page", GoogleRequest{Action: "finish", ID: state.ID, Code: googleCallback + "?state=first&code=4%2Fsynthetic"})
		if err != nil || !state.Connected {
			t.Fatal(err)
		}
		return Driver{Google: &Google{Root: root}}
	}
	d := login()
	pin := d.Probe(ctx, Antigravity)
	if !pin.Ready || !pin.Connected {
		t.Fatal(pin.Reason)
	}
	if text, e := d.Run(ctx, Antigravity, pin.Fingerprint, "test"); e != nil || text != "sandbox-ok" {
		t.Fatal("resume", e)
	}
	if _, e := d.Google.Manage(ctx, ctx, "page", GoogleRequest{Action: "disconnect"}); e != nil {
		t.Fatal(e)
	}
	if _, e := d.Run(ctx, Antigravity, pin.Fingerprint, "test"); e != ErrGoogleMissing {
		t.Fatal("fell back to api key", e)
	}
	d = login()
	if _, e := d.Run(ctx, Antigravity, pin.Fingerprint, "test"); e != ErrChanged {
		t.Fatal("stale pin", e)
	}
}

func TestACPSandbox(t *testing.T) {
	path := os.Getenv("FREEAGENT_TEST_BWRAP")
	if !filepath.IsAbs(path) {
		t.Skip("opt in with absolute path to bubblewrap")
	}
	bin, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	p := profile{kind: Antigravity, path: bin, dir: t.TempDir(), env: []string{"SENTINEL_PATH=" + bin, "GEMINI_API_KEY=not-a-real-key"}}
	var text string
	if e := p.runSandbox(ctx, path, "synthetic", &text); e != nil || text != "sandbox-ok" {
		t.Fatal(e, text)
	}
}
