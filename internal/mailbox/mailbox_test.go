package mailbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T) (*Store, string, string, string) {
	t.Helper()
	data := filepath.Join(t.TempDir(), "mailbox")
	if _, err := Init(t.Context(), data); err != nil {
		t.Fatal(err)
	}
	a, b := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if err := RegisterMember(t.Context(), data, "A", a, "local", false); err != nil {
		t.Fatal(err)
	}
	if err := RegisterMember(t.Context(), data, "B", b, "official", false); err != nil {
		t.Fatal(err)
	}
	s, err := Open(t.Context(), data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, data, a, b
}
func task(id string) Envelope {
	return Envelope{MessageID: id, Recipient: "B", Kind: "task", Body: json.RawMessage(`{"request_key":"test","instructions":"inspect","materials":"snapshot"}`)}
}
func TestLegacyMailboxNeverSilentlyRetargetsMember(t *testing.T) {
	e := task("address")
	e.Body = json.RawMessage(`{"request_key":"r","agent_id":"member-dd","instructions":"review"}`)
	if err := validate(e); !Is(err, "version_mismatch") {
		t.Fatal(err)
	}
	e.Body = json.RawMessage(`{"request_key":"r","agent_id":"default","instructions":"review"}`)
	if err := validate(e); err != nil {
		t.Fatal(err)
	}
}
func TestMailboxTransportIdempotencyAndAccess(t *testing.T) {
	s, _, a, b := fixture(t)
	server := httptest.NewServer(s)
	defer server.Close()
	A, err := NewClient(server.URL, a, s.CoordID)
	if err != nil {
		t.Fatal(err)
	}
	B, _ := NewClient(server.URL, b, s.CoordID)
	if _, err = A.Fetch(t.Context(), 0, 0, true); err != nil {
		t.Fatal(err)
	}
	r, err := A.Send(t.Context(), task("first"))
	if err != nil {
		t.Fatal(err)
	}
	again, err := A.Send(t.Context(), task("first"))
	if err != nil || again.Sequence != r.Sequence {
		t.Fatal(again, err)
	}
	conflict := task("first")
	conflict.Body = json.RawMessage(`{"instructions":"changed"}`)
	if _, err = A.Send(t.Context(), conflict); !Is(err, "conflict") {
		t.Fatal(err)
	}
	if _, err = A.Ack(t.Context(), Envelope{Sender: "A", MessageID: "first"}); !Is(err, "forbidden") {
		t.Fatal("sender could ack", err)
	}
	batch, err := B.Fetch(t.Context(), 0, 0, false)
	if err != nil || len(batch.Messages) != 1 {
		t.Fatal(batch, err)
	}
	if _, err = B.Ack(t.Context(), batch.Messages[0]); err != nil {
		t.Fatal(err)
	}
	if _, err = B.Ack(t.Context(), batch.Messages[0]); err != nil {
		t.Fatal(err)
	}
	batch, err = B.Fetch(t.Context(), 0, 0, false)
	if err != nil || len(batch.Messages) != 0 {
		t.Fatal(batch, err)
	}
	var body sqlNullString
	if err = s.DB.QueryRowContext(t.Context(), `SELECT body FROM mailbox.messages WHERE message_id='first'`).Scan(&body); err != nil || body.Valid {
		t.Fatal("ack retained body", body, err)
	}
}

func TestMailboxOneSenderTwoRecipients(t *testing.T) {
	s, data, a, b := fixture(t)
	c := strings.Repeat("c", 64)
	if err := RegisterMember(t.Context(), data, "C", c, "local", false); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(s)
	defer server.Close()
	clients := map[string]*Client{}
	for name, key := range map[string]string{"A": a, "B": b, "C": c} {
		client, err := NewClient(server.URL, key, s.CoordID)
		if err != nil {
			t.Fatal(err)
		}
		clients[name] = client
	}
	roster, err := clients["A"].Fetch(t.Context(), 0, 0, false)
	if err != nil || len(roster.Members) != 3 {
		t.Fatal("three members", err)
	}
	for _, name := range []string{"B", "C"} {
		message := task("task-" + name)
		message.Recipient = name
		message.Body = json.RawMessage(fmt.Sprintf(`{"request_key":"request-%s","instructions":"inspect"}`, name))
		if _, err = clients["A"].Send(t.Context(), message); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"B", "C"} {
		batch, e := clients[name].Fetch(t.Context(), 0, 0, false)
		if e != nil || len(batch.Messages) != 1 || batch.Messages[0].MessageID != "task-"+name || batch.Messages[0].Recipient != name {
			t.Fatal("incorrect recipient", name, e)
		}
		if _, e = clients[name].Ack(t.Context(), batch.Messages[0]); e != nil {
			t.Fatal(e)
		}
		result := Envelope{MessageID: "result-" + name, Recipient: "A", Kind: "result", Body: json.RawMessage(fmt.Sprintf(`{"request_key":"request-%s"}`, name))}
		if _, e = clients[name].Send(t.Context(), result); e != nil {
			t.Fatal(e)
		}
	}
	received, e := clients["A"].Fetch(t.Context(), 0, 0, false)
	if e != nil || len(received.Messages) != 2 || received.Messages[0].Sender != "B" || received.Messages[1].Sender != "C" {
		t.Fatal("results not distinguished", e)
	}
}

type sqlNullString = sql.NullString

func TestMailboxCapacityPaginationAndRetention(t *testing.T) {
	s, _, _, _ := fixture(t)
	base := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return base }
	for i := 0; i < 63; i++ {
		if _, err := s.Send(t.Context(), "A", task(fmt.Sprint(i))); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := s.Send(t.Context(), "A", task("full")); !Is(err, "queue_full") {
		t.Fatal(err)
	}
	cancel := Envelope{MessageID: "cancel", Recipient: "B", Kind: "cancel", Body: json.RawMessage(`{"request_key":"test"}`)}
	if _, err := s.Send(t.Context(), "A", cancel); err != nil {
		t.Fatal(err)
	}
	seen := 0
	var after, through int64
	for {
		batch, err := s.Fetch(t.Context(), "B", after, through, 7, false)
		if err != nil {
			t.Fatal(err)
		}
		through = batch.Through
		seen += len(batch.Messages)
		if len(batch.Messages) == 0 || batch.Next >= through {
			break
		}
		after = batch.Next
	}
	if seen != 64 {
		t.Fatal("pagination skipped pending messages", seen)
	}
	base = base.Add(8 * 24 * time.Hour)
	batch, err := s.Fetch(t.Context(), "B", 0, 0, 64, false)
	if err != nil || len(batch.Messages) != 0 {
		t.Fatal(batch, err)
	}
	if _, err = s.Send(t.Context(), "B", Envelope{MessageID: "late-result", Recipient: "A", Kind: "result", Body: json.RawMessage(`{"text":"late"}`)}); err != nil {
		t.Fatal(err)
	}
	batch, err = s.Fetch(t.Context(), "A", 0, 0, 64, false)
	if err == nil && batch.Next < batch.Through {
		var next Fetch
		next, err = s.Fetch(t.Context(), "A", batch.Next, batch.Through, 64, false)
		batch.Messages = append(batch.Messages, next.Messages...)
	}
	if err != nil || len(batch.Messages) != 1 {
		t.Fatal("late result lost", batch, err)
	}
	base = base.Add(31 * 24 * time.Hour)
	if _, err = s.Fetch(t.Context(), "A", 0, 0, 64, false); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = s.DB.QueryRowContext(t.Context(), `SELECT count(*) FROM mailbox.messages`).Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}
func TestMailboxRejectsRemoteOriginsAndWrongIdentity(t *testing.T) {
	for _, origin := range []string{"http://localhost:1234", "ftp://127.0.0.1:1234", "http://example.com:1234", "http://127.0.0.1:1234/path"} {
		if _, err := NewClient(origin, "token", "id"); err == nil {
			t.Fatal(origin)
		}
	}
	s, _, a, _ := fixture(t)
	server := httptest.NewServer(s)
	defer server.Close()
	client, _ := NewClient(server.URL, a, "other-mailbox")
	if _, err := client.Fetch(context.Background(), 0, 0, true); !Is(err, "conflict") {
		t.Fatal("wrong mailbox accepted", err)
	}
}

func TestMailboxHTTPSRequiresTrustedCertificate(t *testing.T) {
	s, _, token, _ := fixture(t)
	server := httptest.NewTLSServer(s)
	defer server.Close()
	client, err := NewClient(server.URL, token, s.CoordID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = client.Fetch(t.Context(), 0, 0, true); err == nil {
		t.Fatal("untrusted certificate accepted")
	}
	client.http = server.Client() // Test-only trust root; production has no bypass.
	identity, err := client.Fetch(t.Context(), 0, 0, true)
	if err != nil || identity.CoreID != "A" {
		t.Fatal(identity.CoreID, err)
	}
}

func TestMailboxConcurrentMessageIDConflict(t *testing.T) {
	s, _, _, _ := fixture(t)
	for i := 0; i < 12; i++ {
		start := make(chan struct{})
		results := make(chan error, 2)
		for _, recipient := range []string{"A", "B"} {
			go func(recipient string) {
				<-start
				e := task(fmt.Sprintf("concurrent-%d", i))
				e.Recipient = recipient
				_, err := s.Send(t.Context(), "A", e)
				results <- err
			}(recipient)
		}
		close(start)
		successes, conflicts := 0, 0
		for j := 0; j < 2; j++ {
			err := <-results
			if err == nil {
				successes++
			} else if Is(err, "conflict") {
				conflicts++
			} else {
				t.Fatal(err)
			}
		}
		if successes != 1 || conflicts != 1 {
			t.Fatal(successes, conflicts)
		}
	}
}

func TestMailboxHTTPErrorContract(t *testing.T) {
	s, data, a, _ := fixture(t)
	server := httptest.NewServer(s)
	defer server.Close()
	bad, _ := NewClient(server.URL, "invalid", s.CoordID)
	if _, err := bad.Fetch(t.Context(), 0, 0, true); !Is(err, "unauthenticated") {
		t.Fatal(err)
	}
	client, _ := NewClient(server.URL, a, s.CoordID)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/fetch", strings.NewReader(`{}`))
	request.Header.Set("Authorization", "Bearer "+a)
	request.Header.Set("X-FreeAgent-Protocol", "other-version")
	s.ServeHTTP(recorder, request)
	if !strings.Contains(recorder.Body.String(), `"version_mismatch"`) {
		t.Fatal("version mismatch not rejected")
	}
	e := task("unknown-recipient")
	e.Recipient = "missing"
	if _, err := client.Send(t.Context(), e); !Is(err, "forbidden") {
		t.Fatal(err)
	}
	e = task("too-large")
	e.Body, _ = json.Marshal(map[string]string{"materials": strings.Repeat("x", MaxInput+1)})
	if _, err := client.Send(t.Context(), e); !Is(err, "too_large") {
		t.Fatal(err)
	}
	if err := RevokeMember(t.Context(), data, "A"); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Fetch(t.Context(), 0, 0, true); !Is(err, "unauthenticated") {
		t.Fatal(err)
	}
}
