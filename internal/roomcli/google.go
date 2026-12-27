package roomcli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	ErrGoogleBusy    = errors.New("Google 登录或助手正在使用，请稍后重试")
	ErrGoogleMissing = errors.New("请先登录 Google 个人账号")
	ErrGoogleExpired = errors.New("登录已结束，请重新登录")
	ErrGoogleCode    = errors.New("授权码无效或与本次登录不匹配")
	ErrGoogleProfile = errors.New("Google 登录目录不可用，请检查私有目录权限")
)

// The CLI owns its credentials. A profile lives outside the Core database and
// never shares HOME with an interactive CLI, an API-key seat or another Core.
type Google struct {
	Root    string
	use     sync.Mutex
	mu      sync.Mutex
	pending *googleAttempt
}
type googleAttempt struct {
	id, client string
	cancel     context.CancelFunc
	link       chan string
	input      chan string
	done       chan error
	submitted  bool
}
type GoogleRequest struct {
	Action string `json:"action"`
	ID     string `json:"id,omitempty"`
	Code   string `json:"code,omitempty"`
}
type GoogleResult struct {
	ID        string `json:"id,omitempty"`
	URL       string `json:"url,omitempty"`
	Connected bool   `json:"connected,omitempty"`
}

func privateDir(path string) bool {
	fi, e := os.Lstat(path)
	return e == nil && fi.IsDir() && fi.Mode().Perm()&0077 == 0
}
func (g *Google) connected() bool {
	_, err := os.Lstat(filepath.Join(g.Root, "active"))
	return err == nil
}
func (g *Google) active() (string, string, error) {
	if !g.connected() {
		return "", "", ErrGoogleMissing
	}
	active := filepath.Join(g.Root, "active")
	home := filepath.Join(active, "home")
	if !privateDir(g.Root) || !privateDir(active) || !privateDir(home) {
		return "", "", ErrGoogleProfile
	}
	marker, e := os.ReadFile(filepath.Join(active, "generation"))
	if e != nil || len(marker) != 64 {
		return "", "", ErrGoogleProfile
	}
	return string(marker), home, nil
}

func (g *Google) Manage(owner, ctx context.Context, client string, q GoogleRequest) (GoogleResult, error) {
	var result GoogleResult
	if client == "" || len(client) > 128 || !filepath.IsAbs(g.Root) || g.Root == filepath.Dir(g.Root) {
		return result, ErrUnsafe
	}
	switch q.Action {
	case "status":
		result.Connected = g.connected()
		return result, nil
	case "disconnect":
		if !g.use.TryLock() {
			return result, ErrGoogleBusy
		}
		defer g.use.Unlock()
		if !g.connected() {
			return result, nil
		}
		if !privateDir(g.Root) || os.RemoveAll(filepath.Join(g.Root, "active")) != nil {
			return result, ErrGoogleProfile
		}
		return result, nil
	case "start":
		if !g.use.TryLock() {
			return result, ErrGoogleBusy
		}
		if g.connected() {
			g.use.Unlock()
			return result, ErrGoogleBusy
		}
		lifetime, cancel := context.WithTimeout(owner, 5*time.Minute)
		var nonce [32]byte
		rand.Read(nonce[:])
		a := &googleAttempt{id: hex.EncodeToString(nonce[:]), client: client, cancel: cancel, link: make(chan string, 1), input: make(chan string, 1), done: make(chan error, 1)}
		g.mu.Lock()
		g.pending = a
		g.mu.Unlock()
		go func() {
			err := g.signIn(lifetime, a.id)
			cancel()
			g.mu.Lock()
			g.pending = nil
			g.mu.Unlock()
			g.use.Unlock()
			a.done <- err
		}()
		select {
		case link := <-a.link:
			return GoogleResult{ID: a.id, URL: link}, nil
		case err := <-a.done:
			return result, err
		case <-ctx.Done():
			cancel()
			return result, ErrGoogleExpired
		case <-time.After(15 * time.Second):
			cancel()
			return result, ErrStart
		}
	case "finish", "cancel":
		g.mu.Lock()
		a := g.pending
		if a == nil || a.client != client || a.id != q.ID || a.submitted {
			g.mu.Unlock()
			return result, ErrGoogleExpired
		}
		a.submitted = true
		g.mu.Unlock()
		if q.Action == "cancel" {
			a.cancel()
			return result, nil
		}
		a.input <- strings.TrimSpace(q.Code)
		select {
		case err := <-a.done:
			return GoogleResult{Connected: err == nil}, err
		case <-ctx.Done():
			a.cancel()
			return result, ErrGoogleExpired
		case <-time.After(45 * time.Second):
			a.cancel()
			return result, ErrGoogleExpired
		}
	}
	return result, ErrUnsafe
}

func (g *Google) signIn(ctx context.Context, id string) error {
	p, cleanup, e := resolve(Antigravity)
	if e != nil {
		return e
	}
	defer cleanup()
	if _, e = p.version(ctx); e != nil {
		return e
	}
	if os.MkdirAll(g.Root, 0700) != nil || !privateDir(g.Root) {
		return ErrGoogleProfile
	}
	staging, e := os.MkdirTemp(g.Root, "login-")
	if e != nil {
		return ErrGoogleProfile
	}
	defer os.RemoveAll(staging)
	p.googleHome = filepath.Join(staging, "home")
	if os.Mkdir(p.googleHome, 0700) != nil {
		return ErrGoogleProfile
	}
	p.google, p.login = g, true
	var unused string
	if e := p.antigravity(ctx, "", &unused); e != nil {
		return e
	}
	// Prove a fresh worker can reopen the cached session without an API key.
	p.login = false
	if e := p.antigravity(ctx, "", &unused); e != nil {
		return ErrLogin
	}
	if ctx.Err() != nil {
		return ErrGoogleExpired
	}
	if os.WriteFile(filepath.Join(staging, "generation"), []byte(id), 0600) != nil || os.Rename(staging, filepath.Join(g.Root, "active")) != nil {
		return ErrGoogleProfile
	}
	return nil
}

const googleCallback = "https://antigravity.google/oauth-callback"

func googleLink(link string) string {
	u, e := url.Parse(link)
	if e != nil || u.Scheme != "https" || u.Host != "accounts.google.com" || u.User != nil || u.Path != "/o/oauth2/auth" || u.Fragment != "" {
		return ""
	}
	q, e := url.ParseQuery(u.RawQuery)
	if e != nil {
		return ""
	}
	for _, k := range []string{"state", "redirect_uri", "code_challenge", "code_challenge_method", "response_type", "client_id"} {
		if len(q[k]) != 1 || q.Get(k) == "" {
			return ""
		}
	}
	if q.Get("redirect_uri") != googleCallback || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" {
		return ""
	}
	return q.Get("state")
}

func googleCode(raw, state string) string {
	if len(raw) > 4096 || strings.ContainsAny(raw, "\r\n\t ") {
		return ""
	}
	if strings.HasPrefix(raw, googleCallback+"?") {
		u, e := url.Parse(raw)
		if e != nil || u.Fragment != "" {
			return ""
		}
		q, e := url.ParseQuery(u.RawQuery)
		if e != nil || len(q["state"]) != 1 || q.Get("state") != state || len(q["code"]) != 1 || q.Has("error") {
			return ""
		}
		raw = q.Get("code")
	}
	if len(raw) < 8 || len(raw) > 2048 {
		return ""
	}
	for _, r := range raw {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._~-", r)) {
			return ""
		}
	}
	return raw
}

func (g *Google) loginPrompt(ctx context.Context, w *wire) error {
	g.mu.Lock()
	a := g.pending
	g.mu.Unlock()
	for w.out.Scan() {
		link := strings.TrimSpace(w.out.Text())
		state := googleLink(link)
		if state == "" {
			continue
		}
		a.link <- link
		select {
		case <-ctx.Done():
			return ErrGoogleExpired
		case raw := <-a.input:
			code := googleCode(raw, state)
			if code == "" {
				return ErrGoogleCode
			}
			if _, err := io.WriteString(w.in, code+"\n"); err != nil {
				return ErrLogin
			}
			_ = w.in.Close()
			for w.out.Scan() {
			} // Never forward CLI diagnostics or account data.
			if w.out.Err() != nil {
				return ErrLogin
			}
			return nil
		}
	}
	return ErrLogin
}
