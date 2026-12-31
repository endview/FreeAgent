package harness

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"sort"
	"time"
)

var ErrForegroundQueueFull = errors.New("harness: foreground queue full; request not accepted")
var ErrForegroundExpired = errors.New("harness: request expired before execution")
var ErrForegroundSettings = errors.New("harness: invalid foreground limits")

const foregroundKey = "runtime/foreground-limits"

type ForegroundLimits struct {
	// Zero follows the live task capacity; absent provider entries inherit the Core limit.
	ModelConcurrent int            `json:"model_concurrent"`
	ProviderLimits  map[string]int `json:"provider_limits,omitempty"`
	Concurrent      int            `json:"concurrent"`
	Waiting         int            `json:"waiting"`
	Minutes         int            `json:"minutes"`
	Revision        int64          `json:"revision"`
}

func (l ForegroundLimits) effective() ForegroundLimits {
	if l.Concurrent == 0 {
		return ForegroundLimits{Concurrent: MaxForegroundRuns, Waiting: 64, Minutes: 30}
	}
	return l
}
func (l ForegroundLimits) modelLimit() int {
	if l.ModelConcurrent > 0 {
		return l.ModelConcurrent
	}
	return 2 * l.effective().Concurrent
}
func (l ForegroundLimits) valid() bool {
	if l.ModelConcurrent < 0 || l.ModelConcurrent > 32 {
		return false
	}
	for id, limit := range l.ProviderLimits {
		if !validKeyID(id) || limit < 1 || limit > 32 {
			return false
		}
	}
	return l.Concurrent >= 1 && l.Concurrent <= 32 && l.Waiting >= 1 && l.Waiting <= 512 && l.Minutes >= 1 && l.Minutes <= 1440 && l.Revision >= 0
}
func (store *Store) loadForeground(ctx context.Context) error {
	var raw string
	err := store.db.QueryRowContext(ctx, `SELECT value FROM fa.meta WHERE key=$1`, foregroundKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var limits ForegroundLimits
	if json.Unmarshal([]byte(raw), &limits) != nil || !limits.valid() {
		return ErrStoreFormat
	}
	store.runMu.limits = limits
	return nil
}
func (tasks *TaskService) ForegroundLimits() ForegroundLimits {
	if tasks == nil || tasks.core == nil || tasks.core.Store == nil {
		return (ForegroundLimits{}).effective()
	}
	g := &tasks.core.Store.runMu
	g.mu.Lock()
	defer g.mu.Unlock()
	l := g.limits.effective()
	l.ProviderLimits = maps.Clone(l.ProviderLimits)
	return l
}
func (tasks *TaskService) SaveForegroundLimits(ctx context.Context, l ForegroundLimits) (ForegroundLimits, error) {
	if _, remote := PublicEntryFrom(ctx); remote {
		return ForegroundLimits{}, ErrPermissionDenied
	}
	return tasks.saveForegroundLimits(ctx, l)
}

// Only the local settings entry and an already authorized control decision
// may reach the shared revision-checked write.
func (tasks *TaskService) saveForegroundLimits(ctx context.Context, l ForegroundLimits) (ForegroundLimits, error) {
	if !l.valid() {
		return ForegroundLimits{}, ErrForegroundSettings
	}
	store := tasks.core.Store
	store.inputMu.Lock()
	defer store.inputMu.Unlock()
	prior := tasks.ForegroundLimits()
	if prior.Revision != l.Revision {
		return prior, ErrApprovalChanged
	}
	for id, limit := range l.ProviderLimits {
		if prior.ProviderLimits[id] == limit {
			continue
		}
		if tasks.core.Keys == nil {
			return prior, ErrForegroundSettings
		}
		profile, e := tasks.core.Keys.Find(id)
		if e != nil || profile.ID != id || (profile.Protocol != KeyProtocolOpenAICompatible && profile.Protocol != KeyProtocolAnthropic) {
			return prior, ErrForegroundSettings
		}
	}
	l.Revision++
	res, err := store.db.ExecContext(ctx, `INSERT INTO fa.meta AS m(key,value) VALUES($1,$2)
 ON CONFLICT(key) DO UPDATE SET value=excluded.value WHERE (m.document->>'revision')::bigint=$3`, foregroundKey, string(mustJSON(l)), prior.Revision)
	if err != nil {
		return prior, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return prior, ErrApprovalChanged
	}
	g := &store.runMu
	g.mu.Lock()
	g.limits = l
	g.limits.ProviderLimits = maps.Clone(l.ProviderLimits)
	g.admitModelsLocked()
	g.mu.Unlock()
	return l, nil
}

const (
	PriorityInteractive = 0
	PriorityNormal      = 1
	PriorityBackground  = 2
)

func queuePriority(base int, wait time.Duration) int {
	return max(PriorityInteractive, base-int(max(0, wait)/(5*time.Minute)))
}

// A ticket belongs to an existing input or wake, never a second copy of the prompt.
type QueueTicket struct {
	Sequence int64     `json:"sequence"`
	Priority int       `json:"priority"`
	Enqueued time.Time `json:"enqueued"`
	Deadline time.Time `json:"deadline"`
}

func (q *QueueTicket) expired(now time.Time) bool { return q != nil && !now.Before(q.Deadline) }

func newTicket(ctx context.Context, tx *sql.Tx, l ForegroundLimits, chat string, priority int, now, expires time.Time) (*QueueTicket, error) {
	now = now.UTC().Truncate(time.Microsecond)
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(1178686216, 101)`); err != nil {
		return nil, err
	}
	var count int
	var held bool
	if err := tx.QueryRowContext(ctx, `SELECT count(*),coalesce(bool_or(coalesce(document->>'conversation_id',document#>>'{rule,conversation_id}')=$1),false)
 FROM fa.meta WHERE ((key LIKE 'input/%' AND document->>'action'='queue' AND document->>'status'='pending')
 OR (key LIKE 'extension/wake/%' AND document->>'state'='queued'))
 AND document ? 'ticket' AND (document#>>'{ticket,deadline}')::timestamptz>$2`, chat, now).Scan(&count, &held); err != nil {
		return nil, err
	}
	if held || count >= l.Waiting {
		return nil, ErrForegroundQueueFull
	}
	t := &QueueTicket{Priority: priority, Enqueued: now.UTC(), Deadline: now.UTC().Add(time.Duration(l.Minutes) * time.Minute)}
	if !expires.IsZero() && expires.Before(t.Deadline) {
		t.Deadline = expires.UTC().Truncate(time.Microsecond)
	}
	err := tx.QueryRowContext(ctx, `INSERT INTO fa.meta AS m(key,value) VALUES('runtime/queue-seq','1')
 ON CONFLICT(key) DO UPDATE SET value=(m.value::bigint+1)::text RETURNING value::bigint`).Scan(&t.Sequence)
	return t, err
}

func (tasks *TaskService) QueueForeground(ctx context.Context, chat, key, prompt string, options RunOptions) (PendingInput, error) {
	if options.Memory != nil || options.Collaboration != nil && options.Collaboration.Mode != "off" || isExplicitContinuation(prompt) {
		return PendingInput{}, ErrActiveRun
	}
	if names := namedClauses(prompt); names[0] != "" && names[1] != "" && options.Capabilities == nil && options.ModelID == "" {
		return PendingInput{}, ErrActiveRun
	}
	command := InputCommand{Action: "queue", RequestKey: key, Prompt: prompt, ModelID: options.ModelID, Attachments: options.Attachments, Reasoning: options.Reasoning, Capabilities: options.Capabilities, capacity: true}
	return tasks.acceptInput(ctx, chat, command, options)
}

func (tasks *TaskService) QueueStatus(ctx context.Context, chat, key string) (PendingInput, bool, error) {
	input, err := loadInput(ctx, tasks.core.Store.db, chat, key)
	if errors.Is(err, sql.ErrNoRows) {
		return PendingInput{}, false, nil
	}
	if err != nil {
		return PendingInput{}, false, err
	}
	if input.Principal != InteractivePrincipal(ctx, "local") {
		return PendingInput{}, false, ErrPermissionDenied
	}
	return PendingInput{Key: key, Action: input.Action, Status: input.Status, Ticket: input.Ticket, RunID: input.RunID, ConversationID: chat}, true, nil
}

func (tasks *TaskService) ExpireWaiting(ctx context.Context, now time.Time) error {
	rows, err := tasks.core.Store.db.QueryContext(ctx, `UPDATE fa.meta SET value=jsonb_set(document,'{status}','"expired"'::jsonb)::text
 WHERE key LIKE 'input/%' AND document->>'status'='pending' AND document->>'action'='queue'
 AND document ? 'ticket' AND (document#>>'{ticket,deadline}')::timestamptz <= $1 RETURNING document->>'conversation_id'`, now)
	if err != nil {
		return err
	}
	var chats []string
	for rows.Next() {
		var chat string
		if err = rows.Scan(&chat); err != nil {
			rows.Close()
			return err
		}
		chats = append(chats, chat)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, chat := range chats {
		tasks.inputEvent(PendingInput{ConversationID: chat, Status: "expired"})
	}
	return nil
}

func (s *scheduledOwner) enqueueWake(ctx context.Context, o WakeOpportunity, now time.Time) error {
	if o.Preview || o.Owner != s.id {
		return nil
	}
	due, e := time.Parse(time.RFC3339Nano, o.NotBefore)
	if e != nil || now.Before(due) {
		return nil
	}
	if o.Ticket != nil {
		if o.Ticket.expired(now) {
			return s.tasks.endQueuedWake(ctx, o.ID, "skipped", "queue expired")
		}
		return nil
	}
	deadline, err := time.Parse(time.RFC3339Nano, o.Expires)
	if err != nil {
		return err
	}
	tx, err := s.tasks.core.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	o.Ticket, err = newTicket(ctx, tx, s.tasks.ForegroundLimits(), o.Rule.ConversationID, PriorityBackground, now, deadline)
	if errors.Is(err, ErrForegroundQueueFull) {
		o.State = "skipped"
		o.Reason = "queue full"
	} else if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE fa.meta SET value=$1 WHERE key=$2 AND document->>'state'='queued' AND NOT document ? 'ticket'`, string(mustJSON(o)), wakePrefix+o.ID); err != nil {
		return err
	}
	return tx.Commit()
}

type WaitingWork struct {
	Chat     string
	Key      string
	Wake     string
	Priority int
	Since    time.Time
	Sequence int64
}

func (t *TaskService) WaitingWork(ctx context.Context, now time.Time) ([]WaitingWork, error) {
	if err := t.ExpireWaiting(ctx, now); err != nil {
		return nil, err
	}
	var owner string
	if s := t.core.Store.scheduled; s != nil {
		owner = s.id
	}
	rows, err := t.core.Store.db.QueryContext(ctx, `
 WITH heads AS (
 SELECT DISTINCT ON (c.id) c.id AS chat,m.document AS d,'' AS wake
 FROM fa.meta m JOIN fa.conversations c ON c.id=m.document->>'conversation_id'
 WHERE m.key LIKE 'input/%' AND c.workspace=$1 AND m.document->>'action'='queue' AND m.document->>'status'='pending'
 AND NOT EXISTS(SELECT 1 FROM fa.meta p WHERE p.key='input-paused/'||c.id AND p.value='true')
 AND NOT EXISTS(SELECT 1 FROM fa.runs r WHERE r.conversation_id=c.id AND `+activeRunPredicate+`)
 ORDER BY c.id,(m.document->>'message_id')::bigint)
 SELECT chat,d->>'key',wake,d->>'created_at',d->'ticket' FROM heads
 UNION ALL
 SELECT document#>>'{rule,conversation_id}','',document->>'id',document->>'not_before',document->'ticket'
 FROM fa.meta WHERE starts_with(key,$2) AND document->>'state'='queued' AND document ? 'ticket'
 AND document->>'owner'=$3
 AND (document#>>'{ticket,deadline}')::timestamptz>$4
 AND NOT EXISTS(SELECT 1 FROM fa.runs r WHERE r.conversation_id=fa.meta.document#>>'{rule,conversation_id}' AND `+activeRunPredicate+`)`, t.core.currentConfig().Workspace, wakePrefix, owner, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []WaitingWork
	for rows.Next() {
		var w WaitingWork
		var created string
		var raw []byte
		if err = rows.Scan(&w.Chat, &w.Key, &w.Wake, &created, &raw); err != nil {
			return nil, err
		}
		w.Priority = PriorityNormal
		w.Since, err = time.Parse(time.RFC3339Nano, created)
		// JSON timestamps can retain nanoseconds; timestamptz rounds them.
		// Match enqueueWake and EvaluateWake at the exact trigger boundary.
		if w.Wake != "" && (err != nil || now.Before(w.Since)) {
			continue
		}
		if len(raw) > 0 {
			var ticket QueueTicket
			if json.Unmarshal(raw, &ticket) != nil {
				return nil, ErrStoreFormat
			}
			w.Priority, w.Since, w.Sequence = ticket.Priority, ticket.Enqueued, ticket.Sequence
		}
		w.Priority = queuePriority(w.Priority, now.Sub(w.Since))
		items = append(items, w)
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.Priority != b.Priority {
			return a.Priority < b.Priority
		}
		if !a.Since.Equal(b.Since) {
			return a.Since.Before(b.Since)
		}
		return a.Sequence < b.Sequence
	})
	return items, rows.Err()
}

func (tasks *TaskService) endQueuedWake(ctx context.Context, id, state, reason string) error {
	_, err := tasks.core.Store.db.ExecContext(ctx, `UPDATE fa.meta SET value=(document||jsonb_build_object('state',$2::text,'reason',$3::text))::text WHERE key=$1 AND document->>'state'='queued'`, wakePrefix+id, state, reason)
	return err
}

func (tasks *TaskService) RunWaitingWake(ctx context.Context, id string) (RunResult, error) {
	s := tasks.core.Store.scheduled
	if s == nil {
		return RunResult{}, ErrPermissionDenied
	}
	s.mu.Lock()
	window := s.window
	s.mu.Unlock()
	if window == nil || window.Err() != nil {
		return RunResult{}, tasks.endQueuedWake(ctx, id, "cancelled", "schedule disabled")
	}
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(window, cancel)
	defer stop()
	result, err := tasks.EvaluateWake(child, id)
	if err != nil && ctx.Err() == nil {
		// Only settle a pre-dispatch failure, never overwrite a generated result.
		_ = tasks.endQueuedWake(ctx, id, "failed", "scheduled evaluation unavailable")
	}
	return result, err
}
