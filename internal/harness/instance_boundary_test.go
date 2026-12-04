package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/endview/freeagent/internal/apppaths"
	"github.com/endview/freeagent/internal/postgres"
)

func TestCopiedCoreCannotOpenBeforeRecovery(t *testing.T) {
	core, _, _ := testHarness(t, EchoModel{})
	copy := t.TempDir()
	for _, name := range []string{"config.json", postgres.ConfigFile} {
		raw, err := os.ReadFile(filepath.Join(core.Store.DataDir(), name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(copy, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if store, err := OpenStore(t.Context(), copy); err == nil {
		store.Close()
		t.Fatal("copied identity started")
	} else if !strings.Contains(err.Error(), "duplicate core identity") {
		t.Fatal(err)
	}
	chat := conversation(t, core)
	if result, err := core.Run(t.Context(), chat, "still-live", "still running"); err != nil || result.Run.Status != "completed" {
		t.Fatal(err)
	}
}

func TestInstanceExternalDefaultPathsProtectedBothWays(t *testing.T) {
	private := t.TempDir()
	t.Setenv("APPDATA", private)
	t.Setenv("XDG_CONFIG_HOME", private)
	root := t.TempDir()
	var items []apppaths.Instance
	for _, name := range []string{"default", "second"} {
		data, keys := filepath.Join(root, name, "state"), filepath.Join(root, name, "keys.json")
		if err := os.MkdirAll(data, 0700); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{filepath.Join(data, "private.txt"), keys} {
			if err := os.WriteFile(path, []byte("synthetic-private-data"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		item, err := apppaths.RegisterInstance(apppaths.Instance{Name: name, CoreID: name, DataDir: data, KeysFile: keys})
		if err != nil {
			t.Fatal(err)
		}
		items = append(items, item)
	}
	for _, self := range items {
		files, err := NewFileTools(root, self.DataDir)
		if err != nil {
			t.Fatal(err)
		}
		for _, other := range items {
			for _, path := range []string{filepath.Join(other.DataDir, "private.txt"), other.KeysFile} {
				_, err = files.PrepareWithPolicy(t.Context(), makeCall("private", "file_read", map[string]any{"path": filepath.ToSlash(path)}), FileAccessPolicy{ComputerFiles: true, ComputerRoots: []string{root}})
				if err == nil {
					t.Fatal("private path prepared", self.Name, other.Name)
				}
			}
		}
		files.Close()
	}
}
