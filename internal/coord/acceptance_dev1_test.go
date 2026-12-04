package coord

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/endview/freeagent/internal/mailbox"
)

func TestDev1DocumentVersionAudience(t *testing.T) {
	s := fixture(t)
	publish := func(rev int64, text string, audience ...string) {
		t.Helper()
		command(t, s, "A", Command{Action: "document.publish", ID: "daily", Revision: rev, Text: text, Members: audience})
	}
	publish(0, "first edition", "B")
	publish(1, "second edition", "B", "C")
	for _, tc := range []struct {
		core    string
		version int64
		want    string
	}{{"B", 1, "first edition"}, {"B", 2, "second edition"}, {"C", 1, ""}, {"C", 2, "second edition"}} {
		t.Run(fmt.Sprintf("%s-v%d", tc.core, tc.version), func(t *testing.T) {
			cmd := Command{Action: "document.read", ID: "daily", Revision: tc.version}
			if tc.want == "" {
				if _, err := s.Command(t.Context(), tc.core, cmd); !mailbox.Is(err, "forbidden") {
					t.Fatalf("expected forbidden, got %v", err)
				}
				return
			}
			r := command(t, s, tc.core, cmd)
			var d Document
			if err := json.Unmarshal(r.Body, &d); err != nil || d.Text != tc.want {
				t.Fatal("wrong version content", err)
			}
		})
	}
	publish(2, "third edition", "C")
	if _, err := s.Command(t.Context(), "B", Command{Action: "document.read", ID: "daily", Revision: 1}); !mailbox.Is(err, "forbidden") {
		t.Fatalf("removed reader got historical edition: %v", err)
	}
}

func TestDev1SchedulerReadyJobBehindUnavailableTargets(t *testing.T) {
	s := fixture(t)
	command(t, s, "B", Command{Action: "profile.set", Enabled: true})
	// C is a registered but unavailable worker. A fixed-size scan must
	// eventually service an independent ready job beyond the first page.
	for i := 0; i < 128; i++ {
		command(t, s, "A", Command{Action: "job.create", ID: fmt.Sprintf("waiting-%03d", i), Target: "C", Instructions: "check C report"})
	}
	command(t, s, "A", Command{Action: "job.create", ID: "ready", Target: "B", Instructions: "check B report"})
	for i := 0; i < 5; i++ {
		if err := s.Tick(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	b, err := s.Mailbox.Fetch(t.Context(), "B", 0, 0, 64, false)
	if err != nil || len(b.Messages) != 1 {
		t.Fatalf("ready job: want one letter after five ticks, got %d (%v)", len(b.Messages), err)
	}
	var body struct {
		RequestKey string `json:"request_key"`
	}
	if err = json.Unmarshal(b.Messages[0].Body, &body); err != nil || body.RequestKey != "job-ready" || b.Messages[0].Sender != "A" {
		t.Fatal("unexpected assignment", err)
	}
	c, err := s.Mailbox.Fetch(t.Context(), "C", 0, 0, 64, false)
	if err != nil || len(c.Messages) != 0 {
		t.Fatalf("unavailable target: got %d letters (%v)", len(c.Messages), err)
	}
}
