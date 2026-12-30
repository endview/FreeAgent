package roomcli

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestAssistantIdle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parent := t.Context()
		var warning time.Time
		ctx, progress, stop := watchActivity(parent, func(at time.Time) { warning = at })
		t.Cleanup(stop)
		w := wire{activity: progress, options: Options{Search: &SearchReceipt{}}}
		check := func(waiting bool) {
			t.Helper()
			due := !warning.IsZero() && !time.Now().Before(warning)
			if due != waiting || ctx.Err() != nil {
				t.Fatalf("waiting=%v; warning in %v, err=%v", waiting, time.Until(warning), ctx.Err())
			}
		}
		calls := map[string]*acpSearchCall{}
		for i := 0; i < 12; i++ {
			time.Sleep(359 * time.Second)
			check(false)
			time.Sleep(time.Second)
			check(true)
			if e := w.emit(fmt.Sprint(i)); e != nil {
				t.Fatal(e)
			}
			check(false)
		}
		time.Sleep(899 * time.Second)
		check(true)
		if e := w.updateSearch(calls, true, "s", "search", "search_web", "", "pending", nil, nil); e != nil {
			t.Fatal(e)
		}
		time.Sleep(359 * time.Second)
		check(false)
		if e := w.updateSearch(calls, false, "s", "", "", "", "pending", nil, nil); e != nil {
			t.Fatal(e)
		}
		if e := w.emit("   \n"); e != nil {
			t.Fatal(e)
		}
		time.Sleep(time.Second)
		check(true)
		time.Sleep(539 * time.Second)
		check(true)
		time.Sleep(time.Second)
		synctest.Wait()
		if context.Cause(ctx) != ErrIdle || parent.Err() != nil {
			t.Fatalf("idle cause=%v parent=%v", context.Cause(ctx), parent.Err())
		}
		stop()
		if !warning.IsZero() {
			t.Fatal("stale warning after call ended")
		}
	})
}

func TestAssistantOutputGuard(t *testing.T) {
	var content strings.Builder
	for i := 0; i < 3000; i++ {
		fmt.Fprintf(&content, "https://example.org/reference/%d?q=sample\n", i)
	}
	if e := checkAnswer(content.String()); e != nil {
		t.Fatal("normal output", e)
	}
	var g outputGuard
	if e := g.add("source: HtT"); e != nil {
		t.Fatal(e)
	}
	link := strings.ReplaceAll(content.String(), "\n", "")
	if e := g.add("pS://" + link[:maxLinkBytes-8]); e != nil {
		t.Fatal(e)
	}
	if e := g.add("x"); e != ErrLongLink {
		t.Fatal("link guard", e)
	}
	repeated := strings.Repeat("又重复一段内容。", 120)
	if e := checkAnswer(repeated); e != ErrRepeat {
		t.Fatal("final answer", e)
	}
	if e := checkAnswer(strings.Repeat(content.String()[:250], 5)); e != nil {
		t.Fatal("short repetition", e)
	}
}

func TestAssistantProtocolGuard(t *testing.T) {
	chunk := strings.Repeat("loop", 150)
	acp := fmt.Sprintf(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":%q}}`, chunk)
	w := nativeWire(acpFeed(`{"sessionUpdate":"tool_call","kind":"search","title":"search_web","toolCallId":"a","status":"completed","content":{"type":"text","text":"saved"}}`, acp, acp), true)
	if _, e := w.acp("q", "/work", "antigravity", ""); e != ErrRepeat || len(w.options.Search.Progress.Excerpts) != 1 {
		t.Fatal("ACP", e)
	}
	event := fmt.Sprintf(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":%q}}}`, chunk) + "\n"
	if _, e := nativeWire(event+event, false).claudeReply(); e != ErrRepeat {
		t.Fatal("Claude", e)
	}
	const start = `{"id":1,"result":{}}
{"id":2,"result":{"userId":"id","account":{"type":"chatgpt"}}}
{"id":3,"result":{"thread":{"id":"t"},"isolatedDynamicTools":true,"modelProvider":"openai"}}
{"id":4,"result":{"turn":{"id":"v"}}}
`
	event = fmt.Sprintf(`{"method":"item/agentMessage/delta","params":{"threadId":"t","turnId":"v","delta":%q}}`, chunk) + "\n"
	if _, e := nativeWire(start+event+event, false).codex("q", func(string) error { return nil }); e != ErrRepeat {
		t.Fatal("Codex", e)
	}
}
