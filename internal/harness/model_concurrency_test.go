package harness

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func takeModel(t *testing.T, store *Store, provider string) func() {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	release, err := store.acquireModel(ctx, provider)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	return release
}

func waitModelCount(t *testing.T, store *Store, count int) {
	t.Helper()
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); {
		store.runMu.mu.Lock()
		n := len(store.runMu.modelQueue)
		store.runMu.mu.Unlock()
		if n == count {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("expected %d waiting model calls", count)
}

func TestModelLimitAutomaticAndManual(t *testing.T) {
	for _, tc := range []struct{ tasks, manual, want int }{{0, 0, 8}, {1, 0, 2}, {4, 0, 8}, {6, 0, 12}, {32, 0, 64}, {4, 1, 1}, {1, 32, 32}} {
		t.Run(fmt.Sprintf("%d-%d", tc.tasks, tc.manual), func(t *testing.T) {
			st := &Store{}
			st.runMu.limits = ForegroundLimits{Concurrent: tc.tasks, ModelConcurrent: tc.manual}
			for i := 0; i < tc.want; i++ {
				takeModel(t, st, "one")
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				release, e := st.acquireModel(ctx, "two")
				if e == nil {
					release()
				}
				done <- e
			}()
			waitModelCount(t, st, 1)
			cancel()
			if e := <-done; !errors.Is(e, context.Canceled) {
				t.Fatal(e)
			}
			waitModelCount(t, st, 0)
		})
	}
}

func TestModelLimitProvidersAndLiveResize(t *testing.T) {
	core, _, _ := testHarness(t, EchoModel{})
	tasks := NewTaskService(core)
	st := core.Store
	limits := tasks.ForegroundLimits()
	limits.ModelConcurrent = 2
	core.Keys = NewKeyStore(t.TempDir() + "/keys.json")
	p, err := core.Keys.Add(KeyInput{Name: "fixture", BaseURL: "http://127.0.0.1:8080/v1", Protocol: KeyProtocolOpenAICompatible, Source: KeySourceNone})
	if err != nil {
		t.Fatal(err)
	}
	limits.ProviderLimits = map[string]int{p.ID: 1}
	limits, err = tasks.SaveForegroundLimits(t.Context(), limits)
	if err != nil {
		t.Fatal(err)
	}
	first := takeModel(t, st, p.ID)
	ready := make(chan func(), 1)
	go func() {
		release, e := st.acquireModel(t.Context(), p.ID)
		if e == nil {
			ready <- release
		}
	}()
	waitModelCount(t, st, 1)
	other := takeModel(t, st, "other")
	other()
	waitModelCount(t, st, 1)
	limits.ProviderLimits[p.ID] = 2
	limits, err = tasks.SaveForegroundLimits(t.Context(), limits)
	if err != nil {
		t.Fatal(err)
	}
	var second func()
	select {
	case second = <-ready:
	case <-time.After(2 * time.Second):
		t.Fatal("waiting provider did not resume")
	}
	limits.ModelConcurrent = 1
	limits, err = tasks.SaveForegroundLimits(t.Context(), limits)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		release, e := st.acquireModel(t.Context(), "other")
		if e == nil {
			ready <- release
		}
	}()
	waitModelCount(t, st, 1)
	first()
	first()
	waitModelCount(t, st, 1)
	second()
	select {
	case release := <-ready:
		release()
	case <-time.After(2 * time.Second):
		t.Fatal("resize leaked slot")
	}
	limits.ModelConcurrent = 0
	limits.Concurrent = 5
	limits.ProviderLimits = nil
	if _, err = tasks.SaveForegroundLimits(t.Context(), limits); err != nil {
		t.Fatal(err)
	}
	reopenHarness(t, core)
	if got := tasks.ForegroundLimits().modelLimit(); got != 10 {
		t.Fatal("lost automatic setting", got)
	}
}

func TestModelLimitFourActualGenerations(t *testing.T) {
	entered := make(chan struct{}, 4)
	unblock := make(chan struct{})
	core, _, _ := testHarness(t, modelFunc(func(ctx context.Context, req ModelRequest, emit func(string)) (ModelResponse, error) {
		entered <- struct{}{}
		select {
		case <-ctx.Done():
			return ModelResponse{}, ctx.Err()
		case <-unblock:
			return ModelResponse{Content: "ok"}, nil
		}
	}))
	tasks := NewTaskService(core)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	done := make(chan error, 4)
	for range 4 {
		chat := conversation(t, core)
		go func() { _, e := tasks.Submit(ctx, chat, "overlap", "hello"); done <- e }()
	}
	for range 4 {
		select {
		case <-entered:
		case err := <-done:
			t.Fatalf("ended too soon: %v", err)
		case <-ctx.Done():
			t.Fatal("model calls did not overlap")
		}
	}
	close(unblock)
	for range 4 {
		if e := <-done; e != nil {
			t.Fatal(e)
		}
	}
}
