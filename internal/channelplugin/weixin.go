package channelplugin

import (
	"github.com/endview/freeagent/internal/connectors/weixin"

	"context"
	"errors"
	"sync"
	"time"

	"github.com/endview/freeagent/internal/channels"
	"github.com/endview/freeagent/internal/channelwire"
)

func runWeixin(parent context.Context, c *Client, key channelwire.Credential, path string) error {
	api := channels.Weixin{Origin: key.BaseURL, Token: key.Secret}
	if !weixin.OriginOK(api.Origin) || api.Token == "" {
		return errors.New("weixin: invalid channel credential")
	}
	cursor, err := loadCursor(path, c.Bootstrap)
	if err != nil {
		c.report(parent, "cursor_failed")
		return err
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	type reply struct {
		token string
		at    time.Time
	}
	type address struct{ chat, message string }
	var mu sync.Mutex
	windows := map[address]reply{}
	done := make(chan error, 1)
	go func() {
		err := transportOutbox(ctx, c, func(ctx context.Context, op channelwire.Operation) channelwire.Receipt {
			mu.Lock()
			r, ok := windows[address{op.Target.ChatID, op.Reply}]
			mu.Unlock()
			if op.Kind != "text" || !ok || time.Since(r.at) > time.Hour {
				return channelwire.Receipt{State: "failed"}
			}
			id, e := api.Send(ctx, op.Target.ChatID, r.token, op.Text)
			result := receiptForError(e)
			result.MessageID = id
			return result
		})
		done <- err
		cancel()
	}()
	defer func() { cancel(); <-done }()
	delay := time.Second
	for ctx.Err() == nil {
		batch, e := api.Poll(ctx, cursor.Weixin)
		if e != nil {
			var remote *channels.APIError
			if errors.As(e, &remote) && (remote.Code == -14 || remote.Status == 401 || remote.Status == 403) {
				c.report(ctx, "token_expired")
				return errors.New("weixin: session expired, scan again")
			}
			c.report(ctx, "poll_failed")
			if !wait(ctx, delay) {
				break
			}
			delay = min(60*time.Second, 2*delay)
			continue
		}
		delay = time.Second
		c.report(ctx, "poll_ok")
		for _, m := range batch.Messages {
			id, text, ok := m.Text(cursor.Application)
			if !ok {
				continue
			}
			mu.Lock()
			for k, r := range windows {
				if time.Since(r.at) > time.Hour {
					delete(windows, k)
				}
			}
			if len(windows) >= 1024 {
				mu.Unlock()
				return errors.New("weixin: reply capacity reached")
			}
			windows[address{m.From, id}] = reply{m.Context, time.Now()}
			mu.Unlock()
			if e := c.Inbound(ctx, channelwire.Event{ID: id, Target: channelwire.Target{Source: "weixin", ApplicationID: cursor.Application, ChatID: m.From}, Person: "weixin:" + cursor.Application + ":" + m.From, Message: id, Kind: "private", Text: text, Trigger: true}); e != nil {
				c.report(ctx, "input_failed")
				return e
			}
		}
		if batch.Cursor != "" && batch.Cursor != cursor.Weixin {
			if len(batch.Cursor) > 3072 {
				return errors.New("weixin: invalid synchronization cursor")
			}
			cursor.Weixin = batch.Cursor
			if e := saveCursor(path, cursor); e != nil {
				c.report(ctx, "cursor_failed")
				return e
			}
		} else if !wait(ctx, time.Second) {
			break
		}
	}
	return ctx.Err()
}
