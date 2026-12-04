package chatui

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/endview/freeagent/internal/channelwire"
	"github.com/endview/freeagent/internal/handoff"
	"github.com/endview/freeagent/internal/harness"
)

func TestLocalWebAndAttachedCLIRejectTelegramToolApproval(t *testing.T) {
	ui := setupUI(t, fixtureModel(func(context.Context, harness.ModelRequest, func(string)) (harness.ModelResponse, error) {
		return harness.ModelResponse{ToolCalls: []harness.ToolCall{{ID: "channel-write", Name: "file_create", Arguments: json.RawMessage(`{"path":"channel-only.txt","content":"synthetic"}`)}}}, nil
	}))
	ctx := t.Context()
	key, err := ui.tasks.ChannelKeys().Add(harness.KeyInput{Name: "Synthetic Bot", Protocol: "telegram", BaseURL: "https://api.telegram.org", Source: harness.KeySourceSaved, Secret: []byte("1:SYNTHETIC_TEST_ONLY")})
	if err != nil {
		t.Fatal(err)
	}
	if err := ui.tasks.ConfigureChannels(ctx, harness.ChannelsConfig{Connections: []channelwire.Connection{{ID: "tg", Source: "telegram", ApplicationID: "1", Credential: key.ID, Enabled: true}}}); err != nil {
		t.Fatal(err)
	}
	bridge, err := harness.NewChannelBridge(ui.tasks, "http://127.0.0.1:1", "fixture", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bridge.Close() })
	target := harness.ChannelTarget{Source: "telegram", ApplicationID: "1", ChatID: "90"}
	control, err := ui.tasks.Control()
	if err != nil {
		t.Fatal(err)
	}
	op, err := control.PlanControlChange(ctx, harness.ControlPlanRequest{Kind: harness.ControlTelegramAccess, Authorization: harness.ControlUserDirect, Arguments: mustChannelApprovalJSON(t, harness.TelegramAccessChange{Target: target, Kind: "private", Enabled: true, Members: []string{"telegram:user:7"}})})
	if err != nil {
		t.Fatal(err)
	}
	cap, err := control.IssueInteractiveCapability(ctx, "", "chat-ui")
	if err != nil {
		t.Fatal(err)
	}
	card, err := control.RenderConfirmation(ctx, op.ID, "", "chat-ui")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := control.ConfirmControlChange(ctx, op.ID, harness.ControlAuthorization{Source: harness.ControlUserDirect, Principal: "chat-ui", Capability: cap, Code: card.Code}); err != nil {
		t.Fatal(err)
	}
	input, err := ui.tasks.ReceiveChannelText(ctx, harness.ChannelMessageSource{ChannelTarget: target, PersonID: "telegram:user:7", MessageID: "100", Purpose: "request"}, "create a synthetic file")
	if err != nil {
		t.Fatal(err)
	}
	space, err := ui.tasks.ChannelSpace(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	if err := ui.tasks.SetSpacePermission(ctx, space.ID, harness.PermissionAsk, false); err != nil {
		t.Fatal(err)
	}
	if err := ui.tasks.SetPersonPermission(ctx, "telegram:user:7", "Requester", harness.PermissionAsk, false); err != nil {
		t.Fatal(err)
	}
	waiting, err := ui.tasks.SubmitChannel(ctx, input)
	if err != nil || waiting.Run.Status != "waiting_confirmation" {
		t.Fatal(waiting.Run.Status, err)
	}
	code, raw := ui.request(t, http.MethodPost, "/api/chats/"+input.ConversationID+"/preview", map[string]any{})
	var preview harness.Confirmation
	if code != http.StatusOK || json.Unmarshal(raw, &preview) != nil || preview.RequiredEntry != "telegram_requester" {
		t.Fatal("Web offered local approval", code, string(raw))
	}
	preview.RequiredEntry = "" // Forging the presentation hint cannot authorize.
	code, raw = ui.request(t, http.MethodPost, "/api/chats/"+input.ConversationID+"/confirm", map[string]any{"confirmation": preview, "approved": true})
	if code != http.StatusAccepted {
		t.Fatal("unexpected Web response", code, string(raw))
	}
	_ = ui.settled(t, input.ConversationID)
	client, err := handoff.NewClient(handoff.EngineInfo{Origin: ui.http.URL, Generation: "fixture", OwnerKind: "interactive"}, ui.server.token)
	if err != nil {
		t.Fatal(err)
	}
	client.Header = "X-FreeAgent-Key"
	attached, err := client.Preview(ctx, waiting.Run.ID)
	if err != nil || attached.RequiredEntry != "telegram_requester" {
		t.Fatal("attached CLI did not receive original-entry restriction", err)
	}
	if err := client.Confirm(ctx, preview, true); err == nil {
		// The async route may accept work, but cannot approve it.
		_ = ui.settled(t, input.ConversationID)
	} else if !strings.Contains(err.Error(), "原请求人") {
		t.Fatal("unexpected attach failure", err)
	}
	current, err := ui.tasks.Latest(ctx, input.ConversationID)
	if err != nil || current.ID != waiting.Run.ID || current.Status != "waiting_confirmation" {
		t.Fatal("local decision changed channel Run", current.Status, err)
	}
	if _, err := os.Stat(filepath.Join(ui.work, "channel-only.txt")); !os.IsNotExist(err) {
		t.Fatal("local decision wrote file", err)
	}
	code, raw = ui.request(t, http.MethodPost, "/api/chats/"+input.ConversationID+"/end", map[string]any{"acknowledge": true})
	if code != http.StatusOK {
		t.Fatal("local stop denied", code, string(raw))
	}
	current, err = ui.tasks.Latest(ctx, input.ConversationID)
	if err != nil || current.Status != "abandoned" {
		t.Fatal("local stop did not end Run", current.Status, err)
	}
	if _, err := os.Stat(filepath.Join(ui.work, "channel-only.txt")); !os.IsNotExist(err) {
		t.Fatal("stop approved pending tool", err)
	}
}

func mustChannelApprovalJSON(t *testing.T, value any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
