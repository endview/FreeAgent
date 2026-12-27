package roomcli

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

type sink struct{ bytes.Buffer }

func (*sink) Close() error { return nil }

func TestProtocolGate(t *testing.T) {
	const start = `{"id":1,"result":{}}
{"id":2,"result":{"userId":"id","account":{"type":"chatgpt"}}}
{"id":3,"result":{"thread":{"id":"temp"}}}
`
	var sent sink
	w := wire{in: &sent, out: bufio.NewScanner(strings.NewReader(start))}
	if _, err := w.codex("PRIVATE", func(string) error { return nil }); !errors.Is(err, ErrUnsafe) || strings.Contains(sent.String(), "PRIVATE") {
		t.Fatal("unsupported isolation leaked prompt")
	}
}
func TestACP(t *testing.T) {
	const hello = `{"id":1,"result":{"agentInfo":{"name":"Antigravity ACP Server"},"protocolVersion":1}}
{"id":2,"result":{"sessionId":"s1"}}
`
	const end = `{"id":3,"result":{"stopReason":"end_turn"}}`
	for _, tc := range []struct {
		name, input string
		want        error
	}{
		{"reply", `{"method":"session/update","params":{"sessionId":"s1","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"hidden"}}}}
{"method":"session/update","params":{"sessionId":"s1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"OK"}}}}
` + end, nil},
		{"mismatch", `{"method":"session/update","params":{"sessionId":"s2","update":{"sessionUpdate":"agent_message_chunk"}}}`, ErrProtocol},
		{"cancel", `{"id":3,"result":{"stopReason":"cancelled"}}`, ErrProtocol},
		{"tool", `{"method":"session/update","params":{"sessionId":"s1","update":{"sessionUpdate":"tool_call"}}}`, ErrUnsafe},
		{"ask", `{"id":20,"method":"session/request_permission","params":{}}`, ErrUnsafe},
		{"login", `{"id":3,"error":{"code":-32000}}`, ErrLogin},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := wire{in: &sink{}, out: bufio.NewScanner(strings.NewReader(hello + tc.input))}
			text, e := w.acp("test", "/work", "antigravity", "gemini-api-key")
			if !errors.Is(e, tc.want) || tc.want == nil && text != "OK" {
				t.Fatalf("got %q %v", text, e)
			}
		})
	}
}
func TestInstalledProbe(t *testing.T) {
	if os.Getenv("FREEAGENT_CLI_PROBE") != "1" {
		t.Skip("explicit local CLI detection only")
	}
	for _, kind := range []string{Codex, Claude, Antigravity} {
		v := Driver{}.Probe(t.Context(), kind)
		t.Log(kind, v.Version, "ready:", v.Ready, v.Reason)
	}
}
