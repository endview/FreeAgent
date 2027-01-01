package harness

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/endview/freeagent/internal/roomcli"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func mentionFixture(t *testing.T, model ModelClient) (*TaskService, string, MentionRequest) {
	t.Helper()
	a := mailboxCore(t, model)
	chat, err := a.NewConversation(t.Context(), "inline")
	if err != nil {
		t.Fatal(err)
	}
	if err = a.SetSpacePermission(t.Context(), LocalSpaceID, PermissionAsk, false); err != nil {
		t.Fatal(err)
	}
	var r MemberRoster
	q := MentionRequest{Key: "one", Action: "send", Background: "背景", Parts: []MentionPart{{Text: "背景 "}}}
	for _, name := range []string{"逻辑", "结构"} {
		r = changeMember(t, a, MemberCommand{Action: "save", Revision: r.Revision, Member: MemberProfile{Name: name, Role: name}})
		id := r.Members[len(r.Members)-1].ID
		task := "检查" + name
		q.Parts = append(q.Parts, MentionPart{id, "@" + name}, MentionPart{Text: " " + task + " "})
		q.Preview = append(q.Preview, MentionPart{id, task})
	}
	q.Revision = changeMember(t, a, MemberCommand{Action: "enable", Revision: r.Revision, Enabled: true}).Revision
	return a, chat.ID, q
}

func TestMentionInline(t *testing.T) {
	var mu sync.Mutex
	var inputs []string
	a, chat, q := mentionFixture(t, modelFunc(func(_ context.Context, r ModelRequest, _ func(string)) (ModelResponse, error) {
		mu.Lock()
		defer mu.Unlock()
		inputs = append(inputs, r.Messages[len(r.Messages)-1].Content)
		return ModelResponse{Content: "answer"}, nil
	}))
	ctx := t.Context()
	a.core.Store.runMu.limits = ForegroundLimits{Concurrent: 1, Waiting: 16, Minutes: 1}
	if _, err := a.SubmitWithOptions(ctx, chat, "previous", "上轮限制", RunOptions{}); err != nil {
		t.Fatal(err)
	}
	first, e := a.SubmitMentions(ctx, chat, q, nil)
	if e != nil || first.Run.Status != "completed" || len(inputs) != 3 {
		t.Fatalf("state=%q err=%v calls=%d", first.Run.Status, e, len(inputs))
	}
	for _, p := range inputs[1:] {
		if !strings.Contains(p, "上轮限制") || !strings.Contains(p, "背景") || strings.Contains(p, "检查逻辑") == strings.Contains(p, "检查结构") {
			t.Fatal(p)
		}
	}
	dup, err := a.SubmitMentions(ctx, chat, q, nil)
	if err != nil || !dup.Duplicate || dup.Run.ID != first.Run.ID || len(inputs) != 3 {
		t.Fatal(err)
	}
	changed := q
	changed.Background = "another"
	if _, err = a.SubmitMentions(ctx, chat, changed, nil); !errors.Is(err, ErrRequestKey) {
		t.Fatal(err)
	}
	view, err := a.Chat(ctx, chat, "")
	if err != nil {
		t.Fatal(err)
	}
	turn := view.Turns[len(view.Turns)-1]
	if len(turn.Messages) != 3 || turn.Messages[1].MemberReply == nil || turn.Messages[1].MemberReply.ID != q.Preview[0].ID {
		t.Fatal(turn.Messages)
	}
	if _, err = a.SubmitInteractive(ctx, chat, "back", "继续", RunOptions{}); err != nil || len(inputs) != 4 {
		t.Fatal(err)
	}
}

func TestMentionParser(t *testing.T) {
	r := MemberRoster{Members: []MemberProfile{{ID: "a", Name: "甲"}, {ID: "b", Name: "乙"}}}
	a, b := MentionPart{"a", "@甲"}, MentionPart{"b", "@乙"}
	q := MentionRequest{Parts: []MentionPart{a, {Text: " "}, b, {Text: " 分析"}}, Preview: []MentionPart{{"a", "分析"}, {"b", "分析"}}}
	if prompt, e := q.split(r); e != nil || prompt != "@甲 @乙 分析" {
		t.Fatal(e, prompt)
	}
	for _, parts := range [][]MentionPart{
		{{Text: "@甲 @乙 分析"}}, {a, b}, {a, {Text: "分析"}, b}, {a, a, {Text: "分析"}}, {a, b, {Text: "不同的任务"}}, {{"x", "@甲"}, b, {Text: "分析"}}, {{"a", "@乙"}, b, {Text: "分析"}},
	} {
		q.Parts = parts
		if _, e := q.split(r); e == nil {
			t.Fatal(parts)
		}
	}
}

func TestMentionStopAndSummarize(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	started := make(chan struct{}, 1)
	a, chat, q := mentionFixture(t, modelFunc(func(ctx context.Context, r ModelRequest, _ func(string)) (ModelResponse, error) {
		text := r.Messages[len(r.Messages)-1].Content
		if strings.Contains(text, "仅汇总") {
			if len(r.Tools) > 0 || !strings.Contains(text, "第二份") || !strings.Contains(text, "abandoned") {
				return ModelResponse{}, errors.New("bad summary")
			}
			return ModelResponse{Content: "完成汇总"}, nil
		}
		if strings.Contains(text, "检查逻辑") {
			started <- struct{}{}
			<-ctx.Done()
			return ModelResponse{}, ctx.Err()
		}
		return ModelResponse{Content: "第二份"}, nil
	}))
	parent := make(chan string, 1)
	done := make(chan error, 1)
	go func() { _, e := a.SubmitMentions(ctx, chat, q, func(r Run) { parent <- r.ID }); done <- e }()
	var id string
	select {
	case id = <-parent:
	case err := <-done:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, e := a.MentionAction(ctx, chat, MentionRequest{Action: "stop", Parent: id, Target: q.Preview[0].ID}); e != nil {
		t.Fatal(e)
	}
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	result, e := a.SubmitMentions(ctx, chat, MentionRequest{Action: "summary", Parent: id}, nil)
	if e != nil || result.Answer != "完成汇总" {
		t.Fatal(e, result.Run.Status)
	}
}

func TestMentionCapacity(t *testing.T) {
	for _, limit := range []int{1, 2, 4} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			started, ready := make(chan struct{}, 4), make(chan struct{})
			var calls atomic.Int32
			a, chat, q := mentionFixture(t, modelFunc(func(ctx context.Context, r ModelRequest, _ func(string)) (ModelResponse, error) {
				calls.Add(1)
				started <- struct{}{}
				select {
				case <-ctx.Done():
					return ModelResponse{}, ctx.Err()
				case <-ready:
				}
				return ModelResponse{Content: "ok"}, nil
			}))
			gate := &a.core.Store.runMu
			gate.mu.Lock()
			gate.limits = ForegroundLimits{Concurrent: limit, Waiting: 8, Minutes: 1}
			gate.mu.Unlock()
			for _, name := range []string{"设计", "性能"} {
				r := changeMember(t, a, MemberCommand{Action: "save", Revision: q.Revision, Member: MemberProfile{Name: name}})
				m := r.Members[len(r.Members)-1]
				q.Parts = append(q.Parts, MentionPart{m.ID, "@" + name}, MentionPart{Text: " 查项目"})
				q.Preview = append(q.Preview, MentionPart{m.ID, "查项目"})
				q.Revision = r.Revision
			}
			_, release, e := a.ReserveForeground(ctx, "other")
			if e != nil {
				t.Fatal(e)
			}
			defer release()
			done := make(chan error, 1)
			parent := make(chan string, 1)
			go func() { _, e := a.SubmitMentions(ctx, chat, q, func(run Run) { parent <- run.ID }); done <- e }()
			var id string
			select {
			case id = <-parent:
			case e := <-done:
				t.Fatal(e)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			for i := 1; i < limit; i++ {
				select {
				case <-started:
				case e := <-done:
					t.Fatal(e)
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
			gate.mu.Lock()
			occupied := gate.occupied()
			gate.mu.Unlock()
			if occupied != limit || int(calls.Load()) != limit-1 {
				t.Fatal(occupied, calls.Load())
			}
			if limit == 1 {
				if _, e = a.MentionAction(ctx, chat, MentionRequest{Action: "stop", Parent: id, Target: q.Preview[0].ID}); e != nil {
					t.Fatal(e)
				}
			}
			release()
			select {
			case <-started:
			case e := <-done:
				t.Fatal(e)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			gate.mu.Lock()
			peak := gate.occupied()
			gate.mu.Unlock()
			if peak != limit || int(calls.Load()) != limit {
				t.Fatal(peak, calls.Load())
			}
			close(ready)
			if e := <-done; e != nil {
				t.Fatal(e)
			}
			want := 4
			if limit == 1 {
				want = 3
			}
			if int(calls.Load()) != want {
				t.Fatal(calls.Load())
			}
			t.Logf("task slots=%d peak=%d model calls=%d", limit, peak, calls.Load())
		})
	}
}

type mentionCLIFake struct{ input chan string }

func (d mentionCLIFake) Probe(context.Context, string) roomcli.Status {
	return roomcli.Status{Ready: true, Fingerprint: "test-only"}
}
func (d mentionCLIFake) Run(ctx context.Context, kind, fp, prompt string) (string, error) {
	if fp != "test-only" || kind != roomcli.Codex {
		return "", ErrPermissionDenied
	}
	d.input <- prompt
	return "外部结果", nil
}

func TestMentionCLIBoundary(t *testing.T) {
	ctx := t.Context()
	a, chat, q := mentionFixture(t, modelFunc(func(context.Context, ModelRequest, func(string)) (ModelResponse, error) {
		return ModelResponse{Content: "历史标记"}, nil
	}))
	driver := mentionCLIFake{make(chan string, 2)}
	a.core.Store.assist.driver = driver
	if _, e := a.SubmitWithOptions(ctx, chat, "prior", "私有标记", RunOptions{}); e != nil {
		t.Fatal(e)
	}
	grant := MemberCommand{Action: "cli", Targets: []string{roomcli.Codex}, Enabled: true, Revision: q.Revision}
	apply := func() {
		result, e := a.MemberCommand(ctx, grant)
		if e != nil {
			t.Fatal(e)
		}
		grant.Digest = result.(map[string]string)["digest"]
		result, e = a.MemberCommand(ctx, grant)
		if e != nil {
			t.Fatal(e)
		}
		grant.Revision = result.(MemberRoster).Revision
		grant.Digest = ""
	}
	apply()
	r, e := mentionRoster(ctx, a.core.Store.db)
	if e != nil {
		t.Fatal(e)
	}
	m := r.Members[len(r.Members)-1]
	q = MentionRequest{Action: "send", Key: "ask", Revision: r.Revision, Parts: []MentionPart{{m.ID, "@" + m.Name}, {Text: " 问题"}}, Preview: []MentionPart{{m.ID, "问题"}}}
	if _, e = a.SubmitMentions(ctx, chat, q, nil); !errors.Is(e, ErrApprovalChanged) {
		t.Fatal(e)
	}
	if len(driver.input) != 0 {
		t.Fatal("leaked before consent")
	}
	q.External = []string{m.ID}
	result, e := a.SubmitMentions(ctx, chat, q, nil)
	if e != nil || result.Run.Status != "completed" || len(driver.input) != 1 {
		t.Fatal(e, result.Run.Status)
	}
	if got := <-driver.input; strings.Contains(got, "标记") || !strings.Contains(got, "问题") {
		t.Fatal(got)
	}
	consent := MentionRequest{Action: "history.allow", Target: m.ID, Revision: r.Revision}
	granted, e := a.MentionAction(ctx, chat, consent)
	if e != nil {
		t.Fatal(e)
	}
	q.History = map[string]string{m.ID: granted.(map[string]string)["history"]}
	q.Key = "allow-history"
	if _, e = a.SubmitMentions(ctx, chat, q, nil); e != nil || len(driver.input) != 1 {
		t.Fatal(e)
	}
	if got := <-driver.input; !strings.Contains(got, "历史标记") {
		t.Fatal("missing consented text")
	}
	consent.Action = "history.revoke"
	if _, e = a.MentionAction(ctx, chat, consent); e != nil {
		t.Fatal(e)
	}
	q.Key = "stale-history"
	if _, e = a.SubmitMentions(ctx, chat, q, nil); !errors.Is(e, ErrApprovalChanged) {
		t.Fatal(e)
	}
	grant.Enabled = false
	apply()
	q.Key = "again"
	if _, e = a.SubmitMentions(ctx, chat, q, nil); !errors.Is(e, ErrControlStaleRevision) {
		t.Fatal(e)
	}
	if len(driver.input) > 0 {
		t.Fatal("revoked CLI called")
	}
}

func TestMentionHistoryAndReference(t *testing.T) {
	ctx := t.Context()
	var last string
	a, chat, q := mentionFixture(t, modelFunc(func(_ context.Context, r ModelRequest, _ func(string)) (ModelResponse, error) {
		last = r.Messages[len(r.Messages)-1].Content
		return ModelResponse{Content: "阶段结论"}, nil
	}))
	for i := range 20 {
		if _, e := a.SubmitWithOptions(ctx, chat, newID(), fmt.Sprintf("原则%d：保留证据", i), RunOptions{}); e != nil {
			t.Fatal(e)
		}
	}
	q.Parts = q.Parts[:3]
	q.Preview = q.Preview[:1]
	result, e := a.SubmitMentions(ctx, chat, q, nil)
	if e != nil || !strings.Contains(last, "原则0：保留证据") || !strings.Contains(last, "原则19：保留证据") {
		t.Fatal(e)
	}
	view, e := a.Chat(ctx, chat, "")
	if e != nil {
		t.Fatal(e)
	}
	for _, turn := range view.Turns {
		if turn.Key == result.Run.ID {
			q.Reference = turn.Messages[1].Key
		}
	}
	if q.Reference == "" {
		t.Fatal("missing reply")
	}
	q.Key = "follow-up"
	q.Parts = []MentionPart{{Text: "背景 "}, {ID: "default", Text: "@默认助手"}, {Text: " 复核"}}
	q.Preview = []MentionPart{{ID: "default", Text: "复核"}}
	if _, e = a.SubmitMentions(ctx, chat, q, nil); e != nil || !strings.Contains(last, "引用原文：") || !strings.Contains(last, "逻辑") {
		t.Fatal(e, last)
	}
	other, e := a.NewConversation(ctx, "unrelated")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = a.SubmitMentions(ctx, other.ID, q, nil); !errors.Is(e, ErrRequestKey) {
		t.Fatal(e)
	}
}

func TestMentionAttachmentRecipients(t *testing.T) {
	var seen atomic.Int32
	ctx := t.Context()
	a, chat, q := mentionFixture(t, modelFunc(func(_ context.Context, r ModelRequest, _ func(string)) (ModelResponse, error) {
		for _, m := range r.Messages {
			if strings.Contains(m.Content, "fixture-file-only") {
				if !strings.Contains(m.Content, "检查结构") {
					t.Error("wrong attachment audience")
				}
				seen.Add(1)
			}
		}
		return ModelResponse{Content: "完成"}, nil
	}))
	ref, err := a.UploadAttachment(ctx, chat, "notes.txt", strings.NewReader("fixture-file-only"))
	if err != nil {
		t.Fatal(err)
	}
	q.Attachments = []string{ref.ID}
	q.Recipients = []string{q.Preview[1].ID}
	result, err := a.SubmitMentions(ctx, chat, q, nil)
	if err != nil || seen.Load() != 1 {
		t.Fatal(err, seen.Load(), result.Answer)
	}
	if _, err = a.SubmitInteractive(ctx, chat, "next", "再看看", RunOptions{}); err != nil || seen.Load() != 1 {
		t.Fatal(err, seen.Load())
	}
}

func TestMentionRelay(t *testing.T) {
	ctx := t.Context()
	var n atomic.Int32
	a, chat, q := mentionFixture(t, modelFunc(func(_ context.Context, r ModelRequest, _ func(string)) (ModelResponse, error) {
		if n.Add(1) == 1 {
			return ModelResponse{Content: "handoff-marker"}, nil
		}
		if !strings.Contains(r.Messages[len(r.Messages)-1].Content, "handoff-marker") {
			t.Error("missing reference")
		}
		return ModelResponse{Content: "verified"}, nil
	}))
	q.After = map[string]string{q.Preview[1].ID: q.Preview[0].ID}
	out, e := a.SubmitMentions(ctx, chat, q, nil)
	if e != nil || !strings.Contains(out.Answer, "verified") {
		t.Fatal(e, out.Answer)
	}
}
func TestMentionRestart(t *testing.T) {
	ctx := t.Context()
	a, chat, q := mentionFixture(t, modelFunc(func(context.Context, ModelRequest, func(string)) (ModelResponse, error) {
		t.Error("unexpected replay")
		return ModelResponse{}, nil
	}))
	r, s, e := a.mentionScope(ctx, chat)
	if e != nil {
		t.Fatal(e)
	}
	plan, e := a.mentionPlan(ctx, chat, q, r, s)
	if e != nil {
		t.Fatal(e)
	}
	c := NewCollaboration(a)
	c.organizer = true
	id, e := c.create(ctx, chat, "mention-interrupted", plan, true)
	if e != nil {
		t.Fatal(e)
	}
	rec, _, e := s.mentionRecord(ctx, chat, id)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Store.db.ExecContext(ctx, `UPDATE fa.runs SET status='completed',output='retained' WHERE id=$1`, rec.Children[0].RunID); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if e = s.Store.recover(ctx); e != nil {
			t.Fatal(e)
		}
	}
	messages, e := s.Store.ListMessages(ctx, chat)
	if e != nil || len(messages) != 3 || messages[1].Content != "retained" || !strings.Contains(messages[2].Content, "中断") {
		t.Fatal(e, messages)
	}
}

func TestMentionWriteApproval(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	a, chat, q := mentionFixture(t, modelFunc(func(ctx context.Context, r ModelRequest, _ func(string)) (ModelResponse, error) {
		if r.Messages[len(r.Messages)-1].Role == "tool" {
			return ModelResponse{Content: "done"}, nil
		}
		return ModelResponse{ToolCalls: []ToolCall{makeCall("write", "file_create", map[string]string{"path": "ok.txt", "content": "approved"})}}, nil
	}))
	r, e := roster(ctx, a.core.Store.db)
	if e != nil {
		t.Fatal(e)
	}
	p := r.Members[0]
	p.Directory = "."
	p.Write = true
	q.Revision = changeMember(t, a, MemberCommand{Action: "save", Revision: r.Revision, Member: p}).Revision
	q.Parts = q.Parts[:3]
	q.Preview = q.Preview[:1]
	done := make(chan error, 1)
	started := make(chan string, 1)
	go func() { _, e := a.SubmitMentions(ctx, chat, q, func(r Run) { started <- r.ID }); done <- e }()
	var id string
	select {
	case id = <-started:
	case e := <-done:
		t.Fatal(e)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	path := filepath.Join(a.Config().Workspace, "ok.txt")
	for {
		action := MentionRequest{Action: "status", Parent: id, Target: p.ID}
		v, e := a.MentionAction(ctx, chat, action)
		if e != nil {
			t.Fatal(e)
		}
		row := v.(map[string]any)["rows"].([]MemberReply)[0]
		if row.Approval != nil {
			if _, e = os.Stat(path); !os.IsNotExist(e) {
				t.Fatal("premature write")
			}
			action.Action = "approve"
			action.Decision = row.Approval.ID
			collab, _ := a.core.Store.memberReviews.Load(id)
			if e = collab.(*Collaboration).decideMember(WithPublicEntry(ctx, "not-requester", ""), action); !errors.Is(e, ErrPermissionDenied) {
				t.Fatal(e)
			}
			if _, e = a.MentionAction(ctx, chat, action); e != nil {
				t.Fatal(e)
			}
			if e = <-done; e != nil {
				t.Fatal(e)
			}
			if raw, e := os.ReadFile(path); e != nil || string(raw) != "approved" {
				t.Fatal(string(raw), e)
			}
			return
		}
		select {
		case e := <-done:
			t.Fatal("no approval", row, e)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(15 * time.Millisecond):
		}
	}
}

func TestMentionRoomTransfer(t *testing.T) {
	ctx := t.Context()
	var calls atomic.Int32
	a, chat, q := mentionFixture(t, modelFunc(func(_ context.Context, r ModelRequest, _ func(string)) (ModelResponse, error) {
		if calls.Add(1) > 1 {
			body := r.Messages[len(r.Messages)-1].Content
			if !strings.Contains(body, "selected") || !strings.Contains(body, "room text") || strings.Contains(body, "private") {
				t.Error("incorrect room scope", body)
			}
		}
		return ModelResponse{Content: "selected"}, nil
	}))
	if _, e := a.SubmitInteractive(ctx, chat, "initial", "private", RunOptions{}); e != nil {
		t.Fatal(e)
	}
	view, e := a.Chat(ctx, chat, "")
	if e != nil {
		t.Fatal(e)
	}
	create := MentionRequest{Action: "room.create", Key: "create", Room: &LocalDiscussion{Title: "Review", Members: []string{q.Preview[0].ID}}, Messages: []string{view.Turns[0].Messages[1].Key}}
	v, e := a.MentionAction(ctx, chat, create)
	if e != nil {
		t.Fatal(e)
	}
	room := v.(LocalDiscussion)
	dup, e := a.MentionAction(ctx, chat, create)
	if e != nil || dup.(LocalDiscussion).ID != room.ID {
		t.Fatal(e)
	}
	if _, e = a.MentionAction(ctx, room.ID, MentionRequest{Action: "room.note", Key: "note", Prompt: "room text"}); e != nil {
		t.Fatal(e)
	}
	if calls.Load() != 1 {
		t.Fatal("note triggered run")
	}
	if _, e = a.SubmitMentions(ctx, room.ID, q, nil); !errors.Is(e, ErrPermissionDenied) {
		t.Fatal(e)
	}
	q.Parts = q.Parts[:3]
	q.Preview = q.Preview[:1]
	result, e := a.SubmitMentions(ctx, room.ID, q, nil)
	if e != nil || result.Run.Status != "completed" || calls.Load() != 2 {
		t.Fatal(e, result.Run.Status)
	}
}

func TestMentionLeaderPreview(t *testing.T) {
	var id string
	var calls int
	a, chat, q := mentionFixture(t, modelFunc(func(_ context.Context, r ModelRequest, _ func(string)) (ModelResponse, error) {
		calls++
		if calls == 1 && len(r.Tools) != 0 || calls > 1 && (len(r.Tools) != 1 || r.Tools[0].Name != "propose_assignments") {
			t.Fatal("wrong tools", r.Tools)
		}
		if calls == 3 {
			id = "forged"
		}
		return ModelResponse{Content: fmt.Sprintf(`{"assignments":[{"id":%q,"task":"检查"}]}`, id)}, nil
	}))
	id = q.Preview[0].ID
	for i := range 3 {
		_, e := a.MentionAction(t.Context(), chat, MentionRequest{Action: "propose", Prompt: "分工", Leader: i > 0})
		if i < 2 && e != nil || i == 2 && !errors.Is(e, ErrRequestKey) {
			t.Fatal(i, e)
		}
	}
	msgs, e := a.core.Store.ListMessages(t.Context(), chat)
	if e != nil || len(msgs) != 0 || calls != 3 {
		t.Fatal("proposal dispatched", e, calls)
	}
}

func TestMentionNoRelayOnFailure(t *testing.T) {
	var n atomic.Int32
	a, chat, q := mentionFixture(t, modelFunc(func(context.Context, ModelRequest, func(string)) (ModelResponse, error) {
		n.Add(1)
		return ModelResponse{}, &CallError{Certain: true, Message: "failed"}
	}))
	q.After = map[string]string{q.Preview[1].ID: q.Preview[0].ID}
	result, e := a.SubmitMentions(t.Context(), chat, q, nil)
	if e != nil || n.Load() != 1 || result.Run.Status == "completed" {
		t.Fatal(e, n.Load(), result.Run.Status)
	}
}
func TestMentionRenamed(t *testing.T) {
	ctx := t.Context()
	a, chat, q := mentionFixture(t, EchoModel{})
	q.Parts = q.Parts[:3]
	q.Preview = q.Preview[:1]
	if _, e := a.SubmitMentions(ctx, chat, q, nil); e != nil {
		t.Fatal(e)
	}
	r, e := roster(ctx, a.core.Store.db)
	if e != nil {
		t.Fatal(e)
	}
	p := r.Members[0]
	for i := range 2 {
		p.Name = "改名"
		p.Archived = i == 1
		r = changeMember(t, a, MemberCommand{Action: "save", Revision: r.Revision, Member: p})
		p = r.Members[0]
		if i == 1 {
			changeMember(t, a, MemberCommand{Action: "save", Revision: r.Revision, Member: MemberProfile{Name: "改名"}})
		}
		view, e := a.Chat(ctx, chat, "")
		if e != nil {
			t.Fatal(e)
		}
		m := view.Turns[0].Messages[1].MemberReply
		if m.ID != p.ID || m.Name != []string{"改名", "已删除的成员（逻辑）"}[i] {
			t.Fatal(m)
		}
	}
}

func TestMentionWriteConflict(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	a, chat, q := mentionFixture(t, modelFunc(func(ctx context.Context, r ModelRequest, _ func(string)) (ModelResponse, error) {
		last := r.Messages[len(r.Messages)-1]
		if last.Role == "tool" {
			return ModelResponse{Content: "reported"}, nil
		}
		next := "b"
		if strings.Contains(last.Content, "检查逻辑") {
			next = "a"
		}
		return ModelResponse{ToolCalls: []ToolCall{makeCall("change", "file_edit", map[string]string{"path": "common.txt", "old_text": "original", "new_text": next, "expected_sha256": contentHash([]byte("original"))})}}, nil
	}))
	r, e := roster(ctx, a.core.Store.db)
	if e != nil {
		t.Fatal(e)
	}
	for _, p := range r.Members {
		p.Directory = "."
		p.Write = true
		r = changeMember(t, a, MemberCommand{Action: "save", Revision: r.Revision, Member: p})
	}
	q.Revision = r.Revision
	path := filepath.Join(a.Config().Workspace, "common.txt")
	if e = os.WriteFile(path, []byte("original"), 0600); e != nil {
		t.Fatal(e)
	}
	done := make(chan error, 1)
	started := make(chan string, 1)
	go func() { _, e := a.SubmitMentions(ctx, chat, q, func(r Run) { started <- r.ID }); done <- e }()
	var parent string
	select {
	case parent = <-started:
	case e := <-done:
		t.Fatal(e)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	for {
		action := MentionRequest{Action: "status", Parent: parent}
		v, e := a.MentionAction(ctx, chat, action)
		if e != nil {
			t.Fatal(e)
		}
		rows := v.(map[string]any)["rows"].([]MemberReply)
		if rows[0].Approval != nil && rows[1].Approval != nil {
			for i, row := range rows {
				if i == 1 {
					for {
						b, e := os.ReadFile(path)
						if e == nil && string(b) == "a" {
							break
						}
						select {
						case <-ctx.Done():
							t.Fatal(ctx.Err())
						case <-time.After(15 * time.Millisecond):
						}
					}
				}
				if _, e = a.MentionAction(ctx, chat, MentionRequest{Action: "approve", Parent: parent, Target: row.ID, Decision: row.Approval.ID}); e != nil {
					t.Fatal(e)
				}
			}
			if e = <-done; e != nil {
				t.Fatal(e)
			}
			if b, e := os.ReadFile(path); e != nil || string(b) != "a" {
				t.Fatal("stale edit overwrote first", e, string(b))
			}
			break
		}
		select {
		case e := <-done:
			t.Fatal(e)
		case <-ctx.Done():
			t.Fatal(ctx.Err(), rows)
		case <-time.After(15 * time.Millisecond):
		}
	}
}

func TestMentionImagePublication(t *testing.T) {
	a, chat, _ := mentionFixture(t, EchoModel{})
	var pngBytes bytes.Buffer
	if e := png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 8, 8))); e != nil {
		t.Fatal(e)
	}
	ref, e := a.saveMentionImage(t.Context(), chat, newID(), pngBytes.Bytes())
	if e != nil {
		t.Fatal(e)
	}
	if _, b, e := a.Attachment(t.Context(), chat, ref.ID); e != nil || !bytes.Equal(b, pngBytes.Bytes()) {
		t.Fatal(e)
	}
	if _, e = a.saveMentionImage(t.Context(), chat, newID(), []byte("not an image")); e == nil {
		t.Fatal("invalid image accepted")
	}
}
