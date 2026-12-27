package instancehost

import (
	"context"
	"testing"
)

type roomHostFixture struct {
	*lifecycleFixture
	boxes                []Mailbox
	name, paired, source string
}

func (f *roomHostFixture) Mailboxes() ([]Mailbox, error) { return f.boxes, nil }
func (f *roomHostFixture) Pair(_ context.Context, name, box, source string) error {
	f.name, f.paired, f.source = name, box, source
	return nil
}

func TestPrepareAssistantRoom(t *testing.T) {
	m, base := hostFixture(t)
	f := &roomHostFixture{lifecycleFixture: &lifecycleFixture{fakeBackend: base}}
	m.Backend = f
	if err := m.PrepareRoom(t.Context()); err != nil || f.created != 1 || f.started != 1 || f.paired != "team" || f.name != "default" || f.source != "relay" {
		t.Fatal("first setup", err)
	}
	f.boxes = []Mailbox{{Name: "one"}, {Name: "two"}}
	f.paired = ""
	if m.PrepareRoom(t.Context()) == nil || f.paired != "" {
		t.Fatal("must not guess between services")
	}
	f.boxes = []Mailbox{{Name: "existing", State: "running", CoreID: "box"}}
	if err := m.PrepareRoom(t.Context()); err != nil || f.paired != "existing" || f.started != 1 || f.created != 1 {
		t.Fatal("must reuse running service", err)
	}
}
