package harness

import (
	"context"
	"strings"
)

// Start with the parent conversation's narrowed tool view. The role selector
// can only remove definitions from it, never activate another MCP server.
func (s *Service) mentionTools(ctx context.Context, chat, run string, integrations bool) (ToolRunner, error) {
	selection, err := s.Store.selectedCapabilities(ctx, chat, s.Config)
	if err != nil {
		return nil, err
	}
	base := s.Tools
	switch t := base.(type) {
	case *RuntimeTools:
		base = t.ForCapabilities(selection)
	case *RuntimeToolView:
		base = t.ForCapabilities(selection)
	case *ToolRuntimeManager:
		base = t.Acquire().ForCapabilities(selection)
	}
	if !integrations {
		return base, nil
	}
	scope := s.runCopy()
	scope.capabilities = &selection
	if err = scope.loadSkills(ctx, ""); err != nil {
		return nil, err
	}
	base = scope.skillToolRunner(base)
	if scope.extensions != nil {
		scope.extensionToolDefs = nil
		for _, id := range selection.Extensions {
			def, e := scope.extensions.definition(id)
			if e != nil || !def.Manifest.Tools {
				continue
			}
			defs, e := scope.extensions.extensionTools(ctx, id)
			if e != nil {
				continue
			}
			for _, tool := range defs {
				if !tool.LocalOnly {
					scope.extensionToolDefs = append(scope.extensionToolDefs, tool)
				}
			}
		}
		base = scope.extensionToolRunner(base, run)
	}
	return base, nil
}

func mentionIntegrations(plan CollaborationPlan) bool {
	for _, role := range plan.Roles {
		for _, name := range role.Tools {
			if strings.HasPrefix(name, extensionToolPrefix) || strings.HasPrefix(name, "skill_") || strings.HasPrefix(name, "mcp_") {
				return true
			}
		}
	}
	return false
}
