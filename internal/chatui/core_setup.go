package chatui

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"

	"github.com/endview/freeagent/internal/apppaths"
	"github.com/endview/freeagent/internal/harness"
	"github.com/endview/freeagent/internal/postgres"
)

// This surface accepts human host-admin actions only, never public requests,
// channel credentials or model operations. Secrets have no request fields.
type CoreSetupCommand struct {
	Action         string              `json:"action"`
	CoreID         string              `json:"core_id"`
	WizardID       string              `json:"wizard_id"`
	SpaceID        string              `json:"space_id"`
	ModelID        string              `json:"model_id"`
	Model          harness.ModelConfig `json:"model"`
	SourceID       string              `json:"source_id"`
	ProfileID      string              `json:"profile_id"`
	SourceRevision string              `json:"source_revision"`
	Mailbox        string              `json:"mailbox"`
	MailboxID      string              `json:"mailbox_id"`
	ModelSource    string              `json:"model_source"`
}

func (server *Server) coreSetupAPI(w http.ResponseWriter, r *http.Request) {
	if _, public := publicRequestFrom(r.Context()); public || !server.isAttachRequest(r) {
		server.writeError(w, 403, "local_only", "仅限本机管理员")
		return
	}
	var c CoreSetupCommand
	if !server.readBody(w, r, &c) {
		return
	}
	item, found, err := apppaths.InstanceForData(server.tasks.DataDir())
	if err != nil || !found || !item.Named && c.Action != "pair" || c.CoreID != server.tasks.CoreID() {
		server.writeError(w, 403, "target", "目标不是已登记的命名 Core")
		return
	}
	var result any = map[string]bool{"saved": true}
	switch c.Action {
	case "copy-provider":
		items, e := apppaths.Instances()
		at := slices.IndexFunc(items, func(v apppaths.Instance) bool { return !v.Named && v.CoreID == c.SourceID && v.CoreID != item.CoreID })
		if e != nil || at < 0 {
			err = harness.ErrPermissionDenied
			break
		}
		result, err = server.tasks.CopyOnboardingProvider(r.Context(), harness.NewKeyStore(items[at].KeysFile), c.ProfileID, c.WizardID, c.SourceRevision)
	case "pair":
		dir, e := apppaths.InstanceDirectory("mailbox-" + c.Mailbox)
		if e != nil {
			err = e
			break
		}
		box, e := postgres.Read(filepath.Join(dir, postgres.ConfigFile))
		if e != nil || box.CoreID == "" || box.CoreID != c.MailboxID {
			err = harness.ErrPermissionDenied
			break
		}
		raw, e := os.ReadFile(filepath.Join(item.DataDir, "mailbox.json"))
		if e == nil {
			var pair struct {
				CoordID string `json:"coord_id"`
			}
			if json.Unmarshal(raw, &pair) != nil || pair.CoordID != c.MailboxID {
				err = harness.ErrPermissionDenied
				break
			}
		} else if !errors.Is(e, os.ErrNotExist) {
			err = e
			break
		}
		err = server.tasks.PairMailboxLive(r.Context(), dir, c.ModelSource)
	case "disable.prepare":
		err = server.tasks.QuiesceMailbox(r.Context())
	case "model":
		if c.Model.Key != "" {
			if _, err = server.tasks.Keys().Resolve(c.Model.Key); err != nil {
				break
			}
		}
		config := server.tasks.Config()
		if config.Models[c.ModelID] != c.Model || config.DefaultModel != c.ModelID {
			_, err = server.applyDirectControl(r.Context(), "", "", harness.ControlSetModelProfile, map[string]any{"id": c.ModelID, "provider": c.Model.Provider, "key": c.Model.Key, "model": c.Model.Model, "capabilities": c.Model.Capabilities, "default": true})
		}
		if err == nil && !config.ProviderEnabled(c.Model) {
			_, err = server.applyDirectControl(r.Context(), "", "", harness.ControlSetProviderEnabled, map[string]any{"id": c.Model.Key, "enabled": true})
		}
	case "space":
		result, err = server.tasks.EnsureOnboardingSpace(r.Context(), c.WizardID)
	case "permission":
		space, e := server.tasks.EnsureOnboardingSpace(r.Context(), c.WizardID)
		if e != nil || space.ID != c.SpaceID {
			err = harness.ErrPermissionDenied
			break
		}
		permission, e := server.tasks.SpacePermission(r.Context(), c.SpaceID)
		if e != nil {
			err = e
			break
		}
		if permission.Mode == harness.PermissionAsk {
			break
		}
		if permission.Mode != harness.PermissionNone {
			err = harness.ErrApprovalChanged
			break
		}
		_, err = server.applyDirectControl(r.Context(), "", "", harness.ControlSetSpacePermission, map[string]any{"space_id": c.SpaceID, "mode": "ask"})
	default:
		server.writeError(w, 400, "action", "未知创建步骤")
		return
	}
	if err != nil {
		server.fail(w, err)
	} else {
		server.writeJSON(w, 200, result)
	}
}
