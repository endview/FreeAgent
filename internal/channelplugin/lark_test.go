package channelplugin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/endview/freeagent/internal/channels"
	"github.com/endview/freeagent/internal/channelwire"
	"github.com/gorilla/websocket"
)

func TestLarkMissingBotIsNotInvalidCredentials(t *testing.T) {
	for _, tc := range []struct {
		code, stage string
	}{{"11205", "lark_bot_missing"}, {"99991663", "auth_failed"}} {
		t.Run(tc.stage, func(t *testing.T) {
			stages := make(chan string, 2)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/open-apis/auth/v3/tenant_access_token/internal":
					w.Write([]byte(`{"code":0,"tenant_access_token":"fixture-only","expire":3600}`))
				case "/open-apis/bot/v3/info":
					w.Write([]byte(`{"code":` + tc.code + `,"msg":"private-provider-detail"}`))
				case "/api/channel-plugin/v1/observation":
					var o channelwire.Observation
					if json.NewDecoder(r.Body).Decode(&o) != nil || o.Count != 1 {
						t.Error("invalid observation")
					}
					stages <- o.Stage
				default:
					t.Error("unexpected request after bot check")
				}
			}))
			defer server.Close()
			client := NewClient(channelwire.Bootstrap{Origin: server.URL, Connection: channelwire.Connection{Source: "lark", ApplicationID: "cli_test"}})
			err := runLark(t.Context(), client, channelwire.Credential{BaseURL: server.URL, Secret: "synthetic"}, t.TempDir())
			if err == nil || strings.Contains(err.Error(), "private-provider-detail") || len(stages) != 1 || <-stages != tc.stage {
				t.Fatal("incorrect bot diagnostics")
			}
		})
	}
}

// Use the real app-token, bot identity, binary WS and local channel protocol.
// Reuse the same private state directory to exercise the tenant pin on restart.
func TestLarkTwoFieldConnection(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		identity, tenant string
		accepted         bool
	}{
		{"cli_test", "org1", true}, {"cli_test", "org2", false}, {"cli_test", "org1", true},
		{"cli_test:org1", "org2", false}, {"cli_test:org1", "org1", true},
	} {
		t.Run(tc.identity+"-"+tc.tenant, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
			defer cancel()
			ack := make(chan int, 1)
			inbound := make(chan channelwire.Event, 1)
			up := websocket.Upgrader{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/open-apis/auth/v3/tenant_access_token/internal", "/callback/ws/endpoint":
					var body map[string]string
					if json.NewDecoder(r.Body).Decode(&body) != nil {
						t.Error("invalid body")
						return
					}
					if r.URL.Path == "/callback/ws/endpoint" {
						if body["AppID"] != "cli_test" || body["AppSecret"] != "synthetic" {
							t.Error("endpoint identity mismatch")
						}
						json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"URL": "ws://" + r.Host + "/ws?service_id=1"}})
					} else {
						if body["app_id"] != "cli_test" || body["app_secret"] != "synthetic" {
							t.Error("token identity mismatch")
						}
						w.Write([]byte(`{"code":0,"tenant_access_token":"fixture-only","expire":3600}`))
					}
				case "/open-apis/bot/v3/info":
					if r.Method != "GET" || r.ContentLength != 0 || r.Header.Get("Authorization") != "Bearer fixture-only" {
						t.Error("invalid bot identity request")
					}
					w.Write([]byte(`{"code":0,"bot":{"open_id":"ou_bot"}}`))
				case "/ws":
					socket, err := up.Upgrade(w, r, nil)
					if err != nil {
						t.Error(err)
						return
					}
					defer socket.Close()
					frame := channels.LarkFrame{Service: 1, Method: 1, Headers: map[string]string{"type": "event"}, Payload: []byte(`{"header":{"event_type":"im.message.receive_v1","app_id":"cli_test","tenant_key":"` + tc.tenant + `"},"event":{"sender":{"sender_type":"user","sender_id":{"open_id":"ou_1"}},"message":{"message_id":"om_1","chat_id":"oc_1","chat_type":"p2p","message_type":"text","content":"{\"text\":\"hello\"}"}}}`)}
					if socket.WriteMessage(websocket.BinaryMessage, frame.Marshal()) != nil {
						return
					}
					_, raw, err := socket.ReadMessage()
					if err != nil {
						return
					}
					reply, err := channels.DecodeLarkFrame(raw)
					if err != nil {
						t.Error(err)
						return
					}
					var rc struct{ Code int }
					if err := json.Unmarshal(reply.Payload, &rc); err != nil {
						t.Error(err)
						return
					}
					ack <- rc.Code
					_, _, _ = socket.ReadMessage()
				case "/api/channel-plugin/v1/inbound":
					var event channelwire.Event
					if json.NewDecoder(r.Body).Decode(&event) != nil {
						t.Error("missing inbound")
						return
					}
					inbound <- event
					w.Write([]byte(`{"received":true,"disposition":"accepted"}`))
				case "/api/channel-plugin/v1/observation":
					w.WriteHeader(200)
				case "/api/channel-plugin/v1/outbox":
					w.Write([]byte("[]"))
				default:
					t.Errorf("bad path %s", r.URL.Path)
				}
			}))
			defer server.Close()
			c := NewClient(channelwire.Bootstrap{CoreID: "core", Origin: server.URL, Connection: channelwire.Connection{ID: "lark-main", Source: "lark", ApplicationID: tc.identity}})
			done := make(chan error, 1)
			go func() { done <- runLark(ctx, c, channelwire.Credential{BaseURL: server.URL, Secret: "synthetic"}, dir) }()
			select {
			case err := <-done:
				t.Fatal(err)
			case <-ctx.Done():
				t.Fatal("gateway timeout")
			case code := <-ack:
				if (code == 200) != tc.accepted || (len(inbound) == 1) != tc.accepted {
					t.Errorf("ack=%d count=%d", code, len(inbound))
				}
				if len(inbound) > 0 {
					e := <-inbound
					if e.Target.ApplicationID != tc.identity || !strings.Contains(e.Person, ":"+tc.tenant+":") || e.Text != "hello" {
						t.Error("lost scope")
					}
				}
			}
			cancel()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("shutdown timeout")
			}
		})
	}
}
