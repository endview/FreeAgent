package harness

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/endview/freeagent/internal/mailbox"
	"github.com/endview/freeagent/internal/postgres"
)

func readStoreConnection(data string) (postgres.Connection, error) {
	return postgres.Read(filepath.Join(data, postgres.ConfigFile))
}

func (tasks *TaskService) mailboxClient(ctx context.Context) (*mailbox.Client, error) {
	var pair mailboxPair
	raw, err := os.ReadFile(filepath.Join(tasks.DataDir(), "mailbox.json"))
	if err != nil {
		return nil, err
	}
	if len(raw) > 16384 || json.Unmarshal(raw, &pair) != nil || pair.CoordID == "" || pair.KeyID == "" {
		return nil, ErrStoreFormat
	}
	origin := pair.Origin
	if origin == "" {
		raw, err = os.ReadFile(filepath.Join(pair.Directory, "mailbox-discovery.json"))
		if err != nil {
			return nil, err
		}
		var discovery mailbox.Discovery
		if len(raw) > 4096 || json.Unmarshal(raw, &discovery) != nil || discovery.CoordID != pair.CoordID {
			return nil, ErrStoreFormat
		}
		origin = discovery.Origin
	}
	if tasks.Keys() == nil {
		return nil, ErrKeyNotFound
	}
	key, err := tasks.Keys().Resolve(pair.KeyID)
	if err != nil {
		return nil, err
	}
	if key.Protocol != KeyProtocolMailbox {
		return nil, ErrPermissionDenied
	}
	client, err := mailbox.NewClient(origin, key.secret, pair.CoordID)
	if err != nil {
		return nil, err
	}
	identity, err := client.Fetch(ctx, 0, 0, true)
	if err != nil {
		return nil, err
	}
	if identity.CoreID != tasks.CoreID() {
		return nil, ErrPermissionDenied
	}
	return client, nil
}

// MailboxSync does only transport and local durable bookkeeping. It never
// starts a Run, calls a model, inserts an assistant message or queues channels.
func (tasks *TaskService) MailboxSync(ctx context.Context) error {
	if err := mailboxRequireLocal(ctx); err != nil {
		return err
	}
	tasks.mailboxMu.Lock()
	defer tasks.mailboxMu.Unlock()
	client, err := tasks.mailboxClient(ctx)
	if err != nil {
		return err
	}
	if err = tasks.sendMailboxOutbox(ctx, client); err != nil {
		return err
	}
	var after, through int64
	for {
		batch, e := client.Fetch(ctx, after, through, false)
		if e != nil {
			return e
		}
		through = batch.Through
		if e = metaWrite(ctx, tasks.core.Store.db, "mailbox/members", batch.Members); e != nil {
			return e
		}
		if e = tasks.recordMailboxReceipts(ctx, batch.Receipts); e != nil {
			return e
		}
		for _, envelope := range batch.Messages {
			if e = tasks.acceptMailbox(ctx, envelope); e != nil {
				return e
			}
			if _, e = client.Ack(ctx, envelope); e != nil {
				return e
			}
		}
		if batch.Next == 0 || batch.Next >= through {
			break
		}
		after = batch.Next
	}
	return tasks.sendMailboxOutbox(ctx, client)
}
func (tasks *TaskService) sendMailboxOutbox(ctx context.Context, client *mailbox.Client) error {
	rows, err := tasks.core.Store.db.QueryContext(ctx, `SELECT key,value FROM fa.meta WHERE starts_with(key,$1) AND document->>'state'='pending' ORDER BY key`, mailboxOutboxPrefix)
	if err != nil {
		return err
	}
	var pending []struct {
		key  string
		item mailboxOutbox
	}
	for rows.Next() {
		var key, raw string
		if err = rows.Scan(&key, &raw); err != nil {
			rows.Close()
			return err
		}
		var item mailboxOutbox
		if json.Unmarshal([]byte(raw), &item) != nil {
			rows.Close()
			return ErrStoreFormat
		}
		pending = append(pending, struct {
			key  string
			item mailboxOutbox
		}{key, item})
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	sort.SliceStable(pending, func(i, j int) bool {
		return pending[i].item.Envelope.Kind == "cancel" && pending[j].item.Envelope.Kind != "cancel"
	})
	for _, p := range pending {
		tx, e := tasks.core.Store.db.BeginTx(ctx, nil)
		if e != nil {
			return e
		}
		if _, e = lockMailboxTx(ctx, tx); e == nil {
			e = metaRead(ctx, tx, p.key, &p.item)
		}
		if e != nil {
			tx.Rollback()
			return e
		}
		if p.item.State != "pending" {
			tx.Rollback()
			continue
		}
		if next, e := time.Parse(time.RFC3339Nano, p.item.NextAttempt); e == nil && time.Now().Before(next) {
			tx.Rollback()
			continue
		}
		p.item.Attempts++
		p.item.NextAttempt = time.Now().Add(time.Duration(1<<min(p.item.Attempts, 6)) * time.Second).UTC().Format(time.RFC3339Nano)
		if e = metaWrite(ctx, tx, p.key, p.item); e != nil {
			tx.Rollback()
			return e
		}
		if e = tx.Commit(); e != nil {
			return e
		}
		receipt, e := client.Send(ctx, p.item.Envelope)
		if e != nil {
			if mailbox.Is(e, "queue_full") {
				if err = metaWrite(ctx, tasks.core.Store.db, p.key, p.item); err != nil {
					return err
				}
				continue
			}
			if mailbox.Is(e, "forbidden") || mailbox.Is(e, "conflict") || mailbox.Is(e, "too_large") || mailbox.Is(e, "version_mismatch") || mailbox.Is(e, "unauthenticated") {
				p.item.State = "rejected"
				p.item.Error = e.Error()
				if err = metaWrite(ctx, tasks.core.Store.db, p.key, p.item); err != nil {
					return err
				}
				continue
			}
			if err = metaWrite(ctx, tasks.core.Store.db, p.key, p.item); err != nil {
				return err
			}
			return e
		}
		p.item.State = receipt.State
		if p.item.State == "pending" {
			p.item.State = "sent"
		}
		if err = metaWrite(ctx, tasks.core.Store.db, p.key, p.item); err != nil {
			return err
		}
	}
	return nil
}
func (tasks *TaskService) recordMailboxReceipts(ctx context.Context, receipts []mailbox.Receipt) error {
	tx, err := tasks.core.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = lockMailboxTx(ctx, tx); err != nil {
		return err
	}
	for _, receipt := range receipts {
		var sent mailboxOutbox
		key := mailboxOutboxPrefix + receipt.MessageID
		if err = metaRead(ctx, tx, key, &sent); errors.Is(err, sql.ErrNoRows) {
			continue
		} else if err != nil {
			return err
		}
		sent.State = receipt.State
		if sent.State == "pending" {
			sent.State = "sent"
		}
		if err = metaWrite(ctx, tx, key, sent); err != nil {
			return err
		}
		if sent.Envelope.Kind != "task" {
			continue
		}
		var task MailboxTask
		if json.Unmarshal(sent.Envelope.Body, &task) != nil {
			return ErrStoreFormat
		}
		var out MailboxOutgoing
		key = mailboxOutgoingPrefix + task.RequestKey
		if err = metaRead(ctx, tx, key, &out); err != nil {
			return err
		}
		if receipt.State == "acknowledged" {
			out.Delivered = true
			if out.State == "pending" {
				out.State = "queued"
			}
		}
		if receipt.State == "expired" && !out.Started && out.Result == nil {
			out.State = "unconfirmed"
		}
		if out.Cancel && out.Delivered && !out.CancelSent {
			if err = queueMailboxTx(ctx, tx, out.Target, "cancel", map[string]string{"request_key": out.RequestKey}); err != nil {
				return err
			}
			out.CancelSent = true
		}
		if err = metaWrite(ctx, tx, key, out); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (tasks *TaskService) acceptMailbox(ctx context.Context, envelope mailbox.Envelope) error {
	tx, err := tasks.core.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	settings, err := lockMailboxTx(ctx, tx)
	if err != nil {
		return err
	}
	receiptKey := "mailbox/inbox/" + contentHash([]byte(envelope.Sender+"\x00"+envelope.MessageID))
	var exists bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM fa.meta WHERE key=$1)`, receiptKey).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	var request struct {
		RequestKey string `json:"request_key"`
	}
	if json.Unmarshal(envelope.Body, &request) != nil || request.RequestKey == "" || len(request.RequestKey) > 128 {
		return ErrRequestKey
	}
	key := mailboxBindingKey(envelope.Sender, request.RequestKey)
	var cancelChat string
	switch envelope.Kind {
	case "task":
		if err := mailbox.CheckTaskAudience(envelope.Body); err != nil {
			return err
		}
		var task MailboxTask
		if json.Unmarshal(envelope.Body, &task) != nil || len(task.Instructions)+len(task.Materials) > mailbox.MaxInput {
			return ErrRequestKey
		}
		var b MailboxBinding
		if err = metaRead(ctx, tx, key, &b); err == nil {
			if b.Fingerprint != mailboxInputHash(task) {
				return ErrRequestKey
			}
			if b.ResultID != "" {
				var result MailboxResult
				if err = metaRead(ctx, tx, "mailbox/result/"+b.ResultID, &result); errors.Is(err, sql.ErrNoRows) {
					result = MailboxResult{RequestKey: b.RequestKey, ResultID: b.ResultID, State: b.State, Reason: "body_removed", Text: "已结束，原文不再保留；原哈希 " + b.ResultHash}
					err = nil
				}
				if err != nil {
					return err
				}
				if err = queueMailboxTx(ctx, tx, b.Sender, "result", result); err != nil {
					return err
				}
			} else {
				state := "received"
				if b.State == "running" {
					state = "started"
				}
				if err = queueMailboxTx(ctx, tx, b.Sender, "status", map[string]string{"request_key": b.RequestKey, "state": state}); err != nil {
					return err
				}
			}
		} else if errors.Is(err, sql.ErrNoRows) {
			b = MailboxBinding{Sender: envelope.Sender, RequestKey: task.RequestKey, Fingerprint: mailboxInputHash(task), State: "queued", CreatedAt: nowText()}
			reason, text := "", ""
			if !settings.Enabled {
				reason, text = "receiver_disabled", "未执行：B 未开启接单"
			} else {
				var count int
				if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM fa.meta WHERE starts_with(key,$1) AND document->>'state'='queued'`, mailboxBindingPrefix).Scan(&count); err != nil {
					return err
				}
				if count >= 16 {
					reason, text = "receiver_queue_full", "未执行：B 排队已满"
				}
			}
			if reason != "" {
				if err = bindingResultTx(ctx, tx, key, &b, MailboxResult{State: "failed", Reason: reason, Text: text}); err != nil {
					return err
				}
			} else {
				if err = metaWrite(ctx, tx, key, b); err != nil {
					return err
				}
				if err = metaWrite(ctx, tx, "mailbox/input/"+key[len(mailboxBindingPrefix):], task); err != nil {
					return err
				}
			}
		} else {
			return err
		}
	case "cancel":
		var b MailboxBinding
		if err = metaRead(ctx, tx, key, &b); errors.Is(err, sql.ErrNoRows) {
			return ErrRequestKey
		} else if err != nil {
			return err
		}
		if b.ResultID == "" {
			b.Cancel = true
			if b.State == "queued" {
				if err = bindingResultTx(ctx, tx, key, &b, MailboxResult{State: "abandoned", Reason: "cancelled_before_start", Text: "未执行：已取消"}); err != nil {
					return err
				}
			} else {
				if err = metaWrite(ctx, tx, key, b); err != nil {
					return err
				}
				cancelChat = b.ConversationID
			}
		}
	case "status", "result":
		var out MailboxOutgoing
		key = mailboxOutgoingPrefix + request.RequestKey
		if err = metaRead(ctx, tx, key, &out); err != nil {
			return err
		}
		if out.Target != envelope.Sender {
			return ErrPermissionDenied
		}
		out.Delivered = true
		if envelope.Kind == "status" {
			var status struct {
				State string `json:"state"`
			}
			_ = json.Unmarshal(envelope.Body, &status)
			if status.State == "started" {
				out.Started = true
				if out.Result == nil {
					out.State = "running"
				}
			}
		} else {
			var result MailboxResult
			if json.Unmarshal(envelope.Body, &result) != nil || result.ResultID == "" || len(envelope.Body) > mailbox.MaxResult {
				return ErrStoreFormat
			}
			if out.Result != nil && contentHash(mustJSON(out.Result)) != contentHash(mustJSON(result)) {
				return ErrRequestKey
			}
			out.Result = &result
			out.State = result.State
		}
		if out.Cancel && !out.CancelSent && out.Result == nil {
			if err = queueMailboxTx(ctx, tx, out.Target, "cancel", map[string]string{"request_key": out.RequestKey}); err != nil {
				return err
			}
			out.CancelSent = true
		}
		if err = metaWrite(ctx, tx, key, out); err != nil {
			return err
		}
	default:
		return ErrRequestKey
	}
	if err = metaWrite(ctx, tx, receiptKey, map[string]any{"sender": envelope.Sender, "message_id": envelope.MessageID}); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if cancelChat != "" {
		tasks.CancelConversation(cancelChat)
	}
	return nil
}

// StartMailbox belongs to a persistent Owner's lifecycle. Opening Tasks for a
// one-shot CLI read/configuration must never silently execute received work.
func (tasks *TaskService) StartMailbox(parent context.Context) (func(), error) {
	store := tasks.core.Store
	store.mailboxLifecycleMu.Lock()
	defer store.mailboxLifecycleMu.Unlock()
	if store.mailboxParent != nil {
		return nil, ErrOwnerActive
	}
	store.mailboxParent = parent
	if err := tasks.activateMailboxLocked(); err != nil {
		store.mailboxParent = nil
		return nil, err
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			store.mailboxLifecycleMu.Lock()
			defer store.mailboxLifecycleMu.Unlock()
			if store.mailboxStop != nil {
				store.mailboxStop()
				store.mailboxStop = nil
			}
			store.mailboxParent = nil
		})
	}, nil
}

// Only a persistent Owner installs a lifecycle. Pairing can activate it later;
// unpaired Owners have no timer, network connection or mailbox query.
func (tasks *TaskService) ActivateMailbox(ctx context.Context) error {
	if err := mailboxRequireLocal(ctx); err != nil {
		return err
	}
	store := tasks.core.Store
	store.mailboxLifecycleMu.Lock()
	defer store.mailboxLifecycleMu.Unlock()
	if store.mailboxParent == nil || store.mailboxParent.Err() != nil {
		return errors.New("mailbox: persistent Owner required")
	}
	if _, err := tasks.mailboxClient(ctx); err != nil {
		return err
	}
	return tasks.activateMailboxLocked()
}

// MailboxAvailable is checked on demand by the trusted host UI.
func (tasks *TaskService) MailboxAvailable(ctx context.Context) error {
	if err := mailboxRequireLocal(ctx); err != nil {
		return err
	}
	store := tasks.core.Store
	store.mailboxLifecycleMu.Lock()
	active := store.mailboxStop != nil
	store.mailboxLifecycleMu.Unlock()
	if !active {
		return ErrPermissionDenied
	}
	settings, err := tasks.MailboxConfiguration(ctx)
	if err != nil {
		return err
	}
	if !settings.Enabled {
		return ErrPermissionDenied
	}
	cfg := tasks.Config()
	if cfg.DefaultModel == "" || !cfg.ProviderEnabled(cfg.DefaultModelConfig()) {
		return ErrPermissionDenied
	}
	if model := cfg.DefaultModelConfig(); model.Key != "" {
		if _, err = tasks.Keys().Resolve(model.Key); err != nil {
			return err
		}
	}
	files, err := tasks.prepareMailboxFiles(ctx, settings)
	if err != nil {
		return err
	}
	files.files.Close()
	_, err = tasks.mailboxClient(ctx)
	return err
}
func (tasks *TaskService) activateMailboxLocked() error {
	store := tasks.core.Store
	if store.mailboxStop != nil {
		return nil
	}
	if !tasks.MailboxPaired() {
		return nil
	}
	stop, err := tasks.startMailboxWorker(store.mailboxParent)
	if err == nil {
		store.mailboxStop = stop
	}
	return err
}
func (tasks *TaskService) startMailboxWorker(parent context.Context) (func(), error) {
	if _, err := os.Stat(filepath.Join(tasks.DataDir(), "mailbox.json")); errors.Is(err, os.ErrNotExist) {
		return func() {}, nil
	} else if err != nil {
		return nil, err
	}
	store := tasks.core.Store
	store.mailboxWorkerMu.Lock()
	if store.mailboxWorkerActive {
		store.mailboxWorkerMu.Unlock()
		return nil, ErrOwnerActive
	}
	store.mailboxWorkerActive = true
	store.mailboxWorkerMu.Unlock()
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	execDone := make(chan struct{})
	reviewsDone := make(chan struct{})
	go func() { defer close(reviewsDone); tasks.assistantWorker(ctx) }()
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			_ = tasks.syncCoordination(ctx)
			_ = tasks.MailboxSync(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	go func() {
		defer close(execDone)
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		for {
			if ctx.Err() != nil {
				return
			}
			_ = tasks.workCoordination(ctx)
			if e := tasks.finalizeInactiveMailbox(ctx); e != nil {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
				continue
			}
			settings, e := tasks.MailboxConfiguration(ctx)
			if e == nil && settings.Enabled {
				var key, raw string
				e = tasks.core.Store.db.QueryRowContext(ctx, `SELECT key,value FROM fa.meta WHERE starts_with(key,$1) AND document->>'state'='queued' ORDER BY document->>'created_at',key LIMIT 1`, mailboxBindingPrefix).Scan(&key, &raw)
				if e == nil {
					var b MailboxBinding
					if json.Unmarshal([]byte(raw), &b) == nil {
						_ = tasks.runMailbox(ctx, key, b, settings)
						_ = tasks.mailboxExitAudit(ctx)
					}
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			<-done
			<-execDone
			<-reviewsDone
			store.mailboxWorkerMu.Lock()
			store.mailboxWorkerActive = false
			store.mailboxWorkerMu.Unlock()
		})
	}, nil
}

// Retry primary finalization after a database failure, never execution. A
// terminal Run missing its result is only diagnosed by mailboxExitAudit.
func (tasks *TaskService) finalizeInactiveMailbox(ctx context.Context) error {
	rows, err := tasks.core.Store.db.QueryContext(ctx, `SELECT m.document->>'run_id',m.document->>'conversation_id',r.status FROM fa.meta m JOIN fa.runs r ON r.id=m.document->>'run_id' WHERE starts_with(m.key,$1) AND m.document->>'state'='running' AND coalesce(m.document->>'result_id','')=''`, mailboxBindingPrefix)
	if err != nil {
		return err
	}
	type active struct{ run, chat, status string }
	var items []active
	for rows.Next() {
		var item active
		if err = rows.Scan(&item.run, &item.chat, &item.status); err != nil {
			rows.Close()
			return err
		}
		items = append(items, item)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, item := range items {
		if item.status == "completed" || item.status == "failed" || item.status == "abandoned" {
			continue
		}
		tasks.core.Store.cancelMu.Lock()
		_, executing := tasks.core.Store.requestCancels[item.chat]
		tasks.core.Store.cancelMu.Unlock()
		if executing {
			continue
		}
		if err = tasks.core.Store.FinishRun(ctx, item.run, "failed", "mailbox_interrupted"); err != nil {
			return err
		}
	}
	return nil
}
