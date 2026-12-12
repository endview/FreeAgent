package harness

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func specializedControlBehaviorFixture(t *testing.T, kind string, f controlBehaviorFixture, config Config) controlBehaviorFixture {
	t.Helper()
	core, tasks, ctx := f.core, f.tasks, t.Context()
	set := func(args any, read func() any, want any) { f.args, f.read, f.want = args, read, want }
	exists := func(path string) func() any { return func() any { _, err := os.Stat(path); return err == nil } }
	countChats := func() any { return len(behaviorValue[[]Conversation](t)(tasks.Conversations(ctx))) }
	switch kind {
	case ControlSetStickerSets, ControlTelegramAccess, ControlScheduleDelivery:
		// All external calls are handled by newTestChannelBridge; no Bot API.
		_, channelTasks, target := expressionBridge(t, EchoModel{})
		channelCore := channelTasks.core
		input := behaviorValue[ChannelReceived](t)(channelTasks.ReceiveChannelText(ctx, ChannelMessageSource{ChannelTarget: target, PersonID: "telegram:user:7", MessageID: "behavior", Purpose: "request"}, "fixture"))
		run := behaviorValue[RunResult](t)(channelTasks.SubmitChannel(ctx, input))
		f.core, f.tasks, f.chat = channelCore, channelTasks, input.ConversationID
		switch kind {
		case ControlSetStickerSets:
			set(stickerSetsArguments{f.chat, 0, []string{"fixture"}}, func() any { return behaviorValue[StickerSets](t)(channelTasks.stickerSets(ctx, target, f.chat)).Sets }, []string{"fixture"})
		case ControlTelegramAccess:
			set(TelegramAccessChange{Target: target, Kind: "private", Enabled: false, Members: []string{"telegram:user:7"}}, func() any {
				_, err := channelTasks.CheckTelegramAccess(ctx, target, "telegram:user:7")
				return err == nil
			}, false)
		case ControlScheduleDelivery:
			set(scheduleDeliveryArguments{RunID: run.Run.ID, Candidate: ReplyCandidate{Key: "behavior", Text: "fixed synthetic result", After: time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano), Expires: time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339Nano), Timezone: "UTC"}}, func() any {
				var n int
				if err := channelCore.Store.db.QueryRowContext(ctx, `SELECT count(*) FROM fa.meta WHERE key LIKE 'channel/operation/%'`).Scan(&n); err != nil {
					t.Fatal(err)
				}
				return n
			}, 1)
		}
		return f
	case ControlDeleteAttachment:
		ref := behaviorValue[AttachmentRef](t)(tasks.createAttachment(ctx, f.chat, "fixture.txt", bytes.NewBufferString("synthetic content"), "file_export", "fixture", true))
		set(map[string]any{"conversation_id": f.chat, "id": ref.ID, "sha256": ref.SHA256}, func() any { _, _, err := tasks.Attachment(ctx, f.chat, ref.ID); return err == nil }, false)
	case ControlCreateSpace:
		set(SpaceControlArguments{Title: "created"}, func() any { return len(behaviorValue[[]Space](t)(tasks.Spaces(ctx))) }, 2)
	case ControlRenameSpace, ControlDeleteSpace, ControlMoveConversation, ControlSpaceDefault, ControlSpaceActive, ControlSpaceMulti, ControlSpaceCapabilities, ControlSetSpacePermission:
		space := behaviorValue[Space](t)(tasks.NewSpace(ctx, "fixture-space", SpaceSourceLocal, "", ""))
		chat := behaviorValue[Conversation](t)(tasks.NewConversationInSpace(ctx, space.ID, "space fixture"))
		switch kind {
		case ControlRenameSpace:
			set(SpaceControlArguments{SpaceID: space.ID, Title: "reviewed"}, func() any { return behaviorValue[Space](t)(tasks.Space(ctx, space.ID)).Title }, "reviewed")
		case ControlDeleteSpace:
			set(SpaceControlArguments{SpaceID: space.ID}, func() any { _, err := tasks.Space(ctx, space.ID); return err == nil }, false)
		case ControlMoveConversation:
			set(SpaceControlArguments{SpaceID: space.ID, ConversationID: f.chat}, func() any { return behaviorValue[Conversation](t)(core.Store.GetConversation(ctx, f.chat)).SpaceID }, space.ID)
		case ControlSpaceDefault, ControlSpaceActive:
			other := behaviorValue[Conversation](t)(tasks.NewConversationInSpace(ctx, space.ID, "second fixture"))
			read := func() any {
				v := behaviorValue[Space](t)(tasks.Space(ctx, space.ID))
				if kind == ControlSpaceDefault {
					return v.DefaultConversationID
				}
				return v.ActiveConversationID
			}
			set(SpaceControlArguments{SpaceID: space.ID, ConversationID: other.ID}, read, other.ID)
		case ControlSpaceMulti:
			value := true
			set(SpaceControlArguments{SpaceID: space.ID, Enabled: &value}, func() any { return behaviorValue[Space](t)(tasks.Space(ctx, space.ID)).MultiConversation }, true)
		case ControlSpaceCapabilities:
			selection := CapabilitySelection{Search: "off"}
			set(SpaceControlArguments{SpaceID: space.ID, Capabilities: &selection}, func() any {
				return behaviorValue[SpaceCapabilities](t)(tasks.SpaceCapabilities(ctx, space.ID)).Configured
			}, true)
		case ControlSetSpacePermission:
			set(SpaceControlArguments{SpaceID: space.ID, Mode: PermissionAsk}, func() any { return behaviorValue[PermissionSelection](t)(tasks.SpacePermission(ctx, space.ID)).Mode }, PermissionAsk)
		}
		_ = chat
	case ControlPersonPermission:
		set(SpaceControlArguments{PersonID: "telegram:user:7", DisplayName: "fixture", Mode: PermissionAsk}, func() any {
			return behaviorValue[PersonPermission](t)(tasks.PersonPermission(ctx, "telegram:user:7")).Mode
		}, PermissionAsk)
	case ControlBranchConversation:
		core.setConfig(config)
		if err := WriteConfig(core.Store.DataDir(), config); err != nil {
			t.Fatal(err)
		}
		_ = behaviorValue[RunResult](t)(tasks.Submit(ctx, f.chat, "source", "synthetic source"))
		messages := behaviorValue[[]Message](t)(tasks.Messages(ctx, f.chat))
		set(branchControlArgs{ConversationID: f.chat, MessageID: messages[0].ID, Mode: "rerun"}, countChats, 2)
	case ControlManageConversations:
		core.setConfig(config)
		if err := WriteConfig(core.Store.DataDir(), config); err != nil {
			t.Fatal(err)
		}
		run := behaviorValue[RunResult](t)(tasks.Submit(ctx, f.chat, "source", "synthetic source"))
		f.origin = run.Run.ID
		target := conversation(t, core)
		set(map[string]any{"command": ManagementCommand{Action: "rename", IDs: []string{target}, Title: "reviewed"}}, func() any { return behaviorValue[Conversation](t)(core.Store.GetConversation(ctx, target)).Title }, "reviewed")
	case ControlSetMemoryPin:
		ref := retainedMemory(t, tasks, f.chat, "fixture", "synthetic evidence")
		set(memoryPinArguments{ConversationID: f.chat, Scope: ref.Scope, EntryID: ref.EntryID, ExpectedRevision: 1, Pin: &MemoryPin{Scope: "conversation", Target: f.chat}}, func() any {
			return behaviorValue[MemoryEntry](t)(tasks.ReadMemory(ctx, f.chat, ref.Scope, ref.EntryID)).Pinned != nil
		}, true)
	case ControlImportSkill, ControlRemoveSkill, ControlPublishSkill:
		document := "---\nname: fixture\ndescription: Synthetic behavior fixture\ntrigger: manual\n---\n\nUse only synthetic test data.\n"
		source := filepath.Join(t.TempDir(), "fixture")
		behaviorWrite(t, filepath.Join(source, "SKILL.md"), []byte(document))
		target := filepath.Join(core.Store.DataDir(), "skills", "fixture", "SKILL.md")
		if kind == ControlRemoveSkill {
			behaviorWrite(t, target, []byte(document))
		}
		args := any(map[string]any{"source": source})
		if kind == ControlRemoveSkill {
			args = map[string]any{"id": "fixture"}
		}
		if kind == ControlPublishSkill {
			args = SkillPublication{ID: "fixture", Document: document}
		}
		set(args, exists(target), kind != ControlRemoveSkill)
	case ControlImportExtension, ControlRemoveExtension, ControlRestartExtension, ControlClearExtensionData, ControlInitExtensionStorage:
		id := "com.example.behavior"
		if kind == ControlRestartExtension {
			id = "com.example.test"
		}
		directory := filepath.Join(core.Store.DataDir(), "extensions", id)
		manifest := ExtensionManifest{Protocol: extensionProtocol, ID: id, Name: "Behavior fixture", Version: "1.0.0", Run: ExtensionRun{Command: os.Args[0], Args: []string{"--freeagent-extension-host-helper"}}, Tools: true}
		if kind == ControlRestartExtension {
			manifest.Run.Args = []string{"--freeagent-extension-helper"}
			manifest.Tools = false
			// Race-instrumented helpers otherwise sleep for a second on
			// exit, consuming the entire stdio shutdown deadline.
			t.Setenv("GORACE", "atexit_sleep_ms=0")
			manifest.Env = []string{"GORACE"}
		}
		if kind == ControlInitExtensionStorage {
			manifest.Storage, manifest.StorageSchema, manifest.StorageVersion = "postgresql", "fixture", "1"
			manifest.State, manifest.StateVersion = true, 2
			manifest.StateOperations = map[string]ExtensionStateOperation{"set_label": {Scope: "actor", Model: true, InputSchema: json.RawMessage(`{"type":"object","properties":{"label":{"type":"string"}},"additionalProperties":false}`)}}
		}
		if kind == ControlImportExtension {
			directory = filepath.Join(t.TempDir(), id)
		}
		behaviorWrite(t, filepath.Join(directory, "extension.json"), mustJSON(manifest))
		core.extensions = newExtensionHost(core.Store.DataDir(), core.Config.Workspace, config, nil)
		t.Cleanup(func() { _ = core.extensions.close() })
		switch kind {
		case ControlImportExtension:
			set(map[string]any{"source": directory}, exists(filepath.Join(core.Store.DataDir(), "extensions", id, "extension.json")), true)
		case ControlRemoveExtension:
			set(map[string]any{"id": id}, exists(filepath.Join(directory, "extension.json")), false)
		case ControlClearExtensionData:
			behaviorWrite(t, filepath.Join(directory, "data", "fixture.txt"), []byte("synthetic data"))
			set(map[string]any{"id": id}, exists(filepath.Join(directory, "data", "fixture.txt")), false)
		case ControlInitExtensionStorage:
			set(map[string]any{"id": id}, exists(extensionStoragePath(core.Store.DataDir(), id)), true)
		case ControlRestartExtension:
			config.Extensions.Enabled = map[string]bool{id: true}
			core.extensions.configure(config)
			definition := behaviorValue[extensionDefinition](t)(core.extensions.definition(id))
			_ = behaviorValue[*extensionClient](t)(core.extensions.clientFor(ctx, definition, config))
			set(map[string]any{"id": id}, func() any { return extensionClientClosed(t, core.extensions, id) }, true)
		}
	case ControlRestartMCP:
		// Restart tears down a real fixture connection and recreates it.
		config.MCPServers = map[string]MCPServerConfig{
			"fixture": {
				Command: os.Args[0], Enabled: true, Args: []string{"-test.run=^TestMCPFixtureProcess$"},
				Env: map[string]string{"HARNESS_MCP_FIXTURE": "1", "GORACE": "atexit_sleep_ms=0"},
			},
		}
		runtime := core.Tools.(*RuntimeTools)
		if err := runtime.Connect(ctx, config, ""); err != nil {
			t.Fatal(err)
		}
		old := runtime.sessions[0]
		set(map[string]any{}, func() any { return runtime.sessions[0] != old }, true)
	case ControlChangeExtensionState:
		root := installStateTest(t, core)
		// This real child normally drops its apply ACK. The contract fixture opts
		// into a successful ACK so it can assert the exact one-write result.
		t.Setenv("FREEAGENT_STATE_TEST_ACK", "1")
		config = core.Config
		set(ExtensionStateChange{ID: "com.example.state-test", Scope: ExtensionStateScope{SpaceID: LocalSpaceID, ActorID: "owner", Resource: "fixture"}, Action: "set_label", ExpectedRevision: 1, Payload: json.RawMessage(`{"label":"reviewed"}`)}, func() any {
			raw, err := os.ReadFile(filepath.Join(root, "writes"))
			if os.IsNotExist(err) {
				return ""
			}
			if err != nil {
				t.Fatal(err)
			}
			return string(raw)
		}, "applied\n")
	default:
		t.Fatal("missing behavior fixture", kind)
	}
	core.setConfig(config)
	if err := WriteConfig(core.Store.DataDir(), config); err != nil {
		t.Fatal(err)
	}
	return f
}
