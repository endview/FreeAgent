package coord

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	"github.com/endview/freeagent/internal/corename"
)

// Assistants are addressable, never mailbox principals or room readers.
type Assistant struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Avatar    string `json:"avatar,omitempty"`
	Web       bool   `json:"web,omitempty"`
	Materials bool   `json:"materials,omitempty"`
	Paused    bool   `json:"paused,omitempty"`
}
type Recipient struct {
	ID    string `json:"id"`
	Share bool   `json:"share,omitempty"`
}

func Seat(a []Assistant, id string) (Assistant, bool) {
	for _, v := range a {
		if v.ID == id {
			return v, true
		}
	}
	return Assistant{}, false
}
func validAssistants(room Room, seats []Assistant) bool {
	if len(seats) > 3 || len(room.Members)+len(seats) > 32 {
		return false
	}
	for i, a := range seats {
		if a.Kind != "codex" && a.Kind != "claude" && a.Kind != "agy" {
			return false
		}
		if !strings.HasPrefix(a.ID, "ext-") || len(a.ID) != 36 || !validID(a.ID) || !corename.ValidAvatar(a.Avatar) {
			return false
		}
		if n, ok := corename.Normalize(a.Name); !ok || n == "" || n != a.Name {
			return false
		}
		if old, ok := Seat(room.Assistants, a.ID); ok && old.Kind != a.Kind {
			return false
		}
		for _, v := range seats[:i] {
			if v.Kind == a.Kind || v.ID == a.ID || strings.EqualFold(v.Name, a.Name) {
				return false
			}
		}
		for _, name := range room.MemberNames {
			if strings.EqualFold(a.Name, name) {
				return false
			}
		}
	}
	return true
}
func validRecipients(room Room, c Command, web bool) bool {
	if len(c.Recipients) == 0 || len(c.Recipients)+len(c.Targets) > 15 {
		return false
	}
	for i, t := range c.Recipients {
		a, ok := Seat(room.Assistants, t.ID)
		if !ok || a.Paused || web && !a.Web || !t.Share && strings.TrimSpace(c.Text) == "" || t.Share && (!a.Materials || c.Upload == nil && c.MaterialID == "") {
			return false
		}
		for _, v := range c.Recipients[:i] {
			if v.ID == t.ID {
				return false
			}
		}
	}
	return true
}

type ReviewInput struct {
	Seat     Assistant     `json:"seat"`
	Text     string        `json:"text"`
	Material *RoomMaterial `json:"material,omitempty"`
}

func ReplyID(parent, id string) string {
	d := sha256.Sum256([]byte(parent + "\x00" + id))
	return "review-" + hex.EncodeToString(d[:])
}

// Match the exact confirmed request across a lost response or Owner restart.
func ReviewHash(c Command) string {
	raw, _ := json.Marshal(c)
	d := sha256.Sum256(raw)
	return hex.EncodeToString(d[:])
}
func assistantCommand(ctx context.Context, tx *sql.Tx, core string, c Command, r Record, room Room, web bool, op string) (any, *Command, error) {
	if web || core != r.Owner || room.Paused || r.Revision != c.Revision {
		return nil, nil, fail("stale_revision")
	}
	parent, e := load(ctx, tx, c.Parent)
	if e == sql.ErrNoRows {
		return nil, nil, fail("not_found")
	}
	var p Post
	if e != nil || parent.Kind != "post" || parent.Owner != core || json.Unmarshal(parent.Body, &p) != nil || p.Room != r.ID || p.Kind != "human" || p.RoomRevision != r.Revision || c.Hash == "" || p.ReviewHash != c.Hash {
		return nil, nil, fail("forbidden")
	}
	seat, ok := Seat(room.Assistants, c.ID)
	i := slices.IndexFunc(p.Recipients, func(t Recipient) bool { return t.ID == c.ID })
	if !ok || i < 0 || seat.Paused || p.PublicOrigin && (!seat.Web || !room.Web) {
		return nil, nil, fail("forbidden")
	}
	if op == "assistant.check" {
		v := ReviewInput{Seat: seat, Text: p.Text}
		if p.Recipients[i].Share {
			if !seat.Materials || p.Material == nil {
				return nil, nil, fail("forbidden")
			}
			d, e := readRoomMaterial(ctx, tx, r.ID, p.Material.ID)
			if e != nil {
				return nil, nil, e
			}
			v.Material = &d
		}
		return v, nil, nil
	}
	if strings.TrimSpace(c.Text) == "" {
		return nil, nil, fail("invalid_message")
	}
	return nil, &Command{Action: "post.append", ID: ReplyID(c.Parent, c.ID), Parent: c.Parent, Target: r.ID, Text: c.Text, Revision: r.Revision, roomPost: &Post{Author: &seat, RoomRevision: r.Revision}}, nil
}
