package harness

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"

	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/mailbox"
)

type RoomReplyChange struct {
	GroupID       string `json:"group_id"`
	Revision      int64  `json:"revision"`
	ReplyRevision int64  `json:"reply_revision"`
	Enabled       bool   `json:"enabled"`
	Tools         bool   `json:"tools"`
	SpaceID       string `json:"space_id"`
}

// A group grant is independent of the legacy, Core-wide collaboration switch.
// An explicit opt-out also overrides an existing global room grant.
type groupReplyPolicy struct {
	Room    string `json:"room"`
	SpaceID string `json:"space_id"`
	Enabled bool   `json:"enabled"`
	Tools   bool   `json:"tools"`
	Since   int64  `json:"since"`
}

func (s CoordinationSettings) forRoom(room string) groupReplyPolicy {
	if s.Group != nil && s.Group.Room == room {
		return *s.Group
	}
	return groupReplyPolicy{Room: room, Enabled: s.Enabled && s.Rooms, Tools: s.RoomTools, SpaceID: s.SpaceID}
}

func (t *TaskService) groupRepliesActive() bool {
	_, err := os.Stat(filepath.Join(t.DataDir(), "group-replies.json"))
	return err == nil
}

func (t *TaskService) roomPolicy(s CoordinationSettings, room string) groupReplyPolicy {
	p := s.forRoom(room)
	if s.Group != nil && s.Group.Room == room {
		p.Enabled = p.Enabled && t.groupRepliesActive()
	} else {
		p.Enabled = p.Enabled && t.coordinationActive()
	}
	return p
}

func (t *TaskService) withRoomReplies(ctx context.Context, client *mailbox.Client, v coord.GroupView, initial bool) (coord.GroupView, error) {
	if v.State != "ready" {
		return v, nil
	}
	if v.Owner == t.CoreID() {
		for _, a := range v.Assistants {
			var pin assistantPin
			if metaRead(ctx, t.core.Store.db, profileKey(v.GroupID, a.ID), &pin) == nil && pin.GrantScope != "" {
				if v.GrantScopes == nil {
					v.GrantScopes = map[string]string{}
				}
				v.GrantScopes[a.ID] = pin.GrantScope
			}
		}
	}
	s, e := t.coordinationSettings(ctx)
	if e != nil {
		return v, e
	}
	if initial && s.Group == nil && !(s.Enabled && s.Rooms) && v.Owner == t.CoreID() {
		next, err := t.changeRoomReplies(ctx, client, v, RoomReplyChange{GroupID: v.GroupID, Revision: v.Revision, ReplyRevision: s.Revision, Enabled: true, Tools: true})
		if err == nil {
			return next, nil
		}
		v.ReplySetupFailed = true
	}
	p := t.roomPolicy(s, "group-room-"+v.GroupID)
	v.ReplyEnabled = p.Enabled
	v.ReplyTools = p.Enabled && p.Tools
	v.ReplySpace = p.SpaceID
	v.ReplyRevision = s.Revision
	return v, nil
}

func (t *TaskService) ConfigureRoomReplies(ctx context.Context, q RoomReplyChange) (coord.GroupView, error) {
	var v coord.GroupView
	path := "group.get"
	if _, remote := PublicEntryFrom(ctx); remote {
		if !roomAdmin(ctx) {
			return v, ErrPermissionDenied
		}
		path = "group.web.get"
	}
	client, e := t.mailboxClient(ctx)
	if e != nil {
		return v, e
	}
	if e = client.Coordinate(ctx, coord.Command{Action: path}, &v); e != nil {
		return v, e
	}
	return t.changeRoomReplies(ctx, client, v, q)
}

func (t *TaskService) changeRoomReplies(ctx context.Context, client *mailbox.Client, v coord.GroupView, q RoomReplyChange) (coord.GroupView, error) {
	if v.State != "ready" || v.GroupID != q.GroupID || v.Revision != q.Revision || v.Self != t.CoreID() {
		return v, ErrApprovalChanged
	}
	roomID := "group-room-" + v.GroupID
	var history coord.GroupHistory
	action := "group.posts"
	if _, remote := PublicEntryFrom(ctx); remote {
		action = "group.web.posts"
	}
	if e := client.Coordinate(ctx, coord.Command{Action: action, Target: v.GroupID}, &history); e != nil {
		return v, e
	}
	if history.Revision != v.Revision {
		return v, ErrApprovalChanged
	}
	tx, e := t.core.Store.db.BeginTx(ctx, nil)
	if e != nil {
		return v, e
	}
	defer tx.Rollback()
	if _, e = lockMailboxTx(ctx, tx); e != nil {
		return v, e
	}
	var s CoordinationSettings
	if e = metaRead(ctx, tx, "coordination/settings", &s); e != nil && !errors.Is(e, sql.ErrNoRows) {
		return v, e
	}
	if s.Revision != q.ReplyRevision {
		return v, ErrApprovalChanged
	}
	p := t.roomPolicy(s, roomID)
	if _, public := PublicEntryFrom(ctx); public && q.SpaceID != "" && q.SpaceID != p.SpaceID {
		return v, ErrPermissionDenied
	}
	if q.Enabled {
		if !p.Enabled {
			if n := len(history.Posts); n > 0 {
				p.Since = history.Posts[n-1].Sequence
			}
		}
		id := q.SpaceID
		if id == "" {
			id = p.SpaceID
		}
		if id == "" {
			id = newID()
			now := nowText()
			if _, e = tx.ExecContext(ctx, `INSERT INTO fa.spaces(`+spaceColumns+`) VALUES($1,$2,$3,'','','','',false,$4,$4)`, id, "讨论室", SpaceSourceLocal, now); e != nil {
				return v, e
			}
			if e = metaWrite(ctx, tx, "space/permission/"+id, PermissionSelection{Mode: PermissionAsk, Source: "space", SpaceID: id}); e != nil {
				return v, e
			}
		} else {
			var source string
			if id == LocalSpaceID || tx.QueryRowContext(ctx, "SELECT source FROM fa.spaces WHERE id=$1", id).Scan(&source) != nil || source != SpaceSourceLocal {
				return v, ErrInvalidSpace
			}
		}
		p.SpaceID = id
	}
	p.Enabled = q.Enabled
	p.Tools = q.Enabled && q.Tools
	s.Group = &p
	s.Revision++
	if e = metaWrite(ctx, tx, "coordination/settings", s); e != nil {
		return v, e
	}
	if p.Enabled && !t.groupRepliesActive() {
		if e = os.WriteFile(filepath.Join(t.DataDir(), "group-replies.json"), []byte(`{"enabled":true}`), 0600); e != nil {
			return v, e
		}
	}
	if e = tx.Commit(); e != nil {
		return v, e
	}
	return t.withRoomReplies(ctx, client, v, false)
}
