package channels

import (
	"github.com/endview/freeagent/internal/connectors/weixin"

	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestQQOutboundGateway(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	up := websocket.Upgrader{}
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		ws.WriteMessage(websocket.TextMessage, []byte(`{"op":10,"d":{"heartbeat_interval":1000}}`))
		var login struct {
			Op int
			D  struct {
				Token   string
				Intents int
			}
		}
		if ws.ReadJSON(&login) != nil || login.Op != 2 || login.D.Token != "QQBot fixture" || login.D.Intents != 1<<25 {
			return
		}
		ws.WriteMessage(websocket.TextMessage, []byte(`{"op":0,"s":7,"t":"C2C_MESSAGE_CREATE","d":{"id":"sample","author":{"user_openid":"contact"},"content":"hello"}}`))
		var pulse struct{ Op, D int }
		if ws.ReadJSON(&pulse) != nil || pulse.Op != 1 || pulse.D != 7 {
			t.Error("missing heartbeat")
		}
	}))
	defer host.Close()
	ws, _, e := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(host.URL, "http"), nil)
	if e != nil {
		t.Fatal(e)
	}
	got := false
	_ = qqSession(ctx, ws, "fixture", func(_ context.Context, raw []byte) error {
		m, ok := DecodeQQEvent(raw, "app")
		got = ok && m.Chat == "c2c:contact" && m.Text == "hello"
		return nil
	})
	if !got {
		t.Fatal("lost QQ message")
	}
}

type weixinFixture func(*http.Request) (*http.Response, error)

func (f weixinFixture) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWeixinQRInboundReplyAndExpiry(t *testing.T) {
	ctx := t.Context()
	api := Weixin{Origin: weixin.Origin}
	api.Client = &http.Client{Transport: weixinFixture(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "ilinkai.weixin.qq.com" || r.Header.Get("iLink-App-Id") != "bot" {
			t.Fatal("wrong destination")
		}
		if r.Method == "GET" && r.Header.Get("Authorization") != "" {
			t.Fatal("login received bearer")
		}
		if r.Method == "POST" && (r.Header.Get("Authorization") != "Bearer fixture" || r.Header.Get("AuthorizationType") != "ilink_bot_token") {
			t.Fatal("missing auth")
		}
		var reply string
		switch r.URL.Path {
		case "/ilink/bot/get_bot_qrcode":
			reply = `{"qrcode":"test","qrcode_img_content":"local-test"}`
		case "/ilink/bot/get_qrcode_status":
			reply = `{"status":"confirmed","bot_token":"fixture","ilink_bot_id":"bot@im.bot"}`
		case "/ilink/bot/getupdates":
			reply = `{"ret":0,"get_updates_buf":"cursor","msgs":[{"message_id":9223372036854775806,"from_user_id":"from@im.wechat","to_user_id":"bot@im.bot","message_type":1,"item_list":[{"type":1,"text_item":{"text":"hello"}}],"context_token":"ctx"}]}`
		case "/ilink/bot/sendmessage":
			var b struct {
				Msg struct {
					Who   string `json:"to_user_id"`
					Reply string `json:"context_token"`
				}
			}
			if json.NewDecoder(r.Body).Decode(&b) != nil || b.Msg.Who != "from@im.wechat" || b.Msg.Reply != "ctx" {
				t.Fatal("wrong target or reply context")
			}
			reply = `{"ret":0}`
		default:
			reply = `{"ret":-14}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})}
	qr, e := (weixin.LoginClient{Origin: api.Origin, Client: api.Client}).Login(ctx, "", "")
	if e != nil || qr.QR != "test" {
		t.Fatal(e)
	}
	auth, e := (weixin.LoginClient{Origin: api.Origin, Client: api.Client}).Login(ctx, qr.QR, "")
	if e != nil || auth.Status != "confirmed" {
		t.Fatal(e)
	}
	api.Token = auth.Token
	batch, e := api.Poll(ctx, "")
	if e != nil || len(batch.Messages) != 1 {
		t.Fatal(e)
	}
	m := batch.Messages[0]
	id, msg, ok := m.Text(auth.Bot)
	if !ok || id != "9223372036854775806" || msg != "hello" {
		t.Fatal("bad message")
	}
	if _, _, ok = m.Text("other"); ok {
		t.Fatal("cross-account")
	}
	if _, e = api.Send(ctx, m.From, m.Context, msg); e != nil {
		t.Fatal(e)
	}
	var remote *APIError
	if e = api.call(ctx, "expired", map[string]any{}, nil, false); !errors.As(e, &remote) || remote.Code != -14 {
		t.Fatal(e)
	}
	api.Origin = "https://ilinkai.weixin.qq.com.example.invalid"
	if _, e = api.Poll(ctx, ""); e == nil || strings.Contains(fmt.Sprint(e), "fixture") {
		t.Fatal("bad origin or leaked login")
	}
}
