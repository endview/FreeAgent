package harness

import (
	"context"
	"slices"
	"sync"
	"time"
)

type memberWaiter struct {
	key   string
	ready chan struct{}
}

// Called with the gate locked. Transfer capacity before waking a waiter.
func (g *executionGate) wakeMembers() {
	for !g.exclusive && len(g.memberQueue) > 0 && g.occupied() < g.limits.effective().Concurrent {
		next := g.memberQueue[0]
		g.memberQueue = g.memberQueue[1:]
		if g.chats == nil {
			g.chats = map[string]bool{}
		}
		g.chats[next.key] = true
		close(next.ready)
	}
}
func (g *executionGate) acquireMember(ctx context.Context, key string, timeout <-chan time.Time) (func(), error) {
	w := &memberWaiter{key: key, ready: make(chan struct{})}
	g.mu.Lock()
	if g.exclusive || len(g.memberQueue) >= g.limits.effective().Waiting {
		g.mu.Unlock()
		return nil, ErrForegroundFull
	}
	g.memberQueue = append(g.memberQueue, w)
	g.wakeMembers()
	g.mu.Unlock()
	release := sync.OnceFunc(func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if i := slices.Index(g.memberQueue, w); i >= 0 {
			g.memberQueue = slices.Delete(g.memberQueue, i, i+1)
		} else {
			delete(g.chats, key)
		}
		g.wakeMembers()
	})
	select {
	case <-ctx.Done():
		release()
		return nil, ctx.Err()
	case <-timeout:
		release()
		return nil, ErrForegroundExpired
	case <-w.ready:
		return release, nil
	}
}
