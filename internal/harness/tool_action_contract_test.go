package harness

import (
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/endview/freeagent/internal/channelwire"
)

func TestContextToolActionContract(t *testing.T) {
	for _, mode := range []PermissionMode{PermissionAsk, PermissionWorkspace, PermissionFull} {
		t.Run(string(mode), func(t *testing.T) {
			core, tasks, chat, _ := summaryFixture(t)
			core.controlToolsActive = true
			core.permission = &PermissionSelection{Mode: mode, Source: "turn"}
			raw := behaviorValue[string](t)(core.snapshot())
			run, _, err := core.Store.CreateRun(t.Context(), chat, "context-contract", "inspect", raw)
			if err != nil {
				t.Fatal(err)
			}
			tools := core.runtimeTools(run.ID, newID())
			assertToolActions(t, tools, "context_manage", []string{"inspect", "read", "unresolved", "compact", "refresh", "clear", "resolve"})
			for _, action := range []string{"inspect", "read", "unresolved", "compact", "refresh", "clear"} {
				t.Run(action, func(t *testing.T) {
					prepared, err := tools.Prepare(t.Context(), makeCall("context", "context_manage", map[string]any{"action": action}))
					if err != nil {
						t.Fatal(err)
					}
					write := action == "compact" || action == "refresh" || action == "clear"
					want := EffectRead
					if write {
						want = EffectModify
					}
					if prepared.Effect != want || core.needsApproval(prepared) != write {
						t.Fatal("action bypassed its policy", action, prepared.Effect)
					}
				})
			}
			// The model may append its opinion, but cannot certify an UNKNOWN.
			call := makeCall("unknown", "command_run", map[string]any{"command": "fixture", "cwd": "."})
			attempt := behaviorValue[Attempt](t)(core.Store.startTool(t.Context(), run, call))
			if err := core.Store.markUnknown(t.Context(), attempt, "synthetic missing receipt"); err != nil {
				t.Fatal(err)
			}
			tx := behaviorValue[*sql.Tx](t)(core.Store.db.BeginTx(t.Context(), nil))
			defer tx.Rollback()
			if _, err := putUnresolved(t.Context(), tx, run, attempt, call, "synthetic"); err != nil {
				t.Fatal(err)
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
			items := behaviorValue[[]UnresolvedItem](t)(tasks.Unresolved(t.Context(), chat, 0))
			if len(items) != 1 {
				t.Fatal("missing unresolved fixture", len(items))
			}
			for _, resolution := range []string{"model_note", "ignored", "user_confirmed_applied", "user_confirmed_not_applied"} {
				prepared, err := tools.Prepare(t.Context(), makeCall("resolve", "context_manage", map[string]any{"action": "resolve", "item": items[0].Number, "resolution": resolution, "note": "synthetic opinion"}))
				if err != nil {
					t.Fatal(err)
				}
				if core.needsApproval(prepared) != (resolution != "model_note") {
					t.Fatal("model opinion granted confirmation authority", resolution)
				}
			}
		})
	}
}

func TestReplyExpressionActionContract(t *testing.T) {
	for _, entry := range []string{"private", "group"} {
		for _, mode := range []PermissionMode{PermissionNone, PermissionAsk, PermissionWorkspace, PermissionFull} {
			t.Run(entry+"/"+string(mode), func(t *testing.T) {
				core, tools, run, _ := fixedToolFixture(t, entry, mode)
				assertToolActions(t, tools, "reply_expression", []string{"sets", "targets", "list", "preview", "deliveries", "sticker", "reaction", "schedule", "resume_delivery", "abandon_delivery"})
				ctx := t.Context()
				// Querying, previews and known-resource sending have distinct
				// effects even though the function advertises Modify overall.
				for _, action := range []string{"sets", "targets", "list", "preview", "deliveries", "sticker", "reaction", "schedule", "resume_delivery", "abandon_delivery"} {
					t.Run(action, func(t *testing.T) {
						args := map[string]any{"action": action}
						wantEffect, wantConfirm, wantError := EffectRead, false, false
						switch action {
						case "list":
							args["set"] = "fixture"
						case "preview", "sticker":
							args["resource"] = "forged-resource"
							wantError = true
						case "reaction":
							args["emoji"] = "👍" // default current incoming message
						case "schedule":
							args["candidate"] = ReplyCandidate{Key: "action-fixture", Text: "fixed synthetic notice", After: time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano), Expires: time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339Nano), Timezone: "UTC"}
							wantConfirm = true
						case "resume_delivery", "abandon_delivery":
							args["group"], args["digest"] = "forged-group", "forged-digest"
							wantError = true
						}
						prepared, err := tools.Prepare(ctx, makeCall("expression", "reply_expression", args))
						if wantError {
							if err == nil {
								t.Fatal("unproven resource/delivery accepted", action)
							}
							return
						}
						if err != nil {
							t.Fatal(err)
						}
						if prepared.Effect != wantEffect || core.needsApproval(prepared) != wantConfirm {
							t.Fatal("wrong action permission", action, prepared.Effect, core.needsApproval(prepared))
						}
					})
				}
				// No prepared action has run, so there must be no send or schedule.
				ops := behaviorValue[[]channelwire.Operation](t)(core.Store.channelBridge.Load().Outbox(ctx, "tg"))
				if len(ops) != 0 {
					t.Fatal("preparation dispatched external action", run.ID)
				}
			})
		}
	}
}

func assertToolActions(t *testing.T, tools ToolRunner, name string, want []string) {
	t.Helper()
	for _, definition := range tools.Definitions() {
		if definition.Name != name {
			continue
		}
		var schema struct {
			Properties map[string]struct {
				Enum []string `json:"enum"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(definition.InputSchema, &schema); err != nil {
			t.Fatal(err)
		}
		got := schema.Properties["action"].Enum
		want = slices.Clone(want)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatal("tool action needs a contract case", name, got, want)
		}
		return
	}
	t.Fatal("action tool not registered", name)
}

func TestCredentialStoreVersusAuthorizedDocumentBoundary(t *testing.T) {
	core, tools, _, _ := fixedToolFixture(t, "local", PermissionFull)
	const syntheticSecret = "sk-synthetic-contract-only-987654321"
	key := behaviorValue[KeyProfileView](t)(core.Keys.Add(KeyInput{Name: "synthetic credential", BaseURL: "https://example.test/v1", Source: KeySourceSaved, Secret: []byte(syntheticSecret)}))
	prepared, err := tools.Prepare(t.Context(), makeCall("metadata", controlReadTool, map[string]any{"domain": "models", "operation": ControlSetKeyProfile}))
	if err != nil {
		t.Fatal(err)
	}
	result, err := prepared.Execute(t.Context())
	if err != nil || strings.Contains(result.Content, syntheticSecret) || !strings.Contains(result.Content, key.ID) {
		t.Fatal("metadata failed or disclosed synthetic credential", err)
	}
	// An explicitly authorized document is data, not an unreadable credential
	// interface. Assert this limitation instead of making a false secrecy claim.
	behaviorWrite(t, core.Config.Workspace+"/authorized-note.txt", []byte(syntheticSecret))
	prepared, err = tools.Prepare(t.Context(), makeCall("document", "file_read", map[string]any{"path": "authorized-note.txt"}))
	if err != nil {
		t.Fatal(err)
	}
	if prepared.release != nil {
		defer prepared.release()
	}
	result, err = prepared.Execute(t.Context())
	if err != nil || !strings.Contains(result.Content, syntheticSecret) {
		t.Fatal("authorized document boundary changed", err)
	}
}
