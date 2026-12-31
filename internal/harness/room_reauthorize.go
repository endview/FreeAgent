package harness

import (
	"context"
	"time"

	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/roomcli"
)

type AssistantRenewRequest struct {
	Group     string `json:"group_id"`
	Seat      string `json:"seat"`
	Revision  int64  `json:"revision"`
	Preview   string `json:"preview,omitempty"`
	Confirmed bool   `json:"confirmed,omitempty"`
}
type AssistantRenewResult struct {
	Version  string `json:"version"`
	Previous string `json:"previous,omitempty"`
	Changed  bool   `json:"changed"`
	Program  string `json:"program"`
	Login    string `json:"login"`
	Name     string `json:"name"`
	Preview  string `json:"preview,omitempty"`
}

type assistantRenewal struct {
	id, client string
	admin      bool
	expires    time.Time
	program    roomcli.Program
	pin        assistantPin
	seat       coord.Assistant
	revision   int64
}

// Only the hosting Core can replace the local program pin. No roster edit,
// audience change or replay of the failed message is part of this operation.
func (t *TaskService) RenewAssistant(ctx context.Context, clientID string, q AssistantRenewRequest) (AssistantRenewResult, error) {
	var result AssistantRenewResult
	admin := roomAdmin(ctx)
	if (!admin && mailboxRequireLocal(ctx) != nil) || clientID == "" || len(clientID) > 128 || q.Group == "" || q.Seat == "" || q.Revision < 1 || q.Confirmed != (q.Preview != "") {
		return result, ErrPermissionDenied
	}
	client, err := t.mailboxClient(ctx)
	if err != nil {
		return result, err
	}
	lookup := func() (coord.Assistant, error) {
		var g coord.GroupView
		if e := client.Coordinate(ctx, coord.Command{Action: "group.get"}, &g); e != nil {
			return coord.Assistant{}, e
		}
		a, ok := coord.Seat(g.Assistants, q.Seat)
		if !ok || g.GroupID != q.Group || g.Owner != t.CoreID() || g.State != "ready" || admin && (!g.Web || !a.Web) {
			return a, ErrPermissionDenied
		}
		if g.Revision != q.Revision {
			return a, ErrApprovalChanged
		}
		return a, nil
	}
	a, err := lookup()
	if err != nil {
		return result, err
	}
	db := t.core.Store.db
	key := profileKey(q.Group, q.Seat)
	var pin assistantPin
	if metaRead(ctx, db, key, &pin) != nil || pin.Kind != a.Kind || pin.Fingerprint == "" || pin.Login != "" && (pin.Login != a.Kind || admin && !pin.WebAccount) || pin.Google && a.Kind != roomcli.Antigravity {
		return result, ErrPermissionDenied
	}
	backend, err := t.backend(pin.Google, pin.Login)
	if err != nil {
		return result, err
	}
	drv, ok := backend.(roomcli.Driver)
	if !ok {
		return result, roomcli.ErrUnsafe
	}
	rt := &t.core.Store.assist
	if !q.Confirmed {
		program, e := drv.InspectProgram(ctx, a.Kind)
		if e != nil {
			return result, e
		}
		pending := assistantRenewal{id: newID(), client: clientID, admin: admin, expires: time.Now().Add(3 * time.Minute), program: program, pin: pin, seat: a, revision: q.Revision}
		rt.Lock()
		if rt.renewals == nil {
			rt.renewals = make(map[string]assistantRenewal)
		}
		for k, r := range rt.renewals {
			if time.Now().After(r.expires) {
				delete(rt.renewals, k)
			}
		}
		rt.renewals[key] = pending
		rt.Unlock()
		login := "local"
		if pin.Google {
			login = "google"
		} else if pin.Login != "" {
			login = pin.Login
		} else if a.Kind != roomcli.Codex {
			login = "api"
		}
		return AssistantRenewResult{Name: a.Name, Version: program.Version, Previous: pin.Version, Program: program.ShortID(), Changed: program.Changed(pin.Fingerprint), Login: login, Preview: pending.id}, nil
	}
	rt.Lock()
	pending, ok := rt.renewals[key]
	if !ok || pending.client != clientID || pending.admin != admin || pending.id != q.Preview || pending.pin != pin || pending.revision != q.Revision || pending.seat != a || !time.Now().Before(pending.expires) {
		rt.Unlock()
		return result, ErrApprovalChanged
	}
	delete(rt.renewals, key)
	rt.Unlock()
	err = drv.Reauthorize(ctx, a.Kind, pending.program, pin.Fingerprint, func(s roomcli.Status) error {
		current, e := lookup()
		if e != nil {
			return e
		}
		if current != a {
			return ErrApprovalChanged
		}
		tx, e := db.BeginTx(ctx, nil)
		if e != nil {
			return e
		}
		defer tx.Rollback()
		var matches bool
		if e = tx.QueryRowContext(ctx, "SELECT document=$2::jsonb FROM fa.meta WHERE key=$1 FOR UPDATE", key, string(mustJSON(pin))).Scan(&matches); e != nil || !matches {
			return ErrApprovalChanged
		}
		var busy bool
		if e = tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM fa.meta WHERE starts_with(key,$1) AND document->>'Seat'=$2 AND document->>'state' IN ('queued','running','posting'))", reviewPrefix+q.Group+"/", a.ID).Scan(&busy); e != nil {
			return e
		}
		if busy {
			return roomcli.ErrAccountBusy
		}
		pin.Version, pin.Fingerprint = s.Version, s.Fingerprint
		pin.GrantScope = newID()
		if e = metaWrite(ctx, tx, key, pin); e != nil {
			return e
		}
		return tx.Commit()
	})
	if err != nil {
		return result, err
	}
	return AssistantRenewResult{Name: a.Name, Version: pin.Version}, nil
}
