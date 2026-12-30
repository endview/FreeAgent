package harness

import (
	"context"
	"testing"
)

func TestPasswordEntrancesAreIndependent(t *testing.T) {
	c := InitialWorkspaceConfig(t.TempDir())
	initial := queuedConfigHash(c)
	c.PublicWeb.MaxPermission = PermissionNone
	c.PublicWeb.Security.AllowlistEnabled = true
	c.PublicWeb.Security.Allowlist = []string{"192.0.2.0/24"}
	c.PublicWeb.Origin = "https://example.org:8443"
	if !c.LocalWebPolicy().Security.AllowsIP("127.0.0.1") || c.LocalWebPolicy().MaxPermission != PermissionAsk ||
		c.PublicWeb.Security.AllowsIP("127.0.0.1") || queuedConfigHash(c) != initial {
		t.Fatal("network policy leaked into local login or queue")
	}
	s := &Service{liveConfig: func() Config { return c }}
	if s.entryCeiling(LocalPassword) != PermissionAsk || s.entryCeiling(NetworkPassword) != PermissionNone || s.entryCeiling("") != PermissionNone {
		t.Fatal("wrong ceiling")
	}
	ctx := WithPublicAdministrator(context.Background(), "browser", "127.0.0.1", "admin", func(bool) (func(), error) { return func() {}, nil })
	entry, _ := PublicEntryFrom(WithLoopbackWebUI(ctx))
	if entry.Entrance != LocalPassword {
		t.Fatal("lost local identity")
	}
	c.LocalWeb = nil
	if c.LocalWebPolicy().Security.AllowsIP("127.0.0.1") {
		t.Fatal("migrating an old policy must not unblock loopback")
	}
}
