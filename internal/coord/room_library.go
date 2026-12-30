package coord

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

// Freeze the reachable library at the triggering post, including which
// revision was current. Entries added during a turn require a new grant.
func libraryLookup(ctx context.Context, tx *sql.Tx, room string, before int64, id, query string) (any, error) {
	if before <= 0 || len(query) > 192 || len(id) > 128 || id != "" && query != "" {
		return nil, fail("invalid_message")
	}
	const scope = ` FROM collaboration.records m WHERE m.kind='room_material' AND m.body->>'room'=$1 AND m.seq<$2
 AND NOT EXISTS(SELECT FROM collaboration.records n WHERE n.kind='room_material' AND n.body->>'room'=$1 AND n.seq<$2 AND n.body->>'previous'=m.id) `
	if id != "" {
		var doc RoomMaterial
		var raw []byte
		e := tx.QueryRowContext(ctx, "SELECT m.body"+scope+"AND m.id=$3", room, before, id).Scan(&raw)
		if e == sql.ErrNoRows {
			return nil, fail("forbidden")
		}
		if e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &doc); e != nil {
			return nil, e
		}
		return doc, nil
	}
	rows, e := tx.QueryContext(ctx, "SELECT m.body-'text',left(m.body->>'text',100)"+scope+`AND (strpos(lower(m.body->>'name'),lower($3))>0 OR strpos(lower(m.body->>'text'),lower($3))>0) ORDER BY m.seq DESC LIMIT 30`, room, before, strings.TrimSpace(query))
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	type item struct {
		MaterialRef
		Summary string `json:"summary"`
	}
	out := []item{}
	for rows.Next() {
		var v item
		var raw []byte
		if e = rows.Scan(&raw, &v.Summary); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &v.MaterialRef); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
