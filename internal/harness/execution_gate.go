package harness

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
)

// Default per Core. Model and command quotas are separate.
const MaxForegroundRuns = 4

var ErrForegroundFull = fmt.Errorf("%w: foreground capacity reached", ErrActiveRun)

type reservationKey struct{}
type reservation struct{ chat string }

// executionGate keeps the existing global exclusive boundary for settings,
// backups and workspace changes, while executions lease one conversation.
// It never waits behind a model call and holds no lock during execution.
type executionGate struct {
	mu             sync.Mutex
	exclusive      bool
	chats          map[string]bool // true consumes a foreground slot; false is a short edit
	reserved       map[string]*reservation
	limits         ForegroundLimits
	modelActive    int
	providerActive map[string]int
	modelQueue     []*modelWaiter
	memberQueue    []*memberWaiter
}

func (gate *executionGate) TryLock() bool {
	gate.mu.Lock()
	defer gate.mu.Unlock()
	if gate.exclusive || len(gate.chats) != 0 {
		return false
	}
	gate.exclusive = true
	return true
}

func (gate *executionGate) Unlock() {
	gate.mu.Lock()
	gate.exclusive = false
	gate.mu.Unlock()
}

func (gate *executionGate) acquire(chat string, execution bool) (func(), error) {
	return gate.acquireReserved(chat, execution, nil)
}

func (gate *executionGate) occupied() int {
	count := len(gate.reserved)
	for id, executing := range gate.chats {
		if executing && gate.reserved[id] == nil {
			count++
		}
	}
	return count
}

// The Owner and the worker share this one reservation. Never reserve the same
// slot again when the worker acquires its narrower execution lease.
func (tasks *TaskService) ReserveForeground(ctx context.Context, chat string) (context.Context, func(), error) {
	g := &tasks.core.Store.runMu
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, held := g.chats[chat]; held || g.exclusive || chat == "" || g.reserved[chat] != nil {
		return ctx, nil, ErrActiveRun
	}
	if g.occupied() >= g.limits.effective().Concurrent {
		return ctx, nil, ErrForegroundFull
	}
	if g.reserved == nil {
		g.reserved = make(map[string]*reservation)
	}
	r := &reservation{chat}
	g.reserved[chat] = r
	return context.WithValue(ctx, reservationKey{}, r), func() {
		g.mu.Lock()
		if g.reserved[chat] == r {
			delete(g.reserved, chat)
			g.wakeMembers()
		}
		g.mu.Unlock()
	}, nil
}

func (gate *executionGate) acquireReserved(chat string, execution bool, lease *reservation) (func(), error) {
	gate.mu.Lock()
	defer gate.mu.Unlock()
	_, held := gate.chats[chat]
	limit := gate.limits.effective().Concurrent
	if chat == "" || gate.exclusive || held || execution && gate.reserved[chat] != nil && gate.reserved[chat] != lease {
		ids := make([]string, 0, len(gate.chats))
		for id := range gate.chats {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		return nil, fmt.Errorf("%w; foreground limit=%d; blocking conversations: %s", ErrActiveRun, limit, strings.Join(ids, ", "))
	}
	if execution && gate.reserved[chat] == nil && gate.occupied() >= limit {
		return nil, ErrForegroundFull
	}
	if gate.chats == nil {
		gate.chats = make(map[string]bool)
	}
	gate.chats[chat] = execution
	var once sync.Once
	return func() {
		once.Do(func() { gate.mu.Lock(); delete(gate.chats, chat); gate.wakeMembers(); gate.mu.Unlock() })
	}, nil
}

func (service *Service) acquireConversation(chat string) (func(), error) {
	if chat != "" {
		if err := service.Store.checkLiveConversation(context.Background(), chat); err != nil {
			return nil, err
		}
	}
	if service.ownsLease {
		return func() {}, nil
	}
	if chat == "" {
		chat = "draft-" + newID()
	}
	return service.Store.runMu.acquire(chat, true)
}

func (service *Service) acquireParent(ctx context.Context, runID string) (func(), error) {
	if service.ownsLease {
		return func() {}, nil
	}
	run, err := service.Store.GetRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	return service.acquireConversation(run.ConversationID)
}

// commit permits only the proposing conversation's own lease during an
// interactive confirmation. All other foreground work blocks a global commit.
func (gate *executionGate) commit(allowChat string) (func(), error) {
	gate.mu.Lock()
	defer gate.mu.Unlock()
	blocked := gate.exclusive
	ids := make([]string, 0, len(gate.chats))
	for id := range gate.chats {
		if id != allowChat || allowChat == "" {
			blocked = true
		}
		ids = append(ids, id)
	}
	if blocked {
		sort.Strings(ids)
		return nil, fmt.Errorf("%w; blocking conversations: %s", ErrActiveRun, strings.Join(ids, ", "))
	}
	gate.exclusive = true
	return gate.Unlock, nil
}

type modelWaiter struct {
	provider string
	ready    chan struct{}
}

// Grant both limits together. A saturated provider cannot hold a Core slot
// while it waits, or block an eligible call to a different provider.
func (gate *executionGate) admitModelsLocked() {
	limit := gate.limits.modelLimit()
	for i := 0; i < len(gate.modelQueue) && gate.modelActive < limit; {
		w := gate.modelQueue[i]
		if maxCalls := gate.limits.ProviderLimits[w.provider]; maxCalls > 0 && gate.providerActive[w.provider] >= maxCalls {
			i++
			continue
		}
		if gate.providerActive == nil {
			gate.providerActive = make(map[string]int)
		}
		gate.providerActive[w.provider]++
		gate.modelActive++
		gate.modelQueue = slices.Delete(gate.modelQueue, i, i+1)
		close(w.ready)
	}
}

func (store *Store) acquireModel(ctx context.Context, provider string) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	gate := &store.runMu
	waiter := &modelWaiter{provider: provider, ready: make(chan struct{})}
	gate.mu.Lock()
	gate.modelQueue = append(gate.modelQueue, waiter)
	gate.admitModelsLocked()
	gate.mu.Unlock()
	release := sync.OnceFunc(func() {
		gate.mu.Lock()
		defer gate.mu.Unlock()
		if i := slices.Index(gate.modelQueue, waiter); i >= 0 {
			gate.modelQueue = slices.Delete(gate.modelQueue, i, i+1)
			return
		}
		gate.modelActive--
		gate.providerActive[provider]--
		if gate.providerActive[provider] == 0 {
			delete(gate.providerActive, provider)
		}
		gate.admitModelsLocked()
	})
	select {
	case <-waiter.ready:
	case <-ctx.Done():
	}
	if err := ctx.Err(); err != nil {
		release()
		return nil, err
	}
	return release, nil
}
