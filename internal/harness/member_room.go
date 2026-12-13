package harness

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type roomMessage struct {
	ID      string      `json:"id"`
	Text    string      `json:"text"`
	Targets []string    `json:"targets"`
	Status  string      `json:"status"`
	Created int64       `json:"created"`
	Replies []reviewRow `json:"replies,omitempty"`
}

// This room belongs to this Core only. No per-member inbox or external route.
func (t *TaskService) localRoom(ctx context.Context, c MemberCommand, r MemberRoster) (any, error) {
	db := t.core.Store.db
	if c.Action == "room.list" {
		rows, err := db.QueryContext(ctx, `SELECT value FROM fa.meta WHERE starts_with(key,'member-room/') ORDER BY (document->>'created')::bigint DESC,key DESC LIMIT 60`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		posts := []roomMessage{}
		for rows.Next() {
			var raw string
			var p roomMessage
			if err = rows.Scan(&raw); err != nil {
				return nil, err
			}
			if json.Unmarshal([]byte(raw), &p) != nil {
				return nil, ErrStoreFormat
			}
			posts = append(posts, p)
		}
		return posts, rows.Err()
	}
	if c.Request == "" || len(c.Request) > 90 || strings.ContainsAny(c.Request, "/\n\r\x00") || len(c.Prompt) > 8192 || strings.TrimSpace(c.Prompt) == "" || len(c.Targets) > 2 || len(c.Targets) == 2 && c.Targets[0] == c.Targets[1] {
		return nil, ErrRequestKey
	}
	k := "member-room/" + c.Request
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(36042791)`); err != nil {
		return nil, err
	}
	var post roomMessage
	if err = metaRead(ctx, tx, k, &post); err == nil {
		if post.Text != c.Prompt || string(mustJSON(post.Targets)) != string(mustJSON(c.Targets)) {
			return nil, ErrRequestKey
		}
		return post, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	r, err = roster(ctx, tx)
	if err != nil {
		return nil, err
	}
	if c.Revision != r.Revision {
		return nil, ErrControlStaleRevision
	}
	if len(c.Targets) > 0 && !r.Enabled {
		return nil, ErrCollaborationDisabled
	}
	for _, id := range c.Targets {
		m, err := r.byID(id)
		if err != nil || id == defaultMember || m.available(t.Config()) != nil {
			return nil, ErrPermissionDenied
		}
	}
	post = roomMessage{ID: c.Request, Text: c.Prompt, Targets: c.Targets, Created: time.Now().UnixMicro(), Status: "posted"}
	if len(c.Targets) > 0 {
		post.Status = "pending"
	}
	if err = metaWrite(ctx, tx, k, post); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if len(c.Targets) == 0 {
		return post, nil
	}
	// A room turn has its own transcript and never inherits the dispatcher's private context.
	conversation, e := t.NewConversation(ctx, "本地讨论 · "+c.Request)
	if e == nil {
		c.Conversation = conversation.ID
		c.Action = "review"
		c.room = true
		var result any
		result, e = t.memberReview(ctx, c, r)
		if e == nil {
			values := result.(map[string]any)
			post.Replies = values["rows"].([]reviewRow)
			post.Status = values["state"].(string)
		}
	}
	if e != nil {
		post.Status = "unconfirmed"
	}
	if err := metaWrite(context.Background(), db, k, post); err != nil {
		return nil, err
	}
	return post, e
}
