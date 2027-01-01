package harness

import (
	"context"
	"database/sql"
	"errors"
	"github.com/endview/freeagent/internal/corename"
	"slices"
	"strings"
)

const rosterKey = "members/v1"
const memberLink = "member/chat/"
const defaultMember = "default"

type MemberProfile struct {
	Write        bool   `json:"write,omitempty"`
	Command      bool   `json:"command,omitempty"`
	Network      bool   `json:"network,omitempty"`
	Integrations bool   `json:"integrations,omitempty"`
	ID           string `json:"id"`
	Revision     uint64 `json:"revision"`
	Name         string `json:"name"`
	Avatar       string `json:"avatar,omitempty"`
	Role         string `json:"role,omitempty"`
	Model        string `json:"model,omitempty"`
	Directory    string `json:"directory,omitempty"`
	Disabled     bool   `json:"disabled,omitempty"`
	Archived     bool   `json:"archived,omitempty"`
}
type MemberRoster struct {
	Revision uint64          `json:"revision"`
	Enabled  bool            `json:"enabled"`
	Members  []MemberProfile `json:"members"`
}
type MemberCommand struct {
	room         bool
	accepted     func(Run)
	Action       string        `json:"action"`
	Revision     uint64        `json:"revision"`
	Member       MemberProfile `json:"member"`
	Enabled      bool          `json:"enabled"`
	Conversation string        `json:"conversation_id"`
	Targets      []string      `json:"targets"`
	Prompt       string        `json:"prompt"`
	Request      string        `json:"request_key"`
	Digest       string        `json:"digest"`
}

func roster(ctx context.Context, db metaReader) (MemberRoster, error) {
	var r MemberRoster
	err := metaRead(ctx, db, rosterKey, &r)
	if errors.Is(err, sql.ErrNoRows) {
		return MemberRoster{Members: []MemberProfile{}}, nil
	}
	return r, err
}
func (r MemberRoster) byID(id string) (MemberProfile, error) {
	if id == defaultMember {
		return MemberProfile{ID: id, Name: "默认助手"}, nil
	}
	for _, p := range r.Members {
		if p.ID == id {
			return p, nil
		}
	}
	return MemberProfile{}, ErrPermissionDenied
}
func (p MemberProfile) available(config Config) error {
	if p.Disabled || p.Archived {
		return ErrPermissionRevoked
	}
	if p.Model != "" {
		if _, ok := config.Models[p.Model]; !ok {
			return ErrModelCapability
		}
	}
	return nil
}

func (r *MemberRoster) apply(c MemberCommand, config Config) error {
	if c.Revision != r.Revision {
		return ErrControlStaleRevision
	}
	switch c.Action {
	case "enable":
		r.Enabled = c.Enabled
	case "save":
		p := c.Member
		p.Name = strings.TrimSpace(p.Name)
		if p.Name == "" || len([]rune(p.Name)) > 48 || hasControl(p.Name) || len(p.Role) > 4096 || p.Name == "默认助手" || strings.EqualFold(p.Name, defaultMember) || p.Avatar != "" && !corename.ValidAvatar(p.Avatar) {
			return ErrRequestKey
		}
		if p.Directory != "" {
			dir, err := scopePath(p.Directory)
			if err != nil || len(dir) > 512 || hasControl(dir) {
				return ErrPathNotAllowed
			}
			p.Directory = dir
		}
		if p.Write && p.Directory == "" || (p.Command || p.Integrations) && p.Directory != "." {
			return ErrPathNotAllowed
		}
		for _, other := range r.Members {
			if !p.Archived && !other.Archived && other.ID != p.ID && strings.EqualFold(other.Name, p.Name) {
				return ErrRequestKey
			}
		}
		if !p.Disabled && !p.Archived {
			if err := p.available(config); err != nil {
				return err
			}
		}
		if p.ID == "" {
			if len(r.Members) >= 256 || p.Revision != 0 || p.Archived || p.Disabled {
				return ErrRequestKey
			}
			p.ID = newID()
			p.Revision = 1
			r.Members = append(r.Members, p)
		} else {
			i := slices.IndexFunc(r.Members, func(m MemberProfile) bool { return m.ID == p.ID })
			if i < 0 || r.Members[i].Revision != p.Revision {
				return ErrControlStaleRevision
			}
			p.Revision++
			r.Members[i] = p
		}
	default:
		return ErrRequestKey
	}
	r.Revision++
	return nil
}

func memberForChat(ctx context.Context, db metaReader, chat string) (string, error) {
	var id string
	err := metaRead(ctx, db, memberLink+chat, &id)
	if errors.Is(err, sql.ErrNoRows) {
		return defaultMember, nil
	}
	if err == nil && id == "" {
		return "", ErrStoreFormat
	}
	return id, err
}
func saveMemberTx(ctx context.Context, tx *sql.Tx, c MemberCommand, config Config) (MemberRoster, error) {
	var r MemberRoster
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(36042791)"); err != nil {
		return r, err
	}
	r, err := roster(ctx, tx)
	if err != nil {
		return r, err
	}
	if err = r.apply(c, config); err != nil {
		return r, err
	}
	return r, metaWrite(ctx, tx, rosterKey, r)
}
func (t *TaskService) MemberCommand(ctx context.Context, c MemberCommand) (any, error) {
	if _, ok := PublicEntryFrom(ctx); ok {
		return nil, ErrPermissionDenied
	}
	db := t.core.Store.db
	r, err := roster(ctx, db)
	if err != nil {
		return nil, err
	}
	switch c.Action {
	case "cli":
		return t.cliGrant(ctx, c)
	case "room.post", "room.list":
		return t.localRoom(ctx, c, r)
	case "list":
		if c.Conversation != "" && mailboxConversationLocal(ctx, db, c.Conversation) != nil {
			return nil, ErrPermissionDenied
		}
		current, err := memberForChat(ctx, db, c.Conversation)
		if err != nil {
			return nil, err
		}
		var latest string
		if c.Conversation != "" && current == defaultMember {
			err = db.QueryRowContext(ctx, `SELECT id FROM fa.runs WHERE conversation_id=$1 AND EXISTS(SELECT 1 FROM fa.meta WHERE key='member-review/'||fa.runs.id) ORDER BY created_at DESC LIMIT 1`, c.Conversation).Scan(&latest)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
		}
		grants, e := mentionGrants(ctx, db)
		if e != nil {
			return nil, e
		}
		kinds := []string{}
		for _, g := range grants {
			kinds = append(kinds, g.Kind)
		}
		return map[string]any{"external": kinds, "roster": r, "current": current, "core_id": t.CoreID(), "latest": latest}, nil
	case "save", "enable":
		if c.Digest == "" {
			if err := r.apply(c, t.Config()); err != nil {
				return nil, err
			}
			return map[string]any{"digest": contentHash(mustJSON(c))}, nil
		}
		digest := c.Digest
		c.Digest = ""
		if contentHash(mustJSON(c)) != digest {
			return nil, ErrApprovalChanged
		}
		tx, e := db.BeginTx(ctx, nil)
		if e != nil {
			return nil, e
		}
		defer tx.Rollback()
		r, e = saveMemberTx(ctx, tx, c, t.Config())
		if e != nil {
			return nil, e
		}
		return r, tx.Commit()

	case "review", "report", "summary", "stop":
		return t.memberReview(ctx, c, r)
	case "open":
		p, e := r.byID(c.Member.ID)
		if e != nil {
			return nil, e
		}
		if e = p.available(t.Config()); e != nil {
			return nil, e
		}
		if p.ID == defaultMember {
			return t.NewConversation(ctx, p.Name)
		}
		return t.core.Store.createMemberConversation(ctx, LocalSpaceID, p.Name, t.Config().Workspace, p.ID)
	default:
		return nil, ErrRequestKey
	}
}
