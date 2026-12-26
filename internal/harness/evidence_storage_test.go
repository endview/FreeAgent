package harness

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
)

const sampleTools = `[{"Name":"reader","Description":"read, [x] \\ \"quote\""},{"Name":"search"}]`
const sampleConfig = `{"Permission":{"entry":"telegram","mode":"ask","person_id":"person","private":"omit"},"Tools":` + sampleTools + `,"Channel":{"access_revision":17},"extension_trigger":{"kind":"scheduled"},"analysis_source":{"digest":"abc"}}`
const sampleResponse = `{"IsError":true,"Failure":{"detail":"private"},"Outcome":{"status":"failed"},"Receipts":[{"kind":"http","status":"reading","command_id":"id1"}],"Usage":{"output_tokens":31}}`

func evidenceRequest(msgs string) string {
	return `{"Tools":` + sampleTools + `,"Messages":[` + msgs + `],"ID":"call","Name":"command_run","Arguments":{"background":true,"mode":"service","data":"omit"},"Purpose":"planning","SupplementalKey":"unique","MaxOutputTokens":61}`
}

type evidenceDB interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func writeEvidenceFixture(t *testing.T, db evidenceDB, legacy bool, chat, id, config, request string) {
	t.Helper()
	runs, attempts := "fa.run_rows", "fa.attempt_rows"
	if legacy {
		runs, attempts = "fa.runs", "fa.attempts"
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO `+runs+`(`+runColumns+`) VALUES($1,$2,$1,'prompt',$3,'completed','',1,0,'ok','a','a','')`, id, chat, config); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO `+attempts+`(id,run_id,kind,call_id,status,request_json,response_json)
 VALUES($1,$1,'model','','finished',$2,$3)`, id, request, sampleResponse); err != nil {
		t.Fatal(err)
	}
}

func assertEvidenceFixture(t *testing.T, db evidenceDB, id, cfg, req string) {
	t.Helper()
	var c, q, s string
	err := db.QueryRowContext(t.Context(), `SELECT r.config_json,a.request_json,a.response_json FROM fa.runs r JOIN fa.attempts a ON a.run_id=r.id WHERE r.id=$1`, id).Scan(&c, &q, &s)
	if err != nil || c != cfg || q != req || s != sampleResponse {
		t.Fatalf("evidence did not round-trip: %v", err)
	}
}
func TestEvidenceIncrementalExactAndPurge(t *testing.T) {
	svc, _, _ := testHarness(t, EchoModel{})
	db, ctx := svc.Store.db, t.Context()
	first, second := conversation(t, svc), conversation(t, svc)
	msg := `{"Role":"user","Content":"a,b \u0001 [1] \u003cend\u003e"}`
	next := `{"Role":"user","Content":"new"}`
	req := evidenceRequest(msg + "," + msg)
	req2 := evidenceRequest(next + "," + msg + "," + msg)
	writeEvidenceFixture(t, db, false, first, "a", sampleConfig, req)
	writeEvidenceFixture(t, db, false, second, "b", sampleConfig, req2)
	assertEvidenceFixture(t, db, "a", sampleConfig, req)
	assertEvidenceFixture(t, db, "b", sampleConfig, req2)
	var ok bool
	err := db.QueryRowContext(ctx, `SELECT
   (SELECT count(DISTINCT config_parts) FROM fa.run_rows)=1
   AND (SELECT count(*) FROM fa.evidence_chunks WHERE body=$1)=1
   AND (SELECT count(*) FROM fa.evidence_chunks WHERE body=$2)=1
   AND (SELECT count(*) FROM fa.evidence_chunks WHERE body LIKE '{"Name":"reader",%')=1
   AND NOT (config_doc ? 'Tools' OR request_doc ? 'Messages' OR request_doc ? 'Tools')
   AND config_doc#>>'{Channel,access_revision}'='17'
   AND config_doc#>>'{Permission,entry}'='telegram' AND config_doc#>>'{Permission,person_id}'='person'
   AND config_doc#>>'{extension_trigger,kind}'='scheduled' AND config_doc#>>'{analysis_source,digest}'='abc'
   AND request_doc#>>'{Arguments,mode}'='service' AND request_doc#>>'{Arguments,data}' IS NULL
   AND response_doc#>>'{Usage,output_tokens}'='31' AND response_doc#>>'{Receipts,0,command_id}'='id1'
   AND response_doc->>'Failure'='true'
   FROM fa.run_rows r JOIN fa.attempt_rows a ON r.id=a.run_id WHERE r.id='a'`, msg, next).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("invalid projection or duplicate content", err)
	}
	if _, err = db.ExecContext(ctx, `DELETE FROM fa.attempts WHERE run_id='a'; DELETE FROM fa.runs WHERE id='a'`); err != nil {
		t.Fatal(err)
	}
	assertEvidenceFixture(t, db, "b", sampleConfig, req2)
	if _, err = db.ExecContext(ctx, `DELETE FROM fa.attempts WHERE run_id='b'; DELETE FROM fa.runs WHERE id='b'`); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRowContext(ctx, `SELECT NOT EXISTS(SELECT 1 FROM fa.evidence_chunks)`).Scan(&ok); err != nil || !ok {
		t.Fatal("orphaned content", err)
	}
}
func TestEvidenceConcurrentRevisionsKeepSharedTools(t *testing.T) {
	svc, _, _ := testHarness(t, EchoModel{})
	db, ctx := svc.Store.db, t.Context()
	req := evidenceRequest(`{"Content":"shared"}`)
	for _, id := range []string{"left", "right"} {
		cfg := strings.Replace(sampleConfig, "person_id\":\"person", "person_id\":\""+id, 1)
		writeEvidenceFixture(t, db, false, conversation(t, svc), id, cfg, req)
	}
	var open []*sql.Tx
	for _, id := range []string{"left", "right"} {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		open = append(open, tx)
		cfg := strings.Replace(sampleConfig, "person_id\":\"person", "person_id\":\"new-"+id, 1)
		if _, err = tx.ExecContext(ctx, `UPDATE fa.run_rows SET config_json=$1 WHERE id=$2`, cfg, id); err != nil {
			t.Fatal(err)
		}
	}
	for _, tx := range open {
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"left", "right"} {
		cfg := strings.Replace(sampleConfig, "person_id\":\"person", "person_id\":\"new-"+id, 1)
		assertEvidenceFixture(t, db, id, cfg, req)
	}
}

func TestEvidenceNoStatusRewriteAndBoundedHistory(t *testing.T) {
	svc, _, _ := testHarness(t, EchoModel{})
	db, ctx := svc.Store.db, t.Context()
	chat := conversation(t, svc)
	var history, req string
	const rounds = 48
	total := 0
	for i := 1; i <= rounds; i++ {
		if i > 1 {
			history += ","
		}
		history += fmt.Sprintf(`{"Content":"%d:%s"}`, i, strings.Repeat("synthetic-evidence", 80))
		req = evidenceRequest(history)
		writeEvidenceFixture(t, db, false, chat, fmt.Sprint(i), sampleConfig, req)
		total += len(req)
	}
	assertEvidenceFixture(t, db, "48", sampleConfig, req)
	var chunks, size int
	if err := db.QueryRowContext(ctx, `SELECT count(*),sum(octet_length(body)) FROM fa.evidence_chunks`).Scan(&chunks, &size); err != nil {
		t.Fatal(err)
	}
	t.Logf("logical request bytes=%d; distinct chunks=%d, payload bytes incl. config=%d", total, chunks, size)
	if chunks > rounds+15 || size > total/10 {
		t.Fatal("history was not reused")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	const activity = `SELECT coalesce(sum(n_tup_ins+n_tup_del+n_tup_upd),0) FROM pg_stat_xact_all_tables WHERE
   relid='fa.evidence_chunks'::regclass OR relid IN (SELECT reltoastrelid FROM pg_class WHERE oid IN ('fa.run_rows'::regclass,'fa.evidence_chunks'::regclass))`
	var before, writes int
	if err = tx.QueryRowContext(ctx, activity).Scan(&before); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 7; i++ {
		if _, err = tx.ExecContext(ctx, `UPDATE fa.runs SET status=CASE WHEN status='completed' THEN 'failed' ELSE 'completed' END,steps=steps+1,elapsed_ms=elapsed_ms+1 WHERE conversation_id=$1`, chat); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.QueryRowContext(ctx, activity).Scan(&writes); err != nil || writes != before {
		t.Fatal("status changed large payloads", before, writes, err)
	}
	t.Logf("336 state updates, chunk and TOAST writes: %d", writes-before)
	if _, err = tx.ExecContext(ctx, `DELETE FROM fa.evidence_chunks WHERE body LIKE '{"Content":"48:%'`); err != nil {
		t.Fatal(err)
	}
	var text string
	if err = tx.QueryRowContext(ctx, `SELECT request_json FROM fa.attempts WHERE id='48'`).Scan(&text); err == nil {
		t.Fatal("accepted missing chunk")
	}
}
