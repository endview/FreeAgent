package harness

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/endview/freeagent/internal/webaccess"
)

// Separate from settings-contract: functions are execution surfaces, whereas
// control kinds describe proposed configuration changes.
var fixedToolContract = map[string]ToolEffect{
	"file_list": EffectRead, "file_read": EffectRead, "file_search": EffectRead,
	"file_edit": EffectModify, "file_create": EffectModify, "file_delete": EffectModify, "file_batch_edit": EffectModify, "apply_patch": EffectModify, "file_export": EffectModify,
	"command_run": EffectModify, "command_poll": EffectRead, "command_stop": EffectModify, "command_extend": EffectModify,
	"http_get": EffectModify, "web_fetch": EffectModify, "web_search": EffectRead,
	"memory_list": EffectRead, "memory_read": EffectRead, "memory_write": EffectModify, "knowledge_search": EffectRead,
	"context_manage": EffectModify, "skill_load": EffectRead, "reply_expression": EffectModify,
	controlReadTool: EffectRead, controlPlanTool: EffectModify,
}

func TestFixedToolContractAcrossModesAndEntries(t *testing.T) {
	observed := map[string]bool{}
	for _, entry := range []string{"local", "private", "group"} {
		for _, mode := range []PermissionMode{PermissionNone, PermissionAsk, PermissionWorkspace, PermissionFull} {
			t.Run(entry+"/"+string(mode), func(t *testing.T) {
				core, tools, run, scope := fixedToolFixture(t, entry, mode)
				defs := map[string]ToolDefinition{}
				for _, def := range tools.Definitions() {
					want, registered := fixedToolContract[def.Name]
					if !registered {
						t.Fatal("fixed tool missing contract", def.Name)
					}
					if _, duplicate := defs[def.Name]; duplicate {
						t.Fatal("duplicate tool", def.Name)
					}
					if def.Effect != want {
						t.Fatal("declaration effect changed", def.Name, def.Effect, want)
					}
					defs[def.Name], observed[def.Name] = def, true
				}
				for name := range fixedToolContract {
					t.Run(name, func(t *testing.T) {
						wantVisible := mode != PermissionNone || isControlToolName(name) || name == "reply_expression" && entry != "local"
						if name == "reply_expression" && entry == "local" {
							wantVisible = false
						}
						_, visible := defs[name]
						if visible != wantVisible {
							t.Fatalf("visibility=%t want=%t", visible, wantVisible)
						}
						call := fixedToolCall(t, name, run, scope, core.Config.Workspace)
						prepared, err := tools.Prepare(t.Context(), call)
						// Non-visible invocations are forged calls, not ordinary model
						// choices. The dispatcher must also reject them in None.
						if !wantVisible {
							if err == nil && !core.operationsDenied() {
								t.Fatal("hidden tool accepted", name)
							}
							if err == nil && core.passiveToolAllowed(name) {
								t.Fatal("None permits forged call", name)
							}
							if mode == PermissionNone {
								attempt := behaviorValue[Attempt](t)(core.Store.startTool(t.Context(), run, call))
								err := core.executeToolWithContext(t.Context(), t.Context(), run, attempt, func() error { return nil }, func() error { return nil }, func() context.Context { return t.Context() }, true, false)
								if !errors.Is(err, ErrPermissionDenied) {
									t.Fatal("forged None call reached dispatcher", name, err)
								}
							}
							return
						}
						if name == controlPlanTool && entry != "local" {
							if err == nil {
								t.Fatal("unbound channel acquired global settings proposal")
							}
							return
						}
						if err != nil {
							t.Fatal("valid tool could not be prepared", err)
						}
						if prepared.release != nil {
							defer func() {
								if prepared.release != nil {
									prepared.release()
								}
							}()
						}
						wantEffect := fixedToolContract[name]
						if name == "context_manage" || name == "reply_expression" {
							wantEffect = EffectRead
						}
						if prepared.Effect != wantEffect {
							t.Fatal("prepared effect mismatch", prepared.Effect, wantEffect)
						}
						wantApproval := false
						switch name {
						case "file_edit", "file_create", "file_delete", "file_batch_edit", "apply_patch", "file_export", "command_run":
							wantApproval = mode == PermissionAsk
						case "command_stop":
							wantApproval = mode != PermissionFull
						case "http_get", "web_fetch":
							wantApproval = mode != PermissionFull
						case "command_extend":
							wantApproval = true
						}
						if got := core.needsApproval(prepared); got != wantApproval {
							t.Fatalf("approval=%t want=%t", got, wantApproval)
						}
						if name == "memory_write" && !prepared.preauthorized {
							t.Fatal("task-local write lost explicit grant")
						}
						if mode == PermissionAsk && wantApproval {
							if prepared.release != nil {
								prepared.release()
								prepared.release = nil
							}
							approvals := 0
							core.Approve = func(context.Context, ToolCall, PreparedTool) (bool, error) { approvals++; return false, nil }
							attempt := behaviorValue[Attempt](t)(core.Store.startTool(t.Context(), run, call))
							if err := core.executeToolWithContext(t.Context(), t.Context(), run, attempt, func() error { return nil }, func() error { return nil }, func() context.Context { return t.Context() }, true, false); err != nil {
								t.Fatal("decline failed", name, err)
							}
							if approvals != 1 {
								t.Fatal("decline bypassed interactive decision", name, approvals)
							}
							var dispatched bool
							if err := core.Store.db.QueryRowContext(t.Context(), `SELECT EXISTS(SELECT 1 FROM fa.meta WHERE key=$1)`, "attempt/dispatch-contract/"+attempt.ID).Scan(&dispatched); err != nil || dispatched {
								t.Fatal("declined tool was dispatched", name, err)
							}
						}
					})
				}
			})
		}
	}
	for name := range fixedToolContract {
		if !observed[name] {
			t.Error("contract has no production registration", name)
		}
	}
}

func fixedToolFixture(t *testing.T, entry string, mode PermissionMode) (*Service, ToolRunner, Run, MemoryScope) {
	t.Helper()
	ctx := t.Context()
	var core *Service
	var target ChannelTarget
	if entry == "local" {
		core, _, _ = testHarness(t, EchoModel{})
	} else {
		_, tasks, trg := expressionBridge(t, EchoModel{})
		core, target = tasks.core, trg
		if entry == "group" {
			target.ChatID = "-100"
			grantTelegramFixture(t, tasks, TelegramAccessChange{Target: target, Kind: "group", Enabled: true, Members: []string{"telegram:user:7"}})
		}
	}
	core.Config.Execution.PermissionMode = PermissionFull
	tasks := NewTaskService(core)
	chat := ""
	var origin *ChannelRunOrigin
	if entry == "local" {
		chat = conversation(t, core)
	} else {
		input := behaviorValue[ChannelReceived](t)(tasks.ReceiveChannelText(ctx, ChannelMessageSource{ChannelTarget: target, PersonID: "telegram:user:7", MessageID: "100", Purpose: "request"}, "tool fixture"))
		chat = input.ConversationID
		origin = input.origin
	}
	core.permission = &PermissionSelection{Mode: mode, Source: "turn"}
	if entry != "local" {
		core.permission.PersonID = "telegram:user:7"
		core.permission.Entry = target.Source
		core.permission.SpaceLimit, core.permission.PersonLimit = PermissionFull, PermissionFull
		core.permission.SpaceID = behaviorValue[Conversation](t)(core.Store.GetConversation(ctx, chat)).SpaceID
		if err := tasks.SetSpacePermission(ctx, core.permission.SpaceID, PermissionFull, true); err != nil {
			t.Fatal(err)
		}
		if err := tasks.SetPersonPermission(ctx, core.permission.PersonID, "Fixture", PermissionFull, true); err != nil {
			t.Fatal(err)
		}
		if err := core.bindChannel(ctx, chat, origin); err != nil {
			t.Fatal(err)
		}
	}
	config := core.Config
	config.Tools = BuiltinToolSettings{File: true, CommandRun: true, Network: true, Memory: true}
	config.Commands.Enabled = true
	config.Commands.Rules = []CommandRule{{Program: "unrelated-fixture-program", Decision: CommandRuleDeny}}
	config.Commands.Services.Enabled = true
	config.HTTP = HTTPConfig{Enabled: true, AllowedOrigins: []string{"https://example.test"}, TimeoutSecs: 10, MaxOutput: 4096}
	search := webaccess.DefaultConfig()
	search.Mode = "api"
	search.DefaultConnection = "fixture"
	core.Keys = testKeyStore(t)
	key := behaviorValue[KeyProfileView](t)(core.Keys.Add(KeyInput{Name: "fixture-search", BaseURL: "http://127.0.0.1:1", Source: KeySourceNone, Protocol: KeyProtocolSearch}))
	id := key.ID
	search.Connections = map[string]webaccess.Connection{"fixture": {Provider: "searxng", Key: id}}
	config.WebSearch, config.Memory.KnowledgeEnabled = &search, true
	config.Skills.Enabled = map[string]bool{"fixture": true}
	writeSkill(t, filepath.Join(core.Store.DataDir(), "skills"), "fixture", "Synthetic tools", "manual", "Only fixture content.")
	core.setConfig(config)
	if err := WriteConfig(core.Store.DataDir(), config); err != nil {
		t.Fatal(err)
	}
	core.controlToolsActive = true
	control := behaviorValue[*ControlService](t)(tasks.Control())
	if err := control.refreshBaseline(); err != nil {
		t.Fatal(err)
	}
	runtime := NewRuntimeTools(core.Tools.(*FileTools))
	runtime.SetKeyStore(core.Keys)
	core.toolManager = NewToolRuntimeManager(runtime, config)
	core.Tools = core.toolManager
	core.bindCurrentToolView()
	core.commands = behaviorValue[*commandSupervisor](t)(newCommandSupervisor(ctx, core.Store))
	t.Cleanup(func() { _ = core.commands.close("fixture_end") })
	core.capabilities = &CapabilitySelection{Skills: []string{"fixture"}, Search: "api"}
	if err := core.loadSkills(ctx, ""); err != nil {
		t.Fatal(err)
	}
	agent := behaviorValue[string](t)(tasks.AgentIdentity(ctx, chat))
	knowledge := MemoryScope{Kind: "knowledge", Owner: "fixture", Project: config.Workspace}
	core.memory = &memoryRunPolicy{AgentID: agent, Selection: MemorySelection{TaskPrivate: true, Knowledge: []MemoryScope{knowledge}}}
	raw := behaviorValue[string](t)(core.snapshot())
	request, prompt := newID(), "test"
	if origin != nil {
		request, prompt = origin.RequestKey, "tool fixture"
	}
	run, _, err := core.Store.CreateRun(ctx, chat, request, prompt, raw)
	if err != nil {
		t.Fatal(err)
	}
	if run.Permission == nil {
		t.Fatal("fixture snapshot lacks validated permission")
	}
	scope := MemoryScope{Kind: "private", Owner: agent, Project: config.Workspace, TaskID: run.ID}
	behaviorWrite(t, filepath.Join(config.Workspace, "fixture.txt"), []byte("fixture"))
	command := CommandRecord{ID: "fixture-command", RunID: run.ID, ConversationID: chat, State: "running", Mode: "service", Revision: 1, ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339Nano), MaxExpiresAt: time.Now().Add(2 * time.Hour).Format(time.RFC3339Nano)}
	if err := core.commands.save(ctx, command); err != nil {
		t.Fatal(err)
	}
	return core, core.runtimeTools(run.ID, newID()), run, scope
}

func fixedToolCall(t *testing.T, name string, run Run, scope MemoryScope, work string) ToolCall {
	t.Helper()
	args := any(map[string]any{})
	switch name {
	case "file_list":
		args = map[string]any{"path": "."}
	case "file_read", "file_export":
		args = map[string]any{"path": "fixture.txt"}
	case "file_search":
		args = map[string]any{"path": ".", "query": "fixture"}
	case "file_edit":
		args = map[string]any{"path": "fixture.txt", "expected_sha256": contentHash([]byte("fixture")), "old_text": "fixture", "new_text": "reviewed"}
	case "file_delete":
		args = map[string]any{"path": "fixture.txt", "expected_sha256": contentHash([]byte("fixture"))}
	case "file_create":
		args = map[string]any{"path": "created.txt", "content": "synthetic"}
	case "file_batch_edit":
		args = map[string]any{"changes": []any{map[string]any{"operation": "create", "path": "batch.txt", "content": "synthetic"}}}
	case "apply_patch":
		args = map[string]any{"patch": "--- a/fixture.txt\n+++ b/fixture.txt\n@@ -1 +1 @@\n-fixture\n\\ No newline at end of file\n+reviewed\n\\ No newline at end of file\n", "expected_sha256": map[string]string{"fixture.txt": contentHash([]byte("fixture"))}}
	case "command_run":
		return helperCall(t, "ok")
	case "command_poll", "command_stop":
		args = map[string]any{"id": "fixture-command"}
	case "command_extend":
		args = map[string]any{"id": "fixture-command", "revision": 1, "expires_at": time.Now().Add(90 * time.Minute).Format(time.RFC3339Nano), "request_key": "fixture-extension"}
	case "http_get", "web_fetch":
		args = map[string]any{"url": "https://example.test"}
	case "web_search":
		args = map[string]any{"query": "synthetic fixture"}
	case "memory_list":
		args = map[string]any{"scope": scope}
	case "memory_read":
		args = map[string]any{"scope": scope, "entry_id": "fixture-entry"}
	case "memory_write":
		args = map[string]any{"scope": scope, "action": "create", "kind": "hypothesis", "title": "Synthetic", "body": "Fixture only"}
	case "knowledge_search":
		scope.Kind, scope.Owner, scope.TaskID = "knowledge", "fixture", ""
		args = map[string]any{"scope": scope, "query": "fixture"}
	case "context_manage":
		args = map[string]any{"action": "inspect"}
	case "skill_load":
		args = map[string]any{"name": "fixture"}
	case "reply_expression":
		args = map[string]any{"action": "deliveries"}
	case controlReadTool:
		args = map[string]any{"domain": "runtime"}
	case controlPlanTool:
		args = map[string]any{"kind": ControlSetRuntimeLimits, "arguments": map[string]any{"history_page_size": 73}}
	default:
		t.Fatal("missing tool call fixture", name)
	}
	return makeCall(fmt.Sprintf("fixture-%s", name), name, args)
}
