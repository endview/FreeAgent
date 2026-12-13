package instancehost

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/endview/freeagent/internal/coord"
)

type roomFixture struct {
	*wizardFixture
	room coord.GroupView
	fail int
}

func (f *roomFixture) InspectMailbox(name string) (Mailbox, error) {
	return Mailbox{Name: name, CoreID: "bound-service", State: "running"}, nil
}
func (f *roomFixture) enrollmentRoom(_ context.Context, _ string, _ *coord.Command) (coord.GroupView, error) {
	return f.room, nil
}
func (f *roomFixture) enrollStep(_ context.Context, p *enrollmentPlan, _ roomGrant, n int) error {
	f.calls = append(f.calls, n)
	if n == 1 {
		p.Wizard.CoreID = "new-member"
		f.rows = append(f.rows, View{Name: p.View.Input.Name, Named: true, CoreID: "new-member", State: "stopped"})
	}
	if f.fail == n {
		f.fail = 0
		return errors.New("private error: /hidden/path")
	}
	return nil
}
func newRoomFixture(t *testing.T) (*Manager, *roomFixture, Actor, Command) {
	t.Helper()
	m, fb := hostFixture(t)
	f := &roomFixture{wizardFixture: &wizardFixture{fakeBackend: fb, defaults: WizardDefaults{SourceCoreID: "host", ModelID: "local-model", ModelSource: "local", ProfileID: "private-credential", BaseURL: "https://private.invalid"}}, room: coord.GroupView{State: "ready", Web: true, GroupID: "bound-service", Owner: "host", Self: "host", Revision: 7, Members: []string{"host", "review"}}}
	m.Backend = f
	a := Actor{Public: true, AccountID: "admin", Epoch: "epoch"}
	access := RoomAccess{Enabled: true, ModelID: "local-model", AllowCopy: true, Limit: 2, Mailbox: "private-team"}
	if err := m.SetRoomAccess(t.Context(), access, a); err == nil {
		t.Fatal("remote self grant")
	}
	if err := m.SetRoomAccess(t.Context(), access, Actor{}); err != nil {
		t.Fatal(err)
	}
	cmd := Command{Revision: 1, Action: "enroll.preview", RequestKey: "request-one", Enrollment: &EnrollmentInput{Name: "dd", Avatar: "analytics", Responsibility: "核对数据", Replies: true}}
	return m, f, a, cmd
}
func TestRoomEnrollmentResumesAndMinimizes(t *testing.T) {
	m, f, a, cmd := newRoomFixture(t)
	ctx := t.Context()
	v, err := m.Enroll(ctx, cmd, a)
	if err != nil || !v.Copy || v.Step != 0 {
		t.Fatal(v, err)
	}
	step := Command{Action: "enroll.step", ID: v.ID, Hash: v.Hash, Step: 1}
	if _, err = m.Enroll(ctx, step, Actor{Public: true, AccountID: "admin", Epoch: "rotated"}); err == nil {
		t.Fatal("stale session")
	}
	bad := step
	bad.Hash = "changed"
	if _, err = m.Enroll(ctx, bad, a); err == nil {
		t.Fatal("wrong hash")
	}
	bad = step
	bad.Step = 3
	if _, err = m.Enroll(ctx, bad, a); err == nil {
		t.Fatal("skipped step")
	}
	f.fail = 3
	for _, n := range []int{1, 1, 2, 3, 3, 4, 5, 6, 7, 8, 8} {
		step.Step = n
		v, err = m.Enroll(ctx, step, a)
		if err != nil {
			t.Fatal(n, err)
		}
		if v.State == "paused" && (v.Step != 2 || strings.Contains(v.Reason, "private")) {
			t.Fatal(v)
		}
	}
	if v.State != "done" || !slices.Equal(f.calls, []int{1, 2, 3, 3, 4, 5, 6, 7, 8}) {
		t.Fatal(v, f.calls)
	}
	snapshot, err := m.Snapshot(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Enrollment == nil || len(snapshot.Enrollment.Members) != 1 || snapshot.Enrollment.Members[0].AvatarID != "analytics" || len(snapshot.Instances) != 2 {
		t.Fatal("unexpected projection")
	}
	data, _ := json.Marshal(snapshot)
	for _, bad := range []string{"private.invalid", "private-team", "private-credential", "workspace_root", "hidden/path"} {
		if strings.Contains(string(data), bad) {
			t.Fatal("private metadata exposed", bad)
		}
	}
	cmd.RequestKey = "request-two"
	cmd.Enrollment.Name = "more"
	if _, err = m.Enroll(ctx, cmd, a); err == nil {
		t.Fatal("exceeded limit")
	}
	f.rows[2].CoreID = "same-name-new-core"
	snapshot, err = m.Snapshot(ctx, a)
	if err != nil || len(snapshot.Enrollment.Members) != 0 {
		t.Fatal("old identity exposed new member", err)
	}
}
func TestRoomEnrollmentRequiresCurrentGrant(t *testing.T) {
	m, f, a, c := newRoomFixture(t)
	ctx := t.Context()
	invalid := *c.Enrollment
	invalid.Tools = true
	b := c
	b.Enrollment = &invalid
	if _, e := m.Enroll(ctx, b, a); e == nil {
		t.Fatal("unauthorized tools")
	}
	invalid = EnrollmentInput{Name: "review", ExistingID: "review"}
	if _, e := m.Enroll(ctx, b, a); e == nil {
		t.Fatal("visibility alone enabled joining")
	}
	v, e := m.Enroll(ctx, c, a)
	if e != nil {
		t.Fatal(e)
	}
	step := Command{Action: "enroll.step", ID: v.ID, Hash: v.Hash, Step: 1}
	f.room.Revision++
	if _, e = m.Enroll(ctx, step, a); e == nil {
		t.Fatal("changed audience")
	}
	f.room.Revision--
	f.defaults.SourceRevision = "rotated"
	if _, e = m.Enroll(ctx, step, a); e == nil {
		t.Fatal("credential revision changed")
	}
	f.defaults.SourceRevision = ""
	if _, e = m.Enroll(ctx, step, a); e != nil {
		t.Fatal(e)
	}
	if e = m.SetRoomAccess(ctx, RoomAccess{Revision: 1}, Actor{}); e != nil {
		t.Fatal(e)
	}
	step.Step = 2
	if _, e = m.Enroll(ctx, step, a); e == nil || !slices.Equal(f.calls, []int{1}) {
		t.Fatal("continued after revocation")
	}
	snapshot, e := m.Snapshot(ctx, a)
	if e != nil || snapshot.Enrollment != nil {
		t.Fatal("access retained", e)
	}
}
func TestMemberProfileIndependentRevisions(t *testing.T) {
	m, f := hostFixture(t)
	ctx := t.Context()
	duty := "数据核验"
	avatar := "review"
	c := Command{Action: "responsibility", ID: "review", Target: "review", Responsibility: &duty}
	if e := m.Rename(ctx, c, Actor{}); e != nil {
		t.Fatal(e)
	}
	if e := m.Rename(ctx, c, Actor{}); e == nil {
		t.Fatal("stale duty")
	}
	if e := m.Rename(ctx, Command{Action: "avatar", ID: "review", Target: "review", AvatarID: &avatar}, Actor{}); e != nil {
		t.Fatal(e)
	}
	f.rows[1].Model = "gpt"
	s, e := m.Snapshot(ctx, Actor{})
	if e != nil || s.Instances[1].AvatarID != avatar || s.Instances[1].Responsibility != duty {
		t.Fatal("model changed profile", e)
	}
	f.rows[1].CoreID = "new-id"
	s, e = m.Snapshot(ctx, Actor{})
	if e != nil || s.Instances[1].AvatarID != "" || s.Instances[1].Responsibility != "" {
		t.Fatal("profile transferred by name", e)
	}
}
