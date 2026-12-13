package harness

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/endview/freeagent/internal/mailbox"
)

const mailboxStateKey = "mailbox/state"
const mailboxBindingPrefix = "mailbox/binding/"
const mailboxOutgoingPrefix = "mailbox/outgoing/"
const mailboxOutboxPrefix = "mailbox/outbox/"

// Navigation IDs have no foreign keys. In particular ordinary conversation
// purge must never delete an execution deduplication binding.
type MailboxBinding struct {
	Sender         string `json:"sender"`
	RequestKey     string `json:"request_key"`
	Fingerprint    string `json:"fingerprint"`
	State          string `json:"state"`
	Reason         string `json:"reason,omitempty"`
	ConversationID string `json:"conversation_id,omitempty"`
	RunID          string `json:"run_id,omitempty"`
	ResultID       string `json:"result_id,omitempty"`
	ResultHash     string `json:"result_hash,omitempty"`
	Cancel         bool   `json:"cancel,omitempty"`
	CreatedAt      string `json:"created_at"`
}
type MailboxTask struct {
	RequestKey   string `json:"request_key"`
	Instructions string `json:"instructions"`
	Materials    string `json:"materials"`
	Version      string `json:"version"`
}
type MailboxEvidence struct {
	Path   string `json:"path"`
	Line   int    `json:"line,omitempty"`
	Offset int    `json:"offset,omitempty"`
	Text   string `json:"text"`
	Hash   string `json:"sha256,omitempty"`
}
type MailboxResult struct {
	RequestKey string            `json:"request_key"`
	ResultID   string            `json:"result_id"`
	State      string            `json:"state"`
	Reason     string            `json:"reason,omitempty"`
	Text       string            `json:"text"`
	Evidence   []MailboxEvidence `json:"evidence"`
	Truncated  bool              `json:"truncated,omitempty"`
}
type MailboxOutgoing struct {
	PlanID         string         `json:"plan_id,omitempty"`
	RequestKey     string         `json:"request_key"`
	ConversationID string         `json:"conversation_id"`
	Target         string         `json:"target"`
	Task           MailboxTask    `json:"task"`
	State          string         `json:"state"`
	Delivered      bool           `json:"delivered"`
	Started        bool           `json:"started"`
	Cancel         bool           `json:"cancel"`
	CancelSent     bool           `json:"cancel_sent"`
	Muted          bool           `json:"muted"`
	Result         *MailboxResult `json:"result,omitempty"`
}
type MailboxSettings struct {
	Revision    uint64 `json:"revision"`
	DirectoryID string `json:"directory_id"`
	Enabled     bool   `json:"enabled"`
	SpaceID     string `json:"space_id"`
	Directory   string `json:"directory"`
	Sample      string `json:"sample"`
}
type mailboxDelivery struct {
	Binding      string `json:"binding"`
	SettingsHash string `json:"settings_hash"`
}
type mailboxOutbox struct {
	Attempts    int              `json:"attempts,omitempty"`
	NextAttempt string           `json:"next_attempt,omitempty"`
	Envelope    mailbox.Envelope `json:"envelope"`
	State       string           `json:"state"`
	Error       string           `json:"error,omitempty"`
}

func mailboxBindingKey(sender, request string) string {
	return mailboxBindingPrefix + contentHash([]byte(sender+"\x00"+request))
}
func mailboxInputHash(task MailboxTask) string { return contentHash(mustJSON(task)) }
func metaRead(ctx context.Context, tx interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, key string, out any) error {
	var raw string
	if err := tx.QueryRowContext(ctx, `SELECT value FROM fa.meta WHERE key=$1`, key).Scan(&raw); err != nil {
		return err
	}
	if json.Unmarshal([]byte(raw), out) != nil {
		return ErrStoreFormat
	}
	return nil
}
func metaWrite(ctx context.Context, tx interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO fa.meta(key,value) VALUES($1,$2) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, string(raw))
	return err
}
func lockMailboxTx(ctx context.Context, tx *sql.Tx) (MailboxSettings, error) {
	if _, err := tx.ExecContext(ctx, `INSERT INTO fa.meta(key,value) VALUES($1,'{}') ON CONFLICT DO NOTHING`, mailboxStateKey); err != nil {
		return MailboxSettings{}, err
	}
	var raw string
	err := tx.QueryRowContext(ctx, `SELECT value FROM fa.meta WHERE key=$1 FOR UPDATE`, mailboxStateKey).Scan(&raw)
	var settings MailboxSettings
	if err == nil && json.Unmarshal([]byte(raw), &settings) != nil {
		err = ErrStoreFormat
	}
	return settings, err
}
func queueMailboxTx(ctx context.Context, tx *sql.Tx, recipient, kind string, body any) error {
	envelope := mailbox.Envelope{MessageID: newID(), Recipient: recipient, Kind: kind, Body: mustJSON(body)}
	return metaWrite(ctx, tx, mailboxOutboxPrefix+envelope.MessageID, mailboxOutbox{Envelope: envelope, State: "pending"})
}
func bindingResultTx(ctx context.Context, tx *sql.Tx, key string, b *MailboxBinding, result MailboxResult) error {
	if b.ResultID != "" {
		return nil
	}
	result.RequestKey = b.RequestKey
	result.ResultID = newID()
	result = boundMailboxResult(result)
	b.State, b.Reason, b.ResultID, b.ResultHash = result.State, result.Reason, result.ResultID, contentHash(mustJSON(result))
	if err := metaWrite(ctx, tx, "mailbox/result/"+result.ResultID, result); err != nil {
		return err
	}
	if err := metaWrite(ctx, tx, key, b); err != nil {
		return err
	}
	return queueMailboxTx(ctx, tx, b.Sender, "result", result)
}

// This function only transforms content. It always yields a valid bounded
// result, even when formatting is broken; database failures stay outside it.
func boundMailboxResult(result MailboxResult) (out MailboxResult) {
	defer func() {
		if recover() != nil {
			out = MailboxResult{RequestKey: result.RequestKey, ResultID: result.ResultID, State: result.State, Reason: "result_unavailable", Text: "结果无法生成", Evidence: []MailboxEvidence{}}
		}
	}()
	if !utf8.ValidString(result.Text) {
		result.Text = "结果无法生成"
		result.Reason = "result_unavailable"
		result.Evidence = nil
	}
	if len(mustJSON(result)) <= mailbox.MaxResult {
		return result
	}
	out = result
	out.Text = ""
	out.Evidence = nil
	out.Truncated = true
	for _, paragraph := range strings.Split(result.Text, "\n\n") {
		candidate := out
		candidate.Text += paragraph + "\n\n"
		if len(mustJSON(candidate)) > mailbox.MaxResult-128 {
			break
		}
		out = candidate
	}
	for _, evidence := range result.Evidence {
		candidate := out
		candidate.Evidence = append(append([]MailboxEvidence{}, out.Evidence...), evidence)
		if len(mustJSON(candidate)) > mailbox.MaxResult-128 {
			break
		}
		out = candidate
	}
	if out.Text == "" && len(out.Evidence) == 0 {
		out.Text = "结果已截断"
	} else {
		out.Text += "\n\n[已截断]"
	}
	return out
}
func mailboxTerminal(status, reason string) (string, string) {
	switch status {
	case "completed":
		return "completed", reason
	case "abandoned":
		return "abandoned", "local_stop"
	case "limited":
		return "failed", "mailbox_limit_reached"
	case "stopped":
		return "failed", "mailbox_interrupted"
	case "waiting_confirmation":
		return "failed", "read_requires_approval"
	case "unknown":
		return "failed", "mailbox_interrupted"
	default:
		return "failed", reason
	}
}

// A model may supply structured citations. Only quotes present in this Run's
// durable reads count; natural-language conclusions never become evidence.
func mailboxContent(output string, evidence []MailboxEvidence) (string, string) {
	if strings.HasPrefix(strings.TrimSpace(output), "{") {
		var response struct {
			Text      *string `json:"text"`
			Citations []struct {
				Path  string `json:"path"`
				Quote string `json:"quote"`
			} `json:"citations"`
		}
		if json.Unmarshal([]byte(output), &response) != nil {
			return "结果无法生成", "result_unavailable"
		}
		if response.Text != nil {
			text := *response.Text
			for _, citation := range response.Citations {
				verified := false
				for _, read := range evidence {
					if read.Path == citation.Path && citation.Quote != "" && strings.Contains(read.Text, citation.Quote) {
						verified = true
						break
					}
				}
				if !verified {
					text += "\n\n[证据缺失：" + citation.Path + "]"
				}
			}
			return text, ""
		}
	}
	return output, ""
}
func (store *Store) isMailboxRun(id string) bool { _, ok := store.mailboxRuns.Load(id); return ok }

// Called in the exact transaction that writes a terminal Run. Ordinary Runs
// perform no mailbox queries. Evidence is copied from durable tool responses,
// never from citations invented by a model or from a newly read file version.
func (store *Store) completeMailboxTx(ctx context.Context, tx *sql.Tx, id string) error {
	value, ok := store.mailboxRuns.Load(id)
	if !ok {
		return nil
	}
	key := value.(string)
	if _, err := lockMailboxTx(ctx, tx); err != nil {
		return err
	}
	var b MailboxBinding
	if err := metaRead(ctx, tx, key, &b); err != nil {
		return err
	}
	if b.ResultID != "" {
		return nil
	}
	var status, reason, output string
	if err := tx.QueryRowContext(ctx, `SELECT status,stop_reason,output FROM fa.runs WHERE id=$1`, id).Scan(&status, &reason, &output); err != nil {
		return err
	}
	if status == "running" {
		return nil
	}
	status, reason = mailboxTerminal(status, reason)
	if b.Cancel && status != "completed" {
		status, reason = "abandoned", "local_stop"
	}
	if _, err := tx.ExecContext(ctx, `UPDATE fa.runs SET status=$1,stop_reason=$2,active_since='' WHERE id=$3`, status, reason, id); err != nil {
		return err
	}
	if err := finishMailboxAttemptsTx(ctx, tx, id); err != nil {
		return err
	}
	evidence, err := mailboxEvidenceTx(ctx, tx, id)
	if err != nil {
		return err
	}
	text, contentReason := mailboxContent(output, evidence)
	if contentReason != "" {
		reason = contentReason
	}
	return bindingResultTx(ctx, tx, key, &b, MailboxResult{State: status, Reason: reason, Text: text, Evidence: evidence})
}
func finishMailboxAttemptsTx(ctx context.Context, tx *sql.Tx, id string) error {
	rows, err := tx.QueryContext(ctx, `SELECT id,kind,call_id,status,request_json FROM fa.attempts WHERE run_id=$1 AND status IN ('pending','dispatched','unknown')`, id)
	if err != nil {
		return err
	}
	type unfinished struct{ id, kind, call, status, request string }
	var items []unfinished
	for rows.Next() {
		var a unfinished
		if err = rows.Scan(&a.id, &a.kind, &a.call, &a.status, &a.request); err != nil {
			rows.Close()
			return err
		}
		items = append(items, a)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, a := range items {
		var result any
		if a.kind == "model" {
			result = ModelResponse{Failure: &CallError{Category: "mailbox", Code: "mailbox_model_result_lost", Message: "model response not durably received; billing and usage unknown", Certain: false, Retryable: false}}
		} else {
			dispatched := a.status != "pending"
			code := "not_run"
			if dispatched {
				code = "mailbox_read_result_lost"
			}
			outcome := "not_run"
			if dispatched {
				outcome = "failed"
			}
			result = ToolResult{IsError: true, Content: code, Outcome: &ToolOutcome{Status: outcome, Dispatched: dispatched, CompletionKnown: !dispatched}}
			var call ToolCall
			_ = json.Unmarshal([]byte(a.request), &call)
			var conversation string
			if err = tx.QueryRowContext(ctx, `SELECT conversation_id FROM fa.runs WHERE id=$1`, id).Scan(&conversation); err != nil {
				return err
			}
			if err = insertMessage(ctx, tx, Run{ID: id, ConversationID: conversation}, ModelMessage{Role: "tool", ToolCallID: a.call, Content: result.(ToolResult).Content}); err != nil {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, `UPDATE fa.attempts SET status='finished',response_json=$1 WHERE id=$2`, string(mustJSON(result)), a.id); err != nil {
			return err
		}
	}
	return nil
}
func mailboxEvidenceTx(ctx context.Context, tx *sql.Tx, id string) ([]MailboxEvidence, error) {
	rows, err := tx.QueryContext(ctx, `SELECT request_json,response_json FROM fa.attempts WHERE run_id=$1 AND kind='tool' AND status='finished' ORDER BY seq`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MailboxEvidence{}
	for rows.Next() {
		var request, response string
		if err = rows.Scan(&request, &response); err != nil {
			return nil, err
		}
		var call ToolCall
		var result ToolResult
		if json.Unmarshal([]byte(request), &call) != nil || json.Unmarshal([]byte(response), &result) != nil || result.IsError {
			continue
		}
		if call.Name == "file_read" {
			var read struct {
				Path    string
				Content string
				SHA256  string
				Offset  int
			}
			if json.Unmarshal([]byte(result.Content), &read) == nil && read.Content != "" {
				out = append(out, MailboxEvidence{Path: read.Path, Offset: read.Offset, Text: read.Content, Hash: read.SHA256})
			}
		}
		if call.Name == "file_search" {
			var search struct {
				Matches []struct {
					Path string
					Line int
					Text string
				}
			}
			if json.Unmarshal([]byte(result.Content), &search) == nil {
				for _, match := range search.Matches {
					out = append(out, MailboxEvidence{Path: match.Path, Line: match.Line, Text: match.Text})
				}
			}
		}
	}
	return out, rows.Err()
}

func (store *Store) recoverMailboxTx(ctx context.Context, tx *sql.Tx) error {
	if _, err := os.Stat(filepath.Join(store.dataDir, "mailbox.json")); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT key,value FROM fa.meta WHERE starts_with(key,$1) AND coalesce(document->>'run_id','')<>''`, mailboxBindingPrefix)
	if err != nil {
		return err
	}
	var entries []struct {
		key string
		b   MailboxBinding
	}
	for rows.Next() {
		var key, raw string
		if err = rows.Scan(&key, &raw); err != nil {
			rows.Close()
			return err
		}
		var b MailboxBinding
		if json.Unmarshal([]byte(raw), &b) != nil {
			rows.Close()
			return ErrStoreFormat
		}
		entries = append(entries, struct {
			key string
			b   MailboxBinding
		}{key, b})
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, entry := range entries {
		store.mailboxRuns.Store(entry.b.RunID, entry.key)
		store.mailboxSessions.Store(entry.b.ConversationID, entry.key)
		if entry.b.ResultID != "" {
			continue
		}
		var status string
		if err = tx.QueryRowContext(ctx, `SELECT status FROM fa.runs WHERE id=$1`, entry.b.RunID).Scan(&status); errors.Is(err, sql.ErrNoRows) {
			continue
		} else if err != nil {
			return err
		}
		if status != "completed" && status != "failed" && status != "abandoned" {
			if _, err = tx.ExecContext(ctx, `UPDATE fa.runs SET status='failed',stop_reason='mailbox_interrupted' WHERE id=$1`, entry.b.RunID); err != nil {
				return err
			}
			if err = store.completeMailboxTx(ctx, tx, entry.b.RunID); err != nil {
				return err
			}
		}
	}
	return nil
}

func (tasks *TaskService) MailboxOutgoing(ctx context.Context, chat string) ([]MailboxOutgoing, error) {
	if _, remote := PublicEntryFrom(ctx); remote {
		return nil, ErrPermissionDenied
	}
	rows, err := tasks.core.Store.db.QueryContext(ctx, `SELECT value FROM fa.meta WHERE starts_with(key,$1) AND ($2='' OR document->>'conversation_id'=$2) ORDER BY key`, mailboxOutgoingPrefix, chat)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MailboxOutgoing{}
	for rows.Next() {
		var raw string
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		var item MailboxOutgoing
		if json.Unmarshal([]byte(raw), &item) != nil {
			return nil, ErrStoreFormat
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
func (tasks *TaskService) MailboxBindings(ctx context.Context) ([]MailboxBinding, error) {
	if _, remote := PublicEntryFrom(ctx); remote {
		return nil, ErrPermissionDenied
	}
	rows, err := tasks.core.Store.db.QueryContext(ctx, `SELECT value FROM fa.meta WHERE starts_with(key,$1) ORDER BY document->>'created_at'`, mailboxBindingPrefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MailboxBinding{}
	for rows.Next() {
		var raw string
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		var item MailboxBinding
		if json.Unmarshal([]byte(raw), &item) != nil {
			return nil, ErrStoreFormat
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
func mailboxRequireLocal(ctx context.Context) error {
	if ctx == nil {
		return errors.New("mailbox: context required")
	}
	if _, remote := PublicEntryFrom(ctx); remote {
		return fmt.Errorf("%w: mailbox management requires trusted local Web or CLI", ErrPermissionDenied)
	}
	return nil
}

func (tasks *TaskService) markMailboxStop(ctx context.Context, chat string) error {
	value, ok := tasks.core.Store.mailboxSessions.Load(chat)
	if !ok {
		return nil
	}
	tx, err := tasks.core.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = lockMailboxTx(ctx, tx); err != nil {
		return err
	}
	var b MailboxBinding
	if err = metaRead(ctx, tx, value.(string), &b); err != nil {
		return err
	}
	if b.ResultID != "" {
		return nil
	}
	b.Cancel = true
	if err = metaWrite(ctx, tx, value.(string), b); err != nil {
		return err
	}
	return tx.Commit()
}
