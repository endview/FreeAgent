package instancehost

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/endview/freeagent/internal/apppaths"
	"github.com/endview/freeagent/internal/fileops"
	"github.com/endview/freeagent/internal/harness"
)

type WizardOptions struct {
	Name          string `json:"name"`
	WorkspaceRoot string `json:"workspace_root"`
	Workspace     string `json:"workspace"`
	Mailbox       string `json:"mailbox"`
	ModelSource   string `json:"model_source"`
	ReuseProvider bool   `json:"reuse_provider"`
	Receiving     bool   `json:"receiving"`
	Sample        string `json:"sample"`
}
type WizardDefaults struct {
	WorkspaceRoot  string              `json:"workspace_root"`
	SuggestedName  string              `json:"suggested_name"`
	SourceCoreID   string              `json:"source_core_id"`
	ModelID        string              `json:"model_id"`
	Model          harness.ModelConfig `json:"model"`
	ProfileID      string              `json:"profile_id"`
	BaseURL        string              `json:"base_url"`
	Protocol       string              `json:"protocol"`
	KeySource      string              `json:"key_source"`
	SourceRevision string              `json:"source_revision"`
	ModelSource    string              `json:"model_source"`
}
type Wizard struct {
	ID               string         `json:"id"`
	Hash             string         `json:"hash"`
	InputHash        string         `json:"input_hash"`
	Options          WizardOptions  `json:"options"`
	Source           WizardDefaults `json:"source"`
	CoreID           string         `json:"core_id"`
	DirectoryID      string         `json:"directory_id"`
	RootID           string         `json:"root_id"`
	MailboxID        string         `json:"mailbox_id"`
	ProfileID        string         `json:"profile_id"`
	SpaceID          string         `json:"space_id"`
	Sample           string         `json:"sample"`
	AutoWorkspace    bool           `json:"auto_workspace"`
	WorkspaceID      string         `json:"workspace_id"`
	Step             int            `json:"step"`
	Status           string         `json:"status"`
	Reason           string         `json:"reason,omitempty"`
	Intent           string         `json:"intent,omitempty"`
	Created          time.Time      `json:"created"`
	Expires          time.Time      `json:"expires"`
	SettingsRevision uint64         `json:"settings_revision"`
}
type WizardBackend interface {
	WizardDefaults(context.Context, string) (WizardDefaults, error)
	WizardStep(context.Context, *Wizard, int) error
}

// WizardCommand is deliberately outside the public preview/submit envelope.
// Every step and its outputs are saved; a retry retains the same wizard ID.
func (m *Manager) WizardCommand(ctx context.Context, c Command, a Actor) (Wizard, error) {
	if a.Public {
		return Wizard{}, fail("local_only", "创建向导仅限本机管理员")
	}
	b, ok := m.Backend.(WizardBackend)
	if !ok {
		return Wizard{}, fail("unavailable", "此主机不支持创建向导")
	}
	j, path, release, err := m.load()
	if err != nil {
		return Wizard{}, err
	}
	defer release()
	if c.Action == "wizard.preview" {
		if c.Wizard == nil || !keyPattern.MatchString(c.RequestKey) {
			return Wizard{}, fail("input", "缺少向导参数和请求号")
		}
		options := *c.Wizard
		inputHash := hash(options)
		for _, w := range j.Wizards {
			if w.ID == c.RequestKey {
				if inputHash != w.InputHash {
					return Wizard{}, fail("conflict", "向导已变化")
				}
				return w, nil
			}
		}
		if len(j.Wizards) >= 4096 {
			return Wizard{}, fail("capacity", "向导记录已满")
		}
		source, e := b.WizardDefaults(ctx, m.CoreID)
		if e != nil {
			return Wizard{}, e
		}
		if options.Name == "" {
			options.Name = source.SuggestedName
		}
		if _, e = apppaths.InstanceDirectory(options.Name); e != nil {
			return Wizard{}, e
		}
		rows, e := m.Backend.List(ctx)
		if e != nil {
			return Wizard{}, e
		}
		if slices.ContainsFunc(rows, func(v View) bool { return v.Name == options.Name }) {
			return Wizard{}, fail("conflict", "实例名已存在")
		}
		if options.ModelSource == "" {
			options.ModelSource = source.ModelSource
		}
		if options.ModelSource != "local" && options.ModelSource != "official" && options.ModelSource != "relay" {
			return Wizard{}, fail("source", "请选择模型来源")
		}
		if options.Mailbox == "" {
			options.Mailbox = "team"
		}
		if _, e = mailboxDirectory(options.Mailbox); e != nil {
			return Wizard{}, e
		}
		if options.ReuseProvider && source.ModelID == "" {
			return Wizard{}, fail("provider", "A 没有可复用的默认 Provider，请先配置模型")
		}
		if options.Receiving && !options.ReuseProvider {
			return Wizard{}, fail("provider", "独立配置模型后才能开启接单")
		}
		root := j.Settings.WorkspaceRoot
		if root != "" {
			identity, e := fileops.DirectoryIdentity(root)
			if e != nil || identity != j.Settings.WorkspaceID {
				return Wizard{}, fail("workspace", "已登记工作区根目录不可用，请重新登记")
			}
		} else {
			root = options.WorkspaceRoot
			if root == "" {
				root = source.WorkspaceRoot
			}
		}
		if !filepath.IsAbs(root) {
			return Wizard{}, fail("workspace", "需要工作区根目录绝对路径")
		}
		root, e = fileops.CanonicalPath(root)
		if e != nil {
			return Wizard{}, fail("workspace", "工作区根目录不可用")
		}
		if e = validateWorkspace(root); e != nil {
			return Wizard{}, e
		}
		options.WorkspaceRoot = root
		auto := options.Workspace == ""
		if auto {
			options.Workspace = filepath.Join(root, options.Name)
		}
		resolved, e := fileops.CanonicalPath(options.Workspace)
		if e != nil || !filepath.IsAbs(options.Workspace) || resolved != filepath.Clean(options.Workspace) {
			return Wizard{}, fail("workspace", "工作区路径含链接或无效")
		}
		options.Workspace = resolved
		if e = validateWorkspace(resolved); e != nil {
			return Wizard{}, e
		}
		if _, e := os.ReadDir(resolved); e == nil {
			auto = false
			if options.Receiving && options.Sample == "" {
				return Wizard{}, fail("workspace", "已有工作区需提供样本；请先关闭默认接单并核对目录")
			}
		} else if !errors.Is(e, os.ErrNotExist) {
			return Wizard{}, e
		}
		if !auto && options.Receiving && options.Sample == "" {
			return Wizard{}, fail("sample", "自定义工作区接单须选择现有样本")
		}
		rootID, e := fileops.DirectoryIdentity(root)
		if e != nil && !errors.Is(e, os.ErrNotExist) {
			return Wizard{}, fail("workspace", "工作区根目录身份无法核实")
		}
		w := Wizard{ID: c.RequestKey, InputHash: inputHash, Options: options, Source: source, AutoWorkspace: auto, RootID: rootID, SettingsRevision: j.Settings.Revision, Status: "preview", Created: time.Now().UTC(), Expires: time.Now().UTC().Add(15 * time.Minute)}
		w.Hash = hash(w)
		j.Wizards = append(j.Wizards, w)
		return w, save(path, j)
	}
	at := slices.IndexFunc(j.Wizards, func(w Wizard) bool { return w.ID == c.ID })
	if at < 0 {
		return Wizard{}, fail("not_found", "向导记录不存在")
	}
	w := j.Wizards[at]
	if c.Hash == "" || w.Hash != c.Hash {
		return w, fail("stale_revision", "请核对原向导")
	}
	if c.Action != "wizard.step" || c.Step < 1 || c.Step > 8 {
		return w, fail("action", "未知向导动作")
	}
	if c.Step <= w.Step {
		return w, nil
	}
	if c.Step != w.Step+1 {
		return w, fail("state", "先完成上一项步骤")
	}
	if w.Status == "preview" {
		if time.Now().After(w.Expires) {
			return w, fail("expired", "预览已过期，请重新预览")
		}
		if w.SettingsRevision != j.Settings.Revision {
			return w, fail("stale_revision", "工作区设置已变化，请重新预览")
		}
	}
	w.Status = "running"
	w.Reason = ""
	// Only cross-store operations require an intent; the reserved local artifacts
	// are found using their own wizard/instance IDs on retry.
	switch w.Step + 1 {
	case 3, 6:
		w.Intent = fmt.Sprintf("step_%d", w.Step+1)
	}
	j.Wizards[at] = w
	if err = save(path, j); err != nil {
		return w, err
	}
	err = b.WizardStep(ctx, &w, w.Step+1)
	if err != nil {
		w.Status = "paused"
		w.Reason = wizardStepFailure(w.Step+1, err)
	} else {
		w.Step++
		if w.Step == 1 && j.Settings.WorkspaceRoot == "" {
			j.Settings.CoreID = m.CoreID
			j.Settings.WorkspaceRoot = w.Options.WorkspaceRoot
			j.Settings.WorkspaceID = w.RootID
			j.Settings.Revision++
		}
		w.Intent = ""
		if w.Step == 8 {
			w.Status = "done"
		}
	}
	j.Wizards[at] = w
	if e := save(path, j); e != nil {
		return w, e
	}
	return w, nil
}

func wizardStepFailure(step int, err error) string {
	var detail *Failure
	if errors.As(err, &detail) {
		return detail.Message
	}
	reasons := [...]string{"", "实例或工作区未完成，请核对目录和托管 PostgreSQL。", "未核实目标 Owner 已启动。", "模型配置未完成，请核对源凭据和目标状态。", "未确认专用空间已创建。", "只读目录或样本未通过检查。", "邮箱启动或配对未核实。", "未确认目标已激活收发。", "接单设置未保存，请核对预检状态。"}
	return reasons[step]
}
