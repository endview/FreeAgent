package channelplugin

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/endview/freeagent/internal/channels"
	"github.com/endview/freeagent/internal/channelwire"
)

func runLark(parent context.Context, c *Client, key channelwire.Credential, stateDir string) (result error) {
	identity := c.Bootstrap.Connection.ApplicationID
	app, tenant, explicit := strings.Cut(identity, ":")
	if app == "" || explicit && (tenant == "" || strings.Contains(tenant, ":")) {
		return errors.New("channel: invalid Lark app or tenant")
	}
	api, err := channels.NewLarkAPI(key.BaseURL, app, key.Secret, nil)
	key.Secret = ""
	if err != nil {
		return err
	}
	bot, err := api.BotOpenID(parent)
	if err != nil {
		var failure *channels.APIError
		if errors.As(err, &failure) && failure.Platform == "lark" && failure.Code == 11205 {
			c.report(parent, "lark_bot_missing")
			return errors.New("channel: Lark app has no bot (11205)")
		}
		c.report(parent, "auth_failed")
		return errors.New("channel: Lark identity unavailable")
	}
	// Internal apps need only App ID and App Secret. Bind the first trusted
	// WebSocket tenant across restarts; never learn it from user text.
	var pin cursor
	var pinPath string
	if !explicit {
		pinPath = filepath.Join(stateDir, "lark-"+app+".tenant.json")
		pin, err = loadCursor(pinPath, c.Bootstrap)
		if err != nil {
			c.report(parent, "cursor_failed")
			return err
		}
		tenant = pin.LarkTenant
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	done := make(chan error, 1)
	var transportFailure error
	go func() {
		err := transportOutbox(ctx, c, func(ctx context.Context, op channelwire.Operation) channelwire.Receipt {
			var id string
			var err error
			switch op.Kind {
			case "text":
				var buttons []channels.LarkButton
				for _, b := range op.Buttons {
					buttons = append(buttons, channels.LarkButton{Text: b.Text, Token: b.Token})
				}
				id, err = api.Send(ctx, op.Target.ChatID, op.Reply, op.Text, buttons)
			case "file":
				id, err = api.SendDocument(ctx, op.Target.ChatID, op.Reply, op.Name, op.Data)
			case "download":
				if op.Media == nil {
					return channelwire.Receipt{State: "failed"}
				}
				data, err := api.DownloadMedia(ctx, op.Reply, *op.Media, op.Limit)
				r := receiptForError(err)
				if err == nil {
					r.State = "downloaded"
					r.Data = data
				}
				return r
			default:
				return channelwire.Receipt{State: "failed"}
			}
			r := receiptForError(err)
			r.MessageID = id
			return r
		})
		transportFailure = err
		done <- err
		cancel()
	}()
	defer func() {
		cancel()
		<-done
		if parent.Err() == nil && transportFailure != nil {
			result = transportFailure
		}
	}()
	for ctx.Err() == nil {
		api.OnConnected = func() { c.report(ctx, "connected") }
		err = api.Listen(ctx, func(raw []byte) (any, error) {
			e, ok := channels.DecodeLarkEvent(raw, app, bot)
			if !ok {
				return map[string]string{"status": "ignored"}, nil
			}
			if !explicit && tenant == "" {
				pin.LarkTenant = e.Tenant
				if err := saveCursor(pinPath, pin); err != nil {
					c.report(ctx, "cursor_failed")
					return nil, err
				}
				tenant = e.Tenant
			}
			if e.Tenant != tenant {
				return nil, errors.New("channel: Lark tenant does not match this connection")
			}
			event := channelwire.Event{ID: e.Message, Target: channelwire.Target{Source: "lark", ApplicationID: identity, ChatID: e.Chat}, Person: e.Person, Message: e.Message, Kind: e.Kind, Text: e.Text, Trigger: e.Trigger, Callback: e.Callback, CallbackMessage: e.CallbackMessage, Media: e.Media, ReplyTo: e.ReplyTo}
			// ID must remain one opaque part in the Core protocol.
			if e.Callback != "" {
				event.ID = e.Callback
			}
			ack, err := c.InboundAccepted(ctx, event)
			if err != nil {
				return nil, err
			}
			if e.Callback != "" && ack.Feedback != "" {
				return map[string]any{"toast": map[string]string{"type": "info", "content": ack.Feedback}}, nil
			}
			return map[string]string{"status": "ok"}, nil
		})
		if errors.Is(err, ErrCoreUnavailable) {
			return err
		}
		c.report(ctx, "gateway_failed")
		if !wait(ctx, time.Second) {
			break
		}
	}
	return ctx.Err()
}

func runQQ(parent context.Context, c *Client, key channelwire.Credential) (result error) {
	host, _, err := net.SplitHostPort(c.Bootstrap.Connection.Listen)
	if c.Bootstrap.Connection.Listen != "" && (err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback()) {
		return errors.New("channel: QQ requires an explicit numeric loopback listener")
	}
	api, err := channels.NewQQAPI(key.BaseURL, "", c.Bootstrap.Connection.ApplicationID, key.Secret, nil)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	type window struct {
		at      time.Time
		seq     int
		replyID string
	}
	var mu sync.Mutex
	windows := map[string]window{}
	done := make(chan error, 1)
	var transportFailure error
	go func() {
		err := transportOutbox(ctx, c, func(ctx context.Context, op channelwire.Operation) channelwire.Receipt {
			if op.Kind != "text" {
				return channelwire.Receipt{State: "failed"}
			}
			parts := strings.SplitN(op.Target.ChatID, ":", 2)
			if len(parts) != 2 {
				return channelwire.Receipt{State: "failed"}
			}
			mu.Lock()
			w, ok := windows[op.Target.ChatID+"/"+op.Reply]
			if !ok || time.Since(w.at) > 120*time.Second || w.seq >= 5 {
				mu.Unlock()
				return channelwire.Receipt{State: "failed"}
			}
			w.seq++
			windows[op.Target.ChatID+"/"+op.Reply] = w
			mu.Unlock()
			kind := "private"
			if parts[0] == "group" {
				kind = "group"
			}
			id, err := api.Send(ctx, kind, parts[1], w.replyID, op.Text, w.seq)
			r := receiptForError(err)
			if err != nil {
				var ae *channels.APIError
				if errors.As(err, &ae) {
					log.Printf("qq: reply %s status=%d code=%d", r.State, ae.Status, ae.Code)
				} else {
					log.Printf("qq: reply %s", r.State)
				}
			}
			r.MessageID = id
			return r
		})
		transportFailure = err
		done <- err
		cancel()
	}()
	defer func() {
		cancel()
		<-done
		if parent.Err() == nil && transportFailure != nil {
			result = transportFailure
		}
	}()
	webhook := channels.QQWebhook{Secret: key.Secret, Handle: func(_ context.Context, raw []byte) error {
		e, ok := channels.DecodeQQEvent(raw, c.Bootstrap.Connection.ApplicationID)
		if !ok {
			var envelope struct{ T string }
			if json.Unmarshal(raw, &envelope) == nil {
				switch envelope.T {
				case "READY", "RESUMED":
					c.report(ctx, "connected")
					log.Print("qq: gateway ready")
				case "C2C_MESSAGE_CREATE", "GROUP_AT_MESSAGE_CREATE":
					log.Print("qq: unsupported or incomplete message")
				}
			}
			return nil
		}
		mu.Lock()
		for id, w := range windows {
			if time.Since(w.at) > 120*time.Second {
				delete(windows, id)
			}
		}
		if len(windows) >= 512 {
			mu.Unlock()
			return errors.New("channel: passive reply capacity reached")
		}
		if _, ok := windows[e.Chat+"/"+e.Message]; !ok {
			windows[e.Chat+"/"+e.Message] = window{at: time.Now(), replyID: e.ReplyID}
		}
		mu.Unlock()
		err := c.Inbound(ctx, channelwire.Event{ID: e.Message, Target: channelwire.Target{Source: "qq", ApplicationID: e.App, ChatID: e.Chat}, Person: e.Person, Message: e.Message, Kind: e.Kind, Text: e.Text, Trigger: true})
		if err != nil {
			log.Print("qq: Core did not acknowledge inbound message")
		} else if strings.EqualFold(strings.Fields(e.Text)[0], "/pair") {
			log.Printf("qq: pairing command acknowledged, normalized_id=%t", e.Message != e.ReplyID)
		}
		return err
	}}
	key.Secret = ""
	if c.Bootstrap.Connection.Listen == "" {
		delay := time.Second
		for ctx.Err() == nil {
			start := time.Now()
			if err := api.Gateway(ctx, webhook.Handle); err != nil && ctx.Err() == nil {
				var failure *channels.APIError
				if errors.As(err, &failure) && (failure.Status == 401 || failure.Status == 403) {
					c.report(ctx, "auth_failed")
				} else {
					c.report(ctx, "gateway_failed")
				}
				log.Print("qq: gateway disconnected, retrying")
			}
			if time.Since(start) > time.Minute {
				delay = time.Second
			}
			if !wait(ctx, delay) {
				break
			}
			delay = min(60*time.Second, delay*2)
		}
		return ctx.Err()
	}
	listener, err := net.Listen("tcp", c.Bootstrap.Connection.Listen)
	if err != nil {
		c.report(ctx, "gateway_failed")
		return errors.New("channel: QQ loopback port unavailable")
	}
	c.report(ctx, "webhook_ready")
	server := &http.Server{Handler: webhook, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 90 * time.Second, MaxHeaderBytes: 16 << 10}
	go func() { <-ctx.Done(); _ = server.Close() }()
	err = server.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return ctx.Err()
	}
	return errors.New("channel: QQ listener stopped")
}
