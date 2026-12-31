package harness

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/endview/freeagent/internal/postgres"
)

func TestConversationSchemaUpgradeBacksUpLegacyAndRejectsLegacyWriter(t *testing.T) {
	for _, version := range []string{"1", "2", "3"} {
		t.Run(version, func(t *testing.T) { testLegacyStoreUpgrade(t, version) })
	}
}

func testLegacyStoreUpgrade(t *testing.T, version string) {
	core, _, _ := testHarness(t, EchoModel{})
	chat := conversation(t, core)
	data := core.Store.dataDir
	if err := core.Store.Close(); err != nil {
		t.Fatal(err)
	}
	c, release, err := postgres.AcquireOwner(t.Context(), data)
	if err != nil {
		t.Fatal(err)
	}
	a, err := maintenanceConnection(data, c)
	if err != nil {
		release()
		t.Fatal(err)
	}
	a.Database = c.Database
	db, err := postgres.SQL(a, "", false)
	if err != nil {
		release()
		t.Fatal(err)
	}
	// Keep the disposable harness's seed data but install the exact historical DDL.
	ddl := strings.Replace(postgresSchema, "CREATE EXTENSION pg_trgm WITH SCHEMA public;", "", 1)
	if version == "2" || version == "3" {
		ddl += conversationLifecycleSchema
	}
	for _, query := range []string{`ALTER SCHEMA fa RENAME TO fixture_seed`, ddl,
		`INSERT INTO fa.meta(key,value) SELECT key,value FROM fixture_seed.meta;
		INSERT INTO fa.spaces SELECT * FROM fixture_seed.spaces;
		INSERT INTO fa.conversations SELECT * FROM fixture_seed.conversations;`,
		`GRANT USAGE ON SCHEMA fa TO ` + c.User + `; GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA fa TO ` + c.User} {
		if _, err = db.ExecContext(t.Context(), query); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.ExecContext(t.Context(), `UPDATE fa.meta SET value=$1 WHERE key='schema/version'`, version); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(t.Context(), `UPDATE fa.meta SET value=$1 WHERE key='schema/source'`, schemaSource(version)); err != nil {
		t.Fatal(err)
	}
	req := evidenceRequest(`{"Content":"before migration"}`)
	writeEvidenceFixture(t, db, true, chat, "legacy-evidence", sampleConfig, req)
	if version == "3" {
		if _, err = db.ExecContext(t.Context(), evidenceStorageSchema); err != nil {
			t.Fatal(err)
		}
		if _, err = db.ExecContext(t.Context(), "GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA fa TO "+c.User+"; GRANT SELECT ON ALL SEQUENCES IN SCHEMA fa TO "+c.User); err != nil {
			t.Fatal(err)
		}
	}
	identity, err := schemaIdentity(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(t.Context(), `UPDATE fa.meta SET value=$1 WHERE key='schema/identity'`, identity); err != nil {
		t.Fatal(err)
	}
	if err = verifyPostgres(t.Context(), db, c.CoreID); !errors.Is(err, ErrStoreFormat) {
		t.Fatal("new writer accepted legacy", err)
	}
	if err = verifyPostgresFormat(t.Context(), db, c.CoreID, true); err != nil {
		t.Fatal(err)
	}
	if version == "2" {
		tx, err := db.BeginTx(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if _, err = tx.ExecContext(t.Context(), evidenceStorageSchema); err != nil {
			t.Fatal(err)
		}
		if _, err = tx.ExecContext(t.Context(), "SELECT 1/0"); err == nil {
			t.Fatal("expected simulated failure after conversion")
		}
		if err = tx.Rollback(); err != nil {
			t.Fatal(err)
		}
		if err = verifyPostgresFormat(t.Context(), db, c.CoreID, true); err != nil {
			t.Fatal("legacy catalog changed on rollback", err)
		}
		assertEvidenceFixture(t, db, "legacy-evidence", sampleConfig, req)
	}
	db.Close()
	release()
	backup := filepath.Join(t.TempDir(), "pre-upgrade")
	if err = UpgradeConversationStore(t.Context(), data, backup); err != nil {
		t.Fatal(err)
	}
	if err = VerifyBackup(t.Context(), backup); err != nil {
		t.Fatal(err)
	}
	if err = UpgradeConversationStore(t.Context(), data, backup); err != nil {
		t.Fatal("idempotent upgrade", err)
	}
	store, err := OpenStore(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	assertEvidenceFixture(t, store.db, "legacy-evidence", sampleConfig, req)
	if _, err = store.GetConversation(t.Context(), chat); err != nil {
		t.Fatal("migration lost chat", err)
	}
	if legacy := os.Getenv("FREEAGENT_TEST_LEGACY_ENGINE"); legacy != "" {
		if err = store.Close(); err != nil {
			t.Fatal(err)
		}
		output, oldErr := exec.CommandContext(t.Context(), legacy, "run", "--data-dir", data, "--session", chat, "must not execute against schema 3").CombinedOutput()
		if oldErr == nil || !strings.Contains(strings.ToLower(string(output)), "format") {
			t.Fatal("old engine did not reject upgraded storage", string(output), oldErr)
		}
		fresh, openErr := OpenStoreReadOnly(t.Context(), data)
		if openErr != nil {
			t.Fatal(openErr)
		}
		var count int
		openErr = fresh.db.QueryRowContext(t.Context(), `SELECT count(*) FROM fa.runs WHERE conversation_id=$1`, chat).Scan(&count)
		fresh.Close()
		if openErr != nil || count != 1 {
			t.Fatal("old engine wrote a Run", count, openErr)
		}
		t.Log("legacy executable rejected schema 3 before execution")
	}
	restore := filepath.Join(t.TempDir(), "restored-legacy")
	if err = Restore(t.Context(), backup, restore); err != nil {
		t.Fatal("restore pre-upgrade backup", err)
	}
	old, err := OpenStoreReadOnly(t.Context(), restore)
	if err != nil {
		t.Fatal(err)
	}
	assertEvidenceFixture(t, old.db, "legacy-evidence", sampleConfig, req)
	old.Close()
}
