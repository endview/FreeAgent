package roomcli

import (
	"bufio"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestOptInRoomLiveSearch(t *testing.T) {
	if os.Getenv("FREEAGENT_TEST_LIVE_ROOM_SEARCH") != "codex" {
		t.Skip("requires explicit CLI search authorization")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
	defer cancel()
	proof := &SearchReceipt{}
	d := Driver{Options: Options{Search: proof}}
	v := d.Probe(ctx, Codex)
	if !v.Ready {
		t.Fatal(v.Reason)
	}
	response, e := d.Run(ctx, Codex, v.Fingerprint, "Use native web search now to locate the release history of Go on go.dev. Provide the official release history URL in one short line. Do not run commands or access files.")
	if e != nil {
		t.Fatal(e)
	}
	if !proof.Used || !strings.Contains(response, "https://go.dev/") {
		t.Fatalf("search event=%v, official URL=%v", proof.Used, strings.Contains(response, "https://go.dev/"))
	}
}

func nativeWire(feed string, enabled bool) *wire {
	w := &wire{in: &sink{}, out: bufio.NewScanner(strings.NewReader(feed)), delta: func(string) {}}
	if enabled {
		w.options.Search = &SearchReceipt{}
	}
	return w
}

func TestNativeClaudeSearch(t *testing.T) {
	const feed = `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"WebSearch","id":"s"}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"s","is_error":false}]}}
{"type":"result","subtype":"success","result":"done"}`
	for _, c := range []struct {
		name, data            string
		enabled, used, denied bool
	}{
		{"success", feed, true, true, false}, {"failed", strings.Replace(feed, "false", "true", 1), true, false, false},
		{"off", feed, false, false, true}, {"wrong tool", strings.Replace(feed, "WebSearch", "Bash", 1), true, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := nativeWire(c.data, c.enabled)
			_, e := w.claudeReply()
			if c.denied != errors.Is(e, ErrUnsafe) || !c.denied && e != nil || c.enabled && w.options.Search.Used != c.used {
				t.Fatal(e, w.options.Search)
			}
		})
	}
}

func TestNativeAntigravitySearch(t *testing.T) {
	const feed = `{"id":1,"result":{"agentInfo":{"name":"Antigravity ACP Server"},"protocolVersion":1}}
{"id":2,"result":{"sessionId":"s1"}}
{"method":"session/update","params":{"sessionId":"s1","update":{"sessionUpdate":"tool_call","kind":"search","title":"search_web","toolCallId":"a"}}}
{"method":"session/update","params":{"sessionId":"s1","update":{"sessionUpdate":"tool_call_update","toolCallId":"a","status":"completed"}}}
{"method":"session/update","params":{"sessionId":"s1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"OK"}}}}
{"id":3,"result":{"stopReason":"end_turn"}}`
	for _, c := range []struct {
		name, data string
		enabled    bool
		want       error
	}{
		{"search", feed, true, nil}, {"off", feed, false, ErrUnsafe},
		{"wrong tool", strings.Replace(feed, "search_web", "search_files", 1), true, ErrUnsafe},
		{"wrong kind", strings.Replace(feed, `"search"`, `"execute"`, 1), true, ErrUnsafe},
		{"wrong id", strings.Replace(feed, `"a"`, `"b"`, 1), true, ErrUnsafe},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := nativeWire(c.data, c.enabled)
			_, e := w.acp("test", "/work", "antigravity", "")
			if !errors.Is(e, c.want) || c.enabled && w.options.Search.Used != (c.want == nil) {
				t.Fatal(e, w.options.Search)
			}
		})
	}
}
func TestNativeCodexSearch(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		p := profile{}
		want := `web_search="disabled"`
		if enabled {
			p.options.Search = &SearchReceipt{}
			want = `web_search="live"`
		}
		if !strings.Contains(strings.Join(p.codexArgs(), " "), want) {
			t.Fatal(want)
		}
	}
	if (Options{Work: true, Search: &SearchReceipt{}}).Valid(Codex) {
		t.Fatal("host task permitted native search")
	}
}
