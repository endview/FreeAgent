package harness

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"github.com/endview/freeagent/internal/roomimage"
	"strings"
	"time"

	"github.com/endview/freeagent/internal/roomcli"
)

const mentionCLIKey = "members/cli-v1"

type mentionGrant struct {
	ID          string
	Kind        string
	Account     bool
	Google      bool
	Fingerprint string
	Public      bool
	Search      bool
}

func mentionGrants(ctx context.Context, db metaReader) ([]mentionGrant, error) {
	var grants []mentionGrant
	err := metaRead(ctx, db, mentionCLIKey, &grants)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return grants, err
}

func cliTitle(kind string) string {
	switch kind {
	case roomcli.Codex:
		return "Codex CLI"
	case roomcli.Claude:
		return "Claude Code"
	case roomcli.Antigravity:
		return "Antigravity"
	}
	return ""
}

func (t *TaskService) cliGrant(ctx context.Context, c MemberCommand) (any, error) {
	kind := c.Targets
	if len(kind) != 1 || cliTitle(kind[0]) == "" || c.Member.Model != "" && c.Member.Model != "login" {
		return nil, ErrRequestKey
	}
	g := mentionGrant{Kind: kind[0], Public: c.Prompt == "public", Search: c.Member.Network}
	if c.Member.Model == "login" {
		g.Google = g.Kind == roomcli.Antigravity
		g.Account = !g.Google
	}
	if c.Enabled {
		probe, err := t.ProbeAssistant(ctx, g.Kind, g.Google, g.Account)
		if err != nil {
			return nil, err
		}
		if !probe.Ready || probe.Fingerprint == "" {
			return nil, roomcli.ErrLogin
		}
		g.Fingerprint = probe.Fingerprint
	}
	digest := contentHash(mustJSON([]any{c.Revision, g, c.Enabled}))
	if c.Digest == "" {
		return map[string]string{"digest": digest}, nil
	}
	if c.Digest != digest {
		return nil, ErrApprovalChanged
	}
	tx, err := t.core.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(36042791)"); err != nil {
		return nil, err
	}
	r, err := roster(ctx, tx)
	if err != nil {
		return nil, err
	}
	if c.Revision != r.Revision {
		return nil, ErrControlStaleRevision
	}
	grants, err := mentionGrants(ctx, tx)
	if err != nil {
		return nil, err
	}
	updated := []mentionGrant{}
	for _, prev := range grants {
		if prev.Kind != g.Kind {
			updated = append(updated, prev)
		}
	}
	if c.Enabled {
		g.ID = "cli_" + newID()
		updated = append(updated, g)
	}
	r.Revision++
	if err = metaWrite(ctx, tx, rosterKey, r); err != nil {
		return nil, err
	}
	if err = metaWrite(ctx, tx, mentionCLIKey, updated); err != nil {
		return nil, err
	}
	return r, tx.Commit()
}

func mentionRoster(ctx context.Context, db metaReader) (MemberRoster, error) {
	r, err := roster(ctx, db)
	if err != nil {
		return r, err
	}
	_, public := PublicEntryFrom(ctx)
	grants, err := mentionGrants(ctx, db)
	if err != nil {
		return r, err
	}
	for _, g := range grants {
		if public && (!g.Public || !mentionAdmin(ctx)) {
			continue
		}
		r.Members = append(r.Members, MemberProfile{ID: g.ID, Name: cliTitle(g.Kind), Avatar: "code", Network: g.Search})
	}
	return r, nil
}

func (c *Collaboration) executeCLI(ctx context.Context, core *Service, ch childRecord, role RoleProfile, chat, grant string, image bool) error {
	_, remote := PublicEntryFrom(ctx)
	store := core.Store
	release, err := store.acquireModel(ctx, "cli:"+role.Member.ID)
	if err != nil {
		return err
	}
	defer release()
	grants, err := mentionGrants(ctx, store.db)
	if err != nil {
		return err
	}
	for _, g := range grants {
		if role.Member.ID != g.ID {
			continue
		}
		if remote && (!g.Public || !mentionAdmin(ctx)) {
			return ErrPermissionDenied
		}
		if grant != "" && mentionHistoryGrant(ctx, store.db, chat, g.ID) != grant {
			return ErrPermissionRevoked
		}
		login := ""
		if g.Account {
			login = g.Kind
		}
		driver, e := c.tasks.backend(g.Google, login)
		if e != nil {
			return e
		}
		run, e := store.GetRun(ctx, ch.RunID)
		if e != nil {
			return e
		}
		if run.Status != "stopped" {
			return ErrActiveRun
		}
		if e = store.FinishRun(ctx, ch.RunID, "running", ""); e != nil {
			return e
		}
		c.emit(core, ch.Spec.Name, "started")
		var generated roomcli.GeneratedImage
		if image {
			drv, ok := driver.(roomcli.Driver)
			if !ok || g.Kind == roomcli.Claude {
				return ErrModelCapability
			}
			drv.Options.Image = &generated
			driver = drv
		} else if g.Search && core.activeToolPolicy().EnabledTools.Network && core.discussion == nil {
			if drv, ok := driver.(roomcli.Driver); ok {
				drv.Options.Search = &roomcli.SearchReceipt{}
				driver = drv
			}
		}
		answer, e := driver.Run(ctx, g.Kind, g.Fingerprint, ch.Spec.Context+"\n本次任务：\n"+ch.Spec.Objective)
		finish, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer done()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if e != nil || strings.TrimSpace(answer) == "" || len(answer) > role.Budget.MaxOutputBytes {
			return store.FinishRunOutput(finish, run, "failed", "外部助手未能返回有效回答，请检查授权与连接", "")
		}
		if image {
			ref, e := c.tasks.saveMentionImage(finish, chat, run.ID, generated.Data)
			if e != nil {
				return e
			}
			if e = metaWrite(finish, store.db, "mention-image/"+run.ID, ref); e != nil {
				return e
			}
		}
		return store.FinishRunOutput(finish, run, "completed", "", answer)
	}
	return ErrPermissionRevoked
}

func mentionGrantKey(ctx context.Context, chat, id string) string {
	return "chat/mention-history/" + chat + "/" + contentHash(mustJSON([]string{id, InteractivePrincipal(ctx, "local")}))
}
func mentionHistoryGrant(ctx context.Context, reader metaReader, chat, id string) string {
	var grant string
	if metaRead(ctx, reader, mentionGrantKey(ctx, chat, id), &grant) != nil {
		return ""
	}
	return grant
}

func mentionAdmin(ctx context.Context) bool { _, ok := publicAdministratorFrom(ctx); return ok }
func (t *TaskService) saveMentionImage(ctx context.Context, chat, run string, data []byte) (AttachmentRef, error) {
	info, e := roomimage.Inspect(data)
	if e != nil {
		return AttachmentRef{}, e
	}
	ext := map[string]string{"image/png": ".png", "image/jpeg": ".jpg"}[info.MIME]
	if ext == "" {
		return AttachmentRef{}, ErrAttachment
	}
	return t.createAttachment(ctx, chat, "image-"+run+ext, bytes.NewReader(data), "tool_image", run, true)
}
