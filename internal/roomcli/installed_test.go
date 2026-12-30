package roomcli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestCodexLoopback(t *testing.T) {
	if os.Getenv("FREEAGENT_CODEX_LOOPBACK") != "1" {
		t.Skip("requires native Codex on PATH")
	}
	t.Setenv("CODEX_HOME", t.TempDir())
	for _, stop := range []bool{false, true} {
		t.Run(fmt.Sprintf("stop=%t", stop), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			hit := make(chan struct{}, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/responses" {
					http.NotFound(w, r)
					return
				}
				up := websocket.Upgrader{}
				conn, err := up.Upgrade(w, r, nil)
				if err != nil {
					return
				}
				defer conn.Close()
				conn.SetReadLimit(2 << 20)
				conn.SetReadDeadline(time.Now().Add(6 * time.Second))
				_, raw, err := conn.ReadMessage()
				if err != nil {
					return
				}
				var call struct {
					Tools []json.RawMessage
					Input json.RawMessage
				}
				if json.Unmarshal(raw, &call) != nil || len(call.Tools) > 0 || !strings.Contains(string(call.Input), "test-phrase") {
					t.Error("unexpected request, tool count", len(call.Tools))
					w.WriteHeader(400)
					return
				}
				select {
				case hit <- struct{}{}:
				default:
				}
				if stop {
					cancel()
					select {
					case <-r.Context().Done():
					case <-time.After(2 * time.Second):
					}
					return
				}
				for _, line := range []string{
					`{"type":"response.created","response":{"id":"resp_mock","status":"in_progress","output":[]}}`,
					`{"type":"response.output_item.added","output_index":0,"item":{"id":"msg_mock","type":"message","role":"assistant","phase":"final_answer","content":[]}}`,
					`{"type":"response.output_text.delta","item_id":"msg_mock","output_index":0,"content_index":0,"delta":"local-ok"}`,
					`{"type":"response.output_item.done","output_index":0,"item":{"id":"msg_mock","type":"message","role":"assistant","phase":"final_answer","content":[{"type":"output_text","text":"local-ok"}]}}`,
					`{"type":"response.completed","response":{"id":"resp_mock","status":"completed","output":[],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}}`,
				} {
					if err := conn.WriteMessage(websocket.TextMessage, []byte(line)); err != nil {
						return
					}
				}
			}))
			defer server.Close()
			p, cleanup, e := resolve(Codex)
			if e != nil {
				t.Fatal(e)
			}
			defer cleanup()
			cfg := []string{"-c", `cli_auth_credentials_store="file"`, "-c", `openai_base_url="` + server.URL + `/v1"`}
			login := exec.CommandContext(ctx, p.path, append(cfg, "login", "--with-api-key")...)
			login.Env = p.env
			login.Dir = p.dir
			login.Stdin = strings.NewReader("sk-fake-local-test")
			if e := login.Run(); e != nil {
				t.Fatal("temporary test login", e)
			}
			var text string
			e = p.process(ctx, append([]string{"app-server"}, cfg...), func(w *wire) error {
				var err error
				text, err = w.codex("test-phrase", func(string) error { return nil })
				return err
			})
			if len(hit) == 0 {
				t.Fatal("loopback never received request", e)
			}
			if stop {
				if !errors.Is(e, context.Canceled) || text != "" {
					t.Fatal("cancel failed", e)
				}
			} else if text != "local-ok" || e != nil {
				t.Fatal("response failed", e)
			}
		})
	}
}

// Test the native executable without connecting it to a model account.
// Only this test can override the provider URL, never a room request.
func TestClaudeLoopback(t *testing.T) {
	if os.Getenv("FREEAGENT_CLAUDE_LOOPBACK") != "1" {
		t.Skip("requires official Claude Code on PATH")
	}
	t.Setenv("ANTHROPIC_API_KEY", "fake-local-test")
	for _, stop := range []bool{false, true} {
		t.Run(fmt.Sprintf("stop=%t", stop), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
			defer cancel()
			hit := make(chan struct{}, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/messages" {
					http.NotFound(w, r)
					return
				}
				raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
				var call struct {
					Tools    []json.RawMessage
					Stream   bool
					Messages json.RawMessage
				}
				if json.Unmarshal(raw, &call) != nil || len(call.Tools) > 0 || !strings.Contains(string(call.Messages), "test-phrase") {
					t.Error("unexpected request, tool count", len(call.Tools))
					w.WriteHeader(400)
					return
				}
				select {
				case hit <- struct{}{}:
				default:
				}
				if stop {
					cancel()
					select {
					case <-r.Context().Done():
					case <-time.After(2 * time.Second):
					}
					return
				}
				if !call.Stream {
					t.Error("expected streaming")
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				for _, line := range []string{
					`{"type":"message_start","message":{"id":"msg_local","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":0}}}`,
					`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
					`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"local-ok"}}`,
					`{"type":"content_block_stop","index":0}`,
					`{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":2}}`,
					`{"type":"message_stop"}`,
				} {
					var event struct{ Type string }
					json.Unmarshal([]byte(line), &event)
					fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event.Type, line)
				}
			}))
			defer server.Close()
			p, cleanup, e := resolve(Claude)
			if e != nil {
				t.Fatal(e)
			}
			defer cleanup()
			p.env = append(p.env, "ANTHROPIC_BASE_URL="+server.URL)
			s := Driver{}.Probe(ctx, Claude)
			if !s.Ready {
				t.Fatal(s.Reason)
			}
			out, _, e := p.invoke(ctx, binaryID(p), s.Version, s.Fingerprint, "test-phrase")
			if len(hit) == 0 {
				t.Fatal("loopback never received request", e)
			}
			if stop {
				if !errors.Is(e, context.Canceled) || out != "" {
					t.Fatal("cancel failed", e)
				}
			} else if out != "local-ok" || e != nil {
				t.Fatal("response failed", e)
			}
		})
	}
}
