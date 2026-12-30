package chatui

import (
	"context"
	"errors"
	"github.com/endview/freeagent/internal/harness"
	"net/http"
	"sort"
	"sync"
)

type ownerExecution struct {
	releaseSlot func()
	ctx         context.Context
	cancel      context.CancelFunc
	binding     string
}

func (server *Server) activeChatsLocked() []string {
	ids := make([]string, 0, len(server.running))
	for id := range server.running {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
func (server *Server) firstActiveLocked() (string, string) {
	ids := server.activeChatsLocked()
	if len(ids) == 0 {
		return "", ""
	}
	return ids[0], server.running[ids[0]].binding
}
func (server *Server) reserve(chat, binding string) (*ownerExecution, error) {
	return server.reserveContext(server.ctx, chat, binding)
}
func (server *Server) reserveContext(parent context.Context, chat, binding string) (*ownerExecution, error) {
	server.queueMu.Lock()
	defer server.queueMu.Unlock()
	if server.queueWaiting.Load() {
		server.pumpLocked(harness.PriorityInteractive)
	}
	return server.reserveSlot(parent, chat, binding)
}
func (server *Server) reserveSlot(parent context.Context, chat, binding string) (*ownerExecution, error) {
	server.mu.Lock()
	defer server.mu.Unlock()
	if chat == "" || server.closed || server.stopping || server.running[chat] != nil {
		return nil, harness.ErrActiveRun
	}
	parent, releaseSlot, err := server.tasks.ReserveForeground(parent, chat)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	item := &ownerExecution{ctx: ctx, cancel: cancel, binding: binding, releaseSlot: releaseSlot}
	server.running[chat] = item
	server.wg.Add(1)
	return item, nil
}
func (server *Server) release(chat string, item *ownerExecution) {
	item.cancel()
	server.mu.Lock()
	delete(server.running, chat)
	if item.releaseSlot != nil {
		item.releaseSlot()
	}
	if server.stopping && len(server.running) == 0 {
		server.requestStopLocked()
	}
	server.mu.Unlock()
	server.wg.Done()
	server.notify(harness.EventRefresh, chat, "")
	// A queue accepted in another idle conversation may have been waiting for
	// the same foreground slot. Reuse this Owner dispatch boundary on release.
	server.advanceInputQueues()
}
func (server *Server) cancelConversation(chat, binding string) bool {
	_ = server.tasks.PauseQueue(server.ctx, chat, true)
	server.mu.Lock()
	defer server.mu.Unlock()
	item := server.running[chat]
	if item == nil || binding != "" && binding != item.binding {
		return false
	}
	item.cancel()
	return true
}

// DispatchChannel admits the same bounded operation used by GUI and CLI.
// Receivers remain free to record background messages while a model is busy.
func (server *Server) DispatchChannel(chat string, execute func(context.Context) (harness.RunResult, error)) error {
	return server.dispatchBound(chat, "", execute)
}
func (server *Server) dispatchBound(chat, binding string, execute func(context.Context) (harness.RunResult, error)) error {
	return server.dispatchBoundContext(server.ctx, chat, binding, execute)
}
func (server *Server) dispatchBoundContext(parent context.Context, chat, binding string, execute func(context.Context) (harness.RunResult, error)) error {
	item, err := server.reserveContext(parent, chat, binding)
	if err != nil {
		return err
	}
	server.runBound(item, chat, execute)
	return nil
}
func (server *Server) runBound(item *ownerExecution, chat string, execute func(context.Context) (harness.RunResult, error)) {
	go func() {
		defer server.release(chat, item)
		result, err := execute(item.ctx)
		server.deliverResult(result)
		if err != nil {
			code, message := userError(err)
			server.notify(harness.EventRequestError, chat, code+": "+message)
		}
	}()
}

// A 202 submit receipt means the Run and its input are durable, not merely
// that a goroutine was scheduled. Execution remains independent of the tab.
func (server *Server) submitWithReceipt(w http.ResponseWriter, request *http.Request, chat, key, prompt string, opts harness.RunOptions, execute func(context.Context, func(harness.Run)) (harness.RunResult, error)) {
	if saved, exists, e := server.tasks.QueueStatus(server.executionContext(w), chat, key); e != nil {
		server.fail(w, e)
		return
	} else if exists && saved.Ticket != nil {
		server.queueReceipt(w, chat, key, prompt, opts)
		return
	}
	item, err := server.reserveContext(server.executionContext(w), chat, key)
	if errors.Is(err, harness.ErrForegroundFull) {
		server.queueReceipt(w, chat, key, prompt, opts)
		return
	}
	if err != nil {
		server.fail(w, err)
		return
	}
	server.executionReceipt(w, request, chat, item, execute)
}

func (server *Server) executionReceipt(w http.ResponseWriter, request *http.Request, chat string, item *ownerExecution, execute func(context.Context, func(harness.Run)) (harness.RunResult, error)) {
	ready := make(chan error, 1)
	var once sync.Once
	receipt := func(err error) { once.Do(func() { ready <- err }) }
	go func() {
		defer server.release(chat, item)
		result, err := execute(item.ctx, func(harness.Run) { receipt(nil) })
		if result.Run.ID != "" {
			receipt(nil)
		} else if err != nil {
			receipt(err)
		} else {
			receipt(errors.New("harness: request was not durably accepted"))
		}
		server.deliverResult(result)
		if err != nil && result.Run.ID != "" {
			code, message := userError(err)
			server.notify(harness.EventRequestError, chat, code+": "+message)
		}
	}()
	select {
	case err := <-ready:
		if err != nil {
			server.fail(w, err)
			return
		}
		server.writeJSON(w, http.StatusAccepted, map[string]bool{"accepted": true})
	case <-request.Context().Done():
		// The caller retains its request key and can inspect the accepted Run.
	}
}

func (server *Server) queueReceipt(w http.ResponseWriter, chat, key, prompt string, options harness.RunOptions) {
	input, err := server.tasks.QueueForeground(server.executionContext(w), chat, key, prompt, options)
	if err != nil {
		server.fail(w, err)
		return
	}
	if input.Status == "expired" {
		server.fail(w, harness.ErrForegroundExpired)
		return
	}
	if input.Status == "cancelled" {
		server.fail(w, harness.ErrInputNotPending)
		return
	}
	server.writeJSON(w, http.StatusAccepted, map[string]any{"accepted": true, "queued": input.Status == "pending", "status": input.Status, "ticket": input.Ticket, "request_key": key})
	server.notify(harness.EventInputChanged, chat, input.Status)
	server.wakeQueues()
}
func (server *Server) AddChannelDelivery(deliver func(context.Context, harness.RunResult) error) {
	server.mu.Lock()
	server.deliveries = append(server.deliveries, deliver)
	server.mu.Unlock()
}
func (server *Server) deliverResult(result harness.RunResult) {
	if result.Run.ID == "" || result.Duplicate {
		return
	}
	server.mu.Lock()
	deliveries := append([]func(context.Context, harness.RunResult) error(nil), server.deliveries...)
	server.mu.Unlock()
	server.mu.Lock()
	bridge := server.channelBridge
	server.mu.Unlock()
	if bridge != nil {
		_ = bridge.Deliver(server.ctx, result)
	}
	for _, deliver := range deliveries {
		if err := deliver(server.ctx, result); err != nil {
			server.notify(harness.EventChannelDeliveryError, result.Run.ConversationID, "渠道交付未确认；执行不会重放。")
		}
	}
}

func (server *Server) bindingsLocked() map[string]string {
	out := map[string]string{}
	for chat, item := range server.running {
		out[chat] = item.binding
	}
	return out
}
