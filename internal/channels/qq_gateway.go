package channels

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

var errGateway = errors.New("qq: gateway unavailable")

// Gateway subscribes only to private messages and group mentions. It never
// follows a websocket URL to a different platform with a bot token.
func (a *QQAPI) Gateway(ctx context.Context, receive func(context.Context, []byte) error) error {
	token, err := a.AccessToken(ctx)
	if err != nil {
		return err
	}
	var g struct {
		URL string `json:"url"`
	}
	if err = a.api.requestMethod(ctx, http.MethodGet, "/gateway", "QQBot "+token, nil, &g, false); err != nil {
		return err
	}
	u, err := url.Parse(g.URL)
	if err != nil || u.Scheme != "wss" || u.User != nil || u.Port() != "" || !strings.HasSuffix(u.Hostname(), ".sgroup.qq.com") {
		return errGateway
	}
	ws, _, err := websocket.DefaultDialer.DialContext(ctx, g.URL, nil)
	if err != nil {
		return errGateway
	}
	return qqSession(ctx, ws, token, receive)
}

func qqSession(ctx context.Context, ws *websocket.Conn, token string, receive func(context.Context, []byte) error) error {
	defer ws.Close()
	cancel := context.AfterFunc(ctx, func() { _ = ws.Close() })
	defer cancel()
	ws.SetReadLimit(1 << 20)
	_ = ws.SetReadDeadline(time.Now().Add(15 * time.Second))
	var hello struct {
		Op int
		D  struct {
			Interval int `json:"heartbeat_interval"`
		}
	}
	if ws.ReadJSON(&hello) != nil || hello.Op != 10 || hello.D.Interval < 1000 || hello.D.Interval > 300000 {
		return errGateway
	}
	interval := time.Duration(hello.D.Interval) * time.Millisecond
	_ = ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if ws.WriteJSON(map[string]any{"op": 2, "d": map[string]any{"token": "QQBot " + token, "intents": 1 << 25, "shard": []int{0, 1}, "properties": map[string]string{"$os": runtime.GOOS, "$browser": "FreeAgent", "$device": "FreeAgent"}}}) != nil {
		return errGateway
	}
	stop := make(chan struct{})
	defer close(stop)
	seq := make(chan int64, 1)
	go func() {
		tick := time.NewTicker(interval)
		defer tick.Stop()
		var last *int64
		for {
			select {
			case <-stop:
				return
			case n := <-seq:
				last = &n
			case <-tick.C:
				_ = ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if ws.WriteJSON(map[string]any{"op": 1, "d": last}) != nil {
					ws.Close()
					return
				}
			}
		}
	}()
	for {
		_ = ws.SetReadDeadline(time.Now().Add(3*interval + 10*time.Second))
		_, raw, err := ws.ReadMessage()
		if err != nil {
			return errGateway
		}
		var e struct {
			Op int
			S  int64
		}
		if json.Unmarshal(raw, &e) != nil {
			return errGateway
		}
		switch e.Op {
		case 7, 9:
			return errGateway
		case 0:
			select {
			case seq <- e.S:
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
				return errGateway
			}
			if err = receive(ctx, raw); err != nil {
				return err
			}
		}
	}
}
