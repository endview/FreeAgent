package roomcli

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/endview/freeagent/internal/mcpstdio"
)

// The executable, transport and arguments are never supplied by the client.
const (
	Codex       = "codex"
	Claude      = "claude"
	Antigravity = "agy"
)

var (
	ErrMissing           = errors.New("未找到官方命令行程序")
	ErrPath              = errors.New("无法验证安装路径，Windows 需使用原生 .exe")
	ErrStart             = errors.New("程序无法启动，请检查安装及运行账号权限")
	ErrTree              = errors.New("无法托管进程树，不允许启动助手")
	ErrVersion           = errors.New("无法识别命令行版本")
	ErrClaudeAuth        = errors.New("需为 Core 运行账号配置 ANTHROPIC_API_KEY，精简模式不使用订阅登录")
	ErrAgyAuth           = errors.New("需为 Core 运行账号配置 GEMINI_API_KEY")
	ErrSandbox           = errors.New("Antigravity 需要 Linux 和可用的 bubblewrap 沙箱")
	ErrLogin             = errors.New("请在运行 Core 的账号下配置官方凭据")
	ErrUnsafe            = errors.New("当前版本或环境不满足隔离要求")
	ErrProtocol          = errors.New("助手未返回有效的最终回答")
	ErrSearchFailed      = errors.New("网页搜索失败，助手未返回最终回答")
	ErrSearchInterrupted = errors.New("搜索中断，助手未返回最终回答")
	ErrCheckpoint        = errors.New("保存搜索进度失败")
	ErrChanged           = errors.New("连接已变化，请在本机重新授权")
	versionPattern       = regexp.MustCompile(`\b\d+\.\d+\.\d+[-.a-zA-Z0-9]*`)
)

type Status struct {
	Models      []ModelChoice `json:"models,omitempty"`
	Kind        string        `json:"kind"`
	Version     string        `json:"version,omitempty"`
	Ready       bool          `json:"ready"`
	Connected   bool          `json:"connected,omitempty"`
	Reason      string        `json:"reason,omitempty"`
	Fingerprint string        `json:"-"`
}
type Driver struct {
	Interrupted func(string, string)
	// IdleWarningAt reports the next warning time, or zero when the call ends.
	IdleWarningAt func(time.Time)
	Options       Options
	Discover      bool
	Delta         func(string)
	Google        *Google
	Account       *Account
}
type profile struct {
	interrupted     func(string, string)
	activity        func()
	options         Options
	models          *[]ModelChoice
	delta           func(string)
	path, kind, dir string
	env             []string
	google          *Google
	googleHome      string
	login           bool
	accountID       string
}

func resolve(kind string) (profile, func(), error) {
	var p profile
	if kind != Codex && kind != Claude && kind != Antigravity {
		return p, nil, ErrUnsafe
	}
	path, e := exec.LookPath(kind)
	if e != nil || !filepath.IsAbs(path) {
		return p, nil, ErrMissing
	}
	// WindowsApps allows opening a packaged executable, but not walking
	// every ancestor. Pin the bytes at the absolute executable path.
	if runtime.GOOS != "windows" {
		path, e = filepath.EvalSymlinks(path)
	}
	if e != nil || (runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(path), ".exe")) {
		return p, nil, ErrPath
	}
	dir, e := os.MkdirTemp("", "fa-review-")
	if e != nil {
		return p, nil, ErrUnsafe
	}
	p = profile{path: path, dir: dir, kind: kind}
	clean := func() { _ = os.RemoveAll(dir) }
	for _, k := range []string{"SystemRoot", "WINDIR", "SystemDrive", "LANG", "LC_ALL"} {
		if v := os.Getenv(k); v != "" {
			p.env = append(p.env, k+"="+v)
		}
	}
	search := []string{filepath.Dir(path)}
	if runtime.GOOS == "windows" {
		search = append(search, filepath.Join(os.Getenv("SystemRoot"), "System32"))
	} else {
		search = append(search, "/usr/bin", "/bin")
	}
	p.env = append(p.env, "PATH="+strings.Join(search, string(os.PathListSeparator)), "HOME="+dir, "USERPROFILE="+dir, "TEMP="+dir, "TMP="+dir, "TMPDIR="+dir, "NO_COLOR=1")
	switch kind {
	case Codex:
		home := os.Getenv("CODEX_HOME")
		if home == "" {
			u, err := os.UserHomeDir()
			if err != nil {
				clean()
				return p, nil, ErrUnsafe
			}
			home = filepath.Join(u, ".codex")
		}
		if !filepath.IsAbs(home) {
			clean()
			return p, nil, ErrUnsafe
		}
		p.env = append(p.env, "CODEX_HOME="+home)
	case Claude:
		p.env = append(p.env, "CLAUDE_CONFIG_DIR="+dir, "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1")
	case Antigravity:
		p.env = append(p.env, "GEMINI_HOME="+dir, "AGY_CLI_DISABLE_AUTO_UPDATE=true")
	}
	return p, clean, nil
}

type wire struct {
	activity       func()
	output         outputGuard
	searchHome     string
	steps          *searchSteps
	options        Options
	models         *[]ModelChoice
	delta          func(string)
	pid            int
	in             io.WriteCloser
	out            *bufio.Scanner
	dir            string
	authFile       string
	requireChatGPT bool
	mu             sync.Mutex
	cancel         atomic.Pointer[func()]
}

func (w *wire) onInterrupt(fn func()) { w.cancel.Store(&fn) }

func (p profile) process(ctx context.Context, args []string, interact func(*wire) error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	cmd := exec.Command(p.path, args...)
	cmd.Dir = p.dir
	cmd.Env = p.env
	mcpstdio.ConfigureCommand(cmd)
	in, e := cmd.StdinPipe()
	if e != nil {
		return ErrProtocol
	}
	defer in.Close()
	out, e := cmd.StdoutPipe()
	if e != nil {
		return ErrProtocol
	}
	defer out.Close()
	if cmd.Start() != nil {
		return ErrStart
	}
	tree, e := mcpstdio.AttachCommand(cmd)
	if e != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return ErrTree
	}
	defer tree.Close()
	total, line := int64(8<<20), 2<<20
	if p.options.Image != nil {
		total, line = 64<<20, 12<<20
	}
	scanner := bufio.NewScanner(io.LimitReader(out, total))
	scanner.Buffer(nil, line)
	w := &wire{in: in, out: scanner, dir: p.dir, pid: cmd.Process.Pid}
	w.options, w.models, w.delta = p.options, p.models, p.delta
	w.activity = p.activity
	w.output.collect = p.interrupted
	if p.kind == Codex {
		for _, entry := range p.env {
			if home, ok := strings.CutPrefix(entry, "CODEX_HOME="); ok {
				w.authFile = filepath.Join(home, "auth.json")
			}
		}
	}
	done := make(chan struct{})
	finished := make(chan struct{})
	interrupt := context.AfterFunc(ctx, func() {
		defer close(done)
		if stop := w.cancel.Load(); stop != nil {
			go (*stop)()
			select {
			case <-finished:
			case <-time.After(300 * time.Millisecond):
			}
		}
		_ = tree.Kill()
		_ = out.Close()
		_ = in.Close()
	})
	err := interact(w)
	close(finished)
	_ = in.Close()
	if err != nil || p.kind != Claude && args[0] != "--version" && !p.login {
		_ = tree.Kill()
	}
	exit := cmd.Wait()
	if !interrupt() {
		<-done
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	if exit != nil && p.login {
		return ErrLogin
	}
	if exit != nil && (p.kind == Claude || args[0] == "--version") {
		return ErrProtocol
	}
	return nil
}

// Some app-server builds report a login method without returning an
// account. Pin the local login generation without opening its contents.
func (w *wire) loginGeneration() (string, error) {
	fi, err := os.Stat(w.authFile)
	if err != nil || !fi.Mode().IsRegular() {
		return "", ErrLogin
	}
	return w.authFile + ":" + strconv.FormatInt(fi.ModTime().UnixNano(), 10) + ":" + strconv.FormatInt(fi.Size(), 10), nil
}
func (p profile) version(ctx context.Context) (string, error) {
	var v string
	e := p.process(ctx, []string{"--version"}, func(w *wire) error {
		for w.out.Scan() {
			if v == "" {
				v = versionPattern.FindString(w.out.Text())
			}
		}
		if v == "" || len(v) > 48 {
			return ErrVersion
		}
		if w.out.Err() != nil {
			return ErrProtocol
		}
		return nil
	})
	return v, e
}

func binaryID(p profile) string {
	if info, err := os.Stat(p.path); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	f, e := os.Open(p.path)
	if e != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		return ""
	}
	h.Write([]byte("\x00" + p.path))
	return hex.EncodeToString(h.Sum(nil))
}

func (d Driver) Probe(ctx context.Context, kind string) Status {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	s := Status{Kind: kind}
	if !d.Options.Valid(kind) {
		s.Reason = ErrUnsafe.Error()
		return s
	}
	if d.Account != nil {
		if d.Google != nil || d.Account.Kind != kind {
			s.Reason = ErrUnsafe.Error()
			return s
		}
		if !d.Account.use.TryLock() {
			s.Reason = ErrAccountBusy.Error()
			return s
		}
		defer d.Account.use.Unlock()
	}
	if d.Google != nil {
		if kind != Antigravity {
			s.Reason = ErrUnsafe.Error()
			return s
		}
		s.Connected = d.Google.connected()
	}
	p, cleanup, e := resolve(kind)
	p.google = d.Google
	p.options = d.Options
	if d.Discover {
		p.models = &s.Models
	}
	if e == nil {
		defer cleanup()
		digest := binaryID(p)
		if digest == "" {
			e = ErrPath
		} else if s.Version, e = p.version(ctx); e == nil {
			if d.Account != nil {
				e = d.Account.attach(&p, digest)
			}
			if e == nil {
				_, s.Fingerprint, e = p.invoke(ctx, digest, s.Version, "", "")
			}
		}
	}
	if e != nil {
		s.Reason = e.Error()
	} else {
		s.Ready = s.Fingerprint != ""
	}
	return s
}

func (d Driver) Run(ctx context.Context, kind, fingerprint, prompt string) (string, error) {
	if d.Account != nil {
		if d.Google != nil || d.Account.Kind != kind {
			return "", ErrUnsafe
		}
		if !d.Account.use.TryLock() {
			return "", ErrAccountBusy
		}
		defer d.Account.use.Unlock()
	}
	if prompt == "" || fingerprint == "" || !d.Options.Valid(kind) {
		return "", ErrUnsafe
	}
	ctx, progress, stop := watchActivity(ctx, d.IdleWarningAt)
	defer stop()
	answer, err := d.run(ctx, progress, kind, fingerprint, prompt)
	if context.Cause(ctx) == ErrIdle {
		return "", ErrIdle
	}
	if err != nil {
		return "", err
	}
	if err := inspectAnswer(answer, d.Interrupted); err != nil {
		return "", err
	}
	return answer, nil
}

func (d Driver) run(ctx context.Context, progress func(), kind, fingerprint, prompt string) (string, error) {
	p, cleanup, e := resolve(kind)
	p.activity = progress
	p.interrupted = d.Interrupted
	p.google = d.Google
	p.options, p.delta = d.Options, d.Delta
	if e != nil {
		return "", e
	}
	defer cleanup()
	digest := binaryID(p)
	if digest == "" || !strings.HasPrefix(fingerprint, digest+":") {
		return "", ErrChanged
	}
	if d.Account != nil {
		if err := d.Account.attach(&p, digest); err != nil {
			return "", err
		}
	}
	v, e := p.version(ctx)
	if e != nil {
		return "", e
	}
	result, _, e := p.invoke(ctx, digest, v, fingerprint, prompt)
	if e != nil {
		return "", e
	}
	if strings.TrimSpace(result) == "" || strings.IndexByte(result, 0) >= 0 {
		return "", ErrProtocol
	}
	return result, nil
}

func (p profile) invoke(ctx context.Context, digest, version, expected, prompt string) (text, fp string, err error) {
	check := func(account string) error {
		if account == "" {
			return ErrLogin
		}
		if p.accountID != "" {
			account = p.accountID + "\x00" + account
		}
		id := sha256.Sum256([]byte(version + "\x00" + account))
		fp = digest + ":" + hex.EncodeToString(id[:])
		if expected != "" && fp != expected {
			return ErrChanged
		}
		return nil
	}
	switch p.kind {
	case Codex:
		if p.options.Image != nil {
			for _, entry := range p.env {
				if home, ok := strings.CutPrefix(entry, "CODEX_HOME="); ok {
					for _, file := range []string{"config.toml", "hooks.json", "AGENTS.md"} {
						if _, e := os.Lstat(filepath.Join(home, file)); !errors.Is(e, os.ErrNotExist) {
							return "", "", ErrUnsafe
						}
					}
				}
			}
		}
		err = p.process(ctx, p.codexArgs(), func(w *wire) error {
			w.requireChatGPT = p.accountID != ""
			var e error
			text, e = w.codex(prompt, check)
			return e
		})
	case Claude:
		if !strings.HasPrefix(version, "2.") {
			return "", "", ErrUnsafe
		}
		mode := "--bare"
		var key string
		if p.accountID != "" {
			mode = "--safe-mode"
			key, err = p.claudeIdentity(ctx)
			if err != nil {
				return "", "", err
			}
		} else {
			key = os.Getenv("ANTHROPIC_API_KEY")
			if strings.TrimSpace(key) == "" {
				return "", "", ErrClaudeAuth
			}
		}
		if e := check(key); e != nil {
			return "", "", e
		}
		if prompt == "" {
			err = p.process(ctx, []string{"--help"}, func(w *wire) error {
				var flags strings.Builder
				for w.out.Scan() {
					flags.WriteString(w.out.Text())
				}
				for _, f := range []string{mode, "--tools", "--disallowedTools", "--strict-mcp-config", "--no-session-persistence", "--disable-slash-commands"} {
					if !strings.Contains(flags.String(), f) {
						return ErrUnsafe
					}
				}
				return nil
			})
			break
		}
		tools, turns := "", "1"
		if p.options.Search != nil {
			tools, turns = "WebSearch", "5"
		}
		args := []string{"-p", mode, "--output-format", "json", "--no-session-persistence", "--tools", tools, "--disallowedTools", "mcp__*", "--strict-mcp-config", "--disable-slash-commands", "--max-turns", turns}
		if p.options.Search != nil {
			args = append(args, "--allowedTools", "WebSearch")
		}
		args = p.options.claudeFlags(args)
		if p.delta != nil || p.options.Search != nil || p.activity != nil {
			args[3] = "stream-json"
			args = append(args, "--verbose", "--include-partial-messages")
		}
		if p.accountID == "" {
			p.env = append(p.env, "ANTHROPIC_API_KEY="+key)
		}
		if p.accountID != "" || p.options.Search != nil {
			args = append(args, "--permission-mode", "dontAsk")
		}
		err = p.process(ctx, args, func(w *wire) error {
			if _, e := io.WriteString(w.in, prompt); e != nil {
				return ErrProtocol
			}
			w.in.Close()
			var readErr error
			text, readErr = w.claudeReply()
			return readErr
		})
	case Antigravity:
		if runtime.GOOS != "linux" {
			return "", "", ErrSandbox
		}
		if p.google != nil {
			g := p.google
			if !g.use.TryLock() {
				return "", "", ErrGoogleBusy
			}
			defer g.use.Unlock()
			generation, home, e := g.active()
			if e != nil {
				return "", "", e
			}
			if e := check("oauth-personal:" + generation); e != nil {
				return "", "", e
			}
			p.googleHome = home
			err = p.antigravity(ctx, prompt, &text)
			break
		}
		key := os.Getenv("GEMINI_API_KEY")
		if strings.TrimSpace(key) == "" {
			return "", "", ErrAgyAuth
		}
		if e := check(key); e != nil {
			return "", "", e
		}
		p.env = append(p.env, "GEMINI_API_KEY="+key)
		err = p.antigravity(ctx, prompt, &text)
	default:
		err = ErrUnsafe
	}
	return
}
