package harness

import "context"

// HostStopReady checks persistent work in addition to the transport's active runs.
// This is only called by an explicit host lifecycle request, never ordinary chat.
func (tasks *TaskService) HostStopReady(ctx context.Context) (bool, error) {
	var busy bool
	err := tasks.core.Store.db.QueryRowContext(ctx, `SELECT
 EXISTS(SELECT 1 FROM fa.runs WHERE active_since<>'' OR status IN ('running','waiting_confirmation','unknown','stopped')) OR
 EXISTS(SELECT 1 FROM fa.meta WHERE starts_with(key,'channel/operation/') AND document->>'state' IN ('pending','dispatching','held','reviewing','scheduled','paused')) OR
 EXISTS(SELECT 1 FROM fa.meta WHERE starts_with(key,'mailbox/binding/') AND document->>'state' IN ('queued','starting','running')) OR
 EXISTS(SELECT 1 FROM fa.meta WHERE starts_with(key,'mailbox/outbox/') AND document->>'state'='pending')`).Scan(&busy)
	return !busy, err
}
