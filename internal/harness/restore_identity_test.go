package harness

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRestoreInstanceRequiresOriginalRegisteredPath(t *testing.T) {
	ctx := t.Context()
	core, _, _ := testHarness(t, EchoModel{})
	chat := conversation(t, core)
	if _, err := core.Run(ctx, chat, "one", "retained"); err != nil {
		t.Fatal(err)
	}
	original := core.Store.DataDir()
	backup := filepath.Join(t.TempDir(), "backup")
	if err := core.Store.Backup(ctx, backup); err != nil {
		t.Fatal(err)
	}
	if err := RestoreInstance(ctx, backup, original); err == nil {
		t.Fatal("live directory accepted")
	}
	if err := core.Store.Close(); err != nil {
		t.Fatal(err)
	}
	wrong := original + ".clone"
	if err := RestoreInstance(ctx, backup, wrong); err == nil {
		t.Fatal("registered identity accepted in another directory")
	}
	if _, err := os.Stat(wrong); !os.IsNotExist(err) {
		t.Fatal("partial restore", err)
	}
	archive := original + ".offline"
	if err := os.Rename(original, archive); err != nil {
		t.Fatal(err)
	}
	if err := RestoreInstance(ctx, backup, original); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		restored, err := OpenStore(ctx, original)
		if err != nil {
			t.Fatal(err)
		}
		msgs, err := restored.ListMessages(ctx, chat)
		if err != nil || len(msgs) != 2 || msgs[0].Content != "retained" {
			t.Fatal("history not preserved", err)
		}
		if err := restored.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if old, err := OpenStore(ctx, archive); err == nil {
		old.Close()
		t.Fatal("offline copy could start")
	}
}
