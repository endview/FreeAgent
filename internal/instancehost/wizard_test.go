package instancehost

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

type wizardFixture struct {
	*fakeBackend
	defaults WizardDefaults
	failNext bool
	calls    []int
}

func (f *wizardFixture) WizardDefaults(context.Context, string) (WizardDefaults, error) {
	return f.defaults, nil
}
func (f *wizardFixture) WizardStep(_ context.Context, w *Wizard, n int) error {
	f.calls = append(f.calls, n)
	if n == 1 {
		w.CoreID = "reserved-core"
	}
	if f.failNext {
		f.failNext = false
		return errors.New("synthetic diagnostic, not for UI")
	}
	return nil
}

func TestWizardKeepsIdentityAndRetriesOnlyUnfinishedStep(t *testing.T) {
	m, f := hostFixture(t)
	fake := &wizardFixture{fakeBackend: f, defaults: WizardDefaults{SuggestedName: "new-core", WorkspaceRoot: filepath.Join(t.TempDir(), "new"), ModelSource: "local", ModelID: "echo"}, failNext: true}
	m.Backend = fake
	options := &WizardOptions{Name: "new-core", ReuseProvider: true, Receiving: true}
	p := Command{Action: "wizard.preview", RequestKey: "one-wizard", Wizard: options}
	if _, err := m.WizardCommand(t.Context(), p, Actor{Public: true}); err == nil {
		t.Fatal("public preview allowed")
	}
	w, err := m.WizardCommand(t.Context(), p, Actor{})
	if err != nil {
		t.Fatal(err)
	}
	c := Command{Action: "wizard.step", ID: w.ID, Hash: w.Hash, Step: 1}
	w, err = m.WizardCommand(t.Context(), c, Actor{})
	if err != nil || w.Status != "paused" || w.Step != 0 || w.CoreID != "reserved-core" {
		t.Fatal("partial state not retained", err)
	}
	snap, err := m.Snapshot(t.Context(), Actor{})
	if err != nil || len(snap.Wizards) != 1 || snap.Wizards[0].CoreID != w.CoreID {
		t.Fatal("cannot resume after refresh", err)
	}
	w, err = m.WizardCommand(t.Context(), c, Actor{})
	if err != nil || w.Step != 1 {
		t.Fatal("resume did not complete step", err)
	}
	if _, err = m.WizardCommand(t.Context(), c, Actor{}); err != nil || len(fake.calls) != 2 {
		t.Fatal("lost response caused another step")
	}
	c.Step = 3
	if _, err = m.WizardCommand(t.Context(), c, Actor{}); err == nil {
		t.Fatal("skipped step")
	}
	options.Name = "other-core"
	if _, err = m.WizardCommand(t.Context(), p, Actor{}); err == nil {
		t.Fatal("accepted different intent under old ID")
	}
	if _, err = m.Preview(t.Context(), Command{RequestKey: "public-disable", Operation: "disable", Target: "review"}, Actor{Public: true}); err == nil {
		t.Fatal("public disable preview allowed")
	}
}
