package harness

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCoreSpaceEntryPermissionMatrix(t *testing.T) {
	tasks, chat, _ := publicCoreFixture(t, EchoModel{})
	ctx := WithPublicEntry(t.Context(), "public:matrix", "192.0.2.1")
	modes := []PermissionMode{PermissionNone, PermissionAsk, PermissionWorkspace, PermissionFull}
	for j, space := range append(modes, PermissionInherit) {
		if err := tasks.SetSpacePermission(ctx, LocalSpaceID, space, true); err != nil {
			t.Fatal(err)
		}
		for i, core := range modes {
			for k, limit := range modes {
				c := tasks.Config()
				c.Execution.PermissionMode = core
				c.PublicWeb.MaxPermission = limit
				tasks.core.setConfig(c)
				copy := tasks.core.runCopy()
				if err := copy.resolvePermission(ctx, chat, "", false); err != nil {
					t.Fatal(err)
				}
				if want := modes[min(i, j, k)]; copy.permission.Mode != want {
					t.Fatalf("core=%s space=%s public=%s got=%s want=%s", core, space, limit, copy.permission.Mode, want)
				}
			}
		}
		if got, err := tasks.SelectedPermission(ctx, chat); err != nil || got.Mode != space {
			t.Fatal("stored choice changed", got.Mode, err)
		}
	}
	if err := tasks.SetSpacePermission(ctx, LocalSpaceID, PermissionFull, true); err != nil {
		t.Fatal(err)
	}
	if err := tasks.SetSpacePermission(ctx, LocalSpaceID, PermissionInherit, false); !errors.Is(err, ErrFullAccessConfirmation) {
		t.Fatal(err)
	}
	frozen := tasks.core.runCopy()
	if err := frozen.resolvePermission(ctx, chat, "", false); err != nil {
		t.Fatal(err)
	}
	c := tasks.Config()
	c.Execution.PermissionMode = PermissionAsk
	tasks.core.setConfig(c)
	if err := frozen.checkCurrentPermission(ctx, Run{ConversationID: chat}); !errors.Is(err, ErrPermissionRevoked) {
		t.Fatal("old Full exceeded current Core", err)
	}
}

func TestFullAccessRollsBackUncommittedSpaceOnConfigFailure(t *testing.T) {
	tasks, _, data, _ := attachmentFixture(t, nil, EchoModel{})
	control, err := tasks.Control()
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	prev, err := tasks.SpacePermission(ctx, LocalSpaceID)
	if err != nil {
		t.Fatal(err)
	}
	review := FullAccessReview{SpaceID: LocalSpaceID, Space: prev.Mode, Core: PermissionAsk, SpaceRevision: 1, CoreRevision: 1}
	next := prev
	next.Mode = PermissionFull
	// Only the fixture uses this directory. A directory cannot be replaced
	// by the atomic config file writer on either supported OS.
	name := filepath.Join(data, "config.json")
	if err := os.Rename(name, name+".original"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(name, 0700); err != nil {
		t.Fatal(err)
	}
	err = control.applyFullAccess(ctx, &controlRecord{FullAccess: &review}, SpaceControlArguments{SpaceID: LocalSpaceID, Selection: &next})
	if err == nil || errors.Is(err, ErrControlStaleRevision) {
		t.Fatal("failed to exercise config write", err)
	}
	got, err := tasks.SpacePermission(ctx, LocalSpaceID)
	if err != nil || got.Mode != prev.Mode || tasks.Config().CorePermissionLimit() != PermissionAsk {
		t.Fatal("write failure left a partial grant", got.Mode, err)
	}
}

func TestCoreAskBlocksFullSpaceFileWrite(t *testing.T) {
	tasks, chat, _, work := attachmentFixture(t, nil, permissionCreateModel())
	if err := tasks.SetSpacePermission(t.Context(), LocalSpaceID, PermissionFull, true); err != nil {
		t.Fatal(err)
	}
	result, err := tasks.Submit(t.Context(), chat, "write", "write")
	if err != nil || result.Run.Status != "waiting_confirmation" || result.Run.Permission.Mode != PermissionAsk {
		t.Fatal(result.Run.Status, err)
	}
	if _, err := os.Stat(filepath.Join(work, "permission.txt")); !os.IsNotExist(err) {
		t.Fatal("file created without confirmation", err)
	}
}
