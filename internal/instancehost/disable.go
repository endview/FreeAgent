package instancehost

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/endview/freeagent/internal/apppaths"
	"github.com/endview/freeagent/internal/mailbox"
	"github.com/endview/freeagent/internal/postgres"
)

// Disable is the P0 fallback: close receiving, drain and quiesce this Core,
// revoke its mailbox membership, then request a settled Owner shutdown.
// No shared resource ACL, directory or historical record is removed.
func (r Runtime) Disable(ctx context.Context, name string) error {
	unlock, err := apppaths.LockPrivateState("instance-lifecycle")
	if err != nil {
		return err
	}
	defer unlock()
	item, err := named(name)
	if err != nil {
		return err
	}
	client, err := Client(ctx, item)
	if err != nil {
		return fail("state", "停用需要先核实目标 Owner；请先启动后重试")
	}
	setup, err := hostClient(ctx, item)
	if err != nil || setup.Generation != client.Generation {
		return fail("state", "目标 Owner 已变化，未停用")
	}
	if err = setup.CoreSetup(ctx, map[string]string{"action": "disable.prepare", "core_id": item.CoreID}, nil); err != nil {
		return fail("unsettled", "目标 Core 仍有未决任务、审批或投递，或状态无法核实；本次停用未完成。")
	}
	raw, err := os.ReadFile(filepath.Join(item.DataDir, "mailbox.json"))
	if err == nil {
		var pair struct {
			CoordID   string `json:"coord_id"`
			Directory string `json:"directory"`
		}
		if json.Unmarshal(raw, &pair) != nil || pair.CoordID == "" || pair.Directory == "" {
			return fail("mailbox", "无法确认本机权威邮箱；停用未完成")
		}
		// Never start an unavailable mailbox to manufacture a revocation receipt.
		if mailboxState(pair.Directory, pair.CoordID) != "running" {
			return fail("mailbox", "权威邮箱不可达，撤销未确认；可在本机重新激活后核对")
		}
		c, e := postgres.Read(filepath.Join(pair.Directory, postgres.ConfigFile))
		if e != nil || c.CoreID != pair.CoordID {
			return fail("identity", "权威邮箱身份不符")
		}
		if err = mailbox.RevokeMember(ctx, pair.Directory, item.CoreID); err != nil {
			return err
		}
		_, revoked, e := mailbox.MemberCredentialStatus(ctx, pair.Directory, item.CoreID)
		if e != nil || !revoked {
			return fail("mailbox", "未确认凭据已撤销")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// Stop performs its own durable unsettled check. A concurrent new local
	// request is a blocker, never converted to cancelled or not-executed.
	return stopInstance(ctx, item, client)
}
