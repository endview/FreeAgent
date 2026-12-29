package harness

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/roomcli"
)

// GroupRoomRequest is deliberately not a coordination or attach command.
type GroupRoomRequest struct {
	Library        bool                  `json:"library,omitempty"`
	Document       *coord.DocumentIntent `json:"document,omitempty"`
	Defaults       *coord.ReplyDefaults  `json:"defaults,omitempty"`
	StartReplies   bool                  `json:"start_replies,omitempty"`
	Accounts       map[string]bool       `json:"-"`
	Google         bool                  `json:"-"`
	Assistants     []coord.Assistant     `json:"assistants,omitempty"`
	Recipients     []coord.Recipient     `json:"recipients,omitempty"`
	Confirmed      bool                  `json:"confirmed,omitempty"`
	AvatarID       string                `json:"avatar_id,omitempty"`
	AvatarRevision int64                 `json:"avatar_revision,omitempty"`
	MemberID       string                `json:"member_id,omitempty"`
	DisplayName    string                `json:"display_name,omitempty"`
	NamesRevision  int64                 `json:"names_revision,omitempty"`
	Upload         *coord.MaterialInput  `json:"upload,omitempty"`
	MaterialID     string                `json:"material_id,omitempty"`
	UseTools       bool                  `json:"use_tools,omitempty"`
	GroupID        string                `json:"group_id"`
	Revision       int64                 `json:"revision"`
	RequestID      string                `json:"request_id"`
	Text           string                `json:"text"`
	Targets        []string              `json:"targets"`
	Members        []string              `json:"members"`
	Web            bool                  `json:"web"`
	Paused         bool                  `json:"paused"`
	Before         int64                 `json:"before"`
}

type roomAdminKey struct{}

// BeginRoomAdministration holds the fresh decision only for the duration
// of one authenticated assistant-management request, never a queued job.
func BeginRoomAdministration(ctx context.Context) (context.Context, func(), error) {
	admin, ok := publicAdministratorFrom(ctx)
	entry, remote := PublicEntryFrom(ctx)
	if !ok || !remote {
		return nil, nil, ErrPermissionDenied
	}
	release, err := admin.begin(true)
	if err != nil {
		return nil, nil, err
	}
	return context.WithValue(ctx, roomAdminKey{}, entry.Principal), release, nil
}
func roomAdmin(ctx context.Context) bool {
	entry, remote := PublicEntryFrom(ctx)
	return remote && ctx.Value(roomAdminKey{}) == entry.Principal
}

// GroupRoom is an interactive Web surface. An unverified remote principal
// cannot turn it into a trusted-local command by omitting an identity field.
func (tasks *TaskService) GroupRoom(ctx context.Context, op string, q GroupRoomRequest) (any, error) {
	_, remote := PublicEntryFrom(ctx)
	prefix := "group."
	if roomAdmin(ctx) && (op == "get" || op == "assistants") {
		if op == "assistants" && !q.Web {
			return nil, ErrPermissionDenied
		}
	} else if remote {
		admin, ok := publicAdministratorFrom(ctx)
		if !ok || op == "configure" || op == "assistants" {
			return nil, ErrPermissionDenied
		}
		release, err := admin.begin(false)
		if err != nil {
			return nil, err
		}
		defer release()
		prefix = "group.web."
	}
	switch op {
	case "get", "posts", "send", "configure", "pause", "materials", "material", "rename", "avatar", "assistants", "assistant.stop", "assistant.search", "defaults":
	default:
		return nil, ErrPermissionDenied
	}
	if _, err := os.Stat(filepath.Join(tasks.DataDir(), "mailbox.json")); errors.Is(err, os.ErrNotExist) && op == "get" {
		return coord.GroupView{State: "unpaired"}, nil
	} else if err != nil {
		return nil, err
	}
	client, err := tasks.mailboxClient(ctx)
	if err != nil {
		return nil, err
	}
	c := coord.Command{Action: prefix + op, Target: q.GroupID, Revision: q.Revision}
	switch op {
	case "assistant.search":
		var j reviewJob
		key := reviewJob{Group: q.GroupID, Parent: q.RequestID, Seat: q.MemberID}.key()
		if metaRead(ctx, tasks.core.Store.db, key, &j) != nil || j.Group != q.GroupID || j.Seat != q.MemberID || j.Parent != q.RequestID || j.Revision != q.Revision || j.Kind != roomcli.Antigravity || remote && !j.Public || j.Search == nil || j.State == "revoked" || j.State == "stopped" || j.State == "blocked" {
			return nil, ErrPermissionDenied
		}
		var g coord.GroupView
		if e := client.Coordinate(ctx, coord.Command{Action: prefix + "get"}, &g); e != nil {
			return nil, e
		}
		a, ok := coord.Seat(g.Assistants, j.Seat)
		if g.State != "ready" || g.Owner != tasks.CoreID() || g.GroupID != j.Group || g.Paused || g.Revision != j.Revision || !ok || a.Paused || a.Kind != j.Kind || a.Options.SearchOff || remote && !a.Web {
			return nil, ErrPermissionDenied
		}
		return j.Search, nil
	case "assistants":
		c.Enabled = q.Web
		result, err := tasks.saveAssistants(ctx, client, c, q)
		if err != nil {
			return nil, err
		}
		v := result.(coord.GroupView)
		if remote {
			v.Paired = nil
		}
		return tasks.withRoomReplies(ctx, client, v, q.StartReplies && q.Revision == 0)
	case "assistant.stop":
		return tasks.stopAssistant(ctx, client, q, remote)
	case "get", "configure", "pause", "rename", "avatar", "defaults":
		if op == "defaults" {
			if q.Defaults == nil {
				return nil, ErrPermissionDenied
			}
			c.Defaults = q.Defaults
		}
		c.Members, c.Enabled = q.Members, q.Web
		if op == "pause" {
			c.Enabled = q.Paused
		}
		if op == "rename" {
			c.ID, c.Title, c.NamesRevision = q.MemberID, q.DisplayName, q.NamesRevision
		}
		if op == "avatar" {
			c.ID, c.Title, c.AvatarRevision = q.MemberID, q.AvatarID, q.AvatarRevision
		}
		var v coord.GroupView
		if err := client.Coordinate(ctx, c, &v); err != nil {
			return nil, err
		}
		if (op == "pause" || op == "configure") && len(v.Assistants) > 0 && v.Revision != q.Revision {
			tasks.invalidateReviews(ctx, q.GroupID, v.Revision)
		}
		if remote {
			for i := range v.Assistants {
				if !v.Assistants[i].Web {
					v.Assistants[i].Paused = true
				}
			}
		}
		if v.Owner == tasks.CoreID() {
			for _, a := range v.Assistants {
				var pin assistantPin
				if metaRead(ctx, tasks.core.Store.db, profileKey(v.GroupID, a.ID), &pin) == nil {
					if a.Kind == "agy" {
						v.Google = pin.Google
					}
					if pin.Login != "" {
						if v.Accounts == nil {
							v.Accounts = map[string]bool{}
						}
						v.Accounts[a.Kind] = true
					}
				}
			}
		}
		return tasks.withRoomReplies(ctx, client, v, op == "configure" && q.StartReplies && q.Revision == 0)
	case "posts":
		c.After = q.Before
		var v coord.GroupHistory
		if err := client.Coordinate(ctx, c, &v); err != nil {
			return nil, err
		}
		if err := tasks.reviewProgress(ctx, q.GroupID, &v); err != nil {
			return nil, err
		}
		return v, nil
	case "materials":
		c.After = q.Before
		var v coord.MaterialPage
		err := client.Coordinate(ctx, c, &v)
		return v, err
	case "material":
		c.ID = q.MaterialID
		var v coord.RoomMaterial
		err := client.Coordinate(ctx, c, &v)
		return v, err
	default:
		c.Upload, c.MaterialID, c.UseRoomTools = q.Upload, q.MaterialID, q.UseTools
		c.Document = q.Document
		c.Library = q.Library
		c.ID, c.Text, c.Targets = q.RequestID, q.Text, q.Targets
		if len(q.Recipients) > 0 {
			if !q.Confirmed {
				return nil, ErrPermissionDenied
			}
			c.Action = prefix + "assistant.send"
			c.Recipients = q.Recipients
			return tasks.sendReview(ctx, client, c, remote)
		}
		var record coord.Record
		if err := client.Coordinate(ctx, c, &record); err != nil {
			return nil, err
		}
		return struct {
			ID string `json:"id"`
		}{record.ID}, nil
	}
}
