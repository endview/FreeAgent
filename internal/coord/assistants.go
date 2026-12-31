package coord

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"github.com/endview/freeagent/internal/roomimage"
	"slices"
	"strings"

	"github.com/endview/freeagent/internal/corename"
)

// Assistants are addressable, never mailbox principals or room readers.
type Assistant struct {
	Options   MemberOptions `json:"options,omitzero"`
	ID        string        `json:"id"`
	Kind      string        `json:"kind"`
	Name      string        `json:"name"`
	Avatar    string        `json:"avatar,omitempty"`
	Web       bool          `json:"web,omitempty"`
	Materials bool          `json:"materials,omitempty"`
	Paused    bool          `json:"paused,omitempty"`
}
type MemberOptions struct {
	HistoryOff bool   `json:"history_off,omitempty"`
	Work       bool   `json:"work,omitempty"`
	Model      string `json:"model,omitempty"`
	Effort     string `json:"effort,omitempty"`
	Mode       string `json:"mode,omitempty"`
	Tier       string `json:"tier,omitempty"`
	Budget     int    `json:"budget_usd,omitempty"`
	Fallback   string `json:"fallback,omitempty"`
	Role       string `json:"role,omitempty"`
	// Keep the existing wire key. This is a reminder interval, not a deadline.
	Timeout   int  `json:"timeout,omitempty"`
	History   int  `json:"history,omitempty"`
	SearchOff bool `json:"search_off,omitempty"`
}
type Recipient struct {
	GrantScope    string `json:"grant_scope,omitempty"`
	Brief         bool   `json:"brief,omitempty"`
	GenerateImage bool   `json:"generate_image,omitempty"`
	Library       bool   `json:"library,omitempty"`
	NativeSearch  bool   `json:"native_search,omitempty"`
	AllHistory    bool   `json:"all_history,omitempty"`
	History       bool   `json:"history,omitempty"`
	Query         string `json:"query,omitempty"`
	ID            string `json:"id"`
	Share         bool   `json:"share,omitempty"`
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
		o := a.Options
		if o.History < 0 || o.History > 50 || o.Timeout != 0 && (o.Timeout < 30 || o.Timeout > 3600) || len(o.Role) > 1024 || len(o.Model) > 128 || len(o.Effort) > 128 || len(o.Mode) > 32 || len(o.Tier) > 32 || len(o.Fallback) > 128 {
			return false
		}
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
		if t.Brief && !t.History {
			return false
		}
		if t.GenerateImage && (a.Kind != "codex" && a.Kind != "agy" || t.NativeSearch || t.Query != "" || t.Library || c.Document != nil || strings.TrimSpace(c.Text) == "") {
			return false
		}
		if t.Library && !a.Materials {
			return false
		}
		if room.Defaults.Context == "single" && t.History || room.Defaults.Context == "private" && t.AllHistory {
			return false
		}
		if t.NativeSearch && (a.Options.SearchOff || t.Query != "") {
			return false
		}
		if t.AllHistory && !t.History || t.History && a.Options.HistoryOff || t.Query != "" && (a.Options.SearchOff || len([]rune(t.Query)) > 128 || strings.TrimSpace(t.Query) == "") {
			return false
		}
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
	Usage         ContextUsage    `json:"context_usage"`
	GenerateImage bool            `json:"generate_image,omitempty"`
	Library       bool            `json:"library,omitempty"`
	Document      *DocumentIntent `json:"document,omitempty"`
	NativeSearch  bool            `json:"native_search,omitempty"`
	Query         string          `json:"query,omitempty"`
	History       string          `json:"history,omitempty"`
	Seat          Assistant       `json:"seat"`
	Text          string          `json:"text"`
	Material      *RoomMaterial   `json:"material,omitempty"`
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
	if op == "assistant.library" {
		if !p.Recipients[i].Library || !seat.Materials {
			return nil, nil, fail("forbidden")
		}
		res, err := libraryLookup(ctx, tx, r.ID, parent.Sequence, c.MaterialID, c.Text)
		return res, nil, err
	}
	if op == "assistant.check" {
		v := ReviewInput{Seat: seat, Text: p.Text, Document: p.Document}
		v.GenerateImage = p.Recipients[i].GenerateImage
		v.NativeSearch = p.Recipients[i].NativeSearch && !seat.Options.SearchOff
		v.Library = p.Recipients[i].Library && seat.Materials
		v.Query = p.Recipients[i].Query
		v.Usage.Mode = "single"
		if p.Recipients[i].History && !seat.Options.HistoryOff {
			grant := p.Recipients[i]
			packet, e := contextWindow(ctx, tx, r, parent.Sequence, room, seat.ID, false, grant.AllHistory, grant.Brief, seat.Options.History, MaxRoomContext)
			if e != nil {
				return nil, nil, e
			}
			v.History, v.Usage = packet.History, packet.Usage
		}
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
	if len(c.Answer) > 0 {
		if c.Text != "" || len(c.Answer) > MaxAnswerBytes || len(c.Answer) <= 16<<10 {
			return nil, nil, fail("invalid_message")
		}
		c.Text = string(c.Answer)
	}
	if strings.TrimSpace(c.Text) == "" {
		return nil, nil, fail("invalid_message")
	}
	author := Assistant{ID: seat.ID, Kind: seat.Kind, Name: seat.Name, Avatar: seat.Avatar}
	if len(c.UsedTools) > 0 && (!p.Recipients[i].NativeSearch || seat.Options.SearchOff || !slices.Equal(c.UsedTools, []string{"native_search"})) {
		return nil, nil, fail("forbidden")
	}
	post := &Post{Author: &author, RoomRevision: r.Revision, UsedTools: c.UsedTools}
	id := ReplyID(c.Parent, c.ID)
	if len(c.Image) > 0 || p.Recipients[i].GenerateImage {
		if !p.Recipients[i].GenerateImage || (seat.Kind != "codex" && seat.Kind != "agy") || len(c.Text) > 16<<10 || len(c.UsedTools) != 0 {
			return nil, nil, fail("forbidden")
		}
		info, err := roomimage.Inspect(c.Image)
		if err != nil {
			return nil, nil, fail("invalid_message")
		}
		if err = storeBody(ctx, tx, Record{ID: id, Owner: core}, "image", base64.StdEncoding.EncodeToString(c.Image)); err != nil {
			return nil, nil, err
		}
		post.Image = info
	}
	return nil, &Command{Action: "post.append", ID: id, Parent: c.Parent, Target: r.ID, Text: c.Text, Usage: c.Usage, Revision: r.Revision, roomPost: post}, nil
}

func assistantContext(posts []GroupPost, room Room, seat Assistant, grant Recipient) string {
	if !grant.History || grant.ID != seat.ID || room.Defaults.Context == "single" || seat.Options.HistoryOff {
		return ""
	}
	return roomContext(posts, room, seat.ID, false, grant.AllHistory && room.Defaults.Context != "private", seat.Options.History)
}
func (m GroupPost) forCore(id string) bool {
	return m.Author == nil && m.Kind == "agent" && m.Owner == id || memberTarget(m.Targets, id)
}
func roomContext(posts []GroupPost, room Room, id string, core, shared bool, limit int) string {
	packet, _ := buildContext(context.Background(), nil, posts, room, id, core, shared, limit, MaxRoomContext)
	return packet.History
}
