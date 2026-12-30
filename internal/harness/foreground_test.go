package harness

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestForegroundLimitsAndDrain(t *testing.T) {
	core, _, _ := testHarness(t, EchoModel{})
	tasks := NewTaskService(core)
	l := tasks.ForegroundLimits()
	if l.Concurrent != 4 || l.Waiting != 64 || l.Minutes != 30 {
		t.Fatal(l)
	}
	for _, n := range []int{0, 33, -1} {
		bad := l
		bad.Concurrent = n
		if _, err := tasks.SaveForegroundLimits(t.Context(), bad); !errors.Is(err, ErrForegroundSettings) {
			t.Fatal(err)
		}
	}
	l.Concurrent = 32
	saved, err := tasks.SaveForegroundLimits(t.Context(), l)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tasks.SaveForegroundLimits(t.Context(), l); !errors.Is(err, ErrApprovalChanged) {
		t.Fatal(err)
	}
	if _, err = tasks.SaveForegroundLimits(WithPublicEntry(t.Context(), "test", "127.0.0.1"), saved); !errors.Is(err, ErrPermissionDenied) {
		t.Fatal(err)
	}
	var releases []func()
	for i := 0; i < 32; i++ {
		_, free, err := tasks.ReserveForeground(t.Context(), fmt.Sprint(i))
		if err != nil {
			t.Fatal(err)
		}
		releases = append(releases, free)
	}
	saved.Concurrent = 1
	if _, err = tasks.SaveForegroundLimits(t.Context(), saved); err != nil {
		t.Fatal(err)
	}
	for _, free := range releases {
		if _, _, err := tasks.ReserveForeground(t.Context(), "another"); !errors.Is(err, ErrForegroundFull) {
			t.Fatal(err)
		}
		free()
	}
	_, free, err := tasks.ReserveForeground(t.Context(), "another")
	if err != nil {
		t.Fatal(err)
	}
	free()
	data := core.Store.dataDir
	if err = core.Store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if store.runMu.limits.Concurrent != 1 || store.runMu.limits.Revision != 2 {
		t.Fatal("missing persisted limits")
	}
}

func TestForegroundQueueCapacityExpiryAndCancel(t *testing.T) {
	core, _, _ := testHarness(t, EchoModel{})
	tasks := NewTaskService(core)
	ctx := t.Context()
	var first, last string
	var deadline time.Time
	for i := 0; i < 65; i++ {
		chat := conversation(t, core)
		item, err := tasks.QueueForeground(ctx, chat, "once", "question", RunOptions{})
		if i == 64 {
			if !errors.Is(err, ErrForegroundQueueFull) {
				t.Fatal("expected full", err)
			}
			break
		}
		if err != nil {
			t.Fatal(i, err)
		}
		if item.Ticket.Deadline.Sub(item.Ticket.Enqueued) != 30*time.Minute {
			t.Fatal("wrong timeout")
		}
		if i == 0 {
			first = chat
		}
		last = chat
		deadline = item.Ticket.Deadline
	}
	if _, err := tasks.CancelInput(ctx, first, "once"); err != nil {
		t.Fatal(err)
	}
	items, err := tasks.WaitingWork(ctx, time.Now())
	if err != nil || len(items) != 63 {
		t.Fatal(len(items), err)
	}
	items, err = tasks.WaitingWork(ctx, deadline)
	if err != nil || len(items) != 0 {
		t.Fatal(len(items), err)
	}
	for chat, status := range map[string]string{first: "cancelled", last: "expired"} {
		i, found, err := tasks.QueueStatus(ctx, chat, "once")
		if err != nil || !found || i.Status != status {
			t.Fatal(i.Status, err)
		}
		if _, err := tasks.Submit(ctx, chat, "once", "question"); err == nil {
			t.Fatal("replayed", status)
		}
	}
}

func TestForegroundAging(t *testing.T) {
	for _, test := range []struct{ minutes, priority int }{{0, 2}, {4, 2}, {5, 1}, {9, 1}, {10, 0}, {30, 0}} {
		if got := queuePriority(PriorityBackground, time.Duration(test.minutes)*time.Minute); got != test.priority {
			t.Fatal(test, got)
		}
	}
}

func TestForegroundScheduledSlots(t *testing.T) {
	_, tasks, _, rule := affectWakeHarness(t)
	ctx := t.Context()
	s := &scheduledOwner{id: "local", tasks: tasks, ctx: ctx, notify: func() {}}
	tasks.core.Store.scheduled = s
	now := time.Now().UTC()
	due := now.Add(10 * time.Minute).Truncate(time.Microsecond).Add(999 * time.Nanosecond)
	o, created, err := tasks.ScheduleWake(ctx, rule, "future", rule.SourceRefs, now, false, due)
	if err != nil || !created {
		t.Fatal("future", created, err)
	}
	check := func(at time.Time, n int) {
		t.Helper()
		jobs, e := tasks.WaitingWork(ctx, at)
		if e != nil || len(jobs) != n || len(tasks.ActiveConversations()) > 0 {
			t.Fatal("unexpected scheduled work", jobs, e)
		}
		if n == 1 && jobs[0].Priority != PriorityBackground {
			t.Fatal("priority", jobs)
		}
	}
	if err = s.enqueueWake(ctx, o, now); err != nil {
		t.Fatal(err)
	}
	check(now, 0)
	if jobs, e := tasks.WaitingWork(ctx, due); e != nil || len(jobs) != 0 {
		t.Fatal("future plan was admitted before trigger", e)
	}
	if err = s.enqueueWake(ctx, o, due); err != nil {
		t.Fatal(err)
	}
	if err = s.enqueueWake(ctx, o, due); err != nil {
		t.Fatal(err)
	}
	check(due.Add(-time.Nanosecond), 0)
	check(due, 1)
	if _, err = tasks.core.Store.db.ExecContext(ctx, `UPDATE fa.meta SET value=jsonb_set(document,'{state}','"delivery_queued"')::text WHERE key=$1`, wakePrefix+o.ID); err != nil {
		t.Fatal(err)
	}
	check(due, 0)
}
func TestForegroundScheduleManyFutureRules(t *testing.T) {
	cfg := DefaultConfig(t.TempDir())
	cfg.Extensions.Enabled = map[string]bool{"example": true}
	cfg.Delivery.Enabled = true
	cfg.Delivery.GenerationEnabled = map[string]bool{"example": true}
	for i := range 100 {
		cfg.Delivery.Rules = append(cfg.Delivery.Rules, FollowupRule{ID: fmt.Sprint(i), Timezone: "UTC", Enabled: true, Generation: true, Extension: "example", Slots: []string{"08:00", "12:00"}})
	}
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	if slots := NextGenerationSlots(cfg, now); len(slots) != 100 || slots["0"] != now.Add(3*time.Hour) {
		t.Fatal("next slot", len(slots), slots["0"])
	}
}

func TestForegroundRestartAndRestore(t *testing.T) {
	core, _, _ := testHarness(t, EchoModel{})
	tasks := NewTaskService(core)
	chat := conversation(t, core)
	ctx := t.Context()
	item, err := tasks.QueueForeground(ctx, chat, "restart", "one request", RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	backup := t.TempDir() + "/backup"
	if err := core.Store.Backup(ctx, backup); err != nil {
		t.Fatal(err)
	}
	reopenHarness(t, core)
	tasks = NewTaskService(core)
	queue, err := tasks.WaitingWork(ctx, time.Now())
	if err != nil || len(queue) != 1 || queue[0].Key != item.Key {
		t.Fatal(queue, err)
	}
	saved, found, err := tasks.QueueStatus(ctx, chat, item.Key)
	if err != nil || !found || saved.Ticket == nil || !saved.Ticket.Deadline.Equal(item.Ticket.Deadline) {
		t.Fatal("ticket changed", err)
	}
	if result, err := tasks.RunQueuedKey(ctx, chat, item.Key); err != nil || result.Run.Status != "completed" {
		t.Fatal(result.Run.Status, err)
	}
	if result, err := tasks.RunQueuedKey(ctx, chat, item.Key); err != nil || result.Run.ID != "" {
		t.Fatal("executed again", err)
	}
	target := t.TempDir() + "/copy"
	if err := Restore(ctx, backup, target); err != nil {
		t.Fatal(err)
	}
	copyStore, err := openRestoredTestStore(t, ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	defer copyStore.Close()
	copied := NewTaskService(NewService(copyStore, core.Config, Adapters{Model: EchoModel{}}))
	if _, err = copied.RunQueued(ctx, chat); !errors.Is(err, ErrQueuePaused) {
		t.Fatal("restore did not pause", err)
	}
}
