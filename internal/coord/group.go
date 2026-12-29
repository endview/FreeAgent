package coord

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/endview/freeagent/internal/corename"
	"slices"
	"strings"
)

// Each mailbox has one default room. It is a regular room for the existing
// reply worker, but can only be published with an explicit group decision.
func (s *Server) groupRoomID() string { return "group-room-" + s.Mailbox.CoordID }

type GroupView struct {
	ReplyEnabled     bool              `json:"reply_enabled"`
	ReplyRevision    int64             `json:"reply_revision"`
	ReplyTools       bool              `json:"reply_tools"`
	ReplySpace       string            `json:"reply_space,omitempty"`
	ReplySetupFailed bool              `json:"reply_setup_failed,omitempty"`
	Accounts         map[string]bool   `json:"cli_accounts,omitempty"`
	Google           bool              `json:"agy_google,omitempty"` // Set only by the local hosting Core.
	Assistants       []Assistant       `json:"assistants,omitempty"`
	MemberAvatars    map[string]string `json:"member_avatars,omitempty"`
	AvatarRevision   int64             `json:"avatar_revision,omitempty"`
	MemberNames      map[string]string `json:"member_names,omitempty"`
	NamesRevision    int64             `json:"names_revision,omitempty"`
	State            string            `json:"state"`
	GroupID          string            `json:"group_id,omitempty"`
	Self             string            `json:"self,omitempty"`
	Owner            string            `json:"owner,omitempty"`
	Revision         int64             `json:"revision,omitempty"`
	Members          []string          `json:"members,omitempty"`
	Paired           []string          `json:"paired,omitempty"`
	Web              bool              `json:"web,omitempty"`
	Paused           bool              `json:"paused,omitempty"`
}

type GroupPost struct {
	Streams    map[string]string `json:"streams,omitempty"`
	Progress   map[string]string `json:"progress,omitempty"`
	Recipients []Recipient       `json:"recipients,omitempty"`
	Author     *Assistant        `json:"assistant,omitempty"`
	Parent     string            `json:"parent,omitempty"`
	Material   *MaterialRef      `json:"material,omitempty"`
	UseTools   bool              `json:"use_tools,omitempty"`
	UsedTools  []string          `json:"used_tools,omitempty"`
	ID         string            `json:"id"`
	Owner      string            `json:"owner"`
	Sequence   int64             `json:"sequence"`
	Kind       string            `json:"kind"`
	Text       string            `json:"text"`
	Targets    []string          `json:"targets,omitempty"`
}

type GroupHistory struct {
	AvatarRevision int64       `json:"avatar_revision,omitempty"`
	NamesRevision  int64       `json:"names_revision,omitempty"`
	Posts          []GroupPost `json:"posts"`
	More           bool        `json:"more"`
	Revision       int64       `json:"revision"`
}

func groupHistory(ctx context.Context, tx *sql.Tx, r Record, before int64) (GroupHistory, error) {
	v := GroupHistory{Posts: []GroupPost{}, Revision: r.Revision}
	rows, err := tx.QueryContext(ctx, `SELECT id,owner,seq,body FROM collaboration.records
		WHERE kind='post' AND body->>'room'=$1 AND ($2::bigint=0 OR seq<$2) ORDER BY seq DESC LIMIT 51`, r.ID, before)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(v.Posts) == 50 {
			v.More = true
			break
		}
		var p GroupPost
		var raw []byte
		var body Post
		if err := rows.Scan(&p.ID, &p.Owner, &p.Sequence, &raw); err != nil {
			return v, err
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			return v, err
		}
		p.Text, p.Targets, p.Kind = body.Text, body.Targets, body.Kind
		p.Parent = body.Parent
		p.Recipients, p.Author = body.Recipients, body.Author
		p.Material, p.UseTools, p.UsedTools = body.Material, body.UseTools, body.UsedTools
		v.Posts = append(v.Posts, p)
	}
	slices.Reverse(v.Posts)
	return v, rows.Err()
}

func (s *Server) groupCommand(ctx context.Context, tx *sql.Tx, core string, c Command) (any, *Command, error) {
	var v GroupView
	roomID := s.groupRoomID()
	r, err := load(ctx, tx, roomID)
	exists := err == nil
	if !exists && !errors.Is(err, sql.ErrNoRows) {
		return v, nil, err
	}
	var room Room
	if exists && (r.Kind != "room" || json.Unmarshal(r.Body, &room) != nil || !room.Group) {
		return v, nil, fail("conflict") // Never adopt/publish an existing private record.
	}
	web := strings.HasPrefix(c.Action, "group.web.")
	op := strings.TrimPrefix(strings.TrimPrefix(c.Action, "group."), "web.")
	if web && op == "get" && !exists {
		return GroupView{State: "unconfigured"}, nil, nil
	}
	if (exists && !member(core, r.Owner, room.Members)) || (web && (!exists || !room.Web)) {
		if op == "get" {
			return GroupView{State: "unavailable"}, nil, nil
		}
		return v, nil, fail("forbidden")
	}
	v = GroupView{State: "unconfigured", GroupID: s.Mailbox.CoordID, Self: core}
	if exists {
		v.Assistants = room.Assistants
		v.MemberAvatars, v.AvatarRevision = room.MemberAvatars, room.AvatarRevision
		v.MemberNames, v.NamesRevision = room.MemberNames, room.NamesRevision
		v.State, v.Owner, v.Revision, v.Web, v.Paused = "ready", r.Owner, r.Revision, room.Web, room.Paused
		v.Members = append([]string{r.Owner}, room.Members...)
	}
	if !web && strings.HasPrefix(op, "tool.") && exists && c.Target == roomID {
		result, err := s.roomTool(ctx, tx, core, c, r, room)
		return result, nil, err
	}
	if op != "get" && c.Target != v.GroupID {
		return v, nil, fail("stale_revision")
	}
	switch op {
	case "assistants":
		if web || (exists && core != r.Owner) {
			return v, nil, fail("forbidden")
		}
		if c.Revision != r.Revision || c.NamesRevision != room.NamesRevision || c.AvatarRevision != room.AvatarRevision {
			return v, nil, fail("stale_revision")
		}
		if !validAssistants(room, c.Assistants) || !exists && len(c.Assistants) == 0 {
			return v, nil, fail("invalid_members")
		}
		if !exists {
			r = Record{Kind: "room", Owner: core, ID: roomID}
			room.Group, room.Title = true, "Core 群聊"
			room.Web = c.Enabled
		}
		if exists && slices.EqualFunc(room.Assistants, c.Assistants, func(a, b Assistant) bool {
			a.Name, a.Avatar = b.Name, b.Avatar
			return a == b
		}) {
			for i, a := range c.Assistants {
				if room.Assistants[i].Name != a.Name {
					room.NamesRevision++
				}
				if room.Assistants[i].Avatar != a.Avatar {
					room.AvatarRevision++
				}
			}
			room.Assistants = c.Assistants
			if _, err := tx.ExecContext(ctx, "UPDATE collaboration.records SET body=$1 WHERE id=$2", string(encode(room)), roomID); err != nil {
				return v, nil, err
			}
			return s.groupCommand(ctx, tx, core, Command{Action: "group.get"})
		}
		room.Assistants = c.Assistants
		if err = save(ctx, tx, &r, room); err != nil {
			return v, nil, err
		}
		return s.groupCommand(ctx, tx, core, Command{Action: "group.get"})
	case "assistant.check", "assistant.reply":
		return assistantCommand(ctx, tx, core, c, r, room, web, op)
	case "get", "configure":
		if web && op != "get" {
			return v, nil, fail("forbidden")
		}
		if !web {
			rows, err := tx.QueryContext(ctx, "SELECT core_id FROM mailbox.members WHERE NOT revoked ORDER BY core_id")
			if err != nil {
				return v, nil, err
			}
			defer rows.Close()
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					return v, nil, err
				}
				v.Paired = append(v.Paired, id)
			}
			if err := rows.Err(); err != nil {
				return v, nil, err
			}
		}
		if op == "get" {
			return v, nil, nil
		}
		if exists && r.Owner != core {
			return v, nil, fail("forbidden")
		}
		if c.Revision != v.Revision {
			return v, nil, fail("stale_revision")
		}
		members := slices.Clone(c.Members)
		slices.Sort(members)
		if len(members)+len(room.Assistants) > 32 || (!exists && len(members) == 0) {
			return v, nil, fail("invalid_members")
		}
		for i, id := range members {
			if id == core || !slices.Contains(v.Paired, id) || (i > 0 && members[i-1] == id) {
				return v, nil, fail("invalid_members")
			}
		}
		if !exists {
			r = Record{Kind: "room", Owner: core, ID: roomID}
		}
		room.Title, room.Group, room.Web, room.Members = "Core 群聊", true, c.Enabled, members
		for id := range room.MemberAvatars {
			if !member(id, core, members) {
				delete(room.MemberAvatars, id)
			}
		}
		for id := range room.MemberNames {
			if !member(id, core, members) {
				delete(room.MemberNames, id)
			}
		}
		if err := save(ctx, tx, &r, room); err != nil {
			return v, nil, err
		}
		v.State, v.Owner, v.Revision, v.Web = "ready", core, r.Revision, room.Web
		v.Members = append([]string{core}, members...)
		return v, nil, nil
	case "avatar":
		if !exists || r.Owner != core || !slices.Contains(v.Members, c.ID) {
			return v, nil, fail("forbidden")
		}
		if c.Revision != r.Revision || c.AvatarRevision != room.AvatarRevision {
			return v, nil, fail("stale_revision")
		}
		if !corename.ValidAvatar(c.Title) {
			return v, nil, fail("invalid_avatar")
		}
		if room.MemberAvatars[c.ID] == c.Title {
			return v, nil, nil
		}
		if room.MemberAvatars == nil {
			room.MemberAvatars = map[string]string{}
		}
		if c.Title == "" {
			delete(room.MemberAvatars, c.ID)
		} else {
			room.MemberAvatars[c.ID] = c.Title
		}
		room.AvatarRevision++
		_, err := tx.ExecContext(ctx, "UPDATE collaboration.records SET body=$1 WHERE id=$2", string(encode(room)), roomID)
		v.MemberAvatars, v.AvatarRevision = room.MemberAvatars, room.AvatarRevision
		return v, nil, err
	case "rename":
		if !exists || r.Owner != core || !slices.Contains(v.Members, c.ID) {
			return v, nil, fail("forbidden")
		}
		if c.Revision != r.Revision || c.NamesRevision != room.NamesRevision {
			return v, nil, fail("stale_revision")
		}
		name, valid := corename.Normalize(c.Title)
		if !valid {
			return v, nil, fail("invalid_member_name")
		}
		if name != "" {
			for _, a := range room.Assistants {
				if strings.EqualFold(a.Name, name) {
					return v, nil, fail("duplicate_member_name")
				}
			}
			for _, id := range v.Members {
				if id != c.ID && (strings.EqualFold(id, name) || strings.EqualFold(room.MemberNames[id], name)) {
					return v, nil, fail("duplicate_member_name")
				}
			}
		}
		if room.MemberNames[c.ID] == name {
			return v, nil, nil
		}
		if room.MemberNames == nil {
			room.MemberNames = map[string]string{}
		}
		if name == "" {
			delete(room.MemberNames, c.ID)
		} else {
			room.MemberNames[c.ID] = name
		}
		// Names are not the audience revision: a cosmetic edit must not cancel a running reply.
		room.NamesRevision++
		_, err := tx.ExecContext(ctx, "UPDATE collaboration.records SET body=$1 WHERE id=$2", string(encode(room)), roomID)
		v.MemberNames, v.NamesRevision = room.MemberNames, room.NamesRevision
		return v, nil, err
	case "pause":
		if !exists || core != r.Owner {
			return v, nil, fail("forbidden")
		}
		if c.Revision != r.Revision {
			return v, nil, fail("stale_revision")
		}
		room.Paused = c.Enabled
		if err := save(ctx, tx, &r, room); err != nil {
			return v, nil, err
		}
		v.Paused, v.Revision = room.Paused, r.Revision
		return v, nil, nil
	case "materials", "material":
		if !exists {
			return v, nil, fail("forbidden")
		}
		if op == "material" {
			d, e := readRoomMaterial(ctx, tx, roomID, c.ID)
			return d, nil, e
		}
		page, e := listRoomMaterials(ctx, tx, roomID, c.After)
		return page, nil, e
	case "posts", "send", "assistant.send":
		if !exists {
			return v, nil, fail("forbidden")
		}
		if op == "posts" {
			history, err := groupHistory(ctx, tx, r, c.After)
			history.NamesRevision = room.NamesRevision
			history.AvatarRevision = room.AvatarRevision
			return history, nil, err
		}
		if room.Paused || c.Revision != r.Revision {
			return v, nil, fail("stale_revision")
		}
		if !validID(c.ID) || len(c.ID) > 80 || (strings.TrimSpace(c.Text) == "" && c.Upload == nil && c.MaterialID == "") {
			return v, nil, fail("invalid_message")
		}
		post := Post{UseTools: c.UseRoomTools}
		if op == "assistant.send" {
			if core != r.Owner || !validRecipients(room, c, web) {
				return v, nil, fail("forbidden")
			}
			post.Recipients, post.PublicOrigin, post.RoomRevision = c.Recipients, web, r.Revision
			post.ReviewHash = ReviewHash(c)
		} else if len(c.Recipients) > 0 {
			return v, nil, fail("forbidden")
		}
		if post.UseTools {
			if len(c.Targets) == 0 {
				return v, nil, fail("invalid_message")
			}
			post.RoomRevision = r.Revision
		}
		post.Material, err = s.materialForPost(ctx, tx, roomID, core, c)
		if err != nil {
			return v, nil, err
		}
		return v, &Command{Action: "post.append", ID: "group-post-" + c.ID, Target: roomID, Text: c.Text, Targets: c.Targets, roomPost: &post}, nil
	default:
		return v, nil, fail("forbidden")
	}
}
