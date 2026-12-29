package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// FullAccessReview contains only the values shown before the user agreed.
// The caller cannot supply new settings, paths, tools, or a different entrance.
type FullAccessReview struct {
	SpaceID       string         `json:"space_id"`
	Space         PermissionMode `json:"space"`
	Core          PermissionMode `json:"core"`
	Entrance      string         `json:"entrance"`
	Limit         PermissionMode `json:"limit"`
	SpaceRevision uint64         `json:"space_revision"`
	CoreRevision  uint64         `json:"core_revision"`
	EntryRevision uint64         `json:"entry_revision"`
}

const coreLimitResource = "config." + ControlSetPermission

func (r FullAccessReview) entryResource() string {
	if r.Entrance == LocalPassword {
		return "config.local_web"
	}
	return "config.public_web"
}

func (service *ControlService) checkFullAccess(ctx context.Context, r FullAccessReview) error {
	entry, remote := PublicEntryFrom(ctx)
	if remote {
		if _, ok := publicAdministratorFrom(ctx); !ok || entry.Entrance != r.Entrance ||
			(entry.Entrance != NetworkPassword && entry.Entrance != LocalPassword) {
			return ErrPermissionDenied
		}
		if r.EntryRevision != service.revisionLocked(r.entryResource()) || r.Limit != service.core.entryCeiling(entry.Entrance) {
			return ErrControlStaleRevision
		}
	} else if r.Entrance != "" || r.Limit != "" {
		return ErrPermissionDenied
	}
	p, err := service.core.Store.spacePermission(ctx, r.SpaceID)
	if err != nil {
		return err
	}
	if r.Space != p.Mode || r.Core != service.core.currentConfig().CorePermissionLimit() ||
		r.SpaceRevision != service.revisionLocked("spaces") || r.CoreRevision != service.revisionLocked(coreLimitResource) {
		return ErrControlStaleRevision
	}
	return nil
}

func (r FullAccessReview) raise(c *Config) {
	// Keep legacy optional local policy independent of a network increase.
	if r.Limit != "" && r.Limit != PermissionFull {
		if c.LocalWeb == nil {
			c.LocalWeb = localWebFrom(c.PublicWeb.Effective())
		}
		if r.Entrance == LocalPassword {
			local := *c.LocalWeb
			local.MaxPermission = PermissionFull
			c.LocalWeb = &local
		} else {
			c.PublicWeb.MaxPermission = PermissionFull
		}
	}
	c.Execution.PermissionMode = PermissionFull
}

func (service *ControlService) planFullAccess(ctx context.Context, record *controlRecord, r FullAccessReview) error {
	var args SpaceControlArguments
	if json.Unmarshal(record.Arguments, &args) != nil || args.SpaceID != r.SpaceID || args.Mode != PermissionFull ||
		args.Selection == nil || args.Selection.Mode != PermissionFull {
		return ErrPermissionDenied
	}
	if err := service.checkFullAccess(ctx, r); err != nil {
		return err
	}
	before := service.core.currentConfig()
	after := cloneConfig(before)
	r.raise(&after)
	add := func(resource string, old, next any) {
		record.Operation.ResourceIDs = append(record.Operation.ResourceIDs, resource)
		record.Before[resource], record.After[resource] = mustJSON(old), mustJSON(next)
	}
	if r.Core != PermissionFull {
		add(coreLimitResource, r.Core, PermissionFull)
		record.Operation.Preview += fmt.Sprintf("\nCore ceiling for all spaces: %s -> full.", r.Core)
	}
	if r.Limit != "" && r.Limit != PermissionFull {
		if r.Entrance == LocalPassword {
			add(r.entryResource(), before.LocalWeb, after.LocalWeb)
		} else {
			add(r.entryResource(), before.PublicWeb, after.PublicWeb)
		}
		record.Operation.Preview += fmt.Sprintf("\n%s ceiling for all spaces: %s -> full.", r.Entrance, r.Limit)
	}
	if len(record.Operation.ResourceIDs) > 1 {
		record.FullAccess = &r
		// A space-only revert would leave the shared ceilings elevated.
		record.Operation.RevertClass = "none"
	}
	return after.Validate()
}

func (service *ControlService) applyFullAccess(ctx context.Context, record *controlRecord, args SpaceControlArguments) error {
	r := *record.FullAccess
	if err := service.checkFullAccess(ctx, r); err != nil {
		return err
	}
	if args.SpaceID != r.SpaceID || args.Selection == nil || args.Selection.Mode != PermissionFull {
		return ErrPermissionDenied
	}
	// The control decision already owns the run-commit gate. Stage the space
	// first, so a rejected configuration never commits a latent Full grant.
	tasks := NewTaskService(service.core)
	before := service.core.currentConfig()
	tx, err := service.core.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO fa.meta(key,value) VALUES($1,$2) ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
		"space/permission/"+args.SpaceID, string(mustJSON(args.Selection))); err != nil {
		return err
	}
	_, err = tasks.configureRuntimePolicy(ctx, "", func(c *Config) error {
		r.raise(c)
		return nil
	}, true)
	if err == nil {
		if err = tx.Commit(); err == nil {
			if r.Entrance == NetworkPassword && r.Limit != PermissionFull {
				service.core.recordPublicPolicyChange(ctx)
			}
			return nil
		}
	}
	// File and PG writes cannot share a transaction. Restore the original
	// policy on failure; surface an uncertain outcome instead of retrying.
	_ = tx.Rollback()
	if current := service.core.currentConfig(); current.CorePermissionLimit() != before.CorePermissionLimit() ||
		current.PublicWeb.MaxPermission != before.PublicWeb.MaxPermission ||
		current.LocalWebPolicy().MaxPermission != before.LocalWebPolicy().MaxPermission {
		_, restoreErr := tasks.configureRuntimePolicy(context.WithoutCancel(ctx), "", func(c *Config) error {
			*c = before
			return nil
		}, true)
		if restoreErr != nil {
			return errors.Join(ErrUnknownResult, err, restoreErr)
		}
	}
	return err
}
