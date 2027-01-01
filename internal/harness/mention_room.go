package harness

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

type LocalDiscussion struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Members  []string `json:"members"`
	Default  string   `json:"default,omitempty"`
	Revision uint64   `json:"revision"`
}

func (t *TaskService) discussion(ctx context.Context, chat string, q MentionRequest) (out any, retErr error) {
	store := t.core.Store
	if _, remote := PublicEntryFrom(ctx); remote && !mentionAdmin(ctx) {
		return nil, ErrPermissionDenied
	}
	if q.Action == "room.list" {
		rows, e := store.db.QueryContext(ctx, `SELECT m.value,c.title FROM fa.meta m JOIN fa.conversations c ON m.key='chat/discussion/'||c.id WHERE fa.conversation_live(c.id) AND c.workspace=$1 ORDER BY c.updated_at DESC LIMIT 100`, t.Config().Workspace)
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		list := []LocalDiscussion{}
		for rows.Next() {
			var raw, title string
			var r LocalDiscussion
			if rows.Scan(&raw, &title) != nil || json.Unmarshal([]byte(raw), &r) != nil {
				return nil, ErrStoreFormat
			}
			r.Title = title
			list = append(list, r)
		}
		return list, rows.Err()
	}
	if len(q.Key) > 100 || q.Key == "" {
		return nil, ErrRequestKey
	}
	var source Conversation
	var err error
	if chat != "" {
		if _, _, err = t.mentionScope(ctx, chat); err != nil {
			return nil, err
		}
		source, err = store.GetConversation(ctx, chat)
		if err != nil {
			return nil, err
		}
		release, e := store.runMu.acquire(chat, false)
		if e != nil {
			return nil, e
		}
		defer release()
	}
	store.attachmentMu.Lock()
	defer store.attachmentMu.Unlock()
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(36042791)"); err != nil {
		return nil, err
	}
	receipt := "discussion/request/" + contentHash(mustJSON([]string{chat, mentionPrincipal(ctx), q.Key}))
	var saved struct {
		Digest string
		Room   LocalDiscussion
	}
	digest := contentHash(mustJSON(q))
	if e := metaRead(ctx, tx, receipt, &saved); e == nil {
		if digest != saved.Digest {
			return nil, ErrRequestKey
		}
		return saved.Room, nil
	} else if !errors.Is(e, sql.ErrNoRows) {
		return nil, e
	}
	save := func(room LocalDiscussion) (any, error) {
		saved.Room, saved.Digest = room, digest
		if e := metaWrite(ctx, tx, receipt, saved); e != nil {
			return nil, e
		}
		return room, tx.Commit()
	}
	if q.Action == "room.note" {
		if source.Discussion == nil || source.Discussion.Default != "" || strings.TrimSpace(q.Prompt) == "" || len(q.Prompt) > 32768 {
			return nil, ErrRequestKey
		}
		if err = discussionMessage(ctx, tx, t.core, chat, ModelMessage{Role: "user", Content: q.Prompt}); err != nil {
			return nil, err
		}
		return save(*source.Discussion)
	}
	if q.Room == nil || len(q.Room.Members) > 32 || len(q.Room.Members) < 1 {
		return nil, ErrRequestKey
	}
	room := *q.Room
	roster, err := mentionRoster(ctx, tx)
	if err != nil {
		return nil, err
	}
	for i, id := range room.Members {
		p, e := roster.byID(id)
		if e != nil || p.Archived || p.Disabled || slices.Contains(room.Members[:i], id) {
			return nil, ErrPermissionDenied
		}
	}
	if room.Default != "" && (!slices.Contains(room.Members, room.Default) || strings.HasPrefix(room.Default, "cli_")) {
		return nil, ErrPermissionDenied
	}
	if q.Action == "room.update" {
		if source.Discussion == nil || source.Discussion.Revision != room.Revision {
			return nil, ErrControlStaleRevision
		}
		room.ID = chat
		room.Title = source.Title
		room.Revision++
		if err = metaWrite(ctx, tx, "chat/discussion/"+chat, room); err != nil {
			return nil, err
		}
		return save(room)
	}
	if q.Action != "room.create" || strings.TrimSpace(room.Title) == "" || hasControl(room.Title) || len(room.Title) > 200 || len(q.Messages) > 100 || len(q.Attachments) > 32 {
		return nil, ErrRequestKey
	}
	room.ID = newID()
	room.Revision = 1
	now := nowText()
	if _, err = tx.ExecContext(ctx, `INSERT INTO fa.conversations(id,title,workspace,space_id,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$5)`, room.ID, room.Title, t.Config().Workspace, LocalSpaceID, now); err != nil {
		return nil, err
	}
	if err = initializeSpaceCapabilitiesTx(ctx, tx, room.ID, LocalSpaceID); err != nil {
		return nil, err
	}
	if err = metaWrite(ctx, tx, "chat/discussion/"+room.ID, room); err != nil {
		return nil, err
	}

	if len(q.Messages) > 0 {
		if chat == "" {
			return nil, ErrPermissionDenied
		}
		copyRefs, cleanup, e := attachmentCopier(ctx, tx, store, t.Config(), chat, source.SpaceID, SpaceSourceLocal, room.ID, q.Key)
		if e != nil {
			return nil, e
		}
		defer func() { cleanup(retErr != nil) }()
		var previous int64
		count := 0
		for _, key := range q.Messages {
			var raw string
			var sequence int64
			var m ModelMessage
			if e = tx.QueryRowContext(ctx, `SELECT m.id,m.body_json FROM fa.messages m JOIN fa.runs r ON m.run_id=r.id WHERE m.conversation_id=$1 AND m.id=$2 AND r.status='completed'`, chat, key).Scan(&sequence, &raw); e != nil {
				return nil, ErrRequestKey
			}
			if sequence <= previous || json.Unmarshal([]byte(raw), &m) != nil || m.Deferred || m.Channel != nil || m.Readback != nil || m.ContextSource != nil || len(m.ToolCalls) > 0 || m.Role != "user" && m.Role != "assistant" {
				return nil, ErrPermissionDenied
			}
			if m.Kind != messageUser && m.Kind != messageAssistant {
				return nil, ErrPermissionDenied
			}
			previous = sequence
			var refs []AttachmentRef
			for _, a := range m.Attachments {
				if slices.Contains(q.Attachments, a.ID) {
					refs = append(refs, a)
					count++
				}
			}
			copies, e := copyRefs(refs)
			if e != nil {
				return nil, e
			}
			if m.MemberReply != nil {
				m.MemberReply.Task = ""
				m.MemberReply.Approval = nil
			}
			if e = discussionMessage(ctx, tx, t.core, room.ID, ModelMessage{Role: m.Role, Content: m.Content, MemberReply: m.MemberReply, Attachments: copies, ModelID: m.ModelID, ModelName: m.ModelName}); e != nil {
				return nil, e
			}
		}
		if count != len(q.Attachments) {
			return nil, ErrAttachment
		}
	}
	if q.Legacy {
		if _, remote := PublicEntryFrom(ctx); remote || chat != "" {
			return nil, ErrPermissionDenied
		}
		rows, e := tx.QueryContext(ctx, `SELECT value FROM fa.meta WHERE starts_with(key,'member-room/') ORDER BY (document->>'created')::bigint,key`)
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		var posts []roomMessage
		for rows.Next() {
			var p roomMessage
			var raw string
			if rows.Scan(&raw) != nil || json.Unmarshal([]byte(raw), &p) != nil {
				return nil, ErrStoreFormat
			}
			posts = append(posts, p)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		for _, p := range posts {
			if err = discussionMessage(ctx, tx, t.core, room.ID, ModelMessage{Role: "user", Content: p.Text}); err != nil {
				return nil, err
			}
			for _, a := range p.Replies {
				if err = discussionMessage(ctx, tx, t.core, room.ID, ModelMessage{Role: "assistant", Content: a.Text, MemberReply: &MemberReply{ID: a.ID, Name: a.Name, Status: a.Status, Model: a.Model}}); err != nil {
					return nil, err
				}
			}
		}
	}
	return save(room)
}

func discussionMessage(ctx context.Context, tx *sql.Tx, s *Service, chat string, m ModelMessage) error {
	cfg, err := s.snapshot()
	if err != nil {
		return err
	}
	now := nowText()
	run := Run{ID: newID(), ConversationID: chat, ConfigJSON: cfg}
	_, err = tx.ExecContext(ctx, `INSERT INTO fa.run_rows(`+runColumns+`) VALUES($1,$2,$3,'',$4,'completed','',0,0,'',$5,$5,'')`, run.ID, chat, "room-note-"+run.ID, cfg, now)
	if err != nil {
		return err
	}
	return insertMessage(ctx, tx, run, m)
}
