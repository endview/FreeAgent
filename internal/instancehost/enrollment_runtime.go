package instancehost

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/endview/freeagent/internal/apppaths"
	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/fileops"
	"github.com/endview/freeagent/internal/harness"
)

func (r Runtime) enrollmentRoom(ctx context.Context, host string, change *coord.Command) (coord.GroupView, error) {
	var v coord.GroupView
	items, e := apppaths.Instances()
	at := slices.IndexFunc(items, func(item apppaths.Instance) bool { return !item.Named && item.CoreID == host })
	if e != nil || at < 0 {
		return v, fail("identity", "请在默认 Core 核对主机身份")
	}
	client, e := Client(ctx, items[at])
	if e != nil {
		return v, e
	}
	cmd := coord.Command{Action: "group.get"}
	if change != nil {
		cmd = *change
	}
	e = client.Coordinate(ctx, cmd, &v)
	return v, e
}

func bindExisting(w *Wizard, row View) error {
	item, err := named(row.Name)
	if err != nil || item.CoreID != row.CoreID || !row.Named || row.State == "unverified" {
		return fail("identity", "实例身份或状态无法核实")
	}
	if row.Paired && row.MailboxID != w.MailboxID {
		return fail("mailbox", "已连接其他协作组，不能自动切换")
	}
	config, err := harness.LoadConfig(item.DataDir)
	if err != nil || config.Workspace != w.Options.Workspace {
		return fail("workspace", "现有实例的工作区与授权范围不符")
	}
	w.CoreID = item.CoreID
	w.AutoWorkspace = false
	w.DirectoryID, err = fileops.DirectoryIdentity(filepath.Dir(item.DataDir))
	if err != nil {
		return err
	}
	w.WorkspaceID, err = fileops.DirectoryIdentity(config.Workspace)
	if err != nil {
		return err
	}
	if config.DefaultModel != "" {
		if !config.ProviderEnabled(config.DefaultModelConfig()) || config.DefaultModel != row.Model {
			return fail("model", "请先在目标 Core 修复当前模型")
		}
		w.Options.ReuseProvider = false
	} else if len(config.Models) > 0 {
		return fail("model", "请先在目标 Core 选定模型")
	}
	return checkWizardWorkspace(w)
}

func enrollmentTarget(w *Wizard) (apppaths.Instance, error) {
	item, err := named(w.Options.Name)
	if err != nil || item.CoreID != w.CoreID {
		return item, fail("identity", "目标实例已变化")
	}
	dir, err := fileops.DirectoryIdentity(filepath.Dir(item.DataDir))
	if err != nil || dir != w.DirectoryID {
		return item, fail("identity", "实例目录已变化")
	}
	cfg, err := harness.LoadConfig(item.DataDir)
	if err != nil || cfg.Workspace != w.Options.Workspace {
		return item, fail("workspace", "目标工作区已变化")
	}
	return item, checkWizardWorkspace(w)
}

func (r Runtime) enrollStep(ctx context.Context, p *enrollmentPlan, g roomGrant, step int) error {
	w := &p.Wizard
	v := p.View
	if step == 1 && v.Input.ExistingID == "" {
		return r.createReserved(ctx, w)
	}
	item, e := enrollmentTarget(w)
	if e != nil {
		return e
	}
	switch step {
	case 1:
		return nil
	case 2:
		return r.startBound(ctx, item.Name, w.CoreID)
	case 3:
		config, e := harness.LoadConfig(item.DataDir)
		if e != nil {
			return e
		}
		if !w.Options.ReuseProvider {
			if config.DefaultModel != v.Model || !config.ProviderEnabled(config.DefaultModelConfig()) {
				return fail("stale_revision", "模型选择已变化")
			}
			return nil
		}
		if len(config.Models) > 0 && (len(config.Models) != 1 || config.DefaultModel != w.Source.ModelID) {
			return fail("stale_revision", "目标已有模型，请重新核对")
		}
		if v.Copy {
			if !g.AllowCopy {
				return fail("disabled", "未授权模型复用")
			}
			// Previously created, empty instances have no local wizard marker.
			// Create it exclusively, and only for the verified data directory.
			if v.Input.ExistingID != "" {
				marker := filepath.Join(filepath.Dir(item.DataDir), "onboarding.id")
				f, e := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				if e == nil {
					_, err := f.WriteString(w.ID)
					if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
						return err
					}
				} else if !errors.Is(e, os.ErrExist) {
					return e
				}
				raw, e := os.ReadFile(marker)
				if e != nil || string(raw) != w.ID {
					return fail("identity", "原接入记录不符，请在本机核对")
				}
			}
		}
		return r.WizardStep(ctx, w, 3)
	case 4:
		if !v.Input.Replies {
			return nil
		}
		client, e := r.wizardClient(ctx, w, false)
		if e != nil {
			return e
		}
		var flags harness.CoordinationSettings
		if e = client.Coordinate(ctx, coord.Command{Action: "settings"}, &flags); e != nil {
			return e
		}
		if flags.Rooms && flags.SpaceID != "" {
			w.SpaceID = flags.SpaceID
			return nil
		}
		return r.WizardStep(ctx, w, 4)
	case 5:
		// Unlike a local wizard this cannot create, start or change a mailbox.
		client, e := r.wizardClient(ctx, w, true)
		if e != nil {
			return e
		}
		return client.CoreSetup(ctx, map[string]string{"action": "pair", "core_id": w.CoreID, "mailbox": g.Mailbox, "mailbox_id": g.MailboxID, "model_source": w.Options.ModelSource}, nil)
	case 6:
		return r.WizardStep(ctx, w, 7)
	case 7:
		if !v.Input.Replies {
			return nil
		}
		client, e := r.wizardClient(ctx, w, false)
		if e != nil {
			return e
		}
		var old harness.CoordinationSettings
		if e = client.Coordinate(ctx, coord.Command{Action: "settings"}, &old); e != nil {
			return e
		}
		if !old.Enabled && (old.Writes || old.RoomTools) {
			return fail("state", "请在目标 Core 核对已停用的协作权限")
		}
		if old.Rooms && old.SpaceID != w.SpaceID {
			return fail("stale_revision", "点名空间已变化，请重新预览")
		}
		if old.Enabled && old.Rooms && (!v.Input.Tools || old.RoomTools) {
			return nil
		}
		args, _ := json.Marshal(map[string]bool{"rooms": true, "room_tools": old.RoomTools || v.Input.Tools, "writes": old.Writes})
		var updated harness.CoordinationSettings
		return client.Coordinate(ctx, coord.Command{Action: "configure", Revision: old.Revision, Enabled: true, Target: w.SpaceID, Arguments: args}, &updated)
	case 8:
		client, e := r.wizardClient(ctx, w, false)
		if e != nil {
			return e
		}
		config, e := harness.LoadConfig(item.DataDir)
		if e != nil || config.DefaultModel != v.Model || !config.ProviderEnabled(config.DefaultModelConfig()) {
			return fail("model", "目标模型尚未就绪")
		}
		var flags harness.CoordinationSettings
		if e = client.Coordinate(ctx, coord.Command{Action: "settings"}, &flags); e != nil {
			return e
		}
		if v.Input.Replies && (!flags.Enabled || !flags.Rooms || flags.SpaceID != w.SpaceID || v.Input.Tools && !flags.RoomTools) {
			return fail("state", "点名回复未就绪")
		}
		room, e := checkRoom(ctx, r, g)
		if e != nil {
			return e
		}
		if !slices.Contains(room.Paired, w.CoreID) {
			return fail("mailbox", "目标的协作连接未验证")
		}
		if !slices.Contains(room.Members, w.CoreID) {
			if room.Revision != p.RoomRevision {
				return fail("stale_revision", "成员已变化，请重新预览")
			}
			members := slices.DeleteFunc(slices.Clone(room.Members), func(id string) bool { return id == g.Host })
			_, e = r.enrollmentRoom(ctx, g.Host, &coord.Command{Action: "group.configure", Revision: room.Revision, Target: g.MailboxID, Members: append(members, w.CoreID), Enabled: true})
			if e != nil {
				return e
			}
			room, e = checkRoom(ctx, r, g)
			if e != nil {
				return e
			}
		}
		if !slices.Contains(room.Members, w.CoreID) {
			return fail("state", "入房结果待核实")
		}
		return nil
	}
	return fail("action", "未知接入步骤")
}
