package harness

import (
	"context"
	"strings"
	"time"
)

type mentionDecision struct {
	ID       string `json:"id"`
	Member   string `json:"member"`
	Tool     string `json:"tool"`
	Preview  string `json:"preview"`
	owner    string
	decision chan bool
}

func mentionPrincipal(ctx context.Context) string {
	if admin, ok := publicAdministratorFrom(ctx); ok {
		return "admin/" + admin.id
	}
	return InteractivePrincipal(ctx, "local")
}
func (c *Collaboration) approvalFor(owner string, member MemberProfile) ApprovalFunc {
	return func(ctx context.Context, call ToolCall, p PreparedTool) (bool, error) {
		d := &mentionDecision{ID: newID(), Member: member.ID, Tool: call.Name, Preview: p.Preview, owner: owner, decision: make(chan bool, 1)}
		c.mu.Lock()
		if c.pending == nil {
			c.pending = map[string]*mentionDecision{}
		}
		c.pending[member.ID] = d
		c.mu.Unlock()
		defer func() { c.mu.Lock(); delete(c.pending, member.ID); c.mu.Unlock() }()
		select {
		case approved := <-d.decision:
			return approved, nil
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(15 * time.Minute):
			return false, nil
		}
	}
}
func (c *Collaboration) decideMember(ctx context.Context, q MentionRequest) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	d := c.pending[q.Target]
	if d == nil || d.ID != q.Decision || d.owner != mentionPrincipal(ctx) {
		return ErrPermissionDenied
	}
	delete(c.pending, q.Target)
	d.decision <- q.Action == "approve"
	return nil
}
func (c *Collaboration) decisionFor(ctx context.Context, member string) *mentionDecision {
	c.mu.Lock()
	defer c.mu.Unlock()
	d := c.pending[member]
	if d == nil || d.owner != mentionPrincipal(ctx) {
		return nil
	}
	return d
}

func mentionToolAllowed(name string, member MemberProfile) bool {
	switch name {
	case "file_create", "file_edit", "file_batch_edit":
		return member.Directory != "" && member.Write
	case "command_run":
		return member.Directory == "." && member.Command
	case "web_search", "http_get", "web_fetch":
		return member.Network
	}
	return member.Directory == "." && member.Integrations && (strings.HasPrefix(name, "mcp_") || strings.HasPrefix(name, extensionToolPrefix) || strings.HasPrefix(name, "skill_"))
}
