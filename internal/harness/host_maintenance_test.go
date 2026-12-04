package harness

import "testing"

func TestHostStopRejectsUnsettledWork(t *testing.T) {
	service, _, _ := testHarness(t, EchoModel{})
	tasks := NewTaskService(service)
	if ready, err := tasks.HostStopReady(t.Context()); err != nil || !ready {
		t.Fatal("clean store", ready, err)
	}
	run := reviewBudgetRun(t, service, "host stop")
	for _, status := range []string{"waiting_confirmation", "unknown", "stopped", "running"} {
		if _, err := service.Store.db.ExecContext(t.Context(), `UPDATE fa.runs SET status=$1 WHERE id=$2`, status, run.ID); err != nil {
			t.Fatal(err)
		}
		if ready, err := tasks.HostStopReady(t.Context()); err != nil || ready {
			t.Fatal("unsettled run admitted", status, ready, err)
		}
	}
	if _, err := service.Store.db.ExecContext(t.Context(), `UPDATE fa.runs SET status='completed',active_since='' WHERE id=$1`, run.ID); err != nil {
		t.Fatal(err)
	}
	if ready, err := tasks.HostStopReady(t.Context()); err != nil || !ready {
		t.Fatal("completed run blocked", ready, err)
	}
	for _, key := range []string{"channel/operation/host-test", "mailbox/outbox/host-test"} {
		if err := metaWrite(t.Context(), service.Store.db, key, map[string]string{"state": "pending"}); err != nil {
			t.Fatal(err)
		}
		if ready, err := tasks.HostStopReady(t.Context()); err != nil || ready {
			t.Fatal("pending delivery admitted", key, err)
		}
		if _, err := service.Store.db.ExecContext(t.Context(), `DELETE FROM fa.meta WHERE key=$1`, key); err != nil {
			t.Fatal(err)
		}
	}
	if err := metaWrite(t.Context(), service.Store.db, "mailbox/binding/host-test", map[string]string{"state": "queued"}); err != nil {
		t.Fatal(err)
	}
	if ready, err := tasks.HostStopReady(t.Context()); err != nil || ready {
		t.Fatal("queued inbound task admitted", ready, err)
	}
}
