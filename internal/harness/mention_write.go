package harness

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// Coordinate all local writers, including the main assistant. No write lease
// is held while a human is reviewing a proposal.
var workspaceWriters sync.Map

func (s *Service) workspaceWriter(ctx context.Context, supervisedCommand bool) (func(), error) {
	root, err := filepath.EvalSymlinks(s.Config.Workspace)
	if err != nil {
		return nil, err
	}
	if runtime.GOOS == "windows" {
		root = strings.ToLower(root)
	}
	v, _ := workspaceWriters.LoadOrStore(root, make(chan struct{}, 1))
	slot := v.(chan struct{})
	select {
	case slot <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	release := func() { <-slot }
	// The command supervisor admits compatible services and returns a
	// recorded rejection for overlapping commands. Other writers must wait
	// for the owned processes to exit before changing their workspace.
	if !supervisedCommand && s.commands != nil && s.commands.hasActive() {
		release()
		return nil, ErrActiveRun
	}
	var blocked bool
	err = s.Store.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM fa.attempts a
  JOIN fa.runs r ON r.id=a.run_id JOIN fa.conversations c ON c.id=r.conversation_id
  LEFT JOIN fa.meta m ON m.key='attempt/dispatch-contract/'||a.id
  WHERE c.workspace=$1 AND a.kind='tool' AND a.status='unknown'
  AND (a.request_doc->>'Name'='command_run' OR starts_with(a.request_doc->>'Name','file_') OR starts_with(a.request_doc->>'Name','mcp_') OR starts_with(a.request_doc->>'Name','ext_'))
  AND COALESCE(m.document->>'effect','modify')!='read' AND NOT `+resolvedAttemptSQL+`)`, s.Config.Workspace).Scan(&blocked)
	if err != nil || blocked {
		release()
		if err != nil {
			return nil, err
		}
		return nil, ErrUnknownResult
	}
	return release, nil
}

func workspaceAction(name string) bool {
	return name == "command_run" || strings.HasPrefix(name, "file_") || strings.HasPrefix(name, "mcp_") || strings.HasPrefix(name, extensionToolPrefix)
}
