//go:build !windows

package instancehost

import (
	"os"
	"path/filepath"
	"strings"
)

func defaultWorkspaceRoot() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if os.Getenv("INVOCATION_ID") != "" || strings.HasPrefix(home, "/var/lib/") || home == "/nonexistent" {
		return "/srv/freeagent-workspaces", nil
	}
	return filepath.Join(home, "FreeAgent 工作区"), nil
}
