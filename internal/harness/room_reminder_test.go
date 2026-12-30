package harness

import (
	"context"
	"testing"
	"time"

	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/roomcli"
)

type reminderDriver func(context.Context) (string, error)

func (d reminderDriver) Probe(context.Context, string) roomcli.Status            { return roomcli.Status{} }
func (d reminderDriver) Run(ctx context.Context, _, _, _ string) (string, error) { return d(ctx) }

func TestRoomAssistantReminder(t *testing.T) {
	for _, tc := range []struct {
		end      string
		seconds  int
		interval time.Duration
	}{
		{"sent", 0, time.Hour},
		{"stopped", 600, 10 * time.Minute},
		{"idle_timeout", 0, time.Hour},
	} {
		t.Run(tc.end, func(t *testing.T) {
			ctx := t.Context()
			a, j := roomReviewFixture(t, tc.seconds)
			db := a.core.Store.db
			j.Created = time.Now().Add(-15 * time.Minute).Unix()
			if e := metaWrite(ctx, db, j.key(), j); e != nil {
				t.Fatal(e)
			}
			if e := metaWrite(ctx, db, profileKey(j.Group, j.Seat), assistantPin{Kind: j.Kind}); e != nil {
				t.Fatal(e)
			}
			q := GroupRoomRequest{GroupID: j.Group, Revision: j.Revision, MemberID: j.Seat, RequestID: j.Parent}
			check := func(state string, overdue, waiting bool) {
				t.Helper()
				v, e := a.GroupRoom(ctx, "posts", q)
				if e != nil {
					t.Fatal(e)
				}
				posts := v.(coord.GroupHistory).Posts
				p := posts[0]
				if p.Progress[j.Seat] != state || p.Overdue[j.Seat] != overdue {
					t.Fatalf("want %s overdue=%v; got %s overdue=%v", state, overdue, p.Progress[j.Seat], p.Overdue[j.Seat])
				}
				if p.Waiting[j.Seat] != waiting || len(p.Waiting) > 1 {
					t.Fatalf("want waiting=%v for %s; got %v", waiting, j.Seat, p.Waiting)
				}
				if state == "sent" && (len(posts) != 2 || posts[1].Text != "late reply") {
					t.Fatal("missing final reply")
				}
			}
			check("queued", false, false)
			child, cancel := context.WithCancel(ctx)
			defer cancel()
			rt := &a.core.Store.assist
			rt.stops = map[string]context.CancelFunc{j.key(): cancel}
			start := time.Now()
			rt.driver = reminderDriver(func(run context.Context) (string, error) {
				if _, bounded := run.Deadline(); bounded {
					t.Fatal("member reminder imposed a deadline")
				}
				var active reviewJob
				if e := metaRead(ctx, db, j.key(), &active); e != nil {
					t.Fatal(e)
				}
				if active.RemindAtMS < start.Add(tc.interval).UnixMilli() || active.RemindAtMS > time.Now().Add(tc.interval).UnixMilli() {
					t.Fatal("reminder not anchored to execution start")
				}
				stream := &assistantStream{idleWarningAt: time.Now().Add(time.Minute)}
				rt.streams = map[string]*assistantStream{j.key(): stream}
				check("running", false, false)
				stream.idleWarningAt = time.Now().Add(-time.Second)
				check("running", false, true)
				// Advance just the reminder, keeping the real execution and cancellation path.
				active.RemindAtMS = time.Now().Add(-time.Second).UnixMilli()
				if e := metaWrite(ctx, db, j.key(), active); e != nil {
					t.Fatal(e)
				}
				check("running", true, true)
				stream.idleWarningAt = time.Now().Add(time.Minute)
				check("running", true, false)
				if run.Err() != nil {
					t.Fatal("reminder cancelled the assistant")
				}
				if tc.end == "idle_timeout" {
					stream.idleWarningAt = time.Now().Add(-time.Second)
					return "", roomcli.ErrIdle
				}
				if tc.end == "stopped" {
					if _, e := a.GroupRoom(ctx, "assistant.stop", q); e != nil {
						t.Fatal(e)
					}
					if run.Err() != context.Canceled {
						t.Fatal("stop did not cancel the overdue assistant")
					}
					return "", run.Err()
				}
				return "late reply", nil
			})
			a.runReview(child, j)
			check(tc.end, false, false)
		})
	}
}
