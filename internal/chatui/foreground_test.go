package chatui

import (
	"context"
	"encoding/json"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/endview/freeagent/internal/harness"
)

func TestForegroundOwnerAdmissionAndDrain(t *testing.T) {
	release := make(chan struct{})
	var calls atomic.Int32
	ui := setupUI(t, fixtureModel(func(ctx context.Context, r harness.ModelRequest, _ func(string)) (harness.ModelResponse, error) {
		calls.Add(1)
		select {
		case <-release:
			return harness.ModelResponse{Content: "settled"}, nil
		case <-ctx.Done():
			return harness.ModelResponse{}, ctx.Err()
		}
	}))
	var chats []string
	for range 6 {
		chats = append(chats, ui.create(t))
	}
	submit := func(i int) {
		path := "/api/chats/" + chats[i] + "/submit"
		data := map[string]string{"request_key": "id", "prompt": "question"}
		if i == 5 {
			path = "/api/attach/submit?queue=1"
			data["conversation_id"] = chats[i]
		}
		code, raw := ui.request(t, "POST", path, data)
		var receipt struct{ Accepted, Queued bool }
		if code != 202 || json.Unmarshal(raw, &receipt) != nil || !receipt.Accepted || receipt.Queued != (i >= 4) {
			t.Fatalf("request %d: %d %s", i, code, raw)
		}
	}
	for i := range chats {
		submit(i)
	}
	submit(5)
	for _, chat := range chats[4:] {
		if _, found, err := ui.tasks.RequestStatus(t.Context(), chat, "id"); err != nil || found {
			t.Fatal("waiting input created Run", err)
		}
		if item, exists, err := ui.tasks.QueueStatus(t.Context(), chat, "id"); err != nil || !exists || item.Ticket == nil {
			t.Fatal(item.Status, exists, err)
		}
	}
	if n := len(ui.tasks.ActiveConversations()); n != 4 {
		t.Fatal("actual running", n)
	}
	close(release)
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); {
		done := 0
		for _, chat := range chats {
			if r, found, _ := ui.tasks.RequestStatus(t.Context(), chat, "id"); found && r.Status == "completed" {
				done++
			}
		}
		if done == 6 && calls.Load() == 6 {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("did not drain exactly once, calls=%d", calls.Load())
}

func TestForegroundSettingsRoundTrip(t *testing.T) {
	ui := setupUI(t, harness.EchoModel{})
	const path = "/api/settings/foreground"
	var limits harness.ForegroundLimits
	if code, raw := ui.request(t, "GET", path, nil); code != 200 || json.Unmarshal(raw, &limits) != nil || limits.Concurrent != 4 || limits.Minutes != 30 || limits.Waiting != 64 {
		t.Fatalf("initial limits %d %s", code, raw)
	}
	limits.Concurrent = 32
	limits.Minutes = 12
	limits.Waiting = 127
	p, err := ui.tasks.Keys().Add(harness.KeyInput{Name: "model-limit", Protocol: harness.KeyProtocolOpenAICompatible, BaseURL: "http://127.0.0.1:8080/v1", Source: harness.KeySourceNone})
	if err != nil {
		t.Fatal(err)
	}
	limits.ModelConcurrent = 33
	if code, _ := ui.request(t, "PATCH", path, limits); code != 409 {
		t.Fatal("invalid manual model cap accepted", code)
	}
	limits.ModelConcurrent = 12
	limits.ProviderLimits = map[string]int{p.ID: 33}
	if code, _ := ui.request(t, "PATCH", path, limits); code != 409 {
		t.Fatal("invalid provider cap accepted", code)
	}
	limits.ProviderLimits[p.ID] = 3
	if code, raw := ui.request(t, "PATCH", path, limits); code != 200 {
		t.Fatalf("save %d %s", code, raw)
	}
	if code, _ := ui.request(t, "PATCH", path, limits); code != 409 {
		t.Fatalf("stale revision accepted: %d", code)
	}
	var actual harness.ForegroundLimits
	limits.Revision++
	if code, raw := ui.request(t, "GET", path, nil); code != 200 || json.Unmarshal(raw, &actual) != nil || !reflect.DeepEqual(actual, limits) {
		t.Fatalf("saved limits %d %s", code, raw)
	}
	f := newPublicFixture(t, nil)
	f.login(t)
	for _, method := range []string{"GET", "PATCH"} {
		if w := f.request(t, method, path, nil, nil); w.Code != 404 && w.Code != 403 {
			t.Fatalf("public %s: %d", method, w.Code)
		}
	}
}
