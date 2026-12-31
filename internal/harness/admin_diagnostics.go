package harness

import (
	"context"
	"encoding/json"
	"time"
)

// Only an authenticated private administrator can request this projection.
// Never return the raw bridge status (config, group identifiers, pairing data).
func (tools *controlTools) adminDiagnostics(ctx context.Context, run Run) (map[string]any, error) {
	t := NewTaskService(tools.service)
	origin := channelOriginFromJSON(run.ConfigJSON)
	if origin == nil || run.Permission == nil {
		return nil, ErrPermissionDenied
	}
	space, err := t.ChannelSpace(ctx, origin.ChannelTarget)
	if err != nil || space.ChatKind != "private" {
		return nil, ErrPermissionDenied
	}
	if err := t.channelSettingEligible(ctx, run, ControlSetForeground, nil); err != nil {
		return nil, ErrPermissionDenied
	}
	config := t.Config()
	spaces, err := t.core.Store.ListSpaces(ctx)
	if err != nil {
		return nil, err
	}
	deepseek := map[string]map[string]string{}
	if keys := t.Keys(); keys != nil {
		for id, model := range config.Models {
			if model.Model != "deepseek-flash" && model.Model != "deepseek-v4-pro" {
				continue
			}
			if key, e := keys.Find(model.Key); e == nil && OfficialDeepSeekEndpoint(key.BaseURL) && key.Protocol == KeyProtocolOpenAICompatible {
				deepseek[id] = config.DeepSeekStatus(model)
			}
		}
	}
	links := []map[string]any{}
	bridge := t.core.Store.channelBridge.Load()
	for _, c := range config.Channels.Connections {
		a := map[string]any{"connection": c.ID, "source": c.Source, "enabled": c.Enabled, "status": "unavailable"}
		paired := 0
		for _, sp := range spaces {
			target, ok := channelTarget(sp)
			if ok && target.Source == c.Source && target.ApplicationID == c.ApplicationID {
				paired++
			}
		}
		if c.Source == SpaceSourceTelegram {
			grants, e := t.TelegramAccessList(ctx, c.ApplicationID)
			if e != nil {
				return nil, e
			}
			paired = 0
			for _, grant := range grants {
				if grant.Enabled {
					paired++
				}
			}
		}
		a["admitted_chats"] = paired
		if !c.Enabled {
			a["status"] = "disabled"
		} else if bridge != nil {
			bridge.mu.Lock()
			if conn := bridge.connections[c.ID]; conn != nil && conn.config.ApplicationID == c.ApplicationID && conn.config.Source == c.Source {
				d := conn.diagnostic
				a["platform"], a["last_inbound"], a["last_delivery"], a["delivery_state"] = d.Platform, d.LastInbound, d.LastDelivery, d.DeliveryState
				switch {
				case d.Problem != "":
					a["status"] = d.Problem
				case conn.lastSeen.IsZero() || time.Since(conn.lastSeen) > 30*time.Second || d.Platform != "connected":
					a["status"] = "offline"
				case d.LastInbound == "":
					a["status"] = "waiting_for_first_event"
				case paired == 0:
					a["status"] = "not_paired"
				default:
					a["status"] = "connected"
				}
			} else if _, bad := bridge.unavailable[c.ID]; bad {
				a["status"] = "auth_failed"
			}
			bridge.mu.Unlock()
		}
		links = append(links, a)
	}
	coord, err := t.coordinationSettings(ctx)
	if err != nil {
		return nil, err
	}
	wait, err := t.WaitingWork(ctx, time.Now())
	if err != nil {
		return nil, err
	}
	ops, err := tools.control.ListControlOperations(ctx)
	if err != nil {
		return nil, err
	}
	history := []map[string]any{}
	for i := len(ops) - 1; i >= 0 && len(history) < 10; i-- {
		op := ops[i]
		if op.ConversationID != run.ConversationID || !isAdminEntry(op.RequestEntry) {
			continue
		}
		tools.control.mu.Lock()
		r := tools.control.operations[op.ID]
		rev := tools.control.revisionLocked("config.limits")
		tools.control.mu.Unlock()
		original, source, err := tools.control.telegramAdminOrigin(ctx, r)
		if err != nil || source.ChannelTarget != origin.ChannelTarget || original.Permission == nil || original.Permission.PersonID != run.Permission.PersonID {
			continue
		}
		b, err := t.channelAdminBinding(ctx, origin.ChannelTarget)
		bound, readErr := t.readAdminProposal(ctx, origin.ChannelTarget, op.ID)
		if err != nil || readErr != nil || b.Revision != bound.BindingRevision || b.Epoch != bound.Epoch {
			continue
		}
		row := map[string]any{"kind": op.Kind, "status": op.Status, "created": op.CreatedAt, "applied": op.AppliedAt, "error_code": op.ErrorCode, "reversible": op.Status == ControlApplied && op.RevertClass != "" && op.RevertClass != "none"}
		if op.Status == ControlApplied && op.Kind == ControlSetRuntimeLimits {
			old := map[string]json.RawMessage{}
			newValues := map[string]json.RawMessage{}
			if rev == op.NewRevisions["config.limits"] && json.Unmarshal(r.Before["config.limits"], &old) == nil && json.Unmarshal(r.After["config.limits"], &newValues) == nil {
				for k, v := range old {
					if string(newValues[k]) == string(v) {
						delete(old, k)
					}
				}
				if len(old) > 0 {
					row["restore_proposal"] = map[string]any{"kind": op.Kind, "arguments": old, "expected_revisions": op.NewRevisions}
				}
			}
		}
		history = append(history, row)
	}
	return map[string]any{"deepseek": deepseek, "connections": links, "queue_depth": len(wait), "capacity": t.ForegroundLimits().controlView(), "coordination": map[string]any{"enabled": coord.Enabled, "rooms": coord.Rooms, "room_tools": coord.RoomTools, "remote_writes": coord.Writes}, "delivery_enabled": config.Delivery.Enabled, "delivery_rules": len(config.Delivery.Rules), "recent_here": history, "scope": "This Core only. No remote approval. lark_bot_missing means 11205: enable the bot in the developer console. Activity timestamps are since worker start, not permanent evidence."}, nil
}
