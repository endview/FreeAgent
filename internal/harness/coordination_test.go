package harness

import (
	"context"
	"encoding/json"
	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/mailbox"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCoordinationChatOnlyDoesNotRequireTools(t *testing.T) {
	tasks := mailboxCore(t, modelFunc(func(_ context.Context, r ModelRequest, _ func(string)) (ModelResponse, error) {
		if len(r.Tools) != 0 {
			t.Error("chat-only request exposed tools")
		}
		return ModelResponse{Content: "ordinary chat still works"}, nil
	}))
	if _, err := tasks.CoordinationCommand(t.Context(), coord.Command{Action: "configure", Enabled: true, Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatal(err)
	}
	if err := tasks.SetSpacePermission(t.Context(), LocalSpaceID, PermissionNone, false); err != nil {
		t.Fatal(err)
	}
	chat, err := tasks.NewConversation(t.Context(), "chat-only after coordination")
	if err != nil {
		t.Fatal(err)
	}
	result, err := tasks.Submit(t.Context(), chat.ID, "ordinary", "hello")
	if err != nil || result.Run.Status != "completed" {
		t.Fatal(result.Run.Status, err)
	}
}

func TestCoordinationExactRemoteWriteAndRoomReply(t *testing.T) {
	A := mailboxCore(t, EchoModel{})
	B := mailboxCore(t, EchoModel{})
	if _, err := A.CoordinationCommand(t.Context(), coord.Command{Action: "configure", Enabled: true, Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatal(err)
	}
	definitions := A.core.coordinationDefinitions()
	if len(definitions) != 2 {
		t.Fatal("optional tool contract missing")
	}
	contract := map[string]ToolEffect{"shared_document_read": EffectRead, "delegate_core_task": EffectModify}
	for _, d := range definitions {
		if effect, ok := contract[d.Name]; !ok || effect != d.Effect {
			t.Fatal("unregistered optional coordination tool", d.Name)
		}
	}
	denied := A.core.runCopy()
	denied.analysisOnly = true
	if len(denied.coordinationDefinitions()) != 0 {
		t.Fatal("analysis exposed collaboration tools")
	}
	denied = A.core.runCopy()
	denied.channel = &ChannelRunOrigin{}
	if len(denied.coordinationDefinitions()) != 0 {
		t.Fatal("channel exposed private collaboration tools")
	}
	ordinary, err := A.NewConversation(t.Context(), "proposal source")
	if err != nil {
		t.Fatal(err)
	}
	run, err := A.Submit(t.Context(), ordinary.ID, "proposal-source", "ordinary input")
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := (&controlTools{service: A.core, runID: run.Run.ID, attemptID: "synthetic-attempt"}).prepareCoordination(t.Context(), makeCall("propose", "delegate_core_task", map[string]any{"instructions": "review", "materials": "exact export"}))
	if err != nil || !prepared.userConfirmation || prepared.executeTransaction == nil {
		t.Fatal("delegation bypassed confirmation", err)
	}
	data := filepath.Join(t.TempDir(), "coord")
	if _, err := mailbox.Init(t.Context(), data); err != nil {
		t.Fatal(err)
	}
	m, err := mailbox.Open(t.Context(), data)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = coord.Install(t.Context(), data); err != nil {
		t.Fatal(err)
	}
	shared := &coord.Server{Mailbox: m}
	mux := http.NewServeMux()
	mux.Handle("/coordination", shared)
	mux.Handle("/", m)
	server := httptest.NewServer(mux)
	defer server.Close()
	if err = os.WriteFile(filepath.Join(data, "mailbox-discovery.json"), mustJSON(mailbox.Discovery{CoordID: m.CoordID, Origin: server.URL}), 0600); err != nil {
		t.Fatal(err)
	}
	for _, core := range []*TaskService{A, B} {
		if err = PairMailbox(t.Context(), core.DataDir(), data, "local"); err != nil {
			t.Fatal(err)
		}
	}
	space, err := B.NewSpace(t.Context(), "shared execution", SpaceSourceLocal, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = B.SetSpacePermission(t.Context(), space.ID, PermissionAsk, false); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(B.Config().Workspace, "sample.txt"), []byte("test report"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = B.MailboxConfigure(t.Context(), MailboxSettings{Enabled: true, SpaceID: space.ID, Directory: B.Config().Workspace, Sample: "sample.txt"}); err != nil {
		t.Fatal(err)
	}
	if _, err = B.CoordinationCommand(t.Context(), coord.Command{Action: "configure", Enabled: true, Target: space.ID, Arguments: json.RawMessage(`{"writes":true,"rooms":true}`)}); err != nil {
		t.Fatal(err)
	}
	request := coord.Command{Action: "write.request", ID: "exact-write", Target: B.CoreID(), Tool: "file_create", Arguments: json.RawMessage(`{"path":"approved.txt","content":"written once"}`)}
	if _, err = A.CoordinationCommand(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	client, err := B.mailboxClient(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = B.workCoordinationWrites(t.Context(), client); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(B.Config().Workspace, "approved.txt")); !os.IsNotExist(err) {
		t.Fatal("write happened before approval", err)
	}
	var records []coord.Record
	ac, _ := A.mailboxClient(t.Context())
	if err = ac.Coordinate(t.Context(), coord.Command{Action: "write.list"}, &records); err != nil {
		t.Fatal(err)
	}
	var w coord.Write
	_ = json.Unmarshal(records[0].Body, &w)
	if _, err = A.CoordinationCommand(t.Context(), coord.Command{Action: "write.approve", ID: request.ID, Revision: records[0].Revision, Hash: w.Hash}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err = B.workCoordinationWrites(t.Context(), client); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(B.Config().Workspace, "approved.txt"))
	if err != nil || string(raw) != "written once" {
		t.Fatal("approved write failed", err)
	}
	if _, err = A.CoordinationCommand(t.Context(), coord.Command{Action: "room.save", ID: "room-one", Title: "discussion", Members: []string{B.CoreID()}}); err != nil {
		t.Fatal(err)
	}
	if _, err = A.CoordinationCommand(t.Context(), coord.Command{Action: "post.append", ID: "question-one", Target: "room-one", Text: "hello B", Targets: []string{B.CoreID()}}); err != nil {
		t.Fatal(err)
	}
	settings, _ := B.coordinationSettings(t.Context())
	for i := 0; i < 2; i++ {
		if err = B.workCoordinationRooms(t.Context(), client, settings); err != nil {
			t.Fatal(err)
		}
	}
	var posts []coord.Record
	if err = ac.Coordinate(t.Context(), coord.Command{Action: "post.list", ID: "room-one"}, &posts); err != nil || len(posts) != 2 {
		t.Fatal("room duplicated or missing reply", len(posts), err)
	}
	if err = metaWrite(t.Context(), B.core.Store.db, "mailbox/restore-guard", map[string]bool{"blocked": true}); err != nil {
		t.Fatal(err)
	}
	if files, _, _, err := B.prepareCoordinationWrite(t.Context(), coord.Write{Tool: "file_create", Arguments: json.RawMessage(`{"path":"must-not-create.txt","content":"unsafe replay"}`)}); err == nil {
		files.Close()
		t.Fatal("restored Core bypassed execution deduplication guard")
	}
}
