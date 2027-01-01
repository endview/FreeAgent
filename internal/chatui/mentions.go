package chatui

import (
	"context"
	"net/http"

	"github.com/endview/freeagent/internal/harness"
)

func (server *Server) mentions(w http.ResponseWriter, r *http.Request, chat string) {
	var q harness.MentionRequest
	if !server.readBody(w, r, &q) {
		return
	}
	if q.Action != "send" && q.Action != "summary" {
		result, err := server.tasks.MentionAction(r.Context(), chat, q)
		if err != nil {
			server.fail(w, err)
			return
		}
		server.writeJSON(w, http.StatusOK, result)
		return
	}
	if chat == "" {
		server.fail(w, harness.ErrRequestKey)
		return
	}
	parent := server.executionContext(w)
	var item *ownerExecution
	if q.Action == "summary" {
		var err error
		item, err = server.reserveContext(parent, chat, q.Key)
		if err != nil {
			server.fail(w, err)
			return
		}
	} else {
		// Only the child executions consume foreground slots.
		server.mu.Lock()
		if server.closed || server.stopping || server.running[chat] != nil {
			server.mu.Unlock()
			server.fail(w, harness.ErrActiveRun)
			return
		}
		ctx, cancel := context.WithCancel(parent)
		item = &ownerExecution{ctx: ctx, cancel: cancel, binding: q.Key}
		server.running[chat] = item
		server.wg.Add(1)
		server.mu.Unlock()
	}
	server.executionReceipt(w, r, chat, item, func(ctx context.Context, accepted func(harness.Run)) (harness.RunResult, error) {
		return server.tasks.SubmitMentions(ctx, chat, q, accepted)
	})
}
