// Package instancehost manages host-local instances. It has no model or channel entry.
package instancehost

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/endview/freeagent/internal/apppaths"
	"github.com/endview/freeagent/internal/fileops"
	"github.com/endview/freeagent/internal/handoff"
	"github.com/endview/freeagent/internal/harness"
	"github.com/endview/freeagent/internal/postgres"
)

type View struct {
	Responsibility string `json:"responsibility,omitempty"`
	RoleRevision   uint64 `json:"role_revision,omitempty"`
	DisplayName    string `json:"display_name,omitempty"`
	NameRevision   uint64 `json:"name_revision,omitempty"`
	AvatarID       string `json:"avatar_id,omitempty"`
	AvatarRevision uint64 `json:"avatar_revision,omitempty"`
	Name           string `json:"name"`
	CoreID         string `json:"core_id"`
	Named          bool   `json:"named"`
	Current        bool   `json:"current"`
	State          string `json:"state"`
	Model          string `json:"model"`
	Paired         bool   `json:"paired"`
	MailboxID      string `json:"mailbox_id,omitempty"`
	Receiving      bool   `json:"receiving"`
	Revision       string `json:"revision"`
}

func (r Runtime) ReceiveReady(ctx context.Context, name, id string) bool {
	item, err := apppaths.FindInstance(name)
	if err != nil || item.CoreID != id {
		return false
	}
	probe, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	client, err := Client(probe, item)
	return err == nil && client.Mailbox(probe, map[string]string{"action": "receive_ready"}, nil) == nil
}

type Backend interface {
	List(context.Context) ([]View, error)
	Create(context.Context, string, string) error
	Start(context.Context, string) error
	Stop(context.Context, string) error
	Entry(context.Context, string) (string, error)
}
type Runtime struct{ Executable string }
type Mailbox struct {
	Name   string `json:"name"`
	CoreID string `json:"coord_id"`
	State  string `json:"state"`
}
type PairBackend interface {
	Mailboxes() ([]Mailbox, error)
	Pair(context.Context, string, string, string) error
}

func (r Runtime) Mailboxes() ([]Mailbox, error) {
	root, err := apppaths.InstanceRoot()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(root, "instances"))
	if errors.Is(err, os.ErrNotExist) {
		return []Mailbox{}, nil
	}
	if err != nil {
		return nil, err
	}
	result := []Mailbox{}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "mailbox-") {
			continue
		}
		directory, err := apppaths.InstanceDirectory(e.Name())
		if err != nil {
			continue
		}
		if _, err = os.Stat(filepath.Join(directory, "config.json")); err == nil {
			continue
		}
		c, err := postgres.Read(filepath.Join(directory, postgres.ConfigFile))
		if err != nil {
			continue
		}
		result = append(result, Mailbox{Name: strings.TrimPrefix(e.Name(), "mailbox-"), CoreID: c.CoreID, State: mailboxState(directory, c.CoreID)})
	}
	return result, nil
}
func (r Runtime) Pair(ctx context.Context, target, box, source string) error {
	unlock, err := apppaths.LockPrivateState("instance-lifecycle")
	if err != nil {
		return err
	}
	defer unlock()
	item, err := apppaths.FindInstance(target)
	if err != nil {
		return err
	}
	boxes, err := r.Mailboxes()
	if err != nil {
		return err
	}
	found := false
	var boxID string
	for _, b := range boxes {
		if b.Name == box {
			found = true
			boxID = b.CoreID
		}
	}
	if !found {
		return errors.New("邮箱尚未在本机初始化")
	}
	directory, err := apppaths.InstanceDirectory("mailbox-" + box)
	if err != nil {
		return err
	}
	if source != "local" && source != "official" && source != "relay" {
		return errors.New("请选择模型来源")
	}
	// Keep the established trusted-local credential workflow; no token enters the HTTP response.
	if client, e := hostClient(ctx, item); e == nil {
		return client.CoreSetup(ctx, map[string]string{"action": "pair", "core_id": item.CoreID, "mailbox": box, "mailbox_id": boxID, "model_source": source}, nil)
	}
	if busy, e := harness.OwnerProcessBusy(item.DataDir); e != nil || busy {
		return fail("state", "目标 Owner 状态无法核实，未修改凭据")
	}
	if err = harness.PairMailbox(ctx, item.DataDir, directory, source); err != nil {
		return err
	}
	return nil
}

func validateWorkspace(path string) error {
	private, err := apppaths.PrivateStateDirs()
	if err != nil {
		return err
	}
	registered, err := apppaths.RegisteredPrivatePaths()
	if err != nil {
		return err
	}
	for _, p := range append(private, registered...) {
		resolved, e := fileops.CanonicalPath(p)
		if e != nil {
			return e
		}
		rel, e := filepath.Rel(resolved, path)
		if e == nil && (rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
			return errors.New("工作区不得位于 FreeAgent 私有目录")
		}
	}
	return nil
}

func RegisterDefault() error {
	data, err := apppaths.DataDir()
	if err != nil {
		return err
	}
	if _, err = os.Stat(filepath.Join(data, postgres.ConfigFile)); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	c, err := postgres.Read(filepath.Join(data, postgres.ConfigFile))
	if err != nil {
		return err
	}
	keys, err := apppaths.KeysFileFor(data)
	if err != nil {
		return err
	}
	_, err = apppaths.RegisterInstance(apppaths.Instance{CoreID: c.CoreID, DataDir: data, KeysFile: keys})
	return err
}

// Client refuses routing metadata copied from a different identity.
func Client(ctx context.Context, item apppaths.Instance) (*handoff.Client, error) {
	return instanceClient(ctx, item, false)
}

func hostClient(ctx context.Context, item apppaths.Instance) (*handoff.Client, error) {
	return instanceClient(ctx, item, true)
}

func instanceClient(ctx context.Context, item apppaths.Instance, host bool) (*handoff.Client, error) {
	c, err := postgres.Read(filepath.Join(item.DataDir, postgres.ConfigFile))
	if err != nil {
		return nil, err
	}
	info, attach, secret, err := handoff.Read(item.DataDir)
	if err != nil {
		return nil, err
	}
	if c.CoreID != item.CoreID || info.CoreID != item.CoreID {
		return nil, errors.New("instance identity mismatch")
	}
	var client *handoff.Client
	if host {
		client, err = handoff.NewClient(info, attach)
	} else {
		client, err = handoff.NewInteractiveClient(info, secret)
	}
	if err != nil {
		return nil, err
	}
	state, err := client.State(ctx)
	if err != nil {
		return nil, err
	}
	if state.Generation != info.Generation || state.Stopping {
		return nil, errors.New("instance generation changed or stopping")
	}
	return client, nil
}
func (r Runtime) List(ctx context.Context) ([]View, error) {
	items, err := apppaths.Instances()
	if err != nil {
		return nil, err
	}
	views := make([]View, 0, len(items))
	for _, item := range items {
		v := View{Name: item.Name, CoreID: item.CoreID, Named: item.Named, State: "stopped", Model: "未配置"}
		config, e := harness.LoadConfig(item.DataDir)
		if e != nil {
			return nil, errors.New("无法读取实例配置，请在本机检查")
		}
		if config.DefaultModel != "" {
			v.Model = config.DefaultModel
		}
		if _, e = os.Stat(filepath.Join(item.DataDir, "mailbox.json")); e == nil {
			v.Paired = true
			raw, re := os.ReadFile(filepath.Join(item.DataDir, "mailbox.json"))
			var pair struct {
				CoordID string `json:"coord_id"`
			}
			if re == nil && json.Unmarshal(raw, &pair) == nil {
				v.MailboxID = pair.CoordID
			}
		}
		probe, cancel := context.WithTimeout(ctx, time.Second)
		client, e := Client(probe, item)
		cancel()
		generation := ""
		if e == nil {
			v.State = "running"
			generation = client.Generation
			read, cancel := context.WithTimeout(ctx, time.Second)
			var mailbox struct {
				Settings struct {
					Enabled bool `json:"enabled"`
				} `json:"settings"`
			}
			// Only paired instances need this optional query, never ordinary single-Core chat.
			if v.Paired && client.Mailbox(read, map[string]string{"action": "status"}, &mailbox) == nil {
				v.Receiving = mailbox.Settings.Enabled
			}
			cancel()
		} else if _, e = os.Stat(filepath.Join(item.DataDir, handoff.EngineFile)); e == nil {
			v.State = "unverified"
		}
		raw, _ := json.Marshal([]any{item.CoreID, v.State, generation, config.Workspace})
		sum := sha256.Sum256(raw)
		v.Revision = hex.EncodeToString(sum[:])
		views = append(views, v)
	}
	return views, nil
}
func (r Runtime) Create(ctx context.Context, name, workspace string) error {
	return r.create(ctx, name, workspace, nil)
}

func (r Runtime) create(ctx context.Context, name, workspace string, bound *string) error {
	unlock, err := apppaths.LockPrivateState("instance-lifecycle")
	if err != nil {
		return err
	}
	defer unlock()
	if os.Getenv(postgres.ServiceFileEnv) != "" {
		return errors.New("命名实例需要独立托管 PostgreSQL，请移除共享服务配置")
	}
	base, err := apppaths.InstanceDirectory(name)
	if err != nil {
		return err
	}
	if _, err = os.Lstat(base); !errors.Is(err, os.ErrNotExist) {
		return errors.New("实例目录已存在，未覆盖")
	}
	if !filepath.IsAbs(workspace) {
		return errors.New("工作区需要绝对路径")
	}
	work, err := fileops.CanonicalPath(workspace)
	if err != nil {
		return err
	}
	data := filepath.Join(base, apppaths.DataFormat)
	if err = validateWorkspace(work); err != nil {
		return err
	}
	if err = os.MkdirAll(work, 0700); err != nil {
		return err
	}
	files, err := harness.NewFileTools(work, data)
	if err != nil {
		return err
	}
	files.Close()
	if err = harness.InitWorkspaceStore(ctx, data); err != nil {
		return err
	}
	if err = harness.WriteConfig(data, harness.InitialWorkspaceConfig(work)); err != nil {
		return err
	}
	c, err := postgres.Read(filepath.Join(data, postgres.ConfigFile))
	if err != nil {
		return err
	}
	_, err = apppaths.RegisterInstance(apppaths.Instance{Name: name, CoreID: c.CoreID, DataDir: data, KeysFile: filepath.Join(base, "keys.json"), Named: true})
	if err == nil && bound != nil {
		*bound = c.CoreID
	}
	return err
}
func named(name string) (apppaths.Instance, error) {
	item, err := apppaths.FindInstance(name)
	if err == nil && !item.Named {
		err = errors.New("默认或受服务管理的实例只能通过本机维护启停")
	}
	return item, err
}
func (r Runtime) Start(ctx context.Context, name string) error {
	return r.startBound(ctx, name, "")
}
func (r Runtime) startBound(ctx context.Context, name, id string) error {
	unlock, err := apppaths.LockPrivateState("instance-lifecycle")
	if err != nil {
		return err
	}
	defer unlock()
	item, err := named(name)
	if err != nil {
		return err
	}
	if id != "" && item.CoreID != id {
		return fail("identity", "实例身份已变化")
	}
	if os.Getenv(postgres.ServiceFileEnv) != "" {
		return errors.New("命名实例需要独立托管 PostgreSQL")
	}
	probe, cancel := context.WithTimeout(ctx, time.Second)
	_, e := Client(probe, item)
	cancel()
	if e == nil {
		return nil
	}
	if r.Executable == "" {
		return errors.New("未配置 FreeAgent 可执行程序")
	}
	logs := filepath.Join(filepath.Dir(item.DataDir), "logs")
	if err = os.MkdirAll(logs, 0700); err != nil {
		return err
	}
	log, err := os.OpenFile(filepath.Join(logs, "owner.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	child := exec.Command(r.Executable, "web", "--data-dir", item.DataDir, "--port", "0", "--private-daemon")
	for _, env := range os.Environ() {
		if !strings.HasPrefix(env, apppaths.KeysFileEnv+"=") && !strings.HasPrefix(env, "FREEAGENT_DATA_DIR=") {
			child.Env = append(child.Env, env)
		}
	}
	child.Env = append(child.Env, apppaths.KeysFileEnv+"="+item.KeysFile)
	child.Stdout, child.Stderr = log, log
	detach(child)
	if err = child.Start(); err != nil {
		return err
	}
	go child.Wait()
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New("启动结果未确认，请检查实例状态，勿重复启动")
		case <-tick.C:
			probe, cancel := context.WithTimeout(ctx, time.Second)
			_, err = Client(probe, item)
			cancel()
			if err == nil {
				return nil
			}
		}
	}
}
func (r Runtime) Stop(ctx context.Context, name string) error {
	unlock, err := apppaths.LockPrivateState("instance-lifecycle")
	if err != nil {
		return err
	}
	defer unlock()
	item, err := named(name)
	if err != nil {
		return err
	}
	client, err := Client(ctx, item)
	if err != nil {
		return errors.New("无法核实实例状态，未发送停止请求")
	}
	return stopInstance(ctx, item, client)
}

func stopInstance(ctx context.Context, item apppaths.Instance, client *handoff.Client) error {
	if err := client.StopIdle(ctx); err != nil {
		return err
	}
	// A successful handoff acknowledges intent; wait for discovery removal as the process releases its lock.
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New("停止结果未确认，请检查原请求")
		case <-tick.C:
			if _, err := os.Stat(filepath.Join(item.DataDir, handoff.EngineFile)); errors.Is(err, os.ErrNotExist) {
				busy, e := harness.OwnerProcessBusy(item.DataDir)
				if e != nil {
					return e
				}
				if !busy {
					if _, e := os.Lstat(filepath.Join(item.DataDir, "postgresql", "postmaster.pid")); errors.Is(e, os.ErrNotExist) {
						return nil
					} else if e != nil {
						return e
					}
				}
			}
		}
	}
}
func (r Runtime) Entry(ctx context.Context, name string) (string, error) {
	item, err := apppaths.FindInstance(name)
	if err != nil {
		return "", err
	}
	client, err := Client(ctx, item)
	if err != nil {
		return "", errors.New("实例尚未就绪")
	}
	return fmt.Sprintf("%s/#key=%s", client.Origin, client.Secret), nil
}
