package harness

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/endview/freeagent/internal/channelwire"
	"github.com/endview/freeagent/internal/webaccess"
)

type controlBehaviorFixture struct {
	core   *Service
	tasks  *TaskService
	chat   string
	args   any
	read   func() any
	want   any
	origin string
}

func behaviorValue[T any](t *testing.T) func(T, error) T {
	return func(value T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
}

func TestControlBehaviorContract(t *testing.T) {
	// This is an explicit fixture inventory, not generated from the catalog:
	// adding a kind must supply independent effect evidence before CI passes.
	kinds := []string{
		ControlSetStickerSets, ControlTelegramAccess, ControlSetAttachmentPolicy, ControlSetPublicWeb, ControlDeleteAttachment, ControlSetServerPolicy,
		ControlSetPermission, ControlSetExecutionProfile, ControlSetSandbox, ControlSetNetwork, ControlSetFileScope, ControlSetTool, ControlSetCommandPolicy, ControlSetWorkspace,
		ControlSetDefaultModel, ControlSetModelProfile, ControlSetProviderEnabled, ControlRemoveModel, ControlSetAutoPolicy, ControlSetHTTPPolicy, ControlSetSearchPolicy,
		ControlSetChannelPolicy, ControlSetDeliveryPolicy, ControlScheduleDelivery, ControlSetMemoryPolicy, ControlSetPromptPolicy, ControlSetCollaboration, ControlSetRuntimeLimits, ControlSetForeground,
		ControlSetSkillPolicy, ControlSetExtensionPolicy, ControlSetMCPPolicy, ControlSetMCPProfile, ControlRemoveMCP, ControlRestartMCP, ControlSetKeyProfile, ControlRemoveKey, ControlProbeKey,
		ControlImportSkill, ControlPublishSkill, ControlRemoveSkill, ControlImportExtension, ControlRemoveExtension, ControlRestartExtension, ControlClearExtensionData, ControlInitExtensionStorage, ControlChangeExtensionState,
		ControlSetConversationModel, ControlSetSpacePermission, ControlCreateSpace, ControlRenameSpace, ControlDeleteSpace, ControlMoveConversation, ControlSpaceDefault, ControlSpaceActive, ControlSpaceMulti, ControlSpaceCapabilities,
		ControlPersonPermission, ControlBranchConversation, ControlRenameConversation, ControlManageConversations, ControlPinConversation, ControlSetConversationCapabilities, ControlSetMemoryPin, ControlSetMemorySelection,
		ControlManageAgent,
	}
	seen := map[string]bool{}
	for _, kind := range kinds {
		if seen[kind] {
			t.Fatal("duplicate behavior fixture", kind)
		}
		seen[kind] = true
		if _, ok := catalogEntry(kind); !ok {
			t.Fatal("fixture absent from catalog", kind)
		}
	}
	for _, entry := range ControlOperationCatalog() {
		if !seen[entry.Kind] {
			t.Fatal("control kind needs behavior fixture", entry.Kind)
		}
	}
	for _, kind := range kinds {
		t.Run(kind, func(t *testing.T) {
			f := newControlBehaviorFixture(t, kind)
			control := behaviorValue[*ControlService](t)(f.tasks.Control())
			before := string(mustJSON(f.read()))
			plan := func() ControlOperation {
				return behaviorValue[ControlOperation](t)(control.PlanControlChange(t.Context(), ControlPlanRequest{Kind: kind, Arguments: mustJSON(f.args), Authorization: ControlModelProposed, ConversationID: f.chat, originRunID: f.origin}))
			}
			unchanged := func() {
				t.Helper()
				if got := string(mustJSON(f.read())); got != before {
					t.Fatalf("effect before approval: %s -> %s", before, got)
				}
			}
			authorize := func(op ControlOperation) ControlAuthorization {
				cap := behaviorValue[InteractiveControlCapability](t)(control.IssueInteractiveCapability(t.Context(), f.chat, "fixture-human"))
				card := behaviorValue[ControlConfirmation](t)(control.RenderConfirmation(t.Context(), op.ID, f.chat, "fixture-human"))
				return controlAuth(cap, f.chat, "fixture-human", card.Code)
			}
			declined := plan()
			if kind == ControlSetDefaultModel && (!strings.Contains(declined.Preview, "本 Core 默认模型") || !strings.Contains(declined.Preview, "→")) {
				t.Fatal("missing default scope or model diff")
			}
			if kind == ControlSetConversationModel && (!strings.Contains(declined.Preview, "仅对话") || !strings.Contains(declined.Preview, "→")) {
				t.Fatal("missing conversation scope or model diff")
			}
			if declined.Status != ControlPending {
				t.Fatal("not a proposal", declined.Status)
			}
			unchanged()
			if _, err := control.ConfirmControlChange(t.Context(), declined.ID, ControlAuthorization{Source: ControlModelProposed, ConversationID: f.chat}); err == nil {
				t.Fatal("model approved itself")
			}
			unchanged()
			if _, err := control.RejectControlChange(t.Context(), declined.ID, authorize(declined)); err != nil {
				t.Fatal(err)
			}
			unchanged()
			stale := plan()
			auth := authorize(stale)
			// Model a competing committed writer after the human saw the card.
			// Kind-specific source/hash conflicts are covered by their own tests.
			control.mu.Lock()
			resource := stale.ResourceIDs[0]
			control.revisions[resource] = control.revisionLocked(resource) + 1
			control.mu.Unlock()
			if _, err := control.ConfirmControlChange(t.Context(), stale.ID, auth); !errors.Is(err, ErrControlStaleRevision) {
				t.Fatal("old preview accepted", err)
			}
			unchanged()
			op := plan()
			auth = authorize(op)
			applied, err := control.ConfirmControlChange(t.Context(), op.ID, auth)
			if err != nil || !applied.Applied {
				t.Fatal("confirmed effect failed", applied.Result, err)
			}
			if got := string(mustJSON(f.read())); got != string(mustJSON(f.want)) {
				t.Fatalf("wrong effect: got %s want %s", got, mustJSON(f.want))
			}
			if _, err := control.ConfirmControlChange(t.Context(), op.ID, auth); !errors.Is(err, ErrControlAlreadyUsed) {
				t.Fatal("repeated decision accepted", err)
			}
			if got := string(mustJSON(f.read())); got != string(mustJSON(f.want)) {
				t.Fatal("repeat changed target", got)
			}
			entry, _ := catalogEntry(kind)
			revert, err := control.PlanRevertControlChange(t.Context(), op.ID, ControlUserDirect, f.chat)
			if !entry.Reversible {
				if !errors.Is(err, ErrControlIrreversible) {
					t.Fatal("non-reversible kind offered revert", err)
				}
				// Older journals could incorrectly call these exact_snapshot.
				control.mu.Lock()
				legacy := control.operations[op.ID]
				legacy.Operation.RevertClass = "exact_snapshot"
				control.operations[op.ID] = legacy
				control.mu.Unlock()
				if _, err := control.PlanRevertControlChange(t.Context(), op.ID, ControlUserDirect, f.chat); !errors.Is(err, ErrControlIrreversible) {
					t.Fatal("legacy record bypassed catalog policy", err)
				}
				return
			}
			if err != nil {
				t.Fatal("missing supported revert", err)
			}
			if _, err := control.ConfirmControlChange(t.Context(), revert.ID, authorize(revert)); err != nil {
				t.Fatal("revert failed", err)
			}
			unchanged()
		})
	}
}

func newControlBehaviorFixture(t *testing.T, kind string) controlBehaviorFixture {
	t.Helper()
	core, files, work := testHarness(t, EchoModel{})
	f := controlBehaviorFixture{core: core, tasks: NewTaskService(core), chat: conversation(t, core)}
	config := core.Config
	config.Models["second"] = ModelConfig{Provider: "echo"}
	core.Keys = testKeyStore(t)
	// A profile remains disabled throughout fixtures; no external process is
	// started merely to add/remove or edit its metadata.
	config.MCPServers = map[string]MCPServerConfig{"fixture": {Command: os.Args[0], Enabled: false}}
	core.Tools = NewRuntimeTools(files)
	t.Cleanup(func() { _ = core.Tools.(*RuntimeTools).Close() })
	set := func(args any, read func() any, want any) { f.args, f.read, f.want = args, read, want }
	switch kind {
	case ControlSetPermission:
		set(map[string]any{"mode": PermissionFull}, func() any { return core.Config.Execution.PermissionMode }, PermissionFull)
	case ControlSetExecutionProfile:
		set(map[string]any{"mode": PermissionFull, "scope": FileScopeWorkspace, "network_policy": config.Execution.NetworkPolicy}, func() any { return core.Config.Execution.PermissionMode }, PermissionFull)
	case ControlSetSandbox:
		set(map[string]any{"mode": SandboxWorkspaceWrite}, func() any { return core.Config.Execution.SandboxMode }, SandboxWorkspaceWrite)
	case ControlSetNetwork:
		// Exercise a supported network transition even on Linux, where
		// sandboxed execution cannot opt into Internet access.
		config.Execution.PermissionMode = PermissionFull
		policy := config.Execution.NetworkPolicy
		policy.Mode = NetworkInternet
		set(policy, func() any { return core.Config.Execution.NetworkPolicy.Mode }, NetworkInternet)
	case ControlSetFileScope:
		set(map[string]any{"scope": FileScopeWorkspace, "blocked_paths": []string{filepath.Join(work, "blocked")}}, func() any { return strings.Join(core.Config.Execution.BlockedPaths, ";") }, filepath.Join(work, "blocked"))
	case ControlSetTool:
		set(map[string]any{"tool": "file", "enabled": false}, func() any { return core.Config.Tools.File }, false)
	case ControlSetCommandPolicy:
		policy := config.Commands
		policy.Enabled = true
		set(policy, func() any { return core.Config.Commands.Enabled }, true)
	case ControlSetWorkspace:
		next := behaviorValue[string](t)(canonicalDir(t.TempDir()))
		set(map[string]any{"workspace": next}, func() any { return core.Config.Workspace }, next)
	case ControlSetDefaultModel:
		set(map[string]any{"model_id": "second"}, func() any { return core.Config.DefaultModel }, "second")
	case ControlSetModelProfile:
		set(map[string]any{"id": "added", "provider": "echo"}, func() any { _, ok := core.Config.Models["added"]; return ok }, true)
	case ControlRemoveModel:
		set(map[string]any{"id": "second"}, func() any { _, ok := core.Config.Models["second"]; return ok }, false)
	case ControlSetProviderEnabled:
		id := addTestProfile(t, core.Keys, "http://127.0.0.1:1/v1", KeySourceNone, "", "")
		set(map[string]any{"id": id, "enabled": true}, func() any { return core.Config.Providers[id] }, true)
	case ControlSetAutoPolicy:
		set(map[string]any{"enabled": true, "models": []string{"default"}, "max_candidates": 1, "max_assessments": 0, "max_upgrades": 0}, func() any { return core.Config.Auto.Enabled }, true)
	case ControlSetHTTPPolicy:
		set(map[string]any{"enabled": true, "allowed_origins": []string{"https://example.test"}, "timeout_seconds": 10, "max_output_bytes": 4096}, func() any { return core.Config.HTTP.Enabled }, true)
	case ControlSetSearchPolicy:
		policy := webaccess.DefaultConfig()
		policy.Mode = "auto"
		set(policy, func() any {
			if core.Config.WebSearch == nil {
				return "off"
			}
			return core.Config.WebSearch.Mode
		}, "auto")
	case ControlSetChannelPolicy:
		key := behaviorValue[KeyProfileView](t)(f.tasks.ChannelKeys().Add(KeyInput{Name: "fixture-channel", BaseURL: "https://api.telegram.org", Protocol: "telegram", Source: KeySourceSaved, Secret: []byte("123456:synthetic-channel-credential-only")}))
		policy := ChannelsConfig{Connections: []channelwire.Connection{{ID: "fixture", Source: "telegram", ApplicationID: "1", Credential: key.ID, PlainText: true}}}
		set(policy, func() any { return len(core.Config.Channels.Connections) }, 1)
	case ControlSetAttachmentPolicy:
		policy := config.Attachments.effective()
		policy.MaxFiles = 3
		set(policy, func() any { return core.Config.Attachments.effective().MaxFiles }, 3)
	case ControlSetPublicWeb:
		policy := config.PublicWeb.Effective()
		policy.MaxPermission = PermissionWorkspace
		set(policy, func() any { return core.Config.PublicWeb.Effective().MaxPermission }, PermissionWorkspace)
	case ControlSetServerPolicy:
		set(ServerConfig{Port: 18237}, func() any { return core.Config.Server.Port }, 18237)
	case ControlSetDeliveryPolicy:
		policy := config.Delivery
		policy.Enabled = !policy.Enabled
		set(policy, func() any { return core.Config.Delivery.Enabled }, policy.Enabled)
	case ControlSetMemoryPolicy:
		policy := config.Memory
		policy.KnowledgeEnabled = true
		set(policy, func() any { return core.Config.Memory.KnowledgeEnabled }, true)
	case ControlSetPromptPolicy:
		set(map[string]any{"system_prompt": "reviewed fixture", "instructions": []string{}}, func() any { return core.Config.SystemPrompt }, "reviewed fixture")
	case ControlSetCollaboration:
		policy := config.Collaboration
		policy.Mode = "ask"
		set(policy, func() any { return core.Config.Collaboration.Mode }, "ask")
	case ControlSetForeground:
		set(map[string]any{"concurrent": 8}, func() any { return f.tasks.ForegroundLimits().Concurrent }, 8)
	case ControlSetRuntimeLimits:
		set(map[string]any{"history_page_size": 79}, func() any { return core.Config.HistoryPageSize }, 79)
	case ControlSetSkillPolicy:
		set(map[string]any{"id": "fixture", "enabled": true}, func() any { return core.Config.Skills.Enabled["fixture"] }, true)
	case ControlSetExtensionPolicy:
		set(map[string]any{"id": "com.example.fixture", "enabled": true}, func() any { return core.Config.Extensions.Enabled["com.example.fixture"] }, true)
	case ControlSetMCPPolicy:
		set(map[string]any{"id": "fixture", "trust_read_only_hint": true}, func() any { return core.Config.MCPServers["fixture"].TrustReadOnlyHint }, true)
	case ControlSetMCPProfile:
		set(map[string]any{"id": "added", "config": MCPServerConfig{Command: os.Args[0]}}, func() any { _, ok := core.Config.MCPServers["added"]; return ok }, true)
	case ControlRemoveMCP:
		set(map[string]any{"id": "fixture"}, func() any { _, ok := core.Config.MCPServers["fixture"]; return ok }, false)
	case ControlRestartMCP:
		// A real local MCP child is connected below by the specialized fixture.
		return specializedControlBehaviorFixture(t, kind, f, config)
	case ControlSetKeyProfile, ControlRemoveKey, ControlProbeKey:
		var requests atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"fixture-model"}]}`))
		}))
		t.Cleanup(server.Close)
		id := addTestProfile(t, core.Keys, server.URL+"/v1", KeySourceNone, "", "")
		if kind == ControlSetKeyProfile {
			set(map[string]any{"id": id, "name": "reviewed"}, func() any { return behaviorValue[KeyProfileView](t)(core.Keys.Find(id)).Name }, "reviewed")
		}
		if kind == ControlRemoveKey {
			set(map[string]any{"id": id}, func() any { _, err := core.Keys.Find(id); return err == nil }, false)
		}
		if kind == ControlProbeKey {
			set(map[string]any{"id": id}, func() any { return requests.Load() }, int32(1))
		}
	case ControlSetConversationModel:
		set(map[string]any{"conversation_id": f.chat, "model_id": "second"}, func() any {
			return behaviorValue[Conversation](t)(core.Store.GetConversation(t.Context(), f.chat)).ModelID
		}, "second")
	case ControlRenameConversation:
		set(map[string]any{"conversation_id": f.chat, "title": "reviewed"}, func() any {
			return behaviorValue[Conversation](t)(core.Store.GetConversation(t.Context(), f.chat)).Title
		}, "reviewed")
	case ControlPinConversation:
		set(map[string]any{"conversation_id": f.chat, "pinned": true}, func() any {
			return behaviorValue[Conversation](t)(core.Store.GetConversation(t.Context(), f.chat)).Pinned
		}, true)
	case ControlSetConversationCapabilities:
		set(map[string]any{"conversation_id": f.chat, "capabilities": CapabilitySelection{Search: "off"}}, func() any {
			return behaviorValue[CapabilitySelection](t)(f.tasks.SelectedCapabilities(t.Context(), f.chat)).Search
		}, "off")
	case ControlManageAgent:
		set(memberChange{Action: "save", Member: MemberProfile{Name: "reviewer"}}, func() any { return len(behaviorValue[MemberRoster](t)(roster(t.Context(), core.Store.db)).Members) }, 1)
	case ControlSetMemorySelection:
		set(map[string]any{"conversation_id": f.chat, "selection": MemorySelection{TaskPrivate: true}}, func() any {
			return behaviorValue[MemorySelection](t)(f.tasks.SelectedMemory(t.Context(), f.chat)).TaskPrivate
		}, true)
	default:
		return specializedControlBehaviorFixture(t, kind, f, config)
	}
	core.setConfig(config)
	if err := WriteConfig(core.Store.DataDir(), config); err != nil {
		t.Fatal(err)
	}
	return f
}

// Keep setup writes explicit and local; these fixtures never load real keys,
// start production connectors, or contact a provider.
func behaviorWrite(t *testing.T, path string, value []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, value, 0600); err != nil {
		t.Fatal(err)
	}
}
