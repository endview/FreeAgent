package roomcli

import (
	"bufio"
	"strings"
	"testing"
)

func TestRoomAgentOptions(t *testing.T) {
	for _, tc := range []struct {
		k string
		o Options
	}{
		{Codex, Options{Model: "--config"}}, {Claude, Options{Budget: 101}},
		{Claude, Options{Effort: "invalid"}}, {Antigravity, Options{Mode: "auto"}},
		{Codex, Options{Mode: "plan"}}, {Antigravity, Options{Model: "../../config"}},
	} {
		if tc.o.Valid(tc.k) {
			t.Fatalf("accepted %+v", tc)
		}
	}
	flags := (Options{Model: "sonnet", Effort: "high", Fallback: "haiku", Budget: 3}).claudeFlags(nil)
	if strings.Join(flags, " ") != "--model sonnet --effort high --fallback-model haiku --max-budget-usd 3" {
		t.Fatal(flags)
	}
}

func TestACPPickersFollowModelAndHideThoughts(t *testing.T) {
	const response = `{"id":1,"result":{"agentInfo":{"name":"Antigravity"},"protocolVersion":1}}
{"id":2,"result":{"sessionId":"s","configOptions":[{"id":"model","options":[{"value":"m1"}]}]}}
{"id":10,"result":{"configOptions":[{"id":"thought_level","options":[{"value":"high"}]}]}}
{"id":11,"result":{}}
{"method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"internal"}}}}
{"method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"ok"}}}}
{"id":3,"result":{"stopReason":"end_turn"}}`
	for _, effort := range []string{"high", "low"} {
		var sent sink
		var shown string
		w := wire{in: &sent, out: bufio.NewScanner(strings.NewReader(response)), options: Options{Model: "m1", Effort: effort}, delta: func(v string) { shown += v }}
		reply, e := w.acp("user", "/work", "antigravity", "")
		if effort == "low" {
			if e == nil || strings.Contains(sent.String(), "session/prompt") {
				t.Fatal("sent prompt with unsupported effort")
			}
			continue
		}
		if e != nil || shown != "ok" || reply != "ok" || strings.Count(sent.String(), "session/set_config_option") != 2 {
			t.Fatal(reply, shown, e)
		}
	}
}

func TestClaudeRoomStreamOnlyFinalText(t *testing.T) {
	const events = `{"type":"system","data":"internal"}
{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"thinking_delta","text":"internal"}}}
{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"visible"}}}
{"type":"result","subtype":"success","result":"completed"}`
	var shown string
	w := wire{out: bufio.NewScanner(strings.NewReader(events)), delta: func(v string) { shown += v }}
	if got, e := w.claudeReply(); e != nil || shown != "visible" || got != "completed" {
		t.Fatal(e, shown, got)
	}
}
