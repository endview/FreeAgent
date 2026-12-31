package roomcli

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	ErrAccountBusy    = errors.New("该助手正在使用或登录中")
	ErrAccountExpired = errors.New("登录已结束，请重新发起")
	ErrAccountLogin   = errors.New("官方 CLI 未确认登录，请检查账号授权和网络")
	ErrProfile        = errors.New("助手的本机登录目录不可用")
	deviceCode        = regexp.MustCompile(`^[A-Z0-9]{3,6}-[A-Z0-9]{3,6}$`)
)

type Account struct {
	Kind, Root string
	use        sync.Mutex
	mu         sync.Mutex
	attempt    *attempt
}

type AccountRequest struct {
	Kind   string `json:"kind"`
	Action string `json:"action"`
	ID     string `json:"id,omitempty"`
}
type Challenge struct {
	CallbackPort int    `json:"callback_port,omitempty"`
	ID           string `json:"id,omitempty"`
	URL          string `json:"url,omitempty"`
	UserCode     string `json:"user_code,omitempty"`
	State        string `json:"state"`
}
type attempt struct {
	client, id string
	ready      chan Challenge
	cancel     context.CancelFunc
	done       chan struct{}
	err        error
}

func (a *Account) Manage(owner, ctx context.Context, client string, q AccountRequest) (Challenge, error) {
	var zero Challenge
	if client == "" || len(client) > 128 || q.Kind != a.Kind || a.Kind != Codex && a.Kind != Claude || !filepath.IsAbs(a.Root) || filepath.Dir(a.Root) == a.Root {
		return zero, ErrUnsafe
	}
	switch q.Action {
	case "status":
		if a.exists() {
			return Challenge{State: "saved"}, nil
		}
		return Challenge{State: "absent"}, nil
	case "start":
		if !a.use.TryLock() {
			return zero, ErrAccountBusy
		}
		if a.exists() {
			a.use.Unlock()
			return zero, ErrAccountBusy
		}
		lifetime, cancel := context.WithTimeout(owner, 10*time.Minute)
		var nonce [24]byte
		rand.Read(nonce[:])
		att := &attempt{id: hex.EncodeToString(nonce[:]), client: client, ready: make(chan Challenge, 1), cancel: cancel, done: make(chan struct{})}
		a.mu.Lock()
		a.attempt = att
		a.mu.Unlock()
		go func() {
			att.err = a.login(lifetime, att)
			cancel()
			a.use.Unlock()
			close(att.done)
		}()
		select {
		case result := <-att.ready:
			result.ID = att.id
			result.State = "waiting"
			return result, nil
		case <-att.done:
			if att.err == nil {
				return Challenge{State: "saved"}, nil
			}
			return zero, att.err
		case <-ctx.Done():
			cancel()
			return zero, ErrAccountExpired
		case <-time.After(35 * time.Second):
			cancel()
			return zero, ErrAccountLogin
		}
	case "poll", "cancel":
		a.mu.Lock()
		att := a.attempt
		a.mu.Unlock()
		if att == nil || att.id != q.ID || att.client != client {
			return zero, ErrAccountExpired
		}
		if q.Action == "cancel" {
			att.cancel()
		}
		select {
		case <-att.done:
			if att.err != nil {
				return zero, att.err
			}
			return Challenge{State: "saved"}, nil
		default:
			if q.Action == "cancel" {
				return Challenge{State: "cancelled"}, nil
			}
			return Challenge{State: "waiting"}, nil
		}
	case "disconnect":
		if !a.use.TryLock() {
			return zero, ErrAccountBusy
		}
		defer a.use.Unlock()
		if a.exists() {
			if !accountDir(a.Root) || !accountDir(a.directory()) || os.RemoveAll(a.directory()) != nil {
				return zero, ErrProfile
			}
		}
		a.mu.Lock()
		a.attempt = nil
		a.mu.Unlock()
		return Challenge{State: "absent"}, nil
	}
	return zero, ErrUnsafe
}

func (a *Account) directory() string { return filepath.Join(a.Root, "active") }
func (a *Account) exists() bool      { _, e := os.Lstat(a.directory()); return !os.IsNotExist(e) }
func accountDir(dir string) bool {
	fi, e := os.Lstat(dir)
	return e == nil && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 && (runtime.GOOS == "windows" || fi.Mode().Perm()&0077 == 0)
}

// The CLI owns its private profile. Only the binary and a login generation
// are recorded here; never read, copy or parse a CLI credential file.
func (p *profile) useAccount(home, id string) {
	p.accountID = id
	for i, s := range p.env {
		if k, _, ok := strings.Cut(s, "="); ok && (k == "CODEX_HOME" || k == "CLAUDE_CONFIG_DIR" || k == "HOME" || k == "USERPROFILE") {
			p.env[i] = k + "=" + home
		}
	}
}
func (a *Account) attach(p *profile, digest string) error {
	version, id, err := a.binding()
	if err != nil {
		return err
	}
	if version != digest {
		return ErrChanged
	}
	p.useAccount(filepath.Join(a.directory(), "home"), id)
	return nil
}
func (a *Account) binding() (string, string, error) {
	dir := a.directory()
	if !a.exists() {
		return "", "", ErrLogin
	}
	if !accountDir(a.Root) || !accountDir(dir) || !accountDir(filepath.Join(dir, "home")) {
		return "", "", ErrProfile
	}
	s, e := os.ReadFile(filepath.Join(dir, "binding"))
	if e != nil {
		return "", "", ErrProfile
	}
	version, id, ok := strings.Cut(string(s), ":")
	if !ok || len(id) != 48 || version == "" {
		return "", "", ErrChanged
	}
	return version, id, nil
}

func (a *Account) login(ctx context.Context, att *attempt) error {
	p, cleanup, e := resolve(a.Kind)
	if e != nil {
		return e
	}
	defer cleanup()
	hash := binaryID(p)
	if hash == "" {
		return ErrPath
	}
	if os.MkdirAll(a.Root, 0700) != nil || !accountDir(a.Root) {
		return ErrProfile
	}
	work, e := os.MkdirTemp(a.Root, "attempt-")
	if e != nil {
		return ErrProfile
	}
	defer os.RemoveAll(work)
	home := filepath.Join(work, "home")
	if os.Mkdir(home, 0700) != nil {
		return ErrProfile
	}
	p.useAccount(home, att.id)
	version, e := p.version(ctx)
	if e != nil {
		return ErrVersion
	}
	switch a.Kind {
	case Codex:
		e = p.process(ctx, p.codexArgs(), func(w *wire) error { return w.deviceAuth(att.ready) })
	case Claude:
		e = p.startClaude(ctx, att.ready)
	}
	if ctx.Err() != nil {
		return ErrAccountExpired
	}
	if e != nil {
		return ErrAccountLogin
	}
	if hash != binaryID(p) {
		return ErrChanged
	}
	if _, _, err := p.invoke(ctx, hash, version, "", ""); err != nil {
		return ErrAccountLogin
	}
	if ctx.Err() != nil {
		return ErrAccountExpired
	}
	if os.WriteFile(filepath.Join(work, "binding"), []byte(hash+":"+att.id), 0600) != nil || os.Rename(work, a.directory()) != nil {
		return ErrProfile
	}
	return nil
}

func (p profile) codexArgs() []string {
	args := []string{"app-server", "-c", `model_provider="openai"`}
	search := `web_search="disabled"`
	if p.options.Search != nil {
		search = `web_search="live"`
	}
	args = append(args, "-c", search)
	if p.options.Image != nil {
		args = append(args, "-c", "features.image_generation=true")
	} else {
		args = append(args, "-c", "features.image_generation=false")
	}
	if p.accountID != "" {
		args = append(args, "-c", `cli_auth_credentials_store="file"`, "--forced-login-method", "chatgpt")
	}
	return args
}
func (w *wire) deviceAuth(ready chan<- Challenge) error {
	if err := w.initializeCodex(); err != nil {
		return err
	}
	var start struct{ Type, LoginID, VerificationURL, UserCode string }
	if err := w.call(2, "account/login/start", object{"type": "chatgptDeviceCode"}, &start); err != nil {
		return err
	}
	if start.Type != "chatgptDeviceCode" || start.LoginID == "" || start.VerificationURL != "https://auth.openai.com/codex/device" || !deviceCode.MatchString(start.UserCode) {
		return ErrProtocol
	}
	w.onInterrupt(func() { _ = w.send(3, "account/login/cancel", object{"loginId": start.LoginID}) })
	ready <- Challenge{URL: start.VerificationURL, UserCode: start.UserCode}
	for {
		evt, e := w.read()
		if e != nil {
			return e
		}
		if evt.Method != "account/login/completed" {
			continue
		}
		var v struct {
			LoginID string
			Success bool
		}
		if json.Unmarshal(evt.Params, &v) != nil || v.LoginID != start.LoginID || !v.Success {
			return ErrLogin
		}
		return nil
	}
}

func (p profile) startClaude(ctx context.Context, ready chan<- Challenge) error {
	// The official binary owns the browser callback. Do not relay codes,
	// refresh tokens, raw terminal output or a general purpose shell.
	p.login = true
	p.env = append(p.env, "CLAUDE_CODE_SAFE_MODE=1")
	if runtime.GOOS == "linux" {
		p.env = append(p.env, "BROWSER=/bin/false")
	}
	return p.process(ctx, []string{"auth", "login", "--claudeai"}, func(w *wire) error {
		sent := false
		for w.out.Scan() {
			link := strings.TrimSpace(w.out.Text())
			if sent || !strings.HasPrefix(link, "https://") {
				continue
			}
			u, err := url.Parse(link)
			if err != nil || len(link) > 8192 || u.Host != "claude.ai" || u.Path != "/oauth/authorize" || u.User != nil || u.Fragment != "" || u.RawQuery == "" {
				return ErrUnsafe
			}
			ready <- Challenge{URL: link, CallbackPort: claudeLoopback(w.pid)}
			sent = true
		}
		if !sent || w.out.Err() != nil {
			return ErrLogin
		}
		return nil
	})
}

// Only advertise a unique loopback callback owned by the login child.
func claudeLoopback(pid int) int {
	if runtime.GOOS != "linux" || pid <= 0 {
		return 0
	}
	proc := filepath.Join("/proc", strconv.Itoa(pid))
	files, e := os.ReadDir(filepath.Join(proc, "fd"))
	if e != nil {
		return 0
	}
	owned := map[string]bool{}
	for _, f := range files {
		target, e := os.Readlink(filepath.Join(proc, "fd", f.Name()))
		if e == nil && strings.HasPrefix(target, "socket:[") {
			owned[target] = true
		}
	}
	table, e := os.Open(filepath.Join(proc, "net", "tcp"))
	if e != nil {
		return 0
	}
	defer table.Close()
	sc := bufio.NewScanner(table)
	port := 0
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 10 || !owned["socket:["+fields[9]+"]"] || fields[3] != "0A" {
			continue
		}
		host, p, _ := strings.Cut(fields[1], ":")
		if host != "0100007F" {
			continue
		}
		v, e := strconv.ParseUint(p, 16, 16)
		if e != nil || v < 1024 || port != 0 {
			return 0
		}
		port = int(v)
	}
	if sc.Err() != nil {
		return 0
	}
	return port
}

func (p profile) claudeIdentity(ctx context.Context) (string, error) {
	var state struct {
		LoggedIn                                                             bool
		AuthMethod, APIProvider, Email, OrgID, AccountUUID, SubscriptionType string
	}
	e := p.process(ctx, []string{"auth", "status", "--json"}, func(w *wire) error {
		_ = w.in.Close()
		var body strings.Builder
		for w.out.Scan() {
			body.Write(w.out.Bytes())
		}
		if w.out.Err() != nil || json.Unmarshal([]byte(body.String()), &state) != nil {
			return ErrLogin
		}
		return nil
	})
	if e != nil || !state.LoggedIn || !strings.EqualFold(state.AuthMethod, "claude.ai") || state.APIProvider != "firstParty" || state.Email == "" && state.AccountUUID == "" {
		return "", ErrLogin
	}
	return state.AccountUUID + "\x00" + state.Email + "\x00" + state.OrgID, nil
}
