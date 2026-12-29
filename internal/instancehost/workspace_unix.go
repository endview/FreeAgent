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
		if os.Getenv("FREEAGENT_DATA_DIR") == filepath.Join(home, "data", "Harness-pg-v1") {
			return filepath.Join(home, "workspaces"), nil
		}
		return "/srv/freeagent-workspaces", nil
	}
	return filepath.Join(home, "FreeAgent 工作区"), nil
}
