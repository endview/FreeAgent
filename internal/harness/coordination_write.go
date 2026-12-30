package harness

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/mailbox"
	"path/filepath"
	"time"
)

type coordinationWrite struct {
	State         string     `json:"state"`
	Call          ToolCall   `json:"call"`
	Hash          string     `json:"hash"`
	Preview       string     `json:"preview"`
	Authorization string     `json:"authorization"`
	Expires       string     `json:"expires"`
	Chat          string     `json:"chat"`
	Run           string     `json:"run"`
	Result        ToolResult `json:"result"`
}

func (tasks *TaskService) prepareCoordinationWrite(ctx context.Context, w coord.Write) (*FileTools, PreparedTool, string, error) {
	var restore struct {
		Blocked bool `json:"blocked"`
	}
	err := metaRead(ctx, tasks.core.Store.db, "mailbox/restore-guard", &restore)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, PreparedTool{}, "", err
	}
	if restore.Blocked {
		return nil, PreparedTool{}, "", ErrPermissionDenied
	}
	global, err := tasks.coordinationSettings(ctx)
	if err != nil || !global.Enabled || !global.Writes {
		return nil, PreparedTool{}, "", ErrPermissionDenied
	}
	var args struct {
		Path string `json:"path"`
	}
	if json.Unmarshal(w.Arguments, &args) != nil || !filepath.IsLocal(args.Path) {
		return nil, PreparedTool{}, "", ErrPathNotAllowed
	}
	settings, err := tasks.MailboxConfiguration(ctx)
	if err != nil {
		return nil, PreparedTool{}, "", err
	}
	checked, err := tasks.prepareMailboxFiles(ctx, settings)
	if err != nil {
		return nil, PreparedTool{}, "", err
	}
	checked.files.Close()
	permission, err := tasks.SpacePermission(ctx, settings.SpaceID)
	if err != nil || tasks.Config().effectiveSpaceMode(permission.Mode) == PermissionNone {
		return nil, PreparedTool{}, "", ErrPermissionDenied
	}
	profile, err := buildExecutionProfile(tasks.Config(), permission)
	if err != nil {
		return nil, PreparedTool{}, "", err
	}
	files, err := NewFileTools(settings.Directory, tasks.DataDir())
	if err != nil {
		return nil, PreparedTool{}, "", err
	}
	call := ToolCall{ID: "explicit-remote-file", Name: w.Tool, Arguments: w.Arguments}
	p, err := files.PrepareWithPolicy(ctx, call, toolPolicyForProfile(tasks.Config(), profile).File)
	if err != nil {
		files.Close()
		return nil, p, "", err
	}
	if p.Effect != EffectModify {
		files.Close()
		return nil, p, "", ErrPermissionDenied
	}
	authority := contentHash(mustJSON(struct {
		Coordination CoordinationSettings
		Settings     MailboxSettings
		Permission   PermissionSelection
		Config       Config
	}{global, settings, permission, tasks.Config()}))
	return files, p, authority, nil
}
func (tasks *TaskService) workCoordinationWrites(ctx context.Context, client *mailbox.Client) error {
	var records []coord.Record
	if err := client.Coordinate(ctx, coord.Command{Action: "write.list"}, &records); err != nil {
		return err
	}
	for _, record := range records {
		var w coord.Write
		if json.Unmarshal(record.Body, &w) != nil || w.Target != tasks.CoreID() {
			continue
		}
		if w.State != "requested" && w.State != "approved" {
			continue
		}
		key := "coordination/write/" + record.ID
		var local coordinationWrite
		err := metaRead(ctx, tasks.core.Store.db, key, &local)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if local.State == "dispatched" {
			// Durable dispatch without a durable outcome is never automatically redone.
			local.State = "unknown"
			local.Result = ToolResult{IsError: true, Content: "写入已派发，未取得持久结果；请在执行 Core 核实。"}
			if local.Run != "" {
				if attempts, e := tasks.core.Store.ListAttempts(ctx, local.Run); e == nil {
					for _, a := range attempts {
						if a.Status == "finished" && json.Unmarshal([]byte(a.ResponseJSON), &local.Result) == nil {
							local.State = "completed"
							if local.Result.IsError {
								local.State = "failed"
							}
						}
					}
				}
			}
			if err = metaWrite(ctx, tasks.core.Store.db, key, local); err != nil {
				return err
			}
		}
		if local.State == "completed" || local.State == "failed" || local.State == "unknown" {
			var out json.RawMessage
			if err = client.Coordinate(ctx, coord.Command{Action: "write.result", ID: record.ID, State: local.State, Result: mustJSON(local.Result)}, &out); err != nil {
				return err
			}
			continue
		}
		files, prepared, authority, prepErr := tasks.prepareCoordinationWrite(ctx, w)
		if prepErr != nil {
			local.State = "failed"
			local.Result = ToolResult{IsError: true, Content: "未执行：目录、权限或文件版本预检失败。"}
			if err = metaWrite(ctx, tasks.core.Store.db, key, local); err != nil {
				return err
			}
			continue
		}
		if prepared.release != nil {
			defer prepared.release()
		}
		if w.State == "requested" {
			if local.Hash == "" {
				local = coordinationWrite{State: "previewed", Call: ToolCall{ID: "remote-" + record.ID, Name: w.Tool, Arguments: w.Arguments}, Authorization: authority, Preview: prepared.Preview, Expires: time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339Nano)}
				local.Hash = contentHash(mustJSON(local))
				if err = metaWrite(ctx, tasks.core.Store.db, key, local); err != nil {
					files.Close()
					return err
				}
			}
			files.Close()
			var out json.RawMessage
			if err = client.Coordinate(ctx, coord.Command{Action: "write.preview", ID: record.ID, Text: local.Preview, Hash: local.Hash}, &out); err != nil {
				return err
			}
			continue
		}
		expiry, e := time.Parse(time.RFC3339Nano, local.Expires)
		if e != nil || time.Now().After(expiry) || local.Hash != w.Hash || local.Authorization != authority || local.Call.Name != w.Tool || !jsonEqual(local.Call.Arguments, w.Arguments) {
			files.Close()
			local.State = "failed"
			local.Result = ToolResult{IsError: true, Content: "未执行：预览已过期、权限变化或审批不匹配。"}
			if err = metaWrite(ctx, tasks.core.Store.db, key, local); err != nil {
				return err
			}
			continue
		}
		settings, _ := tasks.MailboxConfiguration(ctx)
		chat, err := tasks.NewConversationInSpace(ctx, settings.SpaceID, "经确认的远端文件操作")
		if err != nil {
			files.Close()
			return err
		}
		local.Chat = chat.ID
		_, err = tasks.execute(ctx, chat.ID, func(ctx context.Context, core *Service) (RunResult, error) {
			if err := core.resolvePermission(ctx, chat.ID, "", false); err != nil {
				return RunResult{}, err
			}
			snapshot, err := core.snapshot()
			if err != nil {
				return RunResult{}, err
			}
			run, _, err := core.Store.createRunWithTool(ctx, chat.ID, "remote-write-"+record.ID, "人工确认的远端文件操作；发起 Core="+record.Owner, snapshot, false, &local.Call)
			if err != nil {
				return RunResult{}, err
			}
			local.Run = run.ID
			attempts, err := core.Store.ListAttempts(ctx, run.ID)
			if err != nil || len(attempts) != 1 {
				return RunResult{}, errors.Join(err, ErrStoreFormat)
			}
			attempt := attempts[0]
			local.State = "dispatched"
			if err = metaWrite(ctx, core.Store.db, key, local); err != nil {
				return RunResult{}, err
			}
			if err = core.Store.dispatchTool(ctx, attempt, 1); err != nil {
				return RunResult{}, err
			}
			// Prepare again immediately before touching the file; the immutable call,
			// file hash and filesystem handle are still checked by the built-in tool.
			fresh, exact, nowAuthority, e := tasks.prepareCoordinationWrite(ctx, w)
			if e != nil || nowAuthority != authority {
				if fresh != nil {
					fresh.Close()
				}
				return RunResult{}, ErrPermissionRevoked
			}
			defer fresh.Close()
			if exact.release != nil {
				defer exact.release()
			}
			started := time.Now()
			result, callErr := exact.Execute(ctx)
			result = normalizeToolOutcome(ctx, result, callErr, started, 32<<10)
			uncertain := result.Outcome != nil && result.Outcome.Dispatched && !result.Outcome.CompletionKnown
			if callErr != nil {
				var known *CallError
				if !errors.As(callErr, &known) || !known.Certain {
					uncertain = true
				}
			}
			if callErr != nil {
				result.IsError = true
				if result.Content == "" {
					result.Content = "文件操作未确认完成，请核实原执行记录。"
				}
			}
			if err = core.Store.saveTool(ctx, run, attempt, local.Call, result); err != nil {
				return RunResult{}, err
			}
			state := "completed"
			if result.IsError {
				state = "failed"
			}
			if uncertain {
				state = "unknown"
			}
			if err = core.Store.FinishRun(ctx, run.ID, state, ""); err != nil {
				return RunResult{}, err
			}
			local.State, local.Result = state, result
			return RunResult{Run: run}, metaWrite(ctx, core.Store.db, key, local)
		})
		files.Close()
		if err != nil {
			return err
		}
		return nil
	}
	return nil
}

func jsonEqual(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return contentHash(mustJSON(x)) == contentHash(mustJSON(y))
}
