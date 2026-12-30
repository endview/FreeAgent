package coord

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxMaterialBytes = 64 << 10

type DocumentIntent struct {
	Name     string `json:"name"`
	Previous string `json:"previous,omitempty"`
}

func (d *DocumentIntent) Prompt() string {
	if d == nil {
		return ""
	}
	return "\n用户指定本次回答保存为房间资料。请直接输出完整的 Markdown 文档，标题为 " + d.Name + "，保留可核实的来源链接、日期和不确定项，不编造来源，不要输出操作说明。"
}

func validMaterialName(name string) bool {
	return strings.TrimSpace(name) != "" && len(name) <= 192 && !strings.ContainsAny(name, "/\\") && strings.IndexFunc(name, unicode.IsControl) < 0
}

type MaterialInput struct {
	Previous string `json:"previous,omitempty"`
	Source   string `json:"source,omitempty"`
	Name     string `json:"name"`
	Text     string `json:"text"`
}
type MaterialRef struct {
	Previous string `json:"previous,omitempty"`
	Source   string `json:"source,omitempty"`
	Author   string `json:"author,omitempty"`
	Version  int    `json:"version,omitempty"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Bytes    int    `json:"bytes"`
}
type RoomMaterial struct {
	MaterialRef
	Room string `json:"room"`
	Text string `json:"text"`
}
type MaterialPage struct {
	Items  []MaterialRef `json:"items"`
	Before int64         `json:"before,omitempty"`
}

func memberTarget(ids []string, core string) bool { return slices.Contains(ids, core) }
func readRoomMaterial(ctx context.Context, tx *sql.Tx, room, id string) (RoomMaterial, error) {
	var d RoomMaterial
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT body FROM collaboration.records WHERE id=$1 AND kind='room_material' AND body->>'room'=$2`, id, room).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return d, fail("forbidden")
	}
	if err != nil {
		return d, err
	}
	err = json.Unmarshal(raw, &d)
	return d, err
}
func listRoomMaterials(ctx context.Context, tx *sql.Tx, room string, before int64) (MaterialPage, error) {
	p := MaterialPage{Items: []MaterialRef{}}
	rows, e := tx.QueryContext(ctx, `SELECT m.body-'text',m.seq FROM collaboration.records m WHERE m.kind='room_material' AND m.body->>'room'=$1 AND ($2::bigint=0 OR m.seq<$2)
	AND NOT EXISTS (SELECT FROM collaboration.records newer WHERE newer.kind='room_material' AND newer.body->>'room'=$1 AND newer.body->>'previous'=m.id)
	ORDER BY m.seq DESC LIMIT 51`, room, before)
	if e != nil {
		return p, e
	}
	defer rows.Close()
	var last int64
	for rows.Next() {
		if len(p.Items) == 50 {
			p.Before = last
			break
		}
		var ref MaterialRef
		var raw []byte
		if e = rows.Scan(&raw, &last); e != nil {
			return p, e
		}
		if e = json.Unmarshal(raw, &ref); e != nil {
			return p, e
		}
		p.Items = append(p.Items, ref)
	}
	return p, rows.Err()
}
func (s *Server) materialForPost(ctx context.Context, tx *sql.Tx, room, core string, c Command) (*MaterialRef, error) {
	if c.Upload == nil {
		if c.MaterialID == "" {
			return nil, nil
		}
		d, e := readRoomMaterial(ctx, tx, room, c.MaterialID)
		return &d.MaterialRef, e
	}
	u := c.Upload
	if c.MaterialID != "" || !validMaterialName(u.Name) || u.Text == "" || len(u.Text) > MaxMaterialBytes || !utf8.ValidString(u.Text) || strings.ContainsRune(u.Text, 0) {
		return nil, fail("invalid_material")
	}
	d := RoomMaterial{MaterialRef: MaterialRef{ID: "group-material-" + c.ID, Name: u.Name, Bytes: len(u.Text)}, Room: room, Text: u.Text}
	if u.Source != "" {
		raw, e := load(ctx, tx, u.Source)
		var source Post
		if e != nil || raw.Kind != "post" || json.Unmarshal(raw.Body, &source) != nil || source.Room != room || source.Kind != "agent" {
			return nil, fail("forbidden")
		}
		d.Source = u.Source
		d.Author = raw.Owner
		if source.Author != nil {
			d.Author = source.Author.Name
		}
	}
	if u.Previous != "" {
		old, e := readRoomMaterial(ctx, tx, room, u.Previous)
		if e != nil {
			return nil, e
		}
		d.Previous = old.ID
		d.Version = max(1, old.Version) + 1
		var stale bool
		if e = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM collaboration.records WHERE kind='room_material' AND body->>'room'=$1 AND body->>'previous'=$2 AND id<>$3)`, room, old.ID, d.ID).Scan(&stale); e != nil {
			return nil, e
		}
		if stale {
			return nil, fail("stale_revision")
		}
	}
	if c.roomPost != nil && c.roomPost.Author != nil {
		d.Author = c.roomPost.Author.Name
	}
	if c.roomPost != nil && c.roomPost.Document != nil {
		if d.Author == "" {
			d.Author = core
		}
		d.Source = c.ID
	}
	if d.Source != "" && d.Version == 0 {
		d.Version = 1
	}
	r, e := load(ctx, tx, d.ID)
	if e == nil {
		if r.Kind != "room_material" || r.Owner != core || !equalJSON(r.Body, encode(d)) {
			return nil, fail("conflict")
		}
	} else if errors.Is(e, sql.ErrNoRows) {
		r = Record{ID: d.ID, Kind: "room_material", Owner: core}
		if e = save(ctx, tx, &r, d); e != nil {
			return nil, e
		}
	} else {
		return nil, e
	}
	return &d.MaterialRef, nil
}

// The triggering post is the capability. A model cannot supply a room,
// private file path, member credential or alternative document ID.
func (s *Server) roomTool(ctx context.Context, tx *sql.Tx, core string, c Command, r Record, room Room) (any, error) {
	if room.Paused || r.Revision != c.Revision {
		return nil, fail("stale_revision")
	}
	source, e := load(ctx, tx, c.ID)
	if e != nil {
		return nil, fail("forbidden")
	}
	var p Post
	if source.Kind != "post" || json.Unmarshal(source.Body, &p) != nil || p.Room != r.ID || p.Kind != "human" || !p.UseTools || p.RoomRevision != r.Revision || !memberTarget(p.Targets, core) {
		return nil, fail("forbidden")
	}
	var material RoomMaterial
	if p.Material != nil {
		material, e = readRoomMaterial(ctx, tx, r.ID, p.Material.ID)
		if e != nil {
			return nil, e
		}
	}
	switch c.Action {
	case "group.tool.check":
		return map[string]bool{"allowed": true}, nil
	case "group.tool.library":
		if !p.Library {
			return nil, fail("forbidden")
		}
		return libraryLookup(ctx, tx, r.ID, source.Sequence, c.MaterialID, c.Text)
	case "group.tool.read":
		if p.Material == nil || c.After < 0 || c.After > MaxMaterialBytes {
			return nil, fail("forbidden")
		}
		chars := []rune(material.Text)
		start := min(len(chars), int(c.After))
		end := min(start+2048, len(chars))
		return map[string]any{"source": material.Name, "offset": start, "text": string(chars[start:end]), "next_offset": end, "done": end == len(chars)}, nil
	case "group.tool.search":
		query := strings.ToLower(strings.TrimSpace(c.Text))
		if query == "" || len(query) > 192 {
			return nil, fail("invalid_message")
		}
		type match struct {
			Source  string `json:"source"`
			Excerpt string `json:"excerpt"`
		}
		found := []match{}
		scan := func(name, body string) {
			for _, line := range strings.Split(body, "\n") {
				if len(found) >= 8 {
					return
				}
				lower := strings.ToLower(line)
				at := strings.Index(lower, query)
				if at < 0 {
					continue
				}
				chars := []rune(line)
				index := utf8.RuneCountInString(lower[:at])
				left := max(0, index-60)
				right := min(len(chars), left+240)
				found = append(found, match{name, string(chars[left:right])})
			}
		}
		if p.Material != nil {
			scan(material.Name, material.Text)
		}
		if room.Defaults.Context == "single" {
			return map[string]any{"matches": found}, nil
		}
		h, e := groupHistory(ctx, tx, r, source.Sequence)
		if e != nil {
			return nil, e
		}
		for i := len(h.Posts) - 1; i >= 0 && len(found) < 8; i-- {
			if room.Defaults.Context == "private" && !h.Posts[i].forCore(core) {
				continue
			}
			scan(h.Posts[i].ID, h.Posts[i].Text)
		}
		return map[string]any{"matches": found}, nil
	default:
		return nil, fail("forbidden")
	}
}
