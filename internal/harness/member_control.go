package harness

import (
	"context"
	"encoding/json"
	"fmt"
)

type memberChange struct {
	Action   string        `json:"action"`
	Revision uint64        `json:"revision"`
	Member   MemberProfile `json:"member,omitempty"`
	Enabled  bool          `json:"enabled,omitempty"`
}

func parseMemberChange(ctx context.Context, raw json.RawMessage, db metaReader) (MemberCommand, error) {
	var a memberChange
	if _, remote := PublicEntryFrom(ctx); remote {
		return MemberCommand{}, ErrPermissionDenied
	}
	if err := decodeControlJSON(raw, &a); err != nil {
		return MemberCommand{}, err
	}
	if a.Action == "save" && a.Member.ID != "" {
		r, err := roster(ctx, db)
		if err != nil {
			return MemberCommand{}, err
		}
		old, err := r.byID(a.Member.ID)
		if err != nil {
			return MemberCommand{}, err
		}
		if old.Revision != a.Member.Revision {
			return MemberCommand{}, ErrControlStaleRevision
		}
		var patch struct {
			Member json.RawMessage `json:"member"`
		}
		if err = json.Unmarshal(raw, &patch); err != nil {
			return MemberCommand{}, err
		}
		if err = json.Unmarshal(patch.Member, &old); err != nil {
			return MemberCommand{}, err
		}
		a.Member = old
	}
	return MemberCommand{Action: a.Action, Revision: a.Revision, Member: a.Member, Enabled: a.Enabled}, nil
}
func (s *ControlService) planMemberChange(ctx context.Context, record *controlRecord) error {
	c, err := parseMemberChange(ctx, record.Arguments, s.core.Store.db)
	if err != nil {
		return err
	}
	if chat := record.Operation.ConversationID; chat != "" && mailboxConversationLocal(ctx, s.core.Store.db, chat) != nil {
		return ErrPermissionDenied
	}
	r, err := roster(ctx, s.core.Store.db)
	if err != nil {
		return err
	}
	resource := "agents"
	record.Operation.ResourceIDs = []string{resource}
	record.Before = map[string]json.RawMessage{resource: mustJSON(r.Revision)}
	before := "新成员"
	if c.Action == "enable" {
		before = fmt.Sprintf("多人协作 %t", r.Enabled)
	} else if c.Member.ID != "" {
		old, e := r.byID(c.Member.ID)
		if e != nil {
			return e
		}
		old.Role = ""
		before = string(mustJSON(old))
	}
	if err = r.apply(c, s.core.currentConfig()); err != nil {
		return err
	}
	record.After = map[string]json.RawMessage{resource: record.Arguments}
	record.Operation.Preview = fmt.Sprintf("本 Core · 成员配置（修订 %d）\n原值：%s\n新值：%s", c.Revision, before, record.Arguments)
	return nil
}
func (s *ControlService) applyMemberChange(ctx context.Context, record *controlRecord) error {
	c, err := parseMemberChange(ctx, record.Arguments, s.core.Store.db)
	if err != nil {
		return err
	}
	tx, err := s.core.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if chat := record.Operation.ConversationID; chat != "" && mailboxConversationLocal(ctx, tx, chat) != nil {
		return ErrPermissionDenied
	}
	if _, err = saveMemberTx(ctx, tx, c, s.core.currentConfig()); err != nil {
		return err
	}
	return tx.Commit()
}
