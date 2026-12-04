package harness

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"regexp"
)

var onboardingID = regexp.MustCompile(`^[a-zA-Z0-9_-]{8,96}$`)

// Keep these host-confirmed writes inside the destination Owner. Updating
// only the credential baseline must not adopt external config or DB changes.
func (tasks *TaskService) withHostCredentials(ctx context.Context, apply func() error) error {
	if err := mailboxRequireLocal(ctx); err != nil {
		return err
	}
	control, err := tasks.Control()
	if err != nil {
		return err
	}
	control.mu.Lock()
	defer control.mu.Unlock()
	if err = control.detectExternalChange(); err != nil {
		return err
	}
	release, err := tasks.core.Store.runMu.commit("")
	if err != nil {
		return err
	}
	defer release()
	control.baselineMu.Lock()
	defer control.baselineMu.Unlock()
	if control.externalChange {
		return ErrExternalControlChange
	}
	changeErr := apply()
	baseline, err := control.credentialBaseline()
	if err == nil {
		control.baselineKeys = baseline
	}
	return errors.Join(changeErr, err)
}

func (tasks *TaskService) CopyOnboardingProvider(ctx context.Context, source *KeyStore, ref, wizardID, revision string) (KeyProfileView, error) {
	if !onboardingID.MatchString(wizardID) {
		return KeyProfileView{}, ErrRequestKey
	}
	marker, err := os.ReadFile(filepath.Join(filepath.Dir(tasks.DataDir()), "onboarding.id"))
	if err != nil || string(marker) != wizardID {
		return KeyProfileView{}, ErrPermissionDenied
	}
	var copy KeyProfileView
	err = tasks.withHostCredentials(ctx, func() error {
		var e error
		copy, e = source.CopyProviderTo(tasks.Keys(), ref, "onboard-"+wizardID, revision)
		return e
	})
	return copy, err
}

func (tasks *TaskService) PairMailboxLive(ctx context.Context, directory, source string) error {
	return tasks.withHostCredentials(ctx, func() error { return PairMailbox(ctx, tasks.DataDir(), directory, source) })
}

// EnsureOnboardingSpace binds the ID and space atomically. Same-name spaces
// are never adopted after a lost response.
func (tasks *TaskService) EnsureOnboardingSpace(ctx context.Context, id string) (Space, error) {
	if err := mailboxRequireLocal(ctx); err != nil {
		return Space{}, err
	}
	if !onboardingID.MatchString(id) {
		return Space{}, ErrRequestKey
	}
	tx, err := tasks.core.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return Space{}, err
	}
	defer tx.Rollback()
	if _, err = lockMailboxTx(ctx, tx); err != nil {
		return Space{}, err
	}
	key := "host/onboarding-space/" + id
	var prior struct {
		SpaceID string `json:"space_id"`
	}
	if err = metaRead(ctx, tx, key, &prior); err == nil {
		tx.Rollback()
		return tasks.core.Store.GetSpace(ctx, prior.SpaceID)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return Space{}, err
	}
	now := nowText()
	space := Space{ID: newID(), Title: "协作核对", Source: SpaceSourceLocal, CreatedAt: now, UpdatedAt: now}
	if _, err = tx.ExecContext(ctx, `INSERT INTO fa.spaces(`+spaceColumns+`) VALUES($1,$2,$3,'','','','',false,$4,$4)`, space.ID, space.Title, space.Source, now); err != nil {
		return Space{}, err
	}
	if err = metaWrite(ctx, tx, "space/permission/"+space.ID, PermissionSelection{SpaceID: space.ID, Source: "space", Mode: PermissionNone}); err != nil {
		return Space{}, err
	}
	prior.SpaceID = space.ID
	if err = metaWrite(ctx, tx, key, prior); err != nil {
		return Space{}, err
	}
	return space, tx.Commit()
}
