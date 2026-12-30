package chatui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/endview/freeagent/internal/apppaths"
)

// TestMain points the default keys file at a temporary directory so no Chat
// UI test can read or write the user's real keys.
func TestMain(m *testing.M) {
	name := filepath.Base(os.Args[0])
	switch name {
	case "codex", "codex.exe", "claude", "claude.exe":
		os.Exit(assistantFixture(name[:len(name)-len(filepath.Ext(name))]))
	}
	dir, err := os.MkdirTemp("", "freeagent-chatui-keys-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	_ = os.Setenv(apppaths.KeysFileEnv, filepath.Join(dir, "keys.json"))
	_ = os.Setenv("XDG_CONFIG_HOME", dir)
	_ = os.Setenv("APPDATA", dir)
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
