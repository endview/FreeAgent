package harness

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/endview/freeagent/internal/channelwire"
)

// Discover through the model tool before proposing; a hard-coded proposal
// alone cannot detect a mismatch between discovery and execution policy.
func TestTelegramGroupSettingDiscoveryBeforeProposal(t *testing.T) {
	b, tasks, target, _ := replyExtensionFixture(t, true, true, true, "parts-valid")
	target.ChatID, target.ThreadID = "-100", "11"
	grantTelegramFixture(t, tasks, TelegramAccessChange{Target: target.group(), Kind: "group", Enabled: true, Members: []string{"telegram:user:7", "telegram:user:8"}})
	chat, err := tasks.ChannelConversation(t.Context(), target)
	if err != nil {
		t.Fatal(err)
	}
	space, err := tasks.ChannelSpace(t.Context(), target)
	if err != nil {
		t.Fatal(err)
	}
	if err := tasks.SetSpacePermission(t.Context(), space.ID, PermissionAsk, false); err != nil {
		t.Fatal(err)
	}
	if err := tasks.SelectCapabilities(t.Context(), chat, CapabilitySelection{Extensions: []string{deliveryTestExtension}}); err != nil {
		t.Fatal(err)
	}
	if _, err := tasks.ApplyTelegramConfirmers(t.Context(), "1", []string{"8"}, 0, "allow"); err != nil {
		t.Fatal(err)
	}
	core := tasks.core
	core.controlToolsActive = true
	if err := WriteConfig(core.Store.DataDir(), core.Config); err != nil {
		t.Fatal(err)
	}
	control, err := tasks.Control()
	if err != nil {
		t.Fatal(err)
	}
	if err := control.refreshBaseline(); err != nil {
		t.Fatal(err)
	}
	calls := 0
	core.Model = modelFunc(func(_ context.Context, request ModelRequest, _ func(string)) (ModelResponse, error) {
		calls++
		if calls == 1 {
			return ModelResponse{ToolCalls: []ToolCall{
				makeCall("list", controlReadTool, map[string]string{"domain": "extensions"}),
				makeCall("capabilities", controlReadTool, map[string]string{"operation": ControlSetConversationCapabilities}),
				makeCall("model", controlReadTool, map[string]string{"operation": ControlSetConversationModel}),
			}}, nil
		}
		if calls != 2 {
			t.Fatal("unexpected model call", calls)
		}
		seen := map[string]bool{}
		for _, message := range request.Messages {
			if message.Role != "tool" {
				continue
			}
			var state struct {
				Available []string `json:"available_operations"`
				Operation struct {
					Kind string `json:"kind"`
				} `json:"operation"`
				Supported bool                `json:"operation_supported_here"`
				Selection CapabilitySelection `json:"conversation_capabilities"`
			}
			if err := json.Unmarshal([]byte(message.Content), &state); err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(state.Available, ControlSetConversationCapabilities) || slices.Contains(state.Available, ControlSetConversationModel) {
				t.Fatalf("wrong group discovery: %+v", state.Available)
			}
			if state.Operation.Kind != "" {
				if state.Supported != (state.Operation.Kind == ControlSetConversationCapabilities) {
					t.Fatal("wrong single-operation discovery", state.Operation.Kind)
				}
				seen[state.Operation.Kind] = true
			}
			if !slices.Contains(state.Selection.Extensions, deliveryTestExtension) {
				t.Fatal("current selection missing")
			}
		}
		if !seen[ControlSetConversationCapabilities] || !seen[ControlSetConversationModel] {
			t.Fatal("missing tool results")
		}
		return ModelResponse{ToolCalls: []ToolCall{makeCall("change", controlPlanTool, map[string]any{"kind": ControlSetConversationCapabilities, "arguments": map[string]any{"capabilities": CapabilitySelection{Extensions: []string{deliveryTestExtension}, Settings: map[string]map[string]string{deliveryTestExtension: {"reply_mode": "single"}}}}})}}, nil
	})
	if err := b.Inbound(t.Context(), "tg", groupEvent(target, 10, "discover then change one option")); err != nil {
		t.Fatal(err)
	}
	run, err := tasks.Latest(t.Context(), chat)
	if err != nil || run.Status != "completed" || run.StopReason != detachedProposalReason || calls != 2 {
		t.Fatal(run.Status, run.StopReason, calls, err)
	}
	// The same policy must reject a forged direct proposal as well as hide it.
	bound := core.runCopy()
	var snapshot runSnapshot
	if err := json.Unmarshal([]byte(run.ConfigJSON), &snapshot); err != nil {
		t.Fatal(err)
	}
	bound.permission, bound.capabilities = snapshot.Permission, snapshot.Capabilities
	if err := bound.bindChannel(t.Context(), chat, channelOriginFromJSON(run.ConfigJSON)); err != nil {
		t.Fatal(err)
	}
	if err := NewTaskService(&bound).channelSettingEligible(t.Context(), run, ControlSetConversationModel, mustJSON(map[string]string{"model_id": run.ModelID})); err == nil {
		t.Fatal("group model change allowed")
	}
	ready, err := b.Outbox(t.Context(), "tg")
	if err != nil {
		t.Fatal(err)
	}
	var card channelwire.Operation
	for _, op := range ready {
		if len(op.Buttons) == 3 {
			card = op
		}
	}
	if card.ID == "" {
		t.Fatal("missing group confirmation")
	}
	if err := b.Receipt(t.Context(), "tg", channelwire.Receipt{ID: card.ID, Dispatch: card.Dispatch, State: "sent", MessageID: "100"}); err != nil {
		t.Fatal(err)
	}
	e := groupEvent(target, 20, "")
	e.Callback, e.CallbackMessage, e.Trigger, e.Person = card.Buttons[0].Token, "100", false, "telegram:user:8"
	if err := b.Inbound(t.Context(), "tg", e); err != nil {
		t.Fatal(err)
	}
	selected, err := tasks.SelectedCapabilities(t.Context(), chat)
	if err != nil || selected.Settings[deliveryTestExtension]["reply_mode"] != "single" || calls != 2 {
		t.Fatal("confirmation failed or called model", selected, calls, err)
	}
}

func TestConversationCapabilitiesStaleRequiresFreshPreview(t *testing.T) {
	_, tasks, target, chat := replyExtensionFixture(t, true, true, true, "parts-valid")
	core := tasks.core
	core.controlToolsActive = true
	if err := WriteConfig(core.Store.DataDir(), core.Config); err != nil {
		t.Fatal(err)
	}
	control := behaviorValue[*ControlService](t)(tasks.Control())
	if err := control.refreshBaseline(); err != nil {
		t.Fatal(err)
	}
	if _, err := tasks.ApplyTelegramConfirmers(t.Context(), "1", []string{"7"}, 0, "allow"); err != nil {
		t.Fatal(err)
	}
	selection := func(mode string) CapabilitySelection {
		return CapabilitySelection{Extensions: []string{deliveryTestExtension}, Settings: map[string]map[string]string{deliveryTestExtension: {"reply_mode": mode}}}
	}
	calls := 0
	core.Model = modelFunc(func(context.Context, ModelRequest, func(string)) (ModelResponse, error) {
		calls++
		return ModelResponse{ToolCalls: []ToolCall{makeCall("change", controlPlanTool, map[string]any{"kind": ControlSetConversationCapabilities, "arguments": map[string]any{"capabilities": selection("single")}})}}, nil
	})
	input := behaviorValue[ChannelReceived](t)(tasks.ReceiveChannelText(t.Context(), ChannelMessageSource{ChannelTarget: target, PersonID: "telegram:user:7", MessageID: "stale", Purpose: "request"}, "one message"))
	waiting := behaviorValue[RunResult](t)(tasks.SubmitChannel(t.Context(), input))
	old := behaviorValue[Confirmation](t)(tasks.Preview(t.Context(), waiting.Run.ID))
	cap := behaviorValue[InteractiveControlCapability](t)(control.IssueInteractiveCapability(t.Context(), chat, "verified-human"))
	oldCard := behaviorValue[ControlConfirmation](t)(control.renderConfirmation(t.Context(), old.ControlOperationID, chat, "verified-human", true))
	// A real competing confirmed change, not just a bumped counter.
	concurrent := behaviorValue[ControlOperation](t)(control.PlanControlChange(t.Context(), ControlPlanRequest{Kind: ControlSetConversationCapabilities, Authorization: ControlUserDirect, ConversationID: chat, Arguments: mustJSON(map[string]any{"conversation_id": chat, "capabilities": selection("paragraphs")})}))
	card := behaviorValue[ControlConfirmation](t)(control.RenderConfirmation(t.Context(), concurrent.ID, chat, "verified-human"))
	if _, err := control.ConfirmControlChange(t.Context(), concurrent.ID, controlAuth(cap, chat, "verified-human", card.Code)); err != nil {
		t.Fatal(err)
	}
	_, err := tasks.ConfirmControl(t.Context(), waiting.Run.ID, old, ControlAuthorization{Source: ControlUserDirect, Principal: "verified-human", ConversationID: chat, Capability: cap, Code: oldCard.Code, finishWithoutModel: true, acceptSatisfied: true}, true)
	if !errors.Is(err, ErrControlStaleRevision) {
		t.Fatal("stale target applied", err)
	}
	current := behaviorValue[CapabilitySelection](t)(tasks.SelectedCapabilities(t.Context(), chat))
	if current.Settings[deliveryTestExtension]["reply_mode"] != "paragraphs" || calls != 1 {
		t.Fatal("old card overwrote value or invoked model", current, calls)
	}
	if _, err := control.ConfirmControlChange(t.Context(), old.ControlOperationID, controlAuth(cap, chat, "verified-human", oldCard.Code)); !errors.Is(err, ErrControlAlreadyUsed) {
		t.Fatal("stale card replayed", err)
	}
	// Re-read the current selection, change just the intended option, and ask
	// for a new preview. No automatic continuation of the original Run.
	current.Settings[deliveryTestExtension]["reply_mode"] = "single"
	fresh := behaviorValue[ControlOperation](t)(control.PlanControlChange(t.Context(), ControlPlanRequest{Kind: ControlSetConversationCapabilities, Authorization: ControlModelProposed, ConversationID: chat, Arguments: mustJSON(map[string]any{"conversation_id": chat, "capabilities": current})}))
	if fresh.ID == old.ControlOperationID || fresh.ExpectedRevisions["conversation.capabilities:"+chat] == 0 {
		t.Fatal("no fresh revision-bound preview")
	}
	freshCard := behaviorValue[ControlConfirmation](t)(control.RenderConfirmation(t.Context(), fresh.ID, chat, "verified-human"))
	if _, err := control.ConfirmControlChange(t.Context(), fresh.ID, controlAuth(cap, chat, "verified-human", freshCard.Code)); err != nil {
		t.Fatal(err)
	}
	current = behaviorValue[CapabilitySelection](t)(tasks.SelectedCapabilities(t.Context(), chat))
	if current.Settings[deliveryTestExtension]["reply_mode"] != "single" || calls != 1 {
		t.Fatal("fresh preview failed or called model", current, calls)
	}
}
