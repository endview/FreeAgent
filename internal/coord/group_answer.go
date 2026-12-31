package coord

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"
)

// A CLI already has an 8 MiB output envelope. Keep the polling history small
// and send only explicitly requested parts of a long answer across the mailbox.
const MaxAnswerBytes = 8 << 20
const answerChunk = 512 << 10

type AnswerPart struct {
	Text  string `json:"text"`
	Bytes int    `json:"bytes"`
}

func storeAnswer(ctx context.Context, tx *sql.Tx, post Record, text string) error {
	return storeBody(ctx, tx, post, "answer", text)
}

func storeBody(ctx context.Context, tx *sql.Tx, post Record, kind, text string) error {
	if len(text) > MaxAnswerBytes || !utf8.ValidString(text) || strings.IndexByte(text, 0) >= 0 {
		return fail("too_large")
	}
	id := kind + "/" + post.ID
	prior, e := load(ctx, tx, id)
	if e == nil {
		if prior.Kind != kind || prior.Owner != post.Owner || !equalJSON(prior.Body, encode(text)) {
			return fail("conflict")
		}
		return nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	return save(ctx, tx, &Record{ID: id, Owner: post.Owner, Kind: kind}, text)
}

func readAnswer(ctx context.Context, tx *sql.Tx, room Record, c Command) (AnswerPart, error) {
	var out AnswerPart
	if room.Revision != c.Revision {
		return out, fail("stale_revision")
	}
	if !validID(c.ID) || c.After < 0 || c.After >= MaxAnswerBytes {
		return out, fail("invalid_message")
	}
	var text string
	kind := "answer"
	if c.Action == "group.image" || c.Action == "group.web.image" {
		kind = "image"
	}
	// Internal answer IDs contain a slash so normal user-created records can
	// neither collide with nor read them. Only the matching room can serve one.
	err := tx.QueryRowContext(ctx, `SELECT a.body #>> '{}'
 FROM collaboration.records p JOIN collaboration.records a ON a.id=$3::text||'/'||p.id AND a.owner=p.owner
 WHERE p.kind='post' AND a.kind=$3 AND p.id=$1 AND p.body->>'room'=$2 AND p.body->>'kind'='agent'`, c.ID, room.ID, kind).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return out, fail("not_found")
	}
	if err != nil {
		return out, err
	}
	start := int(c.After)
	if start >= len(text) || !utf8.RuneStart(text[start]) {
		return out, fail("invalid_message")
	}
	end := min(len(text), start+answerChunk)
	for end < len(text) && !utf8.RuneStart(text[end]) {
		end--
	}
	return AnswerPart{Text: text[start:end], Bytes: len(text)}, nil
}
