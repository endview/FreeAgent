// Package coord owns published documents, scheduler assignments and rooms.
// Mailbox delivery receipts remain transport facts; Core Runs stay private.
package coord

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/endview/freeagent/internal/mailbox"
	"github.com/endview/freeagent/internal/postgres"
	"github.com/endview/freeagent/internal/roomimage"
)

const Version = "freeagent-coordination-v1"

type Command struct {
	ContextBudget  int             `json:"context_budget,omitempty"`
	Usage          *ContextUsage   `json:"context_usage,omitempty"`
	Image          []byte          `json:"image,omitempty"`
	Answer         []byte          `json:"answer,omitempty"`
	Library        bool            `json:"library,omitempty"`
	Document       *DocumentIntent `json:"document,omitempty"`
	Defaults       *ReplyDefaults  `json:"defaults,omitempty"`
	Assistants     []Assistant     `json:"assistants,omitempty"`
	Recipients     []Recipient     `json:"recipients,omitempty"`
	NamesRevision  int64           `json:"names_revision,omitempty"`
	AvatarRevision int64           `json:"avatar_revision,omitempty"`
	Upload         *MaterialInput  `json:"upload,omitempty"`
	MaterialID     string          `json:"material_id,omitempty"`
	UseRoomTools   bool            `json:"use_room_tools,omitempty"`
	UsedTools      []string        `json:"used_tools,omitempty"`
	roomPost       *Post
	Action         string          `json:"action"`
	ID             string          `json:"id,omitempty"`
	Revision       int64           `json:"revision"`
	Title          string          `json:"title,omitempty"`
	Text           string          `json:"text,omitempty"`
	Members        []string        `json:"members,omitempty"`
	Target         string          `json:"target,omitempty"`
	Targets        []string        `json:"targets,omitempty"`
	Parent         string          `json:"parent,omitempty"`
	Dependencies   []string        `json:"dependencies,omitempty"`
	Instructions   string          `json:"instructions,omitempty"`
	Materials      string          `json:"materials,omitempty"`
	ConversationID string          `json:"conversation_id,omitempty"`
	State          string          `json:"state,omitempty"`
	Hash           string          `json:"hash,omitempty"`
	Tool           string          `json:"tool,omitempty"`
	Arguments      json.RawMessage `json:"arguments,omitempty"`
	Result         json.RawMessage `json:"result,omitempty"`
	Enabled        bool            `json:"enabled"`
	After          int64           `json:"after,omitempty"`
}
type Record struct {
	ID       string          `json:"id"`
	Kind     string          `json:"kind"`
	Owner    string          `json:"owner"`
	Revision int64           `json:"revision"`
	Sequence int64           `json:"sequence"`
	Body     json.RawMessage `json:"body"`
}
type Document struct {
	Title   string   `json:"title"`
	Text    string   `json:"text"`
	Members []string `json:"members"`
	Revoked bool     `json:"revoked"`
}
type Job struct {
	Cancel          bool            `json:"cancel_requested,omitempty"`
	InputHash       string          `json:"input_hash"`
	Target          string          `json:"target"`
	RequestedTarget string          `json:"requested_target"`
	Dependencies    []string        `json:"dependencies"`
	Instructions    string          `json:"instructions"`
	Materials       string          `json:"materials"`
	ConversationID  string          `json:"conversation_id"`
	State           string          `json:"state"`
	MessageID       string          `json:"message_id"`
	Result          json.RawMessage `json:"result,omitempty"`
}
type Room struct {
	Defaults       ReplyDefaults     `json:"defaults,omitzero"`
	Assistants     []Assistant       `json:"assistants,omitempty"`
	MemberAvatars  map[string]string `json:"member_avatars,omitempty"`
	AvatarRevision int64             `json:"avatar_revision,omitempty"`
	MemberNames    map[string]string `json:"member_names,omitempty"`
	NamesRevision  int64             `json:"names_revision,omitempty"`
	Title          string            `json:"title"`
	Members        []string          `json:"members"`
	Paused         bool              `json:"paused"`
	Group          bool              `json:"group,omitempty"`
	Web            bool              `json:"web,omitempty"`
}
type Post struct {
	Usage        *ContextUsage   `json:"context_usage,omitempty"`
	Image        *roomimage.Info `json:"image,omitempty"`
	AnswerBytes  int             `json:"answer_bytes,omitempty"`
	Library      bool            `json:"library,omitempty"`
	Document     *DocumentIntent `json:"document,omitempty"`
	ReviewHash   string          `json:"review_hash,omitempty"`
	Recipients   []Recipient     `json:"recipients,omitempty"`
	Author       *Assistant      `json:"assistant,omitempty"`
	PublicOrigin bool            `json:"public_origin,omitempty"`
	Material     *MaterialRef    `json:"material,omitempty"`
	UseTools     bool            `json:"use_tools,omitempty"`
	RoomRevision int64           `json:"room_revision,omitempty"`
	UsedTools    []string        `json:"used_tools,omitempty"`
	Room         string          `json:"room"`
	Root         string          `json:"root"`
	Parent       string          `json:"parent"`
	Text         string          `json:"text"`
	Targets      []string        `json:"targets"`
	Depth        int             `json:"depth"`
	Kind         string          `json:"kind"`
}
type Write struct {
	Target    string          `json:"target"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	State     string          `json:"state"`
	Preview   string          `json:"preview"`
	Hash      string          `json:"hash"`
	Result    json.RawMessage `json:"result,omitempty"`
}
type Profile struct {
	Enabled bool      `json:"enabled"`
	Seen    time.Time `json:"seen"`
}
type Server struct{ Mailbox *mailbox.Store }

func encode(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
func jsonNumber(n int64) string    { return strconv.FormatInt(n, 10) }
func equalJSON(a, b []byte) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}
func validID(s string) bool { return s != "" && len(s) <= 128 && !strings.ContainsAny(s, "/\x00\r\n") }
func member(core, owner string, members []string) bool {
	if core == owner {
		return true
	}
	for _, m := range members {
		if m == core {
			return true
		}
	}
	return false
}
func fail(code string) error { return &mailbox.Error{Code: code} }

// Install runs only under the mailbox Owner lock, via local init/upgrade.
func Install(ctx context.Context, data string) error {
	runtime, err := postgres.Read(filepath.Join(data, postgres.ConfigFile))
	if err != nil {
		return err
	}
	adminFile := filepath.Join(data, "postgres-maintenance.json")
	if !runtime.Managed {
		adminFile = os.Getenv(postgres.ServiceFileEnv)
	}
	admin, err := postgres.Read(adminFile)
	if err != nil {
		return err
	}
	admin.Database = runtime.Database
	db, err := postgres.SQL(admin, "", false)
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS collaboration;
 CREATE TABLE IF NOT EXISTS collaboration.records(id text PRIMARY KEY,kind text NOT NULL,owner text NOT NULL,revision bigint NOT NULL,body jsonb NOT NULL,seq bigserial UNIQUE NOT NULL);
 CREATE INDEX IF NOT EXISTS collaboration_kind ON collaboration.records(kind,owner);
 GRANT USAGE ON SCHEMA collaboration TO `+runtime.User+`;
 GRANT SELECT,INSERT,UPDATE ON collaboration.records TO `+runtime.User+`;
 GRANT USAGE,SELECT ON ALL SEQUENCES IN SCHEMA collaboration TO `+runtime.User)
	return err
}
func load(ctx context.Context, tx *sql.Tx, id string) (Record, error) {
	var r Record
	err := tx.QueryRowContext(ctx, `SELECT id,kind,owner,revision,body,seq FROM collaboration.records WHERE id=$1 FOR UPDATE`, id).Scan(&r.ID, &r.Kind, &r.Owner, &r.Revision, &r.Body, &r.Sequence)
	return r, err
}
func save(ctx context.Context, tx *sql.Tx, r *Record, body any) error {
	r.Revision++
	r.Body = encode(body)
	return tx.QueryRowContext(ctx, `INSERT INTO collaboration.records(id,kind,owner,revision,body) VALUES($1,$2,$3,$4,$5) ON CONFLICT(id) DO UPDATE SET revision=excluded.revision,body=excluded.body RETURNING seq`, r.ID, r.Kind, r.Owner, r.Revision, string(r.Body)).Scan(&r.Sequence)
}
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	var result any
	var err error
	if r.Method != "POST" || r.Header.Get("X-FreeAgent-Protocol") != mailbox.Version || r.Header.Get("X-FreeAgent-Coord-Protocol") != Version {
		err = fail("version_mismatch")
	} else {
		var core string
		core, err = s.Mailbox.Authenticate(r.Context(), strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if err == nil {
			var c Command
			limit := int64(512 << 10)
			if r.Header.Get("X-FreeAgent-Long-Reply") == "1" {
				limit = 12 << 20
			}
			raw, e := io.ReadAll(io.LimitReader(r.Body, limit+1))
			if e != nil || int64(len(raw)) > limit {
				err = fail("too_large")
			} else if json.Unmarshal(raw, &c) != nil {
				err = fail("forbidden")
			} else if len(c.Image) > 0 && (c.Action != "group.assistant.reply" || len(c.Answer) > 0 || len(c.Image) > roomimage.MaxBytes) {
				err = fail("invalid_message")
			} else if len(raw) > 512<<10 && ((c.Action != "group.assistant.reply" && c.Action != "post.append") || len(raw)-((len(c.Answer)+len(c.Image)+2)/3)*4 > 512<<10) {
				err = fail("too_large")
			} else {
				result, err = s.Command(r.Context(), core, c)
			}
		}
	}
	if err != nil {
		var business *mailbox.Error
		if !errors.As(err, &business) {
			business = &mailbox.Error{Code: "unavailable"}
		}
		w.WriteHeader(400)
		_ = json.NewEncoder(w).Encode(business)
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}
func (s *Server) Command(ctx context.Context, core string, c Command) (any, error) {
	tx, err := s.Mailbox.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// One lock orders shared state changes and makes membership/revision checks atomic.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(45920311)`); err != nil {
		return nil, err
	}
	commit := func(v any) (any, error) { return v, tx.Commit() }
	if strings.HasPrefix(c.Action, "group.") {
		state, next, err := s.groupCommand(ctx, tx, core, c)
		if err != nil {
			return nil, err
		}
		if next == nil {
			return commit(state)
		}
		// Carry the checked audience and room into the existing post operation
		// without releasing the lock between authorization and read/write.
		c = *next
	}
	if c.Action == "profile.set" {
		r := Record{ID: "profile-" + core, Kind: "profile", Owner: core}
		if old, e := load(ctx, tx, r.ID); e == nil {
			r = old
		} else if !errors.Is(e, sql.ErrNoRows) {
			return nil, e
		}
		err = save(ctx, tx, &r, Profile{c.Enabled, time.Now().UTC()})
		if err != nil {
			return nil, err
		}
		return commit(r)
	}
	if strings.HasSuffix(c.Action, ".list") || c.Action == "post.list" {
		kind := strings.TrimSuffix(c.Action, ".list")
		if kind != "document" && kind != "job" && kind != "room" && kind != "post" && kind != "write" {
			return nil, fail("forbidden")
		}
		if kind == "post" {
			room, e := load(ctx, tx, c.ID)
			if e != nil {
				return nil, e
			}
			var v Room
			_ = json.Unmarshal(room.Body, &v)
			if room.Kind != "room" || !member(core, room.Owner, v.Members) {
				return nil, fail("forbidden")
			}
		}
		rows, e := tx.QueryContext(ctx, `SELECT id,kind,owner,revision,body,seq FROM collaboration.records WHERE kind=$1 AND seq>$2 AND
 (($1='post' AND body->>'room'=$4) OR ($1<>'post' AND (owner=$3 OR ($1 IN ('document','room') AND body->'members' ? $3) OR ($1='write' AND body->>'target'=$3)))) ORDER BY seq LIMIT 500`, kind, c.After, core, c.ID)
		if e != nil {
			return nil, e
		}
		out := []Record{}
		for rows.Next() {
			var r Record
			if e = rows.Scan(&r.ID, &r.Kind, &r.Owner, &r.Revision, &r.Body, &r.Sequence); e != nil {
				rows.Close()
				return nil, e
			}
			allowed := r.Owner == core
			switch kind {
			case "document":
				var v Document
				_ = json.Unmarshal(r.Body, &v)
				allowed = !v.Revoked && member(core, r.Owner, v.Members)
			case "room":
				var v Room
				_ = json.Unmarshal(r.Body, &v)
				allowed = member(core, r.Owner, v.Members)
			case "post":
				var v Post
				_ = json.Unmarshal(r.Body, &v)
				allowed = v.Room == c.ID
			case "write":
				var v Write
				_ = json.Unmarshal(r.Body, &v)
				allowed = allowed || v.Target == core
			}
			if allowed {
				out = append(out, r)
			}
		}
		e = errors.Join(rows.Err(), rows.Close())
		if e != nil {
			return nil, e
		}
		return commit(out)
	}
	if !validID(c.ID) || len(c.ID) > 96 || len(c.Title) > 1024 {
		return nil, fail("forbidden")
	}
	r, err := load(ctx, tx, c.ID)
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if !exists {
		r = Record{ID: c.ID, Owner: core}
	}
	switch c.Action {
	case "document.publish", "document.revoke", "document.read":
		var v Document
		if exists {
			if r.Kind != "document" {
				return nil, fail("conflict")
			}
			_ = json.Unmarshal(r.Body, &v)
		}
		if c.Action == "document.read" {
			if !exists || v.Revoked || !member(core, r.Owner, v.Members) {
				return nil, fail("forbidden")
			}
			if c.Revision > 0 && c.Revision != r.Revision {
				var historical Record
				historical, err = load(ctx, tx, c.ID+"-v"+jsonNumber(c.Revision))
				if err != nil {
					return nil, err
				}
				r = historical
				var historicalDocument Document
				_ = json.Unmarshal(r.Body, &historicalDocument)
				if !member(core, r.Owner, historicalDocument.Members) {
					return nil, fail("forbidden")
				}
			}
			return commit(r)
		}
		if r.Owner != core {
			return nil, fail("forbidden")
		}
		if r.Revision != c.Revision {
			return nil, fail("stale_revision")
		}
		if c.Action == "document.revoke" {
			v.Revoked = true
		} else {
			if len(c.Text) > 256<<10 || len(c.Members) > 64 {
				return nil, fail("too_large")
			}
			v = Document{Title: c.Title, Text: c.Text, Members: c.Members}
		}
		r.Kind = "document"
		if err = save(ctx, tx, &r, v); err != nil {
			return nil, err
		}
		history := r
		history.ID = r.ID + "-v" + jsonNumber(r.Revision)
		history.Kind = "document_version"
		history.Revision = 0
		if err = save(ctx, tx, &history, v); err != nil {
			return nil, err
		}
		return commit(r)
	case "job.create":
		if c.Target == core {
			return nil, fail("forbidden")
		}
		input := Job{RequestedTarget: c.Target, Dependencies: c.Dependencies, Instructions: c.Instructions, Materials: c.Materials, ConversationID: c.ConversationID, State: "queued"}
		input.InputHash = mailbox.Digest(encode(c))
		if exists {
			var old Job
			_ = json.Unmarshal(r.Body, &old)
			if r.Kind != "job" || r.Owner != core || old.InputHash != input.InputHash {
				return nil, fail("conflict")
			}
			return commit(r)
		}
		if c.Instructions == "" || len(c.Instructions)+len(c.Materials) > mailbox.MaxInput || len(c.Dependencies) > 32 {
			return nil, fail("too_large")
		}
		for _, id := range c.Dependencies {
			dep, e := load(ctx, tx, id)
			if e != nil || dep.Kind != "job" || dep.Owner != core {
				return nil, fail("forbidden")
			}
		}
		r.Kind = "job"
		if err = save(ctx, tx, &r, input); err != nil {
			return nil, err
		}
		return commit(r)
	case "job.cancel":
		if !exists || r.Kind != "job" || r.Owner != core {
			return nil, fail("forbidden")
		}
		var v Job
		_ = json.Unmarshal(r.Body, &v)
		if v.Cancel || v.State == "completed" || v.State == "failed" || v.State == "abandoned" {
			return commit(r)
		}
		if c.Revision != r.Revision {
			return nil, fail("stale_revision")
		}
		v.Cancel = true
		if v.Target == "" {
			v.State = "abandoned"
		}
		if err = save(ctx, tx, &r, v); err != nil {
			return nil, err
		}
		return commit(r)
	case "job.report":
		if !exists || r.Kind != "job" || r.Owner != core {
			return nil, fail("forbidden")
		}
		var v Job
		_ = json.Unmarshal(r.Body, &v)
		if c.State != "completed" && c.State != "failed" && c.State != "abandoned" {
			return nil, fail("forbidden")
		}
		if len(c.Result) > mailbox.MaxResult {
			return nil, fail("too_large")
		}
		if len(v.Result) > 0 {
			if string(v.Result) != string(c.Result) {
				return nil, fail("conflict")
			}
			return commit(r)
		}
		v.State, v.Result = c.State, c.Result
		if err = save(ctx, tx, &r, v); err != nil {
			return nil, err
		}
		return commit(r)
	case "room.save", "room.pause":
		var v Room
		if c.ID == s.groupRoomID() && (c.Action == "room.save" || !exists) {
			return nil, fail("forbidden")
		}
		if exists {
			if r.Kind != "room" || r.Owner != core {
				return nil, fail("forbidden")
			}
			_ = json.Unmarshal(r.Body, &v)
		}
		if r.Revision != c.Revision {
			return nil, fail("stale_revision")
		}
		if c.Action == "room.pause" {
			v.Paused = c.Enabled
		} else {
			if len(c.Members) > 32 {
				return nil, fail("too_large")
			}
			v.Title, v.Members = c.Title, c.Members
		}
		r.Kind = "room"
		if err = save(ctx, tx, &r, v); err != nil {
			return nil, err
		}
		return commit(r)
	case "post.append":
		room, e := load(ctx, tx, c.Target)
		if e != nil {
			return nil, e
		}
		var v Room
		_ = json.Unmarshal(room.Body, &v)
		if room.Kind != "room" || !member(core, room.Owner, v.Members) {
			return nil, fail("forbidden")
		}
		assistantReply := c.Parent != "" && c.roomPost != nil && c.roomPost.Author != nil
		coreReply := v.Group && c.Parent != "" && len(c.Answer) > 16<<10
		if len(c.Answer) > 0 {
			if !coreReply || c.Text != "" {
				return nil, fail("invalid_message")
			}
			c.Text = string(c.Answer)
		}
		if len(c.Text) > MaxAnswerBytes || (!assistantReply && !coreReply && len(c.Text) > MaxMaterialBytes) || c.Parent == "" && len(c.Text) > 16<<10 || len(c.Targets) > 32 {
			return nil, fail("too_large")
		}
		for _, target := range c.Targets {
			if !member(target, room.Owner, v.Members) {
				return nil, fail("forbidden")
			}
		}
		p := Post{Room: room.ID, Root: c.ID, Text: c.Text, Targets: c.Targets, Kind: "human"}
		if c.roomPost != nil {
			p.Image = c.roomPost.Image
			p.Document = c.roomPost.Document
			p.Library = c.roomPost.Library
			p.ReviewHash = c.roomPost.ReviewHash
			p.UsedTools = c.roomPost.UsedTools
			p.Recipients, p.PublicOrigin, p.Author = c.roomPost.Recipients, c.roomPost.PublicOrigin, c.roomPost.Author
			p.Material, p.UseTools, p.RoomRevision = c.roomPost.Material, c.roomPost.UseTools, c.roomPost.RoomRevision
		}
		if c.Parent != "" {
			parent, e := load(ctx, tx, c.Parent)
			if e != nil || parent.Kind != "post" {
				return nil, fail("forbidden")
			}
			var prior Post
			_ = json.Unmarshal(parent.Body, &prior)
			if prior.Room != room.ID {
				return nil, fail("forbidden")
			}
			if v.Group && len(c.Targets) != 0 {
				p.RoomRevision = room.Revision
			}
			if len(c.Text) > 16<<10 {
				if coreReply && (!memberTarget(prior.Targets, core) || prior.RoomRevision != room.Revision || c.Revision != room.Revision) {
					return nil, fail("stale_revision")
				}
				if !assistantReply && !coreReply && prior.Document == nil || prior.Kind != "human" && !coreReply {
					return nil, fail("too_large")
				}
				if assistantReply || coreReply {
					if err := storeAnswer(ctx, tx, r, c.Text); err != nil {
						return nil, err
					}
					p.AnswerBytes = len(c.Text)
				}
				preview := []rune(c.Text)
				p.Text = string(preview[:min(400, len(preview))]) + "…"
			}
			if d := prior.Document; d != nil && prior.Kind == "human" {
				if prior.RoomRevision != room.Revision || v.Paused || c.Revision != room.Revision || p.Author == nil && !memberTarget(prior.Targets, core) {
					return nil, fail("stale_revision")
				}
				if len(c.Text) > MaxMaterialBytes {
					p.Text += "\n\n回复超过 64 KiB，未保存为资料。"
				} else if strings.TrimSpace(c.Text) != "" && !strings.HasSuffix(c.Text, "[回复已截断]") && c.Text != "本次发言中断或失败；未自动续跑。" && c.Text != "原执行中断；未自动重跑。" && c.Text != "本次未取得回复。" {
					doc := Command{ID: c.ID, Upload: &MaterialInput{Name: d.Name, Text: c.Text, Previous: d.Previous}, roomPost: &Post{Author: p.Author, Document: d}}
					p.Material, err = s.materialForPost(ctx, tx, room.ID, core, doc)
					if mailbox.Is(err, "stale_revision") {
						p.Text += "\n\n资料已有新版本，本次回复未覆盖原文。"
					} else if err != nil {
						return nil, err
					}
				} else {
					p.Text += "\n\n未保存为资料。"
				}
			}
			if prior.UseTools && p.Author == nil {
				if !v.Group || prior.RoomRevision != room.Revision || c.Revision != room.Revision {
					return nil, fail("stale_revision")
				}
				if !memberTarget(prior.Targets, core) || len(c.UsedTools) > 3 {
					return nil, fail("forbidden")
				}
				for _, name := range c.UsedTools {
					if name == "room_library" && prior.Library {
						continue
					}
					if name != "room_search" && name != "room_material_read" {
						return nil, fail("forbidden")
					}
				}
				p.UsedTools = c.UsedTools
			}
			p.Root, p.Parent, p.Depth, p.Kind = prior.Root, c.Parent, prior.Depth+1, "agent"
			if v.Group && (assistantReply || memberTarget(prior.Targets, core)) {
				p.Usage = c.Usage
			}
			if p.Depth > 8 {
				return nil, fail("too_large")
			}
			var count int
			if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM collaboration.records WHERE kind='post' AND body->>'root'=$1`, p.Root).Scan(&count); err != nil {
				return nil, err
			}
			if count >= 16 && !exists {
				return nil, fail("queue_full")
			}
			if v.Paused {
				return nil, fail("forbidden")
			}
		}
		if exists {
			if r.Kind != "post" || r.Owner != core || !equalJSON(r.Body, encode(p)) {
				return nil, fail("conflict")
			}
			return commit(r)
		}
		r.Kind = "post"
		if err = save(ctx, tx, &r, p); err != nil {
			return nil, err
		}
		return commit(r)
	case "write.request", "write.preview", "write.approve", "write.result":
		return s.write(ctx, tx, core, c, r, exists, commit)
	default:
		return nil, fail("forbidden")
	}
}
