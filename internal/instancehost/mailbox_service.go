package instancehost

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"time"

	"github.com/endview/freeagent/internal/apppaths"
	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/mailbox"
	"github.com/endview/freeagent/internal/postgres"
)

var boxName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

func mailboxDirectory(name string) (string, error) {
	if !boxName.MatchString(name) {
		return "", fail("name", "邮箱名以小写字母开头，最多 40 位，可用数字和连字符")
	}
	root, e := apppaths.InstanceRoot()
	if e != nil {
		return "", e
	}
	expected := filepath.Join(root, "instances", "mailbox-"+name)
	dir, e := apppaths.InstanceDirectory("mailbox-" + name)
	if e != nil || dir != expected {
		return "", fail("mailbox", "邮箱目录身份不符")
	}
	return dir, nil
}

type MailboxLifecycle interface {
	InspectMailbox(string) (Mailbox, error)
	InitMailbox(context.Context, string) (string, error)
	StartMailbox(context.Context, string, string) (int, error)
}

// Starting or stale discovery is not a positive readiness observation.
func mailboxState(dir, id string) string {
	if _, e := os.Stat(dir + ".initializing"); !errors.Is(e, os.ErrNotExist) {
		return "unverified"
	}
	busy, e := mailbox.OwnerBusy(dir)
	if e != nil {
		return "unverified"
	}
	if !busy {
		return "stopped"
	}
	raw, e := os.ReadFile(filepath.Join(dir, "mailbox-discovery.json"))
	var info mailbox.Discovery
	if e != nil || json.Unmarshal(raw, &info) != nil || info.CoordID != id || info.Generation == "" {
		return "unverified"
	}
	u, e := url.Parse(info.Origin)
	if e != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || !net.ParseIP(u.Hostname()).IsLoopback() || u.Port() == "" {
		return "unverified"
	}
	conn, e := net.DialTimeout("tcp", u.Host, 250*time.Millisecond)
	if e != nil {
		return "unverified"
	}
	conn.Close()
	return "running"
}
func (r Runtime) InspectMailbox(name string) (Mailbox, error) {
	dir, e := mailboxDirectory(name)
	if e != nil {
		return Mailbox{}, e
	}
	if _, e = os.Lstat(dir); errors.Is(e, os.ErrNotExist) {
		return Mailbox{Name: name, State: "absent"}, nil
	} else if e != nil {
		return Mailbox{}, e
	}
	c, e := postgres.Read(filepath.Join(dir, postgres.ConfigFile))
	if e != nil {
		return Mailbox{}, fail("mailbox", "邮箱目录已被占用或初始化未完成")
	}
	return Mailbox{Name: name, CoreID: c.CoreID, State: mailboxState(dir, c.CoreID)}, nil
}
func (r Runtime) InitMailbox(ctx context.Context, name string) (string, error) {
	dir, e := mailboxDirectory(name)
	if e != nil {
		return "", e
	}
	lock, e := apppaths.LockPrivateState("instance-lifecycle")
	if e != nil {
		return "", e
	}
	defer lock()
	if os.Getenv(postgres.ServiceFileEnv) != "" {
		return "", errors.New("邮箱需要独立托管 PostgreSQL")
	}
	if e = os.MkdirAll(filepath.Dir(dir), 0700); e != nil {
		return "", e
	}
	if e = os.Mkdir(dir, 0700); e != nil {
		return "", fail("mailbox", "此邮箱目录已存在，未覆盖")
	}
	// A failed/partial init must never look like a usable mailbox.
	marker, e := os.OpenFile(dir+".initializing", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return "", e
	}
	if e = marker.Close(); e != nil {
		return "", e
	}
	id, e := mailbox.Init(ctx, dir)
	if e != nil {
		return "", e
	}
	store, e := mailbox.Open(ctx, dir)
	if e != nil {
		return "", e
	}
	if e = errors.Join(coord.Install(ctx, dir), store.Close()); e != nil {
		return "", e
	}
	return id, os.Remove(dir + ".initializing")
}
func (r Runtime) StartMailbox(ctx context.Context, name, id string) (int, error) {
	lock, e := apppaths.LockPrivateState("instance-lifecycle")
	if e != nil {
		return 0, e
	}
	defer lock()
	box, e := r.InspectMailbox(name)
	if e != nil {
		return 0, e
	}
	if id == "" || box.CoreID != id || box.State != "stopped" {
		return 0, fail("stale_revision", "邮箱身份或运行状态已变化，未启动")
	}
	dir, e := mailboxDirectory(name)
	if e != nil {
		return 0, e
	}
	log, e := os.OpenFile(filepath.Join(dir, "mailbox.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		return 0, e
	}
	defer log.Close()
	child := exec.Command(r.Executable, "coord", "serve", name)
	child.Stdout, child.Stderr = log, log
	detach(child)
	if e = child.Start(); e != nil {
		return 0, e
	}
	exited := make(chan struct{})
	go func() { _ = child.Wait(); close(exited) }()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-exited:
			return 0, errors.New("邮箱进程已退出")
		case <-deadline.C:
			return 0, errors.New("未能确认邮箱已启动，请核对此请求，不会自动重试")
		case <-ticker.C:
			if mailboxState(dir, id) == "running" {
				return child.Process.Pid, nil
			}
		}
	}
}
