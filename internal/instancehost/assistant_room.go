package instancehost

import "context"

func DefaultAdminWorkspaceRoot() string {
	root, _ := defaultWorkspaceRoot()
	return root
}

// PrepareRoom runs only for a confirmed, trusted-local invitation on the
// default Owner. Never guess which of several existing services to join.
func (m *Manager) PrepareRoom(ctx context.Context) error {
	lifecycle, ok := m.Backend.(MailboxLifecycle)
	pair, canPair := m.Backend.(PairBackend)
	if !ok || !canPair {
		return fail("local_only", "请先在本机建立连接")
	}
	rows, e := m.Backend.List(ctx)
	if e != nil {
		return e
	}
	var name string
	for _, item := range rows {
		if !item.Named && item.CoreID == m.CoreID && !item.Paired {
			name = item.Name
		}
	}
	if name == "" {
		return fail("target", "当前实例不能自动加入")
	}
	boxes, e := pair.Mailboxes()
	if e != nil {
		return e
	}
	if len(boxes) > 1 {
		return fail("target", "请选择协作连接")
	}
	var box Mailbox
	if len(boxes) == 0 {
		id, err := lifecycle.InitMailbox(ctx, "team")
		if err != nil {
			return err
		}
		box, e = lifecycle.InspectMailbox("team")
		if e != nil || id != box.CoreID {
			return fail("target", "连接已变更")
		}
	} else {
		box = boxes[0]
	}
	if box.State != "running" {
		if _, e = lifecycle.StartMailbox(ctx, box.Name, box.CoreID); e != nil {
			return e
		}
	}
	source := "relay"
	if wizard, ok := m.Backend.(WizardBackend); ok {
		if defaults, e := wizard.WizardDefaults(ctx, m.CoreID); e == nil && defaults.ModelSource != "" {
			source = defaults.ModelSource
		}
	}
	return pair.Pair(ctx, name, box.Name, source)
}
