package harness

import (
	"context"
	"errors"
	"path/filepath"
)

// OwnerProcessBusy probes the filesystem writer lock without starting PG or
// creating a Store. Discovery removal alone is not a shutdown confirmation.
func OwnerProcessBusy(data string) (bool, error) {
	lock, err := acquireProcessFileLock(filepath.Join(data, "owner.lock"))
	if errors.Is(err, ErrOwnerActive) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return false, lock.release()
}

// QuiesceMailbox stops only this Owner's mailbox lifecycle after durable work
// is settled. It leaves the parent installed so a failed host operation can be
// explicitly retried or reactivated, never silently restarted by a timer.
func (tasks *TaskService) QuiesceMailbox(ctx context.Context) error {
	settings, err := tasks.MailboxConfiguration(ctx)
	if err != nil {
		return err
	}
	if settings.Enabled {
		if err = tasks.MailboxConfigure(ctx, MailboxSettings{Revision: settings.Revision}); err != nil {
			return err
		}
	}
	store := tasks.core.Store
	store.mailboxLifecycleMu.Lock()
	defer store.mailboxLifecycleMu.Unlock()
	if !store.runMu.TryLock() {
		return ErrActiveRun
	}
	defer store.runMu.Unlock()
	ready, err := tasks.HostStopReady(ctx)
	if err != nil {
		return err
	}
	if !ready {
		return ErrActiveRun
	}
	if store.mailboxStop != nil {
		store.mailboxStop()
		store.mailboxStop = nil
	}
	return nil
}

// HostStopReady checks persistent work in addition to the transport's active runs.
// This is only called by an explicit host lifecycle request, never ordinary chat.
func (tasks *TaskService) HostStopReady(ctx context.Context) (bool, error) {
	var busy bool
	err := tasks.core.Store.db.QueryRowContext(ctx, `SELECT
 EXISTS(SELECT 1 FROM fa.runs WHERE active_since<>'' OR `+activeRunPredicate+`) OR
 EXISTS(SELECT 1 FROM fa.meta WHERE starts_with(key,'channel/operation/') AND document->>'state' IN ('pending','dispatching','held','reviewing','scheduled','paused','unknown')) OR
 EXISTS(SELECT 1 FROM fa.meta WHERE starts_with(key,'input/') AND document->>'status'='pending') OR
 EXISTS(SELECT 1 FROM fa.meta WHERE starts_with(key,'command/process/') AND (document->>'state' IN ('running','stopping') OR document->>'state'='unknown' AND coalesce((document->>'reviewed')::boolean,false)=false)) OR
 EXISTS(SELECT 1 FROM fa.meta WHERE starts_with(key,'extension/wake/') AND document->>'state' IN ('generating','generated','delivery_queued','unknown')) OR
 EXISTS(SELECT 1 FROM fa.meta WHERE starts_with(key,'coordination/room-binding/') AND document->>'state' IN ('started','ready')) OR
 EXISTS(SELECT 1 FROM fa.meta WHERE starts_with(key,'mailbox/binding/') AND document->>'state' IN ('queued','starting','running')) OR
	 EXISTS(SELECT 1 FROM fa.meta WHERE starts_with(key,'mailbox/outbox/') AND document->>'state'='pending') OR
	 EXISTS(SELECT 1 FROM fa.meta WHERE starts_with(key,'coordination/model-job/')) OR
	 EXISTS(SELECT 1 FROM fa.meta WHERE starts_with(key,'coordination/write/') AND document->>'state' IN ('requested','approved','dispatched','unknown')) OR
	 EXISTS(SELECT 1 FROM fa.meta WHERE starts_with(key,'coordination/bridge-input/') AND coalesce((document->>'sent')::boolean,false)=false) OR
	 EXISTS(SELECT 1 FROM fa.meta WHERE starts_with(key,'mailbox/outgoing/') AND document->'result' IS NULL AND document->>'state' IN ('pending','running'))`).Scan(&busy)
	return !busy, err
}
