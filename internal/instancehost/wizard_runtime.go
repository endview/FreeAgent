package instancehost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/endview/freeagent/internal/apppaths"
	"github.com/endview/freeagent/internal/fileops"
	"github.com/endview/freeagent/internal/handoff"
	"github.com/endview/freeagent/internal/harness"
	"github.com/endview/freeagent/internal/postgres"
)

func (r Runtime) WizardDefaults(ctx context.Context, id string) (WizardDefaults, error) {
	rows, e := apppaths.Instances()
	if e != nil {
		return WizardDefaults{}, e
	}
	at := slices.IndexFunc(rows, func(v apppaths.Instance) bool { return v.CoreID == id && !v.Named })
	if at < 0 {
		return WizardDefaults{}, fail("local_only", "只有默认 Core 能创建向导")
	}
	config, e := harness.LoadConfig(rows[at].DataDir)
	if e != nil {
		return WizardDefaults{}, e
	}
	d := WizardDefaults{SourceCoreID: id, ModelID: config.DefaultModel, Model: config.DefaultModelConfig()}
	d.WorkspaceRoot, e = defaultWorkspaceRoot()
	if e != nil {
		return d, e
	}
	for n := 2; n < 4096; n++ {
		name := fmt.Sprintf("core-%d", n)
		base, e := apppaths.InstanceDirectory(name)
		if e != nil {
			return d, e
		}
		if !slices.ContainsFunc(rows, func(v apppaths.Instance) bool { return v.Name == name }) {
			if _, e = os.Lstat(base); errors.Is(e, os.ErrNotExist) {
				d.SuggestedName = name
				break
			}
		}
	}
	if d.ModelID == "" || !config.ProviderEnabled(d.Model) {
		d.ModelID = ""
		d.Model = harness.ModelConfig{}
		return d, nil
	}
	if d.Model.Key == "" {
		if d.Model.Provider != "echo" {
			d.ModelID = ""
		}
		d.ModelSource = "local"
		return d, nil
	}
	p, e := harness.NewKeyStore(rows[at].KeysFile).Find(d.Model.Key)
	if e != nil {
		d.ModelID = ""
		d.Model = harness.ModelConfig{}
		return d, nil
	}
	d.ProfileID, d.BaseURL, d.Protocol, d.KeySource, d.SourceRevision = p.ID, p.BaseURL, p.Protocol, p.Source, harness.ProviderCopyRevision(p)
	u, e := url.Parse(p.BaseURL)
	if e == nil {
		host := strings.ToLower(u.Hostname())
		if host == "localhost" || net.ParseIP(host).IsLoopback() {
			d.ModelSource = "local"
		} else if slices.Contains([]string{"api.openai.com", "api.anthropic.com", "api.deepseek.com", "generativelanguage.googleapis.com"}, host) {
			d.ModelSource = "official"
		}
	}
	return d, nil
}

func (r Runtime) wizardClient(ctx context.Context, w *Wizard, host bool) (*handoff.Client, error) {
	item, e := apppaths.FindInstance(w.Options.Name)
	if e != nil {
		return nil, e
	}
	if item.CoreID != w.CoreID || !item.Named {
		return nil, fail("identity", "目标身份已变化")
	}
	base := filepath.Dir(item.DataDir)
	id, e := fileops.DirectoryIdentity(base)
	if e != nil || id != w.DirectoryID {
		return nil, fail("identity", "目标目录身份已变化")
	}
	return instanceClient(ctx, item, host)
}

func (r Runtime) WizardStep(ctx context.Context, w *Wizard, step int) error {
	switch step {
	case 1:
		return r.createReserved(ctx, w)
	case 2:
		if e := r.Start(ctx, w.Options.Name); e != nil {
			return e
		}
		_, e := r.wizardClient(ctx, w, false)
		return e
	case 3:
		if !w.Options.ReuseProvider {
			return nil
		}
		current, e := r.WizardDefaults(ctx, w.Source.SourceCoreID)
		if e != nil {
			return e
		}
		if current.ModelID != w.Source.ModelID || hash(current.Model) != hash(w.Source.Model) || current.SourceRevision != w.Source.SourceRevision {
			return fail("stale_revision", "源模型或凭据已变化，请核对后重新创建向导")
		}
		client, e := r.wizardClient(ctx, w, true)
		if e != nil {
			return e
		}
		model := w.Source.Model
		if w.Source.ProfileID != "" {
			var p harness.KeyProfileView
			e := client.CoreSetup(ctx, map[string]string{"action": "copy-provider", "core_id": w.CoreID, "source_id": w.Source.SourceCoreID, "wizard_id": w.ID, "profile_id": w.Source.ProfileID, "source_revision": w.Source.SourceRevision}, &p)
			if e != nil {
				return e
			}
			w.ProfileID = p.ID
			model.Key = p.ID
		}
		return client.CoreSetup(ctx, map[string]any{"action": "model", "core_id": w.CoreID, "model_id": w.Source.ModelID, "model": model}, nil)
	case 4:
		client, e := r.wizardClient(ctx, w, true)
		if e != nil {
			return e
		}
		var space harness.Space
		e = client.CoreSetup(ctx, map[string]string{"action": "space", "core_id": w.CoreID, "wizard_id": w.ID}, &space)
		if e == nil {
			w.SpaceID = space.ID
		}
		return e
	case 5:
		if !w.Options.Receiving {
			return nil
		}
		if e := checkWizardWorkspace(w); e != nil {
			return e
		}
		setup, e := r.wizardClient(ctx, w, true)
		if e != nil {
			return e
		}
		if e = setup.CoreSetup(ctx, map[string]string{"action": "permission", "core_id": w.CoreID, "space_id": w.SpaceID, "wizard_id": w.ID}, nil); e != nil {
			return e
		}
		w.Sample = w.Options.Sample
		if w.AutoWorkspace {
			w.Sample = "freeagent-preflight.txt"
			path := filepath.Join(w.Options.Workspace, w.Sample)
			content := []byte("FreeAgent preflight\nWizard: " + w.ID + "\nRead-only sample.\n")
			f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if errors.Is(e, os.ErrExist) {
				info, ie := os.Lstat(path)
				if ie != nil || !info.Mode().IsRegular() {
					return fail("sample", "自检样本不是普通文件")
				}
				prior, re := os.ReadFile(path)
				if re != nil || string(prior) != string(content) {
					return fail("sample", "已有同名样本，未覆盖")
				}
			} else if e != nil {
				return e
			} else {
				_, e = f.Write(content)
				e = errors.Join(e, f.Sync(), f.Close())
				if e != nil {
					return e
				}
			}
		}
		var status struct {
			Settings harness.MailboxSettings `json:"settings"`
		}
		client, e := r.wizardClient(ctx, w, false)
		if e != nil {
			return e
		}
		if e = client.Mailbox(ctx, map[string]string{"action": "status"}, &status); e != nil {
			return e
		}
		return client.Mailbox(ctx, harness.MailboxCommand{Action: "configure", ExpectedRevision: &status.Settings.Revision, SpaceID: w.SpaceID, Directory: w.Options.Workspace, Sample: w.Sample, Enabled: false}, nil)
	case 6:
		// Prepare the common mailbox and A only once; retry inspects actual IDs.
		box, e := r.InspectMailbox(w.Options.Mailbox)
		if e != nil {
			return e
		}
		if box.State == "absent" {
			id, e := r.InitMailbox(ctx, w.Options.Mailbox)
			if e != nil {
				return e
			}
			box, e = r.InspectMailbox(w.Options.Mailbox)
			if e != nil || box.CoreID != id {
				return fail("mailbox", "邮箱身份未核实")
			}
		}
		if w.MailboxID != "" && box.CoreID != w.MailboxID {
			return fail("identity", "邮箱已被替换")
		}
		w.MailboxID = box.CoreID
		if box.State == "stopped" {
			if _, e = r.StartMailbox(ctx, box.Name, box.CoreID); e != nil {
				return e
			}
		} else if box.State != "running" {
			return fail("mailbox", "邮箱尚未就绪，请重试")
		}
		rows, e := apppaths.Instances()
		if e != nil {
			return e
		}
		at := slices.IndexFunc(rows, func(v apppaths.Instance) bool { return v.CoreID == w.Source.SourceCoreID })
		if at < 0 {
			return fail("identity", "源 Core 不存在")
		}
		source := w.Source.ModelSource
		if source == "" {
			source = w.Options.ModelSource
		}
		if e = r.pairWizardCore(ctx, rows[at], box, source); e != nil {
			return e
		}
		a, e := Client(ctx, rows[at])
		if e != nil {
			return e
		}
		if e = a.Mailbox(ctx, map[string]string{"action": "activate"}, nil); e != nil {
			return e
		}
		target, e := apppaths.FindInstance(w.Options.Name)
		if e != nil || target.CoreID != w.CoreID {
			return fail("identity", "目标身份已变化")
		}
		if e = r.pairWizardCore(ctx, target, box, w.Options.ModelSource); e != nil {
			return e
		}
		return a.Mailbox(ctx, map[string]string{"action": "sync"}, nil)
	case 7:
		client, e := r.wizardClient(ctx, w, false)
		if e != nil {
			return e
		}
		if e = client.Mailbox(ctx, map[string]string{"action": "activate"}, nil); e != nil {
			return e
		}
		return client.Mailbox(ctx, map[string]string{"action": "sync"}, nil)
	case 8:
		if !w.Options.Receiving {
			return nil
		}
		if e := checkWizardWorkspace(w); e != nil {
			return e
		}
		client, e := r.wizardClient(ctx, w, false)
		if e != nil {
			return e
		}
		var status struct {
			Settings harness.MailboxSettings `json:"settings"`
		}
		if e = client.Mailbox(ctx, map[string]string{"action": "status"}, &status); e != nil {
			return e
		}
		if status.Settings.Enabled && status.Settings.SpaceID == w.SpaceID && status.Settings.Directory == w.Options.Workspace && status.Settings.Sample == w.Sample {
			return nil
		}
		return client.Mailbox(ctx, harness.MailboxCommand{Action: "configure", ExpectedRevision: &status.Settings.Revision, SpaceID: w.SpaceID, Directory: w.Options.Workspace, Sample: w.Sample, Enabled: true}, nil)
	}
	return fail("step", "未知创建步骤")
}

func checkWizardWorkspace(w *Wizard) error {
	current, e := fileops.CanonicalPath(w.Options.Workspace)
	if e != nil || current != w.Options.Workspace {
		return fail("workspace", "工作区路径已变化")
	}
	id, e := fileops.DirectoryIdentity(current)
	if e != nil || id != w.WorkspaceID {
		return fail("workspace", "工作区已被替换")
	}
	return validateWorkspace(current)
}

func (r Runtime) pairWizardCore(ctx context.Context, item apppaths.Instance, box Mailbox, source string) error {
	raw, e := os.ReadFile(filepath.Join(item.DataDir, "mailbox.json"))
	if e == nil {
		var pair struct {
			CoordID string `json:"coord_id"`
		}
		if json.Unmarshal(raw, &pair) != nil || pair.CoordID != box.CoreID {
			return fail("mailbox", "该 Core 已加入其他邮箱，不自动覆盖")
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return e
	}
	return r.Pair(ctx, item.Name, box.Name, source)
}

func (r Runtime) createReserved(ctx context.Context, w *Wizard) error {
	release, e := apppaths.LockPrivateState("instance-lifecycle")
	if e != nil {
		return e
	}
	defer release()
	if os.Getenv(postgres.ServiceFileEnv) != "" {
		return fail("postgres", "需要独立托管 PostgreSQL")
	}
	root := w.Options.WorkspaceRoot
	if w.RootID != "" {
		id, e := fileops.DirectoryIdentity(root)
		if e != nil || id != w.RootID {
			return fail("workspace", "工作区根目录已变化")
		}
	}
	if e = validateWorkspace(root); e != nil {
		return e
	}
	if e = os.MkdirAll(root, 0700); e != nil {
		return fail("workspace", "工作区根目录无法创建，请选择有权限的目录；原路径未替换")
	}
	w.RootID, e = fileops.DirectoryIdentity(root)
	if e != nil {
		return e
	}
	base, e := apppaths.InstanceDirectory(w.Options.Name)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(base), 0700); e != nil {
		return e
	}
	if e = os.Mkdir(base, 0700); e == nil {
		if e = os.WriteFile(filepath.Join(base, "onboarding.id"), []byte(w.ID), 0600); e != nil {
			return e
		}
	} else if !errors.Is(e, os.ErrExist) {
		return e
	}
	info, e := os.Lstat(base)
	if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fail("identity", "实例目录不是普通目录")
	}
	marker, e := os.ReadFile(filepath.Join(base, "onboarding.id"))
	if e != nil || string(marker) != w.ID {
		return fail("conflict", "目录不属于本次向导，未认领")
	}
	dirID, e := fileops.DirectoryIdentity(base)
	if e != nil {
		return e
	}
	if w.DirectoryID != "" && w.DirectoryID != dirID {
		return fail("identity", "实例目录已变化")
	}
	w.DirectoryID = dirID
	if w.AutoWorkspace {
		if e = os.Mkdir(w.Options.Workspace, 0700); e == nil {
			identity, ie := fileops.DirectoryIdentity(w.Options.Workspace)
			if ie != nil {
				return ie
			}
			if e = os.WriteFile(filepath.Join(base, "workspace.id"), []byte(identity), 0600); e != nil {
				return e
			}
		} else if errors.Is(e, os.ErrExist) {
			marker, e = os.ReadFile(filepath.Join(base, "workspace.id"))
			identity, ie := fileops.DirectoryIdentity(w.Options.Workspace)
			if e != nil || ie != nil || string(marker) != identity {
				return fail("workspace", "工作区被其他对象占用，未自动授权")
			}
		} else {
			return e
		}
	} else if e = os.MkdirAll(w.Options.Workspace, 0700); e != nil {
		return e
	}
	workID, e := fileops.DirectoryIdentity(w.Options.Workspace)
	if e != nil {
		return e
	}
	if w.WorkspaceID != "" && w.WorkspaceID != workID {
		return fail("workspace", "工作区已被替换")
	}
	w.WorkspaceID = workID
	if e = checkWizardWorkspace(w); e != nil {
		return e
	}
	data := filepath.Join(base, apppaths.DataFormat)
	if _, e = os.Stat(filepath.Join(data, postgres.ConfigFile)); errors.Is(e, os.ErrNotExist) {
		if entries, re := os.ReadDir(data); re == nil && len(entries) > 0 {
			return fail("incomplete", "数据库初始化未完成；保留目录，请在本机核对")
		}
		if e = harness.InitWorkspaceStore(ctx, data); e != nil {
			return e
		}
	} else if e != nil {
		return e
	}
	if _, e = os.Stat(filepath.Join(data, "config.json")); errors.Is(e, os.ErrNotExist) {
		e = harness.WriteConfig(data, harness.InitialWorkspaceConfig(w.Options.Workspace))
	}
	if e != nil {
		return e
	}
	config, e := harness.LoadConfig(data)
	if e != nil || config.Workspace != w.Options.Workspace {
		return fail("workspace", "目标配置的工作区不符")
	}
	connection, e := postgres.Read(filepath.Join(data, postgres.ConfigFile))
	if e != nil {
		return e
	}
	if w.CoreID != "" && w.CoreID != connection.CoreID {
		return fail("identity", "目标 Core 已变化")
	}
	w.CoreID = connection.CoreID
	_, e = apppaths.RegisterInstance(apppaths.Instance{Name: w.Options.Name, CoreID: w.CoreID, DataDir: data, KeysFile: filepath.Join(base, "keys.json"), Named: true})
	return e
}
