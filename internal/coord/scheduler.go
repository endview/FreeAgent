package coord

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/endview/freeagent/internal/mailbox"
	"time"
)

// Tick records a single permanent assignment before delivery. A transport
// failure never causes reassignment. Local execution budgets belong to B.
func (s *Server) Tick(ctx context.Context) error {
	tx, err := s.Mailbox.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(45920311)`); err != nil {
		return err
	}
	var cursor struct {
		After int64 `json:"after"`
	}
	r, err := load(ctx, tx, "internal/scheduler-scan")
	if err == nil {
		if err = json.Unmarshal(r.Body, &cursor); err != nil {
			return err
		}
	} else if errors.Is(err, sql.ErrNoRows) {
		r = Record{ID: "internal/scheduler-scan", Kind: "scheduler_cursor", Owner: s.Mailbox.CoordID}
	} else {
		return err
	}
	query := func(after int64) (*sql.Rows, error) {
		return tx.QueryContext(ctx, `SELECT id,seq FROM collaboration.records WHERE kind='job' AND body->>'state' IN ('queued','assigned') AND seq>$1 ORDER BY seq LIMIT 128`, after)
	}
	rows, err := query(cursor.After)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id, &cursor.After); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	if len(ids) == 0 && cursor.After != 0 {
		cursor.After = 0
		rows, err = query(0)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id string
			if err = rows.Scan(&id, &cursor.After); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		if err = errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
	}
	if err = save(ctx, tx, &r, cursor); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	var failures []error
	for _, id := range ids {
		if err = s.tickJob(ctx, id); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
func (s *Server) tickJob(ctx context.Context, id string) error {
	tx, err := s.Mailbox.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(45920311)`); err != nil {
		return err
	}
	r, err := load(ctx, tx, id)
	if err != nil {
		return err
	}
	var j Job
	if json.Unmarshal(r.Body, &j) != nil {
		return fail("conflict")
	}
	if j.State == "queued" {
		for _, depID := range j.Dependencies {
			dep, e := load(ctx, tx, depID)
			if e != nil {
				return e
			}
			var d Job
			_ = json.Unmarshal(dep.Body, &d)
			if d.State == "failed" || d.State == "abandoned" || d.State == "blocked" {
				j.State = "blocked"
				if e = save(ctx, tx, &r, j); e != nil {
					return e
				}
				return tx.Commit()
			}
			if d.State != "completed" {
				return tx.Commit()
			}
		}
		// Profiles are self-reported availability, never authorization to run tools.
		candidates, e := tx.QueryContext(ctx, `SELECT p.owner FROM collaboration.records p JOIN mailbox.members m ON m.core_id=p.owner AND NOT m.revoked WHERE p.kind='profile' AND p.owner<>$1 AND (p.body->>'enabled')::boolean AND (p.body->>'seen')::timestamptz>$2 AND ($3='' OR p.owner=$3) ORDER BY (SELECT count(*) FROM collaboration.records a WHERE a.kind='job' AND a.body->>'target'=p.owner AND a.body->>'state'='sent'),p.owner LIMIT 1`, r.Owner, time.Now().Add(-90*time.Second), j.RequestedTarget)
		if e != nil {
			return e
		}
		if candidates.Next() {
			e = candidates.Scan(&j.Target)
		}
		e = errors.Join(e, candidates.Err(), candidates.Close())
		if e != nil {
			return e
		}
		if j.Target == "" {
			return tx.Commit()
		}
		j.State = "assigned"
		j.MessageID = "job-" + mailbox.Digest([]byte(id))
		if err = save(ctx, tx, &r, j); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if j.State != "assigned" {
		return nil
	}
	body := encode(map[string]string{"request_key": "job-" + r.ID, "instructions": j.Instructions, "materials": j.Materials, "version": "coord-v1"})
	_, err = s.Mailbox.Send(ctx, r.Owner, mailbox.Envelope{MessageID: j.MessageID, Recipient: j.Target, Kind: "task", Body: body})
	if err != nil {
		return err
	}
	tx, err = s.Mailbox.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	r, err = load(ctx, tx, id)
	if err != nil {
		return err
	}
	_ = json.Unmarshal(r.Body, &j)
	if j.State == "assigned" {
		j.State = "sent"
		if err = save(ctx, tx, &r, j); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Server) write(ctx context.Context, tx *sql.Tx, core string, c Command, r Record, exists bool, commit func(any) (any, error)) (any, error) {
	var v Write
	if exists {
		if r.Kind != "write" {
			return nil, fail("conflict")
		}
		_ = json.Unmarshal(r.Body, &v)
	}
	switch c.Action {
	case "write.request":
		if c.Target == "" || c.Target == core || (c.Tool != "file_create" && c.Tool != "file_edit" && c.Tool != "file_delete") || !json.Valid(c.Arguments) || len(c.Arguments) > 64<<10 {
			return nil, fail("forbidden")
		}
		if exists {
			if r.Owner != core || v.Target != c.Target || v.Tool != c.Tool || !equalJSON(v.Arguments, c.Arguments) {
				return nil, fail("conflict")
			}
			return commit(r)
		}
		v = Write{Target: c.Target, Tool: c.Tool, Arguments: c.Arguments, State: "requested"}
	case "write.preview":
		if !exists || v.Target != core {
			return nil, fail("forbidden")
		}
		if v.State != "requested" {
			if v.Hash == c.Hash {
				return commit(r)
			}
			return nil, fail("conflict")
		}
		if len(c.Text) > 32<<10 || c.Hash == "" {
			return nil, fail("too_large")
		}
		v.Preview, v.Hash, v.State = c.Text, c.Hash, "awaiting_approval"
	case "write.approve":
		if exists && r.Owner == core && v.State == "approved" && c.Hash == v.Hash {
			return commit(r)
		}
		if !exists || r.Owner != core || v.State != "awaiting_approval" || c.Hash != v.Hash {
			return nil, fail("forbidden")
		}
		if c.Revision != r.Revision {
			return nil, fail("stale_revision")
		}
		v.State = "approved"
	case "write.result":
		if !exists || v.Target != core || len(c.Result) > 32<<10 {
			return nil, fail("forbidden")
		}
		if c.State != "completed" && c.State != "failed" && c.State != "unknown" {
			return nil, fail("forbidden")
		}
		if len(v.Result) > 0 {
			if !equalJSON(v.Result, c.Result) {
				return nil, fail("conflict")
			}
			return commit(r)
		}
		v.State, v.Result = c.State, c.Result
	}
	r.Kind = "write"
	if err := save(ctx, tx, &r, v); err != nil {
		return nil, err
	}
	return commit(r)
}
