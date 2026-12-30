package harness

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/endview/freeagent/internal/apppaths"
	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/mailbox"
)

func mailboxCore(t *testing.T, model ModelClient) *TaskService {
	t.Helper()
	base := t.TempDir()
	data := filepath.Join(base, "state")
	work := filepath.Join(base, "reports")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	if err := InitStore(t.Context(), data); err != nil {
		t.Fatal(err)
	}
	c, err := readStoreConnection(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = apppaths.RegisterInstance(apppaths.Instance{CoreID: c.CoreID, DataDir: data, KeysFile: filepath.Join(base, "keys.json")}); err != nil {
		t.Fatal(err)
	}
	config := testEchoConfig(work)
	if err = WriteConfig(data, config); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(t.Context(), data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	files, err := NewFileTools(work, data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { files.Close() })
	return NewTaskService(NewService(store, config, Adapters{Model: model, Tools: files, Keys: NewKeyStore(filepath.Join(base, "keys.json"))}))
}

func TestMailboxDelegateToTwoCores(t *testing.T) {
	for _, proposed := range []bool{false, true} {
		t.Run(map[bool]string{true: "model", false: "manual"}[proposed], func(t *testing.T) { twoCoreReview(t, proposed) })
	}
}

func twoCoreReview(t *testing.T, proposed bool) {
	ctx := t.Context()
	var calls [3]int
	labels := []string{"sender", "result-b", "result-c"}
	cores := make([]*TaskService, 3)
	for i := range cores {
		cores[i] = mailboxCore(t, modelFunc(func(context.Context, ModelRequest, func(string)) (ModelResponse, error) {
			calls[i]++
			if proposed && i == 0 && calls[i] == 1 {
				var work []map[string]string
				for _, peer := range cores[1:] {
					work = append(work, map[string]string{"target": peer.CoreID(), "instructions": "review", "materials": "material-" + peer.CoreID()})
				}
				return ModelResponse{ToolCalls: []ToolCall{makeCall("review", "delegate_core_task", map[string]any{"assignments": work})}}, nil
			}
			return ModelResponse{Content: labels[i]}, nil
		}))
	}
	dir := filepath.Join(t.TempDir(), "mailbox")
	if _, err := mailbox.Init(ctx, dir); err != nil {
		t.Fatal(err)
	}
	s, err := mailbox.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	server := httptest.NewServer(s)
	defer server.Close()
	if err = os.WriteFile(filepath.Join(dir, "mailbox-discovery.json"), mustJSON(mailbox.Discovery{CoordID: s.CoordID, Origin: server.URL, Generation: "fixture"}), 0600); err != nil {
		t.Fatal(err)
	}
	for _, core := range cores {
		if err = PairMailbox(ctx, core.DataDir(), dir, "local"); err != nil {
			t.Fatal(err)
		}
	}
	A := cores[0]
	if err = A.MailboxSync(ctx); err != nil {
		t.Fatal(err)
	}
	chat, err := A.NewConversation(ctx, "two recipients")
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]string{}
	settings := map[string]MailboxSettings{}
	for _, core := range cores[1:] {
		space, e := core.NewSpace(ctx, "reports", SpaceSourceLocal, "", "")
		if e != nil {
			t.Fatal(e)
		}
		if e = core.SetSpacePermission(ctx, space.ID, PermissionAsk, false); e != nil {
			t.Fatal(e)
		}
		work := core.Config().Workspace
		if e = os.WriteFile(filepath.Join(work, "report.txt"), []byte("fixture"), 0600); e != nil {
			t.Fatal(e)
		}
		set := MailboxSettings{Enabled: true, SpaceID: space.ID, Directory: work, Sample: "report.txt"}
		if e = core.MailboxConfigure(ctx, set); e != nil {
			t.Fatal(e)
		}
		settings[core.CoreID()] = set
		if proposed {
			continue
		}
		preview, e := A.MailboxPreview(ctx, chat.ID, core.CoreID(), "review", "material-"+core.CoreID(), "1", "")
		if e != nil {
			t.Fatal(e)
		}
		out, e := A.MailboxSend(ctx, preview)
		if e != nil {
			t.Fatal(e)
		}
		keys[core.CoreID()] = out.RequestKey
	}
	if proposed {
		A.core.controlToolsActive = true
		if e := A.SetSpacePermission(ctx, LocalSpaceID, PermissionAsk, false); e != nil {
			t.Fatal(e)
		}
		if _, e := A.CoordinationCommand(ctx, coord.Command{Action: "configure", Enabled: true, Arguments: mustJSON(map[string]any{})}); e != nil {
			t.Fatal(e)
		}
		waiting, e := A.Submit(ctx, chat.ID, "assignment", "delegate reviews")
		if e != nil || waiting.Run.Status != "waiting_confirmation" {
			t.Fatal(waiting.Run.Status, e)
		}
		decision, e := A.Preview(ctx, waiting.Run.ID)
		if e != nil {
			t.Fatal(e)
		}
		if before, e := A.MailboxOutgoing(ctx, chat.ID); e != nil || len(before) > 0 {
			t.Fatal("sent without approval", e)
		}
		if _, e := A.Confirm(ctx, waiting.Run.ID, decision, true); e != nil {
			t.Fatal(e)
		}
		out, e := A.MailboxOutgoing(ctx, chat.ID)
		if e != nil || len(out) != 2 {
			t.Fatal("approved plan missing", e)
		}
		for _, item := range out {
			keys[item.Target] = item.RequestKey
		}
	}
	beforeReceipt := calls[0]
	if keys[cores[1].CoreID()] == keys[cores[2].CoreID()] {
		t.Fatal("delegations shared a request key")
	}
	if err = A.MailboxSync(ctx); err != nil {
		t.Fatal(err)
	}
	for _, core := range cores[1:] {
		if err = core.MailboxSync(ctx); err != nil {
			t.Fatal(err)
		}
		key := mailboxBindingKey(A.CoreID(), keys[core.CoreID()])
		var binding MailboxBinding
		if err = metaRead(ctx, core.core.Store.db, key, &binding); err != nil {
			t.Fatal(err)
		}
		if err = core.runMailbox(ctx, key, binding, settings[core.CoreID()]); err != nil {
			t.Fatal(err)
		}
		if err = core.MailboxSync(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err = A.MailboxSync(ctx); err != nil {
		t.Fatal(err)
	}
	results, err := A.MailboxOutgoing(ctx, chat.ID)
	if err != nil || len(results) != 2 {
		t.Fatal(results, err)
	}
	want := map[string]string{cores[1].CoreID(): labels[1], cores[2].CoreID(): labels[2]}
	for _, out := range results {
		if out.RequestKey != keys[out.Target] || out.Result == nil || out.Result.Text != want[out.Target] {
			t.Fatal("wrong result binding", out)
		}
		delete(want, out.Target)
	}
	if len(want) != 0 || calls != [3]int{beforeReceipt, 1, 1} {
		t.Fatal("missing or duplicate execution", calls, want)
	}
}

func TestMailboxTwoCoresEndToEndAndExplicitSummary(t *testing.T) {
	var aCalls, bCalls atomic.Int32
	A := mailboxCore(t, modelFunc(func(ctx context.Context, r ModelRequest, _ func(string)) (ModelResponse, error) {
		aCalls.Add(1)
		if len(r.Tools) != 0 {
			t.Error("summary had tools")
		}
		return ModelResponse{Content: "summary based on chosen result"}, nil
	}))
	B := mailboxCore(t, modelFunc(func(ctx context.Context, r ModelRequest, _ func(string)) (ModelResponse, error) {
		if bCalls.Add(1) == 1 {
			return ModelResponse{ToolCalls: []ToolCall{makeCall("read", "file_read", map[string]any{"path": "report.txt"})}}, nil
		}
		return ModelResponse{Content: "case 12 failed"}, nil
	}))
	coord := filepath.Join(t.TempDir(), "mailbox")
	if _, err := mailbox.Init(t.Context(), coord); err != nil {
		t.Fatal(err)
	}
	s, err := mailbox.Open(t.Context(), coord)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	server := httptest.NewServer(s)
	defer server.Close()
	if err = os.WriteFile(filepath.Join(coord, "mailbox-discovery.json"), mustJSON(mailbox.Discovery{CoordID: s.CoordID, Origin: server.URL, Generation: "fixture"}), 0600); err != nil {
		t.Fatal(err)
	}
	for _, core := range []*TaskService{A, B} {
		if err = PairMailbox(t.Context(), core.DataDir(), coord, "local"); err != nil {
			t.Fatal(err)
		}
		if err = core.MailboxSync(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if err = A.MailboxSync(t.Context()); err != nil {
		t.Fatal(err)
	}
	space, err := B.NewSpace(t.Context(), "report review", SpaceSourceLocal, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = B.SetSpacePermission(t.Context(), space.ID, PermissionAsk, false); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(B.Config().Workspace, "report.txt"), []byte("case 12: FAILED"), 0600); err != nil {
		t.Fatal(err)
	}
	settings := MailboxSettings{Enabled: true, SpaceID: space.ID, Directory: B.Config().Workspace, Sample: "report.txt"}
	if err = B.MailboxConfigure(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	chat, err := A.NewConversation(t.Context(), "delegate report")
	if err != nil {
		t.Fatal(err)
	}
	bID, _ := readStoreConnection(B.DataDir())
	preview, err := A.MailboxPreview(t.Context(), chat.ID, bID.CoreID, "核对测试报告", "only selected materials", "1", "")
	if err != nil {
		t.Fatal(err)
	}
	out, err := A.MailboxSend(t.Context(), preview)
	if err != nil {
		t.Fatal(err)
	}
	if err = A.MailboxSync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = B.MailboxSync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = A.MailboxAction(t.Context(), out.RequestKey, "mute"); err != nil {
		t.Fatal(err)
	}
	aID, _ := readStoreConnection(A.DataDir())
	key := mailboxBindingKey(aID.CoreID, out.RequestKey)
	var binding MailboxBinding
	if err = metaRead(t.Context(), B.core.Store.db, key, &binding); err != nil {
		t.Fatal(err)
	}
	if err = B.runMailbox(t.Context(), key, binding, settings); err != nil {
		t.Fatal(err)
	}
	if err = B.MailboxSync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = A.MailboxSync(t.Context()); err != nil {
		t.Fatal(err)
	}
	items, err := A.MailboxOutgoing(t.Context(), chat.ID)
	if err != nil || len(items) != 1 || items[0].Result == nil || !items[0].Muted {
		t.Fatal(items, err)
	}
	if aCalls.Load() != 0 || bCalls.Load() != 2 {
		t.Fatal("receipt started model", aCalls.Load(), bCalls.Load())
	}
	var messages int
	if err = A.core.Store.db.QueryRowContext(t.Context(), `SELECT count(*) FROM fa.messages WHERE conversation_id=$1`, chat.ID).Scan(&messages); err != nil || messages != 0 {
		t.Fatal("receipt entered context", messages, err)
	}
	if _, err = A.MailboxCommand(t.Context(), MailboxCommand{Action: "summarize", RequestKey: out.RequestKey}); err != nil {
		t.Fatal(err)
	}
	if aCalls.Load() != 1 {
		t.Fatal("explicit summary not run")
	}
	var kind string
	if err = A.core.Store.db.QueryRowContext(t.Context(), `SELECT body_json->>'kind' FROM fa.messages WHERE conversation_id=$1 AND body_json->>'Role'='user'`, chat.ID).Scan(&kind); err != nil || kind != string(messageReference) {
		t.Fatal(kind, err)
	}
	public := WithPublicEntry(t.Context(), "fixture", "127.0.0.1")
	if _, err = A.MailboxCommand(public, MailboxCommand{Action: "status"}); err == nil {
		t.Fatal("public mailbox access allowed")
	}
	oldClient, err := A.mailboxClient(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = RevokeMailbox(t.Context(), A.DataDir(), coord, "local"); err != nil {
		t.Fatal(err)
	}
	if err = A.MailboxSync(t.Context()); !mailbox.Is(err, "unauthenticated") {
		t.Fatal("revoked token accepted", err)
	}
	if err = PairMailbox(t.Context(), A.DataDir(), coord, "local"); err != nil {
		t.Fatal(err)
	}
	if _, err = oldClient.Fetch(t.Context(), 0, 0, true); !mailbox.Is(err, "unauthenticated") {
		t.Fatal("revoked credential revived", err)
	}
	if err = A.MailboxSync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = A.core.Store.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = UnpairMailbox(t.Context(), A.DataDir(), coord, "local"); err != nil {
			t.Fatal(err)
		}
	}
	if A.MailboxPaired() {
		t.Fatal("activation survived unpair")
	}
	profiles, err := A.Keys().List()
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range profiles {
		if profile.Protocol == KeyProtocolMailbox {
			t.Fatal("mailbox protocol survived rollback preparation")
		}
	}
}
