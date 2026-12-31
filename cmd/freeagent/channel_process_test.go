package main

import (
	"context"
	"maps"
	"sync"
	"testing"
	"time"
)

func TestChannelSupervisorLiveIsolation(t *testing.T) {
	var mu sync.Mutex
	desired := map[string]string{}
	starts := map[string]int{}
	live := map[string]string{}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		superviseChannels(ctx, func() map[string]string { mu.Lock(); defer mu.Unlock(); return maps.Clone(desired) }, 5*time.Millisecond, func(ctx context.Context, id, rev string) {
			mu.Lock()
			if live[id] != "" {
				t.Error("duplicate worker", id)
			}
			starts[id]++
			live[id] = rev
			failed := id == "bad"
			mu.Unlock()
			if !failed {
				<-ctx.Done()
			}
			mu.Lock()
			delete(live, id)
			mu.Unlock()
		})
	}()
	wait := func(cond func() bool) {
		t.Helper()
		end := time.Now().Add(4 * time.Second)
		for time.Now().Before(end) {
			mu.Lock()
			ok := cond()
			mu.Unlock()
			if ok {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("worker state did not converge")
	}
	mu.Lock()
	desired["qq"] = "a"
	desired["wx"] = "b"
	desired["bad"] = "x"
	mu.Unlock()
	wait(func() bool { return starts["bad"] >= 3 && live["qq"] == "a" && live["wx"] == "b" })
	mu.Lock()
	delete(desired, "bad")
	desired["wx"] = "new"
	mu.Unlock()
	wait(func() bool { return live["wx"] == "new" && starts["qq"] == 1 && starts["wx"] == 2 })
	mu.Lock()
	clear(desired)
	mu.Unlock()
	wait(func() bool { return len(live) == 0 })
	cancel()
	<-done
}
