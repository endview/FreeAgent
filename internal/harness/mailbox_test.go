package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/endview/freeagent/internal/mailbox"
	"github.com/endview/freeagent/internal/postgres"
)

func mailboxFixture(t *testing.T, model ModelClient) (*TaskService, MailboxSettings) {
	t.Helper()
	service, _, workspace := testHarness(t, model)
	tasks := NewTaskService(service)
	space, err := service.Store.CreateSpace(t.Context(), "委派核对", SpaceSourceLocal, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = tasks.SetSpacePermission(t.Context(), space.ID, PermissionAsk, false); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(workspace, "report.txt"), []byte("case 12: FAILED\nexpected 1, got 2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	settings := MailboxSettings{Enabled: true, SpaceID: space.ID, Directory: workspace, Sample: "report.txt"}
	if err = tasks.MailboxConfigure(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	settings, err = tasks.MailboxConfiguration(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return tasks, settings
}
func enqueueMailbox(t *testing.T, tasks *TaskService, sender, key string) MailboxBinding {
	t.Helper()
	task := MailboxTask{RequestKey: key, Instructions: "check report.txt", Version: "1"}
	if err := tasks.acceptMailbox(t.Context(), mailbox.Envelope{Sender: sender, MessageID: "message-" + key, Kind: "task", Body: mustJSON(task)}); err != nil {
		t.Fatal(err)
	}
	var b MailboxBinding
	if err := metaRead(t.Context(), tasks.core.Store.db, mailboxBindingKey(sender, key), &b); err != nil {
		t.Fatal(err)
	}
	return b
}
func TestMailboxFinalResultExactlyOnce(t *testing.T) {
	for _, scenario := range []string{"completed", "failed", "result_truncated", "bad_citation", "format_invalid"} {
		t.Run(scenario, func(t *testing.T) {
			calls := 0
			model := modelFunc(func(ctx context.Context, r ModelRequest, _ func(string)) (ModelResponse, error) {
				calls++
				if len(r.Tools) != 2 {
					t.Errorf("restricted tool count %d", len(r.Tools))
				}
				if scenario == "failed" {
					return ModelResponse{}, &CallError{Certain: true, Code: "fixture_failure", Message: "fixture", Retryable: false}
				}
				if calls == 1 {
					return ModelResponse{ToolCalls: []ToolCall{makeCall("read", "file_read", map[string]any{"path": "report.txt"})}}, nil
				}
				text := "case 12 failed"
				if scenario == "result_truncated" {
					text = strings.Repeat("long paragraph", 3000)
				}
				if scenario == "bad_citation" {
					text = `{"text":"结论","citations":[{"path":"report.txt","quote":"not actually read"}]}`
				}
				if scenario == "format_invalid" {
					text = "{"
				}
				return ModelResponse{Content: text}, nil
			})
			tasks, settings := mailboxFixture(t, model)
			b := enqueueMailbox(t, tasks, "A", scenario)
			key := mailboxBindingKey("A", scenario)
			err := tasks.runMailbox(t.Context(), key, b, settings)
			if scenario == "completed" && err != nil {
				t.Fatal(err)
			}
			if err = metaRead(t.Context(), tasks.core.Store.db, key, &b); err != nil {
				t.Fatal(err)
			}
			if b.ResultID == "" {
				t.Fatalf("no final result; binding=%+v err=%v", b, err)
			}
			var initial int
			if err = tasks.core.Store.db.QueryRowContext(t.Context(), `SELECT count(*) FROM fa.meta WHERE starts_with(key,$1) AND document#>>'{envelope,kind}'='result'`, mailboxOutboxPrefix).Scan(&initial); err != nil || initial != 1 {
				t.Fatal("initial final count", initial, err)
			}
			var result MailboxResult
			if err = metaRead(t.Context(), tasks.core.Store.db, "mailbox/result/"+b.ResultID, &result); err != nil {
				t.Fatal(err)
			}
			if scenario == "completed" && (result.State != "completed" || len(result.Evidence) != 1 || !strings.Contains(result.Evidence[0].Text, "FAILED")) {
				t.Fatalf("result %+v", result)
			}
			if scenario == "bad_citation" && !strings.Contains(result.Text, "证据缺失") {
				t.Fatal(result)
			}
			if scenario == "format_invalid" && (result.State != "completed" || result.Text != "结果无法生成") {
				t.Fatal(result)
			}
			if len(mustJSON(result)) > mailbox.MaxResult {
				t.Fatal("unbounded result")
			}
			prior := b.ResultHash
			if err = tasks.core.Store.FinishRun(t.Context(), b.RunID, result.State, result.Reason); err != nil {
				t.Fatal(err)
			}
			if err = tasks.acceptMailbox(t.Context(), mailbox.Envelope{Sender: "A", MessageID: "resend", Kind: "task", Body: mustJSON(MailboxTask{RequestKey: scenario, Instructions: "check report.txt", Version: "1"})}); err != nil {
				t.Fatal(err)
			}
			if err = metaRead(t.Context(), tasks.core.Store.db, key, &b); err != nil || b.ResultHash != prior {
				t.Fatal("result changed", b, err)
			}
			var count int
			if err = tasks.core.Store.db.QueryRowContext(t.Context(), `SELECT count(*) FROM fa.runs WHERE id=$1`, b.RunID).Scan(&count); err != nil || count != 1 {
				t.Fatal(count, err)
			}
			if _, err = tasks.Continue(t.Context(), b.RunID); err == nil {
				t.Fatal("restricted Run continued")
			}
		})
	}
}
func TestMailboxQueueDisabledAndGlobalCapacity(t *testing.T) {
	tasks, settings := mailboxFixture(t, EchoModel{})
	for i := 0; i < 16; i++ {
		b := enqueueMailbox(t, tasks, fmt.Sprintf("sender-%d", i%2), fmt.Sprint(i))
		if b.State != "queued" {
			t.Fatal(b)
		}
	}
	b := enqueueMailbox(t, tasks, "third", "overflow")
	if b.ResultID == "" || b.Reason != "receiver_queue_full" {
		t.Fatal(b)
	}
	settings.Enabled = false
	if err := tasks.MailboxConfigure(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	items, err := tasks.MailboxBindings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.State == "queued" {
			t.Fatal("close left queued item", item)
		}
	}
	b = enqueueMailbox(t, tasks, "A", "disabled")
	if b.Reason != "receiver_disabled" || b.RunID != "" {
		t.Fatal(b)
	}
}
func TestMailboxPreflightRejectsNoneExternalAndDisabled(t *testing.T) {
	tasks, settings := mailboxFixture(t, EchoModel{})
	if err := tasks.SetSpacePermission(t.Context(), settings.SpaceID, PermissionNone, false); err != nil {
		t.Fatal(err)
	}
	if err := tasks.MailboxConfigure(t.Context(), settings); err == nil {
		t.Fatal("None enabled")
	}
	if err := tasks.SetSpacePermission(t.Context(), settings.SpaceID, PermissionAsk, false); err != nil {
		t.Fatal(err)
	}
	settings.Directory = t.TempDir()
	if err := tasks.MailboxConfigure(t.Context(), settings); err == nil {
		t.Fatal("external root enabled")
	}
}

func TestMailboxRestartTerminatesReadOnlyAttempts(t *testing.T) {
	started := make(chan struct{})
	done := make(chan struct{})
	model := modelFunc(func(ctx context.Context, _ ModelRequest, _ func(string)) (ModelResponse, error) {
		close(started)
		<-ctx.Done()
		return ModelResponse{}, ctx.Err()
	})
	tasks, settings := mailboxFixture(t, model)
	store := tasks.core.Store
	if err := os.WriteFile(filepath.Join(store.DataDir(), "mailbox.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	b := enqueueMailbox(t, tasks, "A", "crash")
	key := mailboxBindingKey("A", "crash")
	go func() { defer close(done); _ = tasks.runMailbox(t.Context(), key, b, settings) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("model not started")
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(6 * time.Second):
		t.Fatal("executor not stopped")
	}
	reopened, err := OpenStore(t.Context(), store.DataDir())
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if err = metaRead(t.Context(), reopened.db, key, &b); err != nil {
		t.Fatal(err)
	}
	if b.Reason != "mailbox_interrupted" || b.ResultID == "" {
		t.Fatal("restart did not terminate", b)
	}
	attempts, err := reopened.ListAttempts(t.Context(), b.RunID)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range attempts {
		if a.Status != "finished" || !strings.Contains(a.ResponseJSON, "mailbox_model_result_lost") {
			t.Fatal(a)
		}
	}
	hash := b.ResultHash
	if err = reopened.recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = metaRead(t.Context(), reopened.db, key, &b); err != nil || hash != b.ResultHash {
		t.Fatal("second recovery changed result", err)
	}
}

func TestMailboxRunNeverWaitsForHuman(t *testing.T) {
	for _, scenario := range []string{"unknown_model", "revoked", "out_of_scope", "step_limit"} {
		t.Run(scenario, func(t *testing.T) {
			calls := 0
			var tasks *TaskService
			var settings MailboxSettings
			model := modelFunc(func(ctx context.Context, r ModelRequest, _ func(string)) (ModelResponse, error) {
				calls++
				if scenario == "unknown_model" {
					return ModelResponse{}, &CallError{Certain: false, Code: "response_lost", Message: "lost", Retryable: true}
				}
				if scenario == "revoked" && calls == 1 {
					if err := tasks.SetSpacePermission(ctx, settings.SpaceID, PermissionNone, false); err != nil {
						t.Error(err)
					}
				}
				if scenario == "out_of_scope" && calls == 2 {
					return ModelResponse{Content: "outside report missing"}, nil
				}
				path := "report.txt"
				if scenario == "out_of_scope" {
					path = "../private.txt"
				}
				return ModelResponse{ToolCalls: []ToolCall{makeCall(fmt.Sprint(calls), "file_read", map[string]any{"path": path})}}, nil
			})
			tasks, settings = mailboxFixture(t, model)
			b := enqueueMailbox(t, tasks, "A", scenario)
			key := mailboxBindingKey("A", scenario)
			_ = tasks.runMailbox(t.Context(), key, b, settings)
			if err := metaRead(t.Context(), tasks.core.Store.db, key, &b); err != nil {
				t.Fatal(err)
			}
			if b.ResultID == "" {
				t.Fatal("no final", b)
			}
			run, err := tasks.core.Store.GetRun(t.Context(), b.RunID)
			if err != nil {
				t.Fatal(err)
			}
			if run.Status != "completed" && run.Status != "failed" && run.Status != "abandoned" {
				t.Fatal("nonterminal", run.Status)
			}
			attempts, err := tasks.core.Store.ListAttempts(t.Context(), run.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, a := range attempts {
				if a.Status != "finished" {
					t.Fatal("unfinished attempt", a)
				}
			}
			if scenario == "unknown_model" && calls != 1 {
				t.Fatal("unknown model replayed", calls)
			}
			if scenario == "step_limit" && b.Reason != "mailbox_limit_reached" {
				t.Fatal(b)
			}
		})
	}
}

func TestMailboxLocalStopAndCancelBeforeStart(t *testing.T) {
	started := make(chan struct{})
	done := make(chan struct{})
	tasks, settings := mailboxFixture(t, modelFunc(func(ctx context.Context, _ ModelRequest, _ func(string)) (ModelResponse, error) {
		close(started)
		<-ctx.Done()
		return ModelResponse{}, ctx.Err()
	}))
	b := enqueueMailbox(t, tasks, "A", "stop")
	key := mailboxBindingKey("A", "stop")
	go func() { defer close(done); _ = tasks.runMailbox(t.Context(), key, b, settings) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("not started")
	}
	if err := metaRead(t.Context(), tasks.core.Store.db, key, &b); err != nil {
		t.Fatal(err)
	}
	if !tasks.CancelConversation(b.ConversationID) {
		t.Fatal("stop rejected")
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("did not stop")
	}
	if err := metaRead(t.Context(), tasks.core.Store.db, key, &b); err != nil || b.State != "abandoned" {
		t.Fatal(b, err)
	}
	b = enqueueMailbox(t, tasks, "A", "cancel")
	if err := tasks.acceptMailbox(t.Context(), mailbox.Envelope{Sender: "A", MessageID: "cancel", Kind: "cancel", Body: mustJSON(map[string]string{"request_key": "cancel"})}); err != nil {
		t.Fatal(err)
	}
	if err := metaRead(t.Context(), tasks.core.Store.db, mailboxBindingKey("A", "cancel"), &b); err != nil || b.RunID != "" || b.Reason != "cancelled_before_start" {
		t.Fatal(b, err)
	}
}

func TestMailboxExitAuditWarnsWithoutRepair(t *testing.T) {
	tasks, settings := mailboxFixture(t, EchoModel{})
	b := enqueueMailbox(t, tasks, "A", "audit")
	key := mailboxBindingKey("A", "audit")
	if err := tasks.runMailbox(t.Context(), key, b, settings); err != nil {
		t.Fatal(err)
	}
	if err := metaRead(t.Context(), tasks.core.Store.db, key, &b); err != nil {
		t.Fatal(err)
	}
	b.ResultID = ""
	b.ResultHash = ""
	if _, err := tasks.core.Store.db.ExecContext(t.Context(), `DELETE FROM fa.meta WHERE starts_with(key,'mailbox/outbox/') AND document#>>'{envelope,kind}'='result'`); err != nil {
		t.Fatal(err)
	}
	if err := metaWrite(t.Context(), tasks.core.Store.db, key, b); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tasks.DataDir(), "mailbox.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := tasks.mailboxExitAudit(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := tasks.core.Store.db.QueryRowContext(t.Context(), `SELECT count(*) FROM fa.meta WHERE starts_with(key,'mailbox/warning/')`).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	if err := metaRead(t.Context(), tasks.core.Store.db, key, &b); err != nil || b.ResultID != "" {
		t.Fatal("audit repaired data", b, err)
	}
}

func TestMailboxRecoveryPreservesAttemptCertaintyAndPartialEvidence(t *testing.T) {
	for _, stage := range []string{"pending", "dispatched"} {
		t.Run(stage, func(t *testing.T) {
			calls := 0
			tasks, settings := mailboxFixture(t, modelFunc(func(ctx context.Context, _ ModelRequest, _ func(string)) (ModelResponse, error) {
				calls++
				if calls <= 2 {
					return ModelResponse{ToolCalls: []ToolCall{makeCall(fmt.Sprint(calls), "file_read", map[string]any{"path": "report.txt"})}}, nil
				}
				return ModelResponse{Content: "unexpected continuation"}, nil
			}))
			store := tasks.core.Store
			if err := os.WriteFile(filepath.Join(store.DataDir(), "mailbox.json"), []byte(`{}`), 0600); err != nil {
				t.Fatal(err)
			}
			toolStarted, modelFinished := 0, 0
			tasks.SetEvents(func(e Event) {
				if e.Kind == EventToolStarted {
					toolStarted++
				}
				if e.Kind == EventModelFinished {
					modelFinished++
				}
				if stage == "pending" && e.Kind == EventModelFinished && modelFinished == 2 || stage == "dispatched" && e.Kind == EventToolStarted && toolStarted == 2 {
					if err := store.Close(); err != nil {
						t.Error(err)
					}
				}
			})
			b := enqueueMailbox(t, tasks, "A", stage)
			key := mailboxBindingKey("A", stage)
			_ = tasks.runMailbox(t.Context(), key, b, settings)
			reopened, err := OpenStore(t.Context(), store.DataDir())
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			if err = metaRead(t.Context(), reopened.db, key, &b); err != nil {
				t.Fatal(err)
			}
			if b.Reason != "mailbox_interrupted" || b.ResultID == "" {
				t.Fatal(b)
			}
			attempts, err := reopened.ListAttempts(t.Context(), b.RunID)
			if err != nil {
				t.Fatal(err)
			}
			for _, a := range attempts {
				if a.Status != "finished" {
					t.Fatal(a)
				}
				if a.Kind != "tool" || a.CallID != "2" {
					continue
				}
				var response ToolResult
				if json.Unmarshal([]byte(a.ResponseJSON), &response) != nil || response.Outcome == nil {
					t.Fatal(a)
				}
				if stage == "pending" && (response.Outcome.Status != "not_run" || response.Outcome.Dispatched || !response.Outcome.CompletionKnown) {
					t.Fatal(response)
				}
				if stage == "dispatched" && (response.Outcome.Status != "failed" || !response.Outcome.Dispatched || response.Outcome.CompletionKnown || response.Content != "mailbox_read_result_lost") {
					t.Fatal(response)
				}
			}
			var result MailboxResult
			if err = metaRead(t.Context(), reopened.db, "mailbox/result/"+b.ResultID, &result); err != nil || len(result.Evidence) != 1 {
				t.Fatal(result, err)
			}
			if calls != 2 {
				t.Fatal("replayed interrupted call", calls)
			}
		})
	}
}

func TestMailboxRegisteredSubdirectoryAndRevocation(t *testing.T) {
	tasks, settings := mailboxFixture(t, EchoModel{})
	sub := filepath.Join(tasks.Config().Workspace, "reports")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "one.txt"), []byte("report"), 0600); err != nil {
		t.Fatal(err)
	}
	settings.Directory = sub
	settings.Sample = "reports/one.txt"
	if err := tasks.MailboxConfigure(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	settings, err := tasks.MailboxConfiguration(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	files, err := tasks.prepareMailboxFiles(t.Context(), settings)
	if err != nil {
		t.Fatal(err)
	}
	defer files.files.Close()
	call := makeCall("read", "file_read", map[string]any{"path": "one.txt"})
	p, err := files.Prepare(t.Context(), call)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Execute(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err = files.Prepare(t.Context(), makeCall("outside", "file_read", map[string]any{"path": "../report.txt"})); err == nil {
		t.Fatal("sibling escaped registered root")
	}
	if err = tasks.SetSpacePermission(t.Context(), settings.SpaceID, PermissionNone, false); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Execute(t.Context()); err == nil {
		t.Fatal("previous preparation ignored revocation")
	}
}

func TestMailboxResultContentAlwaysBounded(t *testing.T) {
	for _, text := range []string{strings.Repeat("一段", 20000), strings.Repeat("<quoted>\n\n", 20000), string([]byte{0xff, 0xfe})} {
		result := boundMailboxResult(MailboxResult{RequestKey: "request", ResultID: "result", State: "completed", Text: text})
		if len(mustJSON(result)) > mailbox.MaxResult || !json.Valid(mustJSON(result)) {
			t.Fatal("unbounded/invalid result")
		}
	}
}

func TestMailboxConfigurationRejectsStaleRevision(t *testing.T) {
	tasks, settings := mailboxFixture(t, EchoModel{})
	old := settings
	settings.Enabled = false
	if err := tasks.MailboxConfigure(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	if err := tasks.MailboxConfigure(t.Context(), old); !errors.Is(err, ErrApprovalChanged) {
		t.Fatal(err)
	}
	current, err := tasks.MailboxConfiguration(t.Context())
	if err != nil || current.Enabled || current.Revision != old.Revision+1 {
		t.Fatal(current, err)
	}
}

func TestMailboxUnpairedOwnerDoesNotStartWorker(t *testing.T) {
	calls := 0
	core, _, _ := testHarness(t, modelFunc(func(context.Context, ModelRequest, func(string)) (ModelResponse, error) {
		calls++
		return ModelResponse{Content: "ordinary answer"}, nil
	}))
	tasks := NewTaskService(core)
	stop, err := tasks.StartMailbox(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if core.Store.mailboxWorkerActive {
		t.Fatal("unpaired Owner started mailbox worker")
	}
	chat, err := tasks.NewConversation(t.Context(), "ordinary")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tasks.Submit(t.Context(), chat.ID, "ordinary", "hello"); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = core.Store.db.QueryRowContext(t.Context(), `SELECT count(*) FROM fa.meta WHERE starts_with(key,'mailbox/')`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 || calls != 1 {
		t.Fatal("unpaired ordinary request did collaboration work", count, calls)
	}
}

func TestMailboxHardTimeAndContextLimits(t *testing.T) {
	for _, kind := range []string{"time", "context"} {
		t.Run(kind, func(t *testing.T) {
			calls := 0
			tasks, settings := mailboxFixture(t, modelFunc(func(context.Context, ModelRequest, func(string)) (ModelResponse, error) {
				calls++
				return ModelResponse{Content: "must not dispatch"}, nil
			}))
			if kind == "context" {
				tasks.core.Config.MaxContextBytes = 4096
				tasks.core.Config.MaxOutputTokens = 64
			}
			if kind == "time" {
				tasks.SetEvents(func(e Event) {
					if e.Kind == EventRunStarted {
						_, err := tasks.core.Store.db.ExecContext(t.Context(), `UPDATE fa.runs SET elapsed_ms=120000 WHERE id=$1`, e.RunID)
						if err != nil {
							t.Error(err)
						}
					}
				})
			}
			key := mailboxBindingKey("A", kind)
			var b MailboxBinding
			if kind == "context" {
				task := MailboxTask{RequestKey: kind, Instructions: "inspect", Materials: strings.Repeat("x", 6000), Version: "1"}
				if err := tasks.acceptMailbox(t.Context(), mailbox.Envelope{Sender: "A", MessageID: "context-message", Kind: "task", Body: mustJSON(task)}); err != nil {
					t.Fatal(err)
				}
				if err := metaRead(t.Context(), tasks.core.Store.db, key, &b); err != nil {
					t.Fatal(err)
				}
			} else {
				b = enqueueMailbox(t, tasks, "A", kind)
			}
			runErr := tasks.runMailbox(t.Context(), key, b, settings)
			if err := metaRead(t.Context(), tasks.core.Store.db, key, &b); err != nil {
				t.Fatal(err)
			}
			if b.ResultID == "" || b.Reason != "mailbox_limit_reached" || calls != 0 {
				t.Fatal(b, calls, runErr)
			}
		})
	}
}

func TestMailboxTerminalDatabaseFailureRetriesOnlyFinalization(t *testing.T) {
	calls := 0
	tasks, settings := mailboxFixture(t, modelFunc(func(context.Context, ModelRequest, func(string)) (ModelResponse, error) {
		calls++
		return ModelResponse{Content: "finished before database rejection"}, nil
	}))
	s := tasks.core.Store
	c, err := readStoreConnection(s.DataDir())
	if err != nil {
		t.Fatal(err)
	}
	admin, err := maintenanceConnection(s.DataDir(), c)
	if err != nil {
		t.Fatal(err)
	}
	admin.Database = c.Database
	db, err := postgres.SQL(admin, "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.ExecContext(t.Context(), `ALTER TABLE fa.meta ADD CONSTRAINT mailbox_result_fault CHECK(NOT(starts_with(key,'mailbox/outbox/') AND document#>>'{envelope,kind}'='result'))`); err != nil {
		t.Fatal(err)
	}
	b := enqueueMailbox(t, tasks, "A", "db-fault")
	key := mailboxBindingKey("A", "db-fault")
	if err = tasks.runMailbox(t.Context(), key, b, settings); err == nil {
		t.Fatal("database rejection hidden")
	}
	if err = metaRead(t.Context(), s.db, key, &b); err != nil {
		t.Fatal(err)
	}
	run, err := s.GetRun(t.Context(), b.RunID)
	if err != nil || run.Status != "running" || b.ResultID != "" {
		t.Fatal("partial terminal transaction committed", b, run.Status, err)
	}
	if _, err = db.ExecContext(t.Context(), `ALTER TABLE fa.meta DROP CONSTRAINT mailbox_result_fault`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = tasks.finalizeInactiveMailbox(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if err = metaRead(t.Context(), s.db, key, &b); err != nil || b.ResultID == "" || calls != 1 {
		t.Fatal(b, calls, err)
	}
	var count int
	if err = s.db.QueryRowContext(t.Context(), `SELECT count(*) FROM fa.meta WHERE starts_with(key,'mailbox/outbox/') AND document#>>'{envelope,kind}'='result' AND document#>>'{envelope,body,request_key}'='db-fault'`).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestMailboxPermanentBindingSurvivesConversationPurge(t *testing.T) {
	for _, mode := range []string{"manual", "expiry"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			tasks, settings := mailboxFixture(t, modelFunc(func(context.Context, ModelRequest, func(string)) (ModelResponse, error) {
				calls++
				return ModelResponse{Content: "original"}, nil
			}))
			b := enqueueMailbox(t, tasks, "A", mode)
			key := mailboxBindingKey("A", mode)
			if err := tasks.runMailbox(t.Context(), key, b, settings); err != nil {
				t.Fatal(err)
			}
			if err := metaRead(t.Context(), tasks.core.Store.db, key, &b); err != nil {
				t.Fatal(err)
			}
			original := b
			manageOnce(t, tasks, ManagementCommand{Action: "trash", IDs: []string{b.ConversationID}})
			if mode == "manual" {
				manageOnce(t, tasks, ManagementCommand{Action: "purge", IDs: []string{b.ConversationID}})
			} else if err := tasks.core.Store.expireConversations(t.Context(), time.Now().Add(169*time.Hour)); err != nil {
				t.Fatal(err)
			}
			if err := tasks.acceptMailbox(t.Context(), mailbox.Envelope{Sender: "A", MessageID: "after-purge", Kind: "task", Body: mustJSON(MailboxTask{RequestKey: mode, Instructions: "check report.txt", Version: "1"})}); err != nil {
				t.Fatal(err)
			}
			if err := metaRead(t.Context(), tasks.core.Store.db, key, &b); err != nil || b.ResultID != original.ResultID || b.ResultHash != original.ResultHash || calls != 1 {
				t.Fatal(b, calls, err)
			}
		})
	}
}
