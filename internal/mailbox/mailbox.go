// Package mailbox implements the local authenticated mailbox. It knows messages
// and receipts, never Runs, task ownership, budgets or execution permissions.
package mailbox

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/endview/freeagent/internal/postgres"
)

const Version = "freeagent-mailbox-v1"
const MaxMessage = 64 << 10
const MaxInput = 24 << 10
const MaxResult = 16 << 10
const QueueCapacity = 64

var errOwnerBusy = errors.New("mailbox: service already running")

// OwnerBusy probes only the local process lock; it does not open a PG connection.
func OwnerBusy(data string) (bool, error) {
	release, err := lockOwner(filepath.Join(data, "owner.lock"))
	if errors.Is(err, errOwnerBusy) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	release()
	return false, nil
}

type Error struct {
	Code string `json:"code"`
}

func (e *Error) Error() string       { return "mailbox: " + e.Code }
func Is(err error, code string) bool { var e *Error; return errors.As(err, &e) && e.Code == code }
func problem(code string) error      { return &Error{Code: code} }

type Envelope struct {
	MessageID string          `json:"message_id"`
	Sender    string          `json:"sender_core_id,omitempty"`
	Recipient string          `json:"recipient_core_id"`
	Kind      string          `json:"kind"`
	Body      json.RawMessage `json:"body"`
	Sequence  int64           `json:"sequence,omitempty"`
}
type Receipt struct {
	MessageID   string    `json:"message_id"`
	Sender      string    `json:"sender_core_id"`
	Recipient   string    `json:"recipient_core_id"`
	Fingerprint string    `json:"fingerprint"`
	State       string    `json:"state"`
	Sequence    int64     `json:"sequence"`
	CreatedAt   time.Time `json:"created_at"`
}
type Member struct {
	CoreID      string `json:"core_id"`
	ModelSource string `json:"model_source"`
}
type Fetch struct {
	CoreID   string     `json:"core_id"`
	CoordID  string     `json:"coord_id"`
	Messages []Envelope `json:"messages"`
	Receipts []Receipt  `json:"receipts"`
	Members  []Member   `json:"members"`
	Next     int64      `json:"next"`
	Through  int64      `json:"through"`
}
type Discovery struct {
	CoordID    string `json:"coord_id"`
	Origin     string `json:"origin"`
	Generation string `json:"generation"`
}
type Store struct {
	DB      *sql.DB
	CoordID string
	Now     func() time.Time
	release func() error
}

const schema = `CREATE SCHEMA mailbox;
CREATE TABLE mailbox.identity(id text PRIMARY KEY);
CREATE TABLE mailbox.members(core_id text PRIMARY KEY, token_hash text UNIQUE NOT NULL, revoked boolean NOT NULL DEFAULT false, model_source text NOT NULL);
CREATE TABLE mailbox.messages(seq bigserial UNIQUE NOT NULL, sender text NOT NULL, message_id text NOT NULL, recipient text NOT NULL, kind text NOT NULL,
 fingerprint text NOT NULL, body text, state text NOT NULL DEFAULT 'pending', created_at timestamptz NOT NULL, PRIMARY KEY(sender,message_id));
CREATE INDEX mailbox_recipient ON mailbox.messages(recipient,seq);
CREATE INDEX mailbox_expiry ON mailbox.messages(created_at);
`

func Init(ctx context.Context, data string) (string, error) {
	if entries, err := os.ReadDir(data); err == nil && len(entries) > 0 {
		return "", errors.New("mailbox: initialization requires a new empty directory")
	}
	if err := os.MkdirAll(data, 0700); err != nil {
		return "", err
	}
	c, admin, release, err := postgres.Bootstrap(ctx, data)
	if err != nil {
		return "", err
	}
	defer release()
	defer admin.Close()
	tx, err := admin.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, schema); err != nil {
		return "", err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO mailbox.identity VALUES($1)`, c.CoreID); err != nil {
		return "", err
	}
	manager := c
	manager.User = "mm_" + postgres.ID()
	manager.Password = postgres.ID() + postgres.ID()
	if _, err = tx.ExecContext(ctx, `CREATE ROLE `+manager.User+` LOGIN PASSWORD '`+manager.Password+`' NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT;
 GRANT CONNECT ON DATABASE `+manager.Database+` TO `+manager.User+`;
 GRANT USAGE ON SCHEMA mailbox TO `+manager.User+`,`+c.User+`;
 GRANT SELECT ON mailbox.identity TO `+manager.User+`,`+c.User+`;
 GRANT SELECT,INSERT,UPDATE ON mailbox.members TO `+manager.User+`;
 GRANT SELECT ON mailbox.members TO `+c.User+`;
 GRANT SELECT,INSERT,UPDATE,DELETE ON mailbox.messages TO `+c.User+`;
 GRANT USAGE,SELECT ON SEQUENCE mailbox.messages_seq_seq TO `+c.User); err != nil {
		return "", err
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	manager.Bin = ""
	if err = postgres.Write(filepath.Join(data, "members-admin.json"), manager); err != nil {
		return "", err
	}
	return c.CoreID, nil
}

func Open(ctx context.Context, data string) (*Store, error) {
	unlock, err := lockOwner(filepath.Join(data, "owner.lock"))
	if err != nil {
		return nil, err
	}
	c, release, err := postgres.AcquireOwner(ctx, data)
	if err != nil {
		unlock()
		return nil, err
	}
	db, err := postgres.SQL(c, "", false)
	if err != nil {
		release()
		unlock()
		return nil, err
	}
	s := &Store{DB: db, CoordID: c.CoreID, Now: time.Now, release: func() error { err := release(); unlock(); return err }}
	var id string
	if err = db.QueryRowContext(ctx, `SELECT id FROM mailbox.identity`).Scan(&id); err != nil || id != c.CoreID {
		s.Close()
		return nil, errors.New("mailbox: identity mismatch")
	}
	return s, nil
}
func (s *Store) Close() error { return errors.Join(s.DB.Close(), s.release()) }
func Digest(b []byte) string  { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }

// RegisterMember is a local-only database operation. Callers persist the token
// in the instance Key file first, and can repeat this operation after a crash.
func RegisterMember(ctx context.Context, data, core, token, source string, revoked bool) error {
	if core == "" || len(token) < 32 {
		return problem("forbidden")
	}
	if source != "local" && source != "official" && source != "relay" {
		return problem("forbidden")
	}
	_, release, err := postgres.Acquire(ctx, data)
	if err != nil {
		return err
	}
	defer release()
	c, err := postgres.Read(filepath.Join(data, "members-admin.json"))
	if err != nil {
		return err
	}
	db, err := postgres.SQL(c, "", false)
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.ExecContext(ctx, `INSERT INTO mailbox.members(core_id,token_hash,model_source,revoked) VALUES($1,$2,$3,$4)
 ON CONFLICT(core_id) DO UPDATE SET token_hash=excluded.token_hash,model_source=excluded.model_source,revoked=excluded.revoked`, core, Digest([]byte(token)), source, revoked)
	return err
}

func RevokeMember(ctx context.Context, data, core string) error {
	_, release, err := postgres.Acquire(ctx, data)
	if err != nil {
		return err
	}
	defer release()
	c, err := postgres.Read(filepath.Join(data, "members-admin.json"))
	if err != nil {
		return err
	}
	db, err := postgres.SQL(c, "", false)
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.ExecContext(ctx, `UPDATE mailbox.members SET revoked=true WHERE core_id=$1`, core)
	return err
}

// Local management can distinguish an already saved replacement credential
// from the revoked one, without introducing a network issuance handshake.
func MemberCredentialStatus(ctx context.Context, data, core string) (hash string, revoked bool, err error) {
	_, release, err := postgres.Acquire(ctx, data)
	if err != nil {
		return "", false, err
	}
	defer release()
	c, err := postgres.Read(filepath.Join(data, "members-admin.json"))
	if err != nil {
		return "", false, err
	}
	db, err := postgres.SQL(c, "", false)
	if err != nil {
		return "", false, err
	}
	defer db.Close()
	err = db.QueryRowContext(ctx, `SELECT token_hash,revoked FROM mailbox.members WHERE core_id=$1`, core).Scan(&hash, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return
}

func (s *Store) Maintain(ctx context.Context) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = cleanup(ctx, tx, s.Now()); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) authenticate(ctx context.Context, token string) (string, error) {
	var core string
	if len(token) < 32 {
		return "", problem("unauthenticated")
	}
	err := s.DB.QueryRowContext(ctx, `SELECT core_id FROM mailbox.members WHERE token_hash=$1 AND NOT revoked`, Digest([]byte(token))).Scan(&core)
	if errors.Is(err, sql.ErrNoRows) {
		return "", problem("unauthenticated")
	}
	return core, err
}
func (s *Store) Authenticate(ctx context.Context, token string) (string, error) {
	return s.authenticate(ctx, token)
}
func validID(v string) bool { return v != "" && len(v) <= 128 && !strings.ContainsAny(v, "\x00\r\n/") }
func validate(e Envelope) error {
	if !validID(e.MessageID) || !validID(e.Recipient) {
		return problem("forbidden")
	}
	switch e.Kind {
	case "task", "cancel", "status", "result":
	default:
		return problem("forbidden")
	}
	raw, err := json.Marshal(e)
	if err != nil || len(raw) > MaxMessage || !json.Valid(e.Body) {
		return problem("too_large")
	}
	if e.Kind == "result" && len(e.Body) > MaxResult {
		return problem("too_large")
	}
	if e.Kind == "task" {
		if err := CheckTaskAudience(e.Body); err != nil {
			return err
		}
		var in struct {
			Instructions string `json:"instructions"`
			Materials    string `json:"materials"`
		}
		if json.Unmarshal(e.Body, &in) != nil || len(in.Instructions)+len(in.Materials) > MaxInput {
			return problem("too_large")
		}
	}
	return nil
}

// V1 has no authenticated per-member address. Never drop an explicit
// recipient and deliver their materials to the default assistant.
func CheckTaskAudience(raw json.RawMessage) error {
	var body map[string]json.RawMessage
	if json.Unmarshal(raw, &body) != nil {
		return problem("forbidden")
	}
	for key, value := range body {
		switch strings.ToLower(key) {
		case "agent_id", "target_agent_id", "target_agent", "member_id":
			var id string
			if json.Unmarshal(value, &id) != nil || id != "default" {
				return problem("version_mismatch")
			}
		}
	}
	return nil
}

const receiptColumns = `message_id,sender,recipient,fingerprint,state,seq,created_at`

func scanReceipt(row interface{ Scan(...any) error }) (Receipt, error) {
	var r Receipt
	err := row.Scan(&r.MessageID, &r.Sender, &r.Recipient, &r.Fingerprint, &r.State, &r.Sequence, &r.CreatedAt)
	return r, err
}
func cleanup(ctx context.Context, tx *sql.Tx, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM mailbox.messages WHERE created_at<$1`, now.Add(-30*24*time.Hour)); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE mailbox.messages SET body=NULL,state='expired' WHERE state='pending' AND created_at<=$1`, now.Add(-7*24*time.Hour))
	return err
}
func (s *Store) Send(ctx context.Context, core string, e Envelope) (Receipt, error) {
	e.Sender = core
	e.Sequence = 0
	if err := validate(e); err != nil {
		return Receipt{}, err
	}
	fingerprint := Digest(append([]byte(e.Recipient+"\x00"+e.Kind+"\x00"), e.Body...))
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Receipt{}, err
	}
	defer tx.Rollback()
	var target string
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, e.Recipient); err != nil {
		return Receipt{}, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT core_id FROM mailbox.members WHERE core_id=$1 AND NOT revoked`, e.Recipient).Scan(&target); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = problem("forbidden")
		}
		return Receipt{}, err
	}
	if err = cleanup(ctx, tx, s.Now()); err != nil {
		return Receipt{}, err
	}
	r, err := scanReceipt(tx.QueryRowContext(ctx, `SELECT `+receiptColumns+` FROM mailbox.messages WHERE sender=$1 AND message_id=$2`, core, e.MessageID))
	if err == nil {
		if r.Fingerprint != fingerprint {
			return Receipt{}, problem("conflict")
		}
		return r, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Receipt{}, err
	}
	var count int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM mailbox.messages WHERE recipient=$1 AND state='pending'`, e.Recipient).Scan(&count); err != nil {
		return Receipt{}, err
	}
	limit := QueueCapacity - 1
	if e.Kind == "cancel" {
		limit = QueueCapacity
	}
	if count >= limit {
		return Receipt{}, problem("queue_full")
	}
	r, err = scanReceipt(tx.QueryRowContext(ctx, `INSERT INTO mailbox.messages(sender,message_id,recipient,kind,fingerprint,body,created_at) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(sender,message_id) DO NOTHING RETURNING `+receiptColumns, core, e.MessageID, e.Recipient, e.Kind, fingerprint, string(e.Body), s.Now()))
	if errors.Is(err, sql.ErrNoRows) {
		// Different recipients hold different capacity locks. Resolve their
		// concurrent use of one sender/message ID as a protocol conflict.
		r, err = scanReceipt(tx.QueryRowContext(ctx, `SELECT `+receiptColumns+` FROM mailbox.messages WHERE sender=$1 AND message_id=$2`, core, e.MessageID))
		if err == nil && r.Fingerprint != fingerprint {
			return Receipt{}, problem("conflict")
		}
	}
	if err != nil {
		return Receipt{}, err
	}
	return r, tx.Commit()
}
func (s *Store) Fetch(ctx context.Context, core string, after, through int64, limit int, identityOnly bool) (Fetch, error) {
	out := Fetch{CoreID: core, CoordID: s.CoordID, Messages: []Envelope{}, Receipts: []Receipt{}, Members: []Member{}}
	if identityOnly {
		return out, nil
	}
	if limit < 1 || limit > 64 {
		limit = 32
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err = cleanup(ctx, tx, s.Now()); err != nil {
		return out, err
	}
	if through == 0 {
		if err = tx.QueryRowContext(ctx, `SELECT coalesce(max(seq),0) FROM mailbox.messages WHERE recipient=$1 OR sender=$1`, core).Scan(&through); err != nil {
			return out, err
		}
	}
	out.Through = through
	rows, err := tx.QueryContext(ctx, `SELECT `+receiptColumns+`,kind,body FROM mailbox.messages WHERE ((recipient=$1 AND state='pending') OR sender=$1) AND seq>$2 AND seq<=$3 ORDER BY seq LIMIT $4`, core, after, through, limit)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var receipt Receipt
		var kind string
		var body sql.NullString
		if err = rows.Scan(&receipt.MessageID, &receipt.Sender, &receipt.Recipient, &receipt.Fingerprint, &receipt.State, &receipt.Sequence, &receipt.CreatedAt, &kind, &body); err != nil {
			rows.Close()
			return out, err
		}
		if receipt.Recipient == core && receipt.State == "pending" && body.Valid {
			out.Messages = append(out.Messages, Envelope{MessageID: receipt.MessageID, Sender: receipt.Sender, Recipient: core, Kind: kind, Body: json.RawMessage(body.String), Sequence: receipt.Sequence})
		}
		if receipt.Sender == core {
			out.Receipts = append(out.Receipts, receipt)
		}
		out.Next = receipt.Sequence
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return out, err
	}
	rows, err = tx.QueryContext(ctx, `SELECT core_id,model_source FROM mailbox.members WHERE NOT revoked ORDER BY core_id`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var m Member
		if err = rows.Scan(&m.CoreID, &m.ModelSource); err != nil {
			rows.Close()
			return out, err
		}
		out.Members = append(out.Members, m)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return out, err
	}
	return out, tx.Commit()
}
func (s *Store) Ack(ctx context.Context, core, sender, message string) (Receipt, error) {
	r, err := scanReceipt(s.DB.QueryRowContext(ctx, `UPDATE mailbox.messages SET state='acknowledged',body=NULL WHERE sender=$1 AND message_id=$2 AND recipient=$3 RETURNING `+receiptColumns, sender, message, core))
	if errors.Is(err, sql.ErrNoRows) {
		return r, problem("forbidden")
	}
	return r, err
}

func (s *Store) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	respond := func(value any, err error) {
		if err != nil {
			var e *Error
			if !errors.As(err, &e) {
				http.Error(w, `{"code":"unavailable"}`, 503)
				return
			}
			status := 400
			if e.Code == "unauthenticated" {
				status = 401
			}
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(e)
			return
		}
		_ = json.NewEncoder(w).Encode(value)
	}
	if r.Method != "POST" {
		http.NotFound(w, r)
		return
	}
	if r.Header.Get("X-FreeAgent-Protocol") != Version {
		respond(nil, problem("version_mismatch"))
		return
	}
	core, err := s.authenticate(r.Context(), strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if err != nil {
		respond(nil, err)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, MaxMessage+1))
	if err != nil || len(raw) > MaxMessage {
		respond(nil, problem("too_large"))
		return
	}
	switch r.URL.Path {
	case "/send":
		var e Envelope
		if json.Unmarshal(raw, &e) != nil {
			respond(nil, problem("forbidden"))
			return
		}
		value, err := s.Send(r.Context(), core, e)
		respond(value, err)
	case "/fetch":
		var in struct {
			After        int64 `json:"after"`
			Through      int64 `json:"through"`
			Limit        int   `json:"limit"`
			IdentityOnly bool  `json:"identity_only"`
		}
		if json.Unmarshal(raw, &in) != nil {
			respond(nil, problem("forbidden"))
			return
		}
		value, err := s.Fetch(r.Context(), core, in.After, in.Through, in.Limit, in.IdentityOnly)
		respond(value, err)
	case "/ack":
		var in struct {
			Sender    string `json:"sender"`
			MessageID string `json:"message_id"`
		}
		if json.Unmarshal(raw, &in) != nil {
			respond(nil, problem("forbidden"))
			return
		}
		value, err := s.Ack(r.Context(), core, in.Sender, in.MessageID)
		respond(value, err)
	default:
		http.NotFound(w, r)
	}
}

type Client struct {
	origin, token, coord string
	http                 *http.Client
}

func NewClient(origin, token, coord string) (*Client, error) {
	u, err := url.Parse(origin)
	if err != nil || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Hostname() == "" {
		return nil, errors.New("mailbox: HTTPS or numeric loopback HTTP origin required")
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "https" && (u.Scheme != "http" || ip == nil || !ip.IsLoopback() || u.Port() == "") {
		return nil, errors.New("mailbox: numeric loopback HTTP origin required")
	}
	return &Client{origin: origin, token: token, coord: coord, http: &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (c *Client) call(ctx context.Context, path string, input, output any) error {
	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, "POST", c.origin+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	request.Header.Set("X-FreeAgent-Protocol", Version)
	if path == "/coordination" {
		request.Header.Set("X-FreeAgent-Coord-Protocol", "freeagent-coordination-v1")
		if len(raw) > 512<<10 {
			request.Header.Set("X-FreeAgent-Long-Reply", "1")
		}
	}
	response, err := c.http.Do(request)
	if err != nil {
		return errors.New("mailbox: service unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		var e Error
		if json.NewDecoder(io.LimitReader(response.Body, 1024)).Decode(&e) == nil && e.Code != "" {
			return &e
		}
		return fmt.Errorf("mailbox: transport status %d", response.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(response.Body, 5<<20)).Decode(output)
}
func (c *Client) Fetch(ctx context.Context, after, through int64, identityOnly bool) (Fetch, error) {
	var out Fetch
	err := c.call(ctx, "/fetch", map[string]any{"after": after, "through": through, "identity_only": identityOnly}, &out)
	if err == nil && out.CoordID != c.coord {
		err = problem("conflict")
	}
	return out, err
}
func (c *Client) Send(ctx context.Context, e Envelope) (Receipt, error) {
	var out Receipt
	err := c.call(ctx, "/send", e, &out)
	return out, err
}
func (c *Client) Ack(ctx context.Context, e Envelope) (Receipt, error) {
	var out Receipt
	err := c.call(ctx, "/ack", map[string]string{"sender": e.Sender, "message_id": e.MessageID}, &out)
	return out, err
}

func (c *Client) Coordinate(ctx context.Context, input, output any) error {
	return c.call(ctx, "/coordination", input, output)
}
