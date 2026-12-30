package roomcli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestOptInLiveAntigravitySearch(t *testing.T) {
	if runtime.GOOS != "linux" || os.Getenv("FREEAGENT_TEST_LIVE_ROOM_SEARCH") != "agy" {
		t.Skip("requires explicit live Antigravity authorization")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Second)
	defer cancel()
	proof := &SearchReceipt{}
	d := Driver{Google: &Google{Root: os.Getenv("FREEAGENT_TEST_AGY_PROFILE")}, Options: Options{Search: proof}}
	v := d.Probe(ctx, Antigravity)
	if !v.Ready {
		t.Fatal(v.Reason)
	}
	checkpoints := 0
	proof.Checkpoint = func(p SearchProgress) error { checkpoints++; return nil }
	text, e := d.Run(ctx, Antigravity, v.Fingerprint, "Use search_web once to locate the official Go release history on go.dev. Answer briefly with the official https://go.dev/ reference, even if a second search would be useful. Do not access files or commands.")
	source := strings.Contains(text, "https://go.dev/")
	t.Logf("completed=%d failed=%d checkpoints=%d excerpts=%d official=%v answerBytes=%d", proof.Progress.Completed, proof.Progress.Failed, checkpoints, len(proof.Progress.Excerpts), source, len(text))
	if e != nil {
		t.Fatal(e)
	}
	if !proof.Used || checkpoints == 0 || len(proof.Progress.Excerpts) == 0 || !source {
		t.Fatal("incomplete live search evidence")
	}
}

const acpHello = `{"id":1,"result":{"agentInfo":{"name":"Antigravity ACP Server"},"protocolVersion":1}}
{"id":2,"result":{"sessionId":"s"}}
`
const acpFinish = `{"id":3,"result":{"stopReason":"end_turn"}}`

func acpFeed(updates ...string) string {
	var b strings.Builder
	b.WriteString(acpHello)
	for _, u := range updates {
		b.WriteString(`{"method":"session/update","params":{"sessionId":"s","update":` + u + "}}\n")
	}
	return b.String()
}

const acpSearch = `{"sessionUpdate":"tool_call","kind":"search","title":"search_web","toolCallId":"one","status":"in_progress","content":[]}`
const acpResult = `{"sessionUpdate":"tool_call_update","toolCallId":"one","status":"completed","content":[{"type":"content","content":{"type":"text","text":"Source: https://go.dev/doc/devel/release"}}]}`
const acpFailed = `{"sessionUpdate":"tool_call_update","toolCallId":"two","status":"failed","content":[{"type":"content","content":{"type":"text","text":"no summary returned"}}]}`
const acpAnswer = `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"answer"}}`

func TestACPSearchListWithFailedSibling(t *testing.T) {
	w := nativeWire(acpFeed(acpSearch, strings.Replace(acpSearch, "one", "two", 1), acpResult, acpFailed, acpAnswer)+acpFinish, true)
	got, e := w.acp("test", "/work", "antigravity", "")
	if e != nil || got != "answer" || !w.options.Search.Used {
		t.Fatalf("lost valid answer: %v", e)
	}
	p := w.options.Search.Progress
	if p.Completed != 1 || p.Failed != 1 || len(p.Excerpts) != 1 || !strings.Contains(p.Excerpts[0], "go.dev/") {
		t.Fatal("invalid progress")
	}
}

func TestACPInterruptedProgress(t *testing.T) {
	for _, tc := range []struct {
		name, feed        string
		want              error
		completed, failed int
	}{
		{"connection lost", acpFeed(acpSearch, acpResult), ErrSearchInterrupted, 1, 0},
		{"no summary", acpFeed(strings.Replace(acpSearch, "one", "two", 1), acpFailed) + acpFinish, ErrSearchFailed, 0, 1},
		{"duplicate completion", acpFeed(acpSearch, acpResult, acpResult) + acpFinish, ErrSearchInterrupted, 1, 0},
		{"wrong session", acpFeed(acpSearch) + strings.Replace(acpFeed(acpResult)[len(acpHello):], `"sessionId":"s"`, `"sessionId":"t"`, 1), ErrProtocol, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := nativeWire(tc.feed, true)
			count := 0
			w.options.Search.Checkpoint = func(p SearchProgress) error { count++; return nil }
			_, err := w.acp("test", "/work", "antigravity", "")
			p := w.options.Search.Progress
			if !errors.Is(err, tc.want) || p.Completed != tc.completed || p.Failed != tc.failed || count != tc.completed+tc.failed {
				t.Fatal(err, p)
			}
		})
	}
}

func TestACPBatchPartialSearch(t *testing.T) {
	var updates []string
	for i := 0; i < 30; i++ {
		id := fmt.Sprintf("search-%d", i)
		updates = append(updates, strings.Replace(acpSearch, "one", id, 1))
		if i < 25 {
			updates = append(updates, strings.Replace(acpResult, "one", id, 1))
		}
		if i == 25 {
			updates = append(updates, strings.Replace(acpFailed, "two", id, 1))
		}
	}
	updates = append(updates, `{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"hidden"}}`)
	w := nativeWire(acpFeed(updates...), true)
	var saved SearchProgress
	w.options.Search.Checkpoint = func(p SearchProgress) error { saved = p; return nil }
	_, err := w.acp("test", "/work", "antigravity", "")
	if err != ErrSearchInterrupted || saved.Completed != 25 || saved.Failed != 1 || len(saved.Excerpts) != 25 || strings.Contains(strings.Join(saved.Excerpts, ""), "hidden") {
		t.Fatal("batch progress not preserved", err)
	}
}

func TestACPStatusOnlySearch(t *testing.T) {
	home := t.TempDir()
	const id = "12345678-1234-1234-1234-123456789012"
	s := newSearchSteps(home, id)
	if s == nil || newSearchSteps(home, "../other") != nil {
		t.Fatal("session boundary")
	}
	dir := filepath.Join(home, s.dir, "2")
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	if newSearchSteps(home, id) != nil {
		t.Fatal("adopted an existing session")
	}
	if e := os.WriteFile(filepath.Join(dir, "output.txt"), []byte("The search for private query returned the following summary:\nsource text"), 0600); e != nil {
		t.Fatal(e)
	}
	w := nativeWire("", true)
	w.steps = s
	if e := w.updateSearch(map[string]*acpSearchCall{}, true, "c", "search", "search_web", "", "completed", nil, nil); e != nil {
		t.Fatal(e)
	}
	if got := strings.Join(w.options.Search.Progress.Excerpts, ""); got != "source text" {
		t.Fatal("wrong status-only excerpt")
	}
	for i := 3; i <= 69; i++ {
		extra := filepath.Join(home, s.dir, fmt.Sprint(i))
		if e := os.MkdirAll(extra, 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(filepath.Join(extra, "output.txt"), []byte(fmt.Sprintf("The search for q returned the following summary: result %d", i)), 0600); e != nil {
			t.Fatal(e)
		}
	}
	s.missing = 67
	w.readSteps()
	if len(w.options.Search.Progress.Excerpts) != 68 || s.missing != 0 {
		t.Fatal("lost status-only search summaries")
	}
}

func TestACPRecoveryPreservesResults(t *testing.T) {
	for _, n := range []int{52, 68, 256} {
		var updates []string
		for i := 0; i < n; i++ {
			id := fmt.Sprintf("lookup-%d", i)
			updates = append(updates, strings.Replace(acpSearch, "one", id, 1), strings.Replace(acpResult, "one", id, 1))
		}
		updates = append(updates, `{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"hidden"}}`, `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"已完成的部分。"}}`)
		for i := 0; i < 8; i++ {
			updates = append(updates, fmt.Sprintf(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":%q}}`, strings.Repeat("循环", 40)))
		}
		w := nativeWire(acpFeed(updates...), true)
		var draft, fragment string
		w.output.collect = func(a, b string) { draft, fragment = a, b }
		_, e := w.acp("test", "/work", "antigravity", "")
		if e != ErrRepeat || draft != "已完成的部分。" || !strings.HasPrefix(fragment, "循环") || len(fragment) > 512 || len(w.options.Search.Progress.Excerpts) != n {
			t.Fatalf("n=%d draft=%q fragment=%d excerpts=%d err=%v", n, draft, len(fragment), len(w.options.Search.Progress.Excerpts), e)
		}
	}
}
