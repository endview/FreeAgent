package harness

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/endview/freeagent/internal/postgres"
	"github.com/jackc/pgx/v5"
)

// This is a probe table in the fixture database, not a production mailbox schema.
func TestConversationPurgePreservesIndependentBinding(t *testing.T) {
	core, _, _ := testHarness(t, EchoModel{})
	s := core.Store
	tasks := NewTaskService(core)
	c, err := postgres.Read(filepath.Join(s.dataDir, postgres.ConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	admin, err := maintenanceConnection(s.dataDir, c)
	if err != nil {
		t.Fatal(err)
	}
	admin.Database = c.Database // only the new, isolated testHarness database
	db, err := postgres.SQL(admin, "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(t.Context(), `CREATE TABLE fa.purge_binding_probe (
		sender text NOT NULL, request_key text NOT NULL, intent_hash text NOT NULL,
		result_hash text NOT NULL, conversation_id text, run_id text,
		PRIMARY KEY(sender, request_key))`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `GRANT SELECT,INSERT,UPDATE,DELETE ON fa.purge_binding_probe TO `+pgx.Identifier{c.User}.Sanitize()); err != nil {
		t.Fatal(err)
	}

	for _, mode := range []string{"manual", "expiry"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			chat := conversation(t, core)
			out, err := tasks.Submit(ctx, chat, mode, "synthetic input")
			if err != nil || out.Run.Status != "completed" {
				t.Fatalf("expected completed fixture Run: status=%s err=%v", out.Run.Status, err)
			}
			const insert = `INSERT INTO fa.purge_binding_probe
				(sender,request_key,intent_hash,result_hash,conversation_id,run_id)
				VALUES('core-a',$1,$2,$3,$4,$5) ON CONFLICT(sender,request_key) DO NOTHING`
			intent, result := contentHash([]byte("original input")), contentHash([]byte(out.Answer))
			if _, err := s.db.ExecContext(ctx, insert, mode, intent, result, chat, out.Run.ID); err != nil {
				t.Fatal(err)
			}
			manageOnce(t, tasks, ManagementCommand{Action: "trash", IDs: []string{chat}})
			if mode == "manual" {
				manageOnce(t, tasks, ManagementCommand{Action: "purge", IDs: []string{chat}})
			} else if err := s.expireConversations(ctx, time.Now().Add(169*time.Hour)); err != nil {
				t.Fatal(err)
			}
			life, err := readLifecycle(ctx, s.db, chat)
			if err != nil || life == nil || life.State != "purged" {
				t.Fatalf("conversation not purged: %+v err=%v", life, err)
			}
			if _, err := s.GetRun(ctx, out.Run.ID); !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("ordinary Run was not removed: %v", err)
			}
			replay, err := s.db.ExecContext(ctx, insert, mode, "different", "different", chat, out.Run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if count, err := replay.RowsAffected(); err != nil || count != 0 {
				t.Fatalf("duplicate key inserted after purge: count=%d err=%v", count, err)
			}
			var savedIntent, savedResult string
			if err := s.db.QueryRowContext(ctx, `SELECT intent_hash,result_hash FROM fa.purge_binding_probe
				WHERE sender='core-a' AND request_key=$1`, mode).Scan(&savedIntent, &savedResult); err != nil {
				t.Fatal(err)
			}
			if savedIntent != intent || savedResult != result {
				t.Fatal("purge or replay changed the binding")
			}
		})
	}
}
