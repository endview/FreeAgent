package chatui

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"

	"github.com/endview/freeagent/internal/harness"
	"github.com/endview/freeagent/internal/instancehost"
)

type mailboxTarget struct {
	CoreID   string `json:"core_id"`
	Name     string `json:"name"`
	Eligible bool   `json:"eligible"`
	Reason   string `json:"reason"`
}

func (s *Server) localMailboxTargets(ctx context.Context) ([]mailboxTarget, error) {
	var pair struct {
		CoordID string `json:"coord_id"`
	}
	raw, err := os.ReadFile(filepath.Join(s.tasks.DataDir(), "mailbox.json"))
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(raw, &pair) != nil || pair.CoordID == "" {
		return nil, harness.ErrStoreFormat
	}
	runtime := instancehost.Runtime{}
	rows, err := runtime.List(ctx)
	if err != nil {
		return nil, err
	}
	targets := []mailboxTarget{}
	for _, v := range rows {
		if v.CoreID == s.tasks.CoreID() {
			continue
		}
		reason := ""
		switch {
		case v.MailboxID != pair.CoordID:
			reason = "未加入同一邮箱"
		case v.State != "running":
			reason = "离线或运行状态未核实"
		case !v.Receiving:
			reason = "未开启接单"
		case !runtime.ReceiveReady(ctx, v.Name, v.CoreID):
			reason = "邮箱、模型或读取权限未核实"
		}
		targets = append(targets, mailboxTarget{CoreID: v.CoreID, Name: v.Name, Eligible: reason == "", Reason: reason})
	}
	return targets, nil
}

func (s *Server) mailboxBatchAPI(w http.ResponseWriter, r *http.Request, c harness.MailboxCommand) bool {
	if c.Action != "targets" && c.Action != "send_batch" {
		return false
	}
	if _, public := publicRequestFrom(r.Context()); public || !s.isInteractiveAttachRequest(r) {
		s.writeError(w, 403, "local_only", "仅限本机人工委派")
		return true
	}
	targets, err := s.localMailboxTargets(r.Context())
	if err != nil {
		s.fail(w, err)
		return true
	}
	if c.Action == "targets" {
		s.writeJSON(w, 200, map[string]any{"targets": targets})
		return true
	}
	if len(c.Items) == 0 || len(c.Items) > 16 {
		s.writeError(w, 400, "capacity", "一次确认 1 至 16 项委派")
		return true
	}
	result := []map[string]any{}
	for _, item := range c.Items {
		committed, e := s.tasks.MailboxCommitted(r.Context(), item.RequestKey, item.Hash)
		if committed {
			result = append(result, map[string]any{"request_key": item.RequestKey, "sent": true})
			continue
		}
		if e != nil {
			result = append(result, map[string]any{"request_key": item.RequestKey, "sent": false, "reason": "原请求状态无法核实，请沿用原号重试"})
			continue
		}
		preview, e := s.tasks.MailboxDraft(r.Context(), item.RequestKey)
		eligible := false
		for _, t := range targets {
			if t.CoreID == preview.Target && t.Eligible {
				eligible = true
			}
		}
		if e != nil || preview.Task.RequestKey != item.RequestKey || preview.Hash != item.Hash || preview.Task.RequestKey == "" || !eligible {
			result = append(result, map[string]any{"request_key": item.RequestKey, "sent": false, "repreview": true, "reason": "目标或预览已变化，请只重新预览此项"})
			continue
		}
		_, e = s.tasks.MailboxCommand(r.Context(), harness.MailboxCommand{Action: "send", RequestKey: item.RequestKey, Hash: item.Hash})
		if e != nil {
			result = append(result, map[string]any{"request_key": item.RequestKey, "sent": false, "reason": "此项未确认，请沿用原请求核对后重试"})
		} else {
			result = append(result, map[string]any{"request_key": item.RequestKey, "sent": true})
		}
	}
	s.writeJSON(w, 200, map[string]any{"items": result})
	return true
}
