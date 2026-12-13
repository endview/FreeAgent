package harness

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/endview/freeagent/internal/apppaths"
	"github.com/endview/freeagent/internal/mailbox"
)

type delegateIdentity struct {
	mailbox.Member
	InstanceName string `json:"instance_name,omitempty"`
}

// Names are hints only. Never export the instance registry or resolve an
// approval by name: a recreated instance has a different Core ID.
func delegateNames() map[string]string {
	rows, err := apppaths.Instances()
	if err != nil {
		return nil
	}
	names := map[string]string{}
	for _, row := range rows {
		if row.Named {
			names[row.CoreID] = row.Name
		}
	}
	return names
}

func (tools *controlTools) readDelegates(ctx context.Context) (ToolResult, error) {
	if !tools.service.coordinationToolsEnabled() || tools.runID == "" || mailboxRequireLocal(ctx) != nil {
		return ToolResult{}, ErrPermissionDenied
	}
	tasks := NewTaskService(tools.service)
	settings, err := tasks.coordinationSettings(ctx)
	if err != nil || !settings.Enabled || !tasks.MailboxPaired() {
		return ToolResult{}, ErrToolDisabled
	}
	run, err := tools.service.Store.GetRun(ctx, tools.runID)
	if err != nil {
		return ToolResult{}, err
	}
	if err = mailboxConversationLocal(ctx, tools.service.Store.db, run.ConversationID); err != nil {
		return ToolResult{}, err
	}
	var members []mailbox.Member
	if err = metaRead(ctx, tools.service.Store.db, "mailbox/members", &members); err != nil {
		return ToolResult{}, err
	}
	self := tasks.CoreID()
	names := delegateNames()
	peers := []delegateIdentity{}
	for _, m := range members {
		if m.CoreID != "" && m.CoreID != self && m.ModelSource != "" {
			peers = append(peers, delegateIdentity{Member: m, InstanceName: names[m.CoreID]})
		}
	}
	return ToolResult{Content: string(mustJSON(map[string]any{"paired_members": peers, "availability": "not verified", "read_only_proposals": true, "requires_confirmation": true, "remote_settings": false}))}, nil
}

type coreAssignment struct {
	Target       string  `json:"target"`
	Instructions string  `json:"instructions"`
	Materials    *string `json:"materials"`
}

func (tools *controlTools) prepareAssignments(ctx context.Context, raw json.RawMessage, settings CoordinationSettings) (PreparedTool, error) {
	var items []coreAssignment
	if err := decodeControlJSON(raw, &items); err != nil {
		return PreparedTool{}, err
	}
	if tools.attemptID == "" || tools.runID == "" || len(items) < 1 || len(items) > 2 {
		return PreparedTool{}, ErrRequestKey
	}
	tasks := NewTaskService(tools.service)
	if !tasks.MailboxPaired() {
		return PreparedTool{}, ErrToolDisabled
	}
	run, err := tools.service.Store.GetRun(ctx, tools.runID)
	if err != nil {
		return PreparedTool{}, err
	}
	plan := "plan-" + tools.attemptID
	names := delegateNames()
	var previews []MailboxPreview
	p := PreparedTool{Effect: EffectModify, userConfirmation: true, Preview: "只读委派 · 每位成员仅收到对应的任务和材料，结果返回本对话。"}
	for i, item := range items {
		if item.Materials == nil || strings.TrimSpace(item.Target) == "" || i > 0 && items[0].Target == item.Target {
			return PreparedTool{}, ErrRequestKey
		}
		pr, err := tasks.MailboxPreview(ctx, run.ConversationID, item.Target, item.Instructions, *item.Materials, "1", fmt.Sprintf("%s-%d", plan, i+1))
		if err != nil {
			return PreparedTool{}, err
		}
		previews = append(previews, pr)
		label := pr.Target
		if name := names[pr.Target]; name != "" {
			label = name + " · " + label
		}
		p.Preview += fmt.Sprintf("\n\n%d. %s · %s\n任务：%q\n材料：%q", i+1, label, pr.ModelSource, item.Instructions, *item.Materials)
		p.Items = append(p.Items, ApprovalItem{Kind: "data_export", Target: pr.Target, Hash: contentHash(mustJSON(pr)), Fields: map[string]string{"request_key": pr.Task.RequestKey, "revision": fmt.Sprint(settings.Revision)}})
	}

	p.Reject = func() ToolResult { return ToolResult{IsError: true, Content: "未批准委派，未发送材料。"} }
	p.executeTransaction = func(ctx context.Context, tx *sql.Tx) (ToolResult, error) {
		if mailboxRequireLocal(ctx) != nil || !tasks.MailboxPaired() {
			return ToolResult{}, ErrPermissionDenied
		}
		if _, err := lockMailboxTx(ctx, tx); err != nil {
			return ToolResult{}, err
		}
		if err := lockLiveConversationTx(ctx, tx, run.ConversationID); err != nil {
			return ToolResult{}, err
		}
		if err := mailboxConversationLocal(ctx, tx, run.ConversationID); err != nil {
			return ToolResult{}, err
		}
		var current CoordinationSettings
		if err := metaRead(ctx, tx, "coordination/settings", &current); err != nil {
			return ToolResult{}, err
		}
		if !current.Enabled || current.Revision != settings.Revision {
			return ToolResult{}, ErrPermissionRevoked
		}
		var members []mailbox.Member
		if err := metaRead(ctx, tx, "mailbox/members", &members); err != nil {
			return ToolResult{}, err
		}
		var keys []string
		for _, pr := range previews {
			ok := false
			for _, member := range members {
				if member.CoreID == pr.Target && member.ModelSource == pr.ModelSource {
					ok = true
					break
				}
			}
			if !ok {
				return ToolResult{}, ErrPermissionRevoked
			}
			if _, err := enqueueMailboxPreviewTx(ctx, tx, pr, plan); err != nil {
				return ToolResult{}, err
			}
			keys = append(keys, pr.Task.RequestKey)
		}
		return ToolResult{Content: "已批准并排队，尚未确认送达。任务：" + strings.Join(keys, "、") + "。收件后由用户决定是否汇总。"}, nil
	}
	return p, nil
}
