package harness

import "context"

func (s *Service) bindMember(ctx context.Context, chat string) error {
	id, err := memberForChat(ctx, s.Store.db, chat)
	if err != nil || id == defaultMember {
		return err
	}
	if _, remote := PublicEntryFrom(ctx); remote || s.channel != nil || s.remoteEntry != nil || s.guard != nil || s.roomTurn != nil {
		return ErrPermissionDenied
	}
	if err = mailboxConversationLocal(ctx, s.Store.db, chat); err != nil {
		return err
	}
	r, err := roster(ctx, s.Store.db)
	if err != nil {
		return err
	}
	p, err := r.byID(id)
	if err != nil {
		return err
	}
	if err = p.available(s.Config); err != nil {
		return err
	}
	s.member = &p
	s.memory = &memoryRunPolicy{AgentID: "member-" + id}
	s.capabilities = &CapabilitySelection{}
	s.controlToolsDisabled = true
	s.commandManagementDisabled = true
	s.serviceManagementDisabled = true
	s.contextToolsDisabled = true
	return nil
}

func (s *Service) checkMember() error {
	p := s.member
	if p == nil {
		return nil
	}
	r, err := roster(context.Background(), s.Store.db)
	if err != nil {
		return err
	}
	now, err := r.byID(p.ID)
	if err != nil || now.Archived || now.Disabled || now.Directory != p.Directory || s.childBudget != nil && (!r.Enabled || now != *p) {
		return ErrPermissionRevoked
	}
	return nil
}
func (s *Service) memberTools() ToolRunner {
	if s.childBudget != nil {
		if s.operationsDenied() {
			return deniedTools{}
		}
		if scoped, ok := s.Tools.(*assignedTools); ok {
			return scoped
		}
		return deniedTools{}
	}
	if s.operationsDenied() || s.Tools == nil || s.member.Directory == "" {
		return deniedTools{}
	}
	role := RoleProfile{Paths: []string{s.member.Directory}}
	for _, d := range s.Tools.Definitions() {
		if d.Effect == EffectRead && (d.Name == "file_read" || d.Name == "file_search" || d.Name == "file_list") {
			role.Tools = append(role.Tools, d.Name)
		}
	}
	base, err := newAssignedTools(s.Tools, role)
	if err != nil {
		return deniedTools{}
	}
	return base
}
