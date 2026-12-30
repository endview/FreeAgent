package chatui

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/endview/freeagent/internal/harness"
	"github.com/endview/freeagent/internal/instancehost"
	"github.com/endview/freeagent/internal/publicweb"
)

// SetHostManagement is configured by the host executable, not by model or channel input.
func (s *Server) SetHostManagement(m *instancehost.Manager) { s.hostManagement = m }

func (s *Server) instancesAPI(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/api/instances" {
		return false
	}
	public, remote := publicRequestFrom(r.Context())
	actor := instancehost.Actor{Public: remote}
	if remote {
		id, epoch, release, err := publicweb.LockAdministrator(s.tasks.DataDir())
		if release != nil {
			release()
		}
		if err != nil || id != public.Session.AccountID {
			s.writeError(w, 403, "account", "无法验证管理员账号")
			return true
		}
		actor.AccountID, actor.Epoch = id, epoch
	}
	m := s.hostManagement
	if m == nil {
		if r.Method == http.MethodGet {
			s.writeJSON(w, 200, instancehost.Snapshot{Local: !remote, Instances: []instancehost.View{{Name: "当前 Core", CoreID: s.tasks.CoreID(), Current: true, State: "running", Paired: s.tasks.MailboxPaired(), Model: s.tasks.Config().DefaultModel}}, Requests: []instancehost.Request{}})
		} else {
			s.writeError(w, 403, "host_management_unavailable", "请从默认 Core 的本机管理入口办理")
		}
		return true
	}
	failure := func(err error) {
		var e *instancehost.Failure
		if errors.As(err, &e) {
			status := 409
			if e.Code == "local_only" || e.Code == "disabled" || e.Code == "target" {
				status = 403
			}
			s.writeError(w, status, e.Code, e.Message)
		} else {
			s.writeError(w, 500, "host_management", "本机实例管理未完成，请在本机查看诊断；不会自动重试")
		}
	}
	if r.Method == http.MethodGet {
		if id := r.URL.Query().Get("id"); id != "" {
			result, err := m.Inspect(id, actor)
			if err != nil {
				failure(err)
			} else {
				s.writeJSON(w, 200, result)
			}
			return true
		}
		result, err := m.Snapshot(r.Context(), actor)
		if err != nil {
			failure(err)
		} else {
			s.writeJSON(w, 200, result)
		}
		return true
	}
	if r.Method != http.MethodPost {
		s.writeError(w, 405, "method", "Unsupported method")
		return true
	}
	var c instancehost.Command
	if !s.readBody(w, r, &c) {
		return true
	}
	// The public whitelist admits one narrow endpoint; each action is checked again.
	if remote {
		switch c.Action {
		case "preview", "submit", "approve", "rename", "avatar", "responsibility", "enroll.preview", "enroll.step":
		default:
			s.writeError(w, 403, "local_only", "此操作只能在本机办理")
			return true
		}
		release, err := harness.BeginPublicSettingsDecision(r.Context(), true)
		if err != nil {
			s.adminDecisionFailure(w, err)
			return true
		}
		defer release()
	}
	ctx, cancel := context.WithTimeout(s.ctx, 90*time.Second)
	defer cancel()
	switch c.Action {
	case "enroll.policy":
		if c.Access == nil {
			s.writeError(w, 400, "settings", "缺少接入授权")
			return true
		}
		if err := m.SetRoomAccess(ctx, *c.Access, actor); err != nil {
			failure(err)
		} else {
			s.writeJSON(w, 200, map[string]bool{"saved": true})
		}
	case "enroll.preview", "enroll.step":
		result, err := m.Enroll(ctx, c, actor)
		if err != nil {
			failure(err)
		} else {
			s.writeJSON(w, 200, result)
		}
	case "rename", "avatar", "responsibility":
		if err := m.Rename(ctx, c, actor); err != nil {
			failure(err)
		} else {
			s.writeJSON(w, 200, map[string]bool{"saved": true})
		}
	case "wizard.preview", "wizard.step":
		result, err := m.WizardCommand(ctx, c, actor)
		if err != nil {
			failure(err)
		} else {
			s.writeJSON(w, 200, result)
		}
	case "configure":
		if c.Settings == nil {
			s.writeError(w, 400, "settings", "缺少设置")
			break
		}
		if err := m.Configure(ctx, *c.Settings, c.Revision); err != nil {
			failure(err)
		} else {
			s.writeJSON(w, 200, map[string]bool{"saved": true})
		}
	case "preview":
		result, err := m.Preview(ctx, c, actor)
		if err != nil {
			failure(err)
		} else {
			s.writeJSON(w, 200, result)
		}
	case "submit", "approve", "reject":
		result, err := m.Decide(ctx, c, actor)
		if err != nil {
			failure(err)
		} else {
			s.writeJSON(w, 200, result)
		}
	case "entry":
		result, err := m.Backend.Entry(ctx, c.Target)
		if err != nil {
			failure(err)
		} else {
			s.writeJSON(w, 200, map[string]string{"url": result})
		}
	default:
		s.writeError(w, 400, "action", "未知主机管理动作")
	}
	return true
}
