package harness

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMemberBranchCancel(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	ready := make(chan struct{}, 2)
	release := make(chan struct{})
	halted := make(chan struct{})
	a := mailboxCore(t, modelFunc(func(call context.Context, r ModelRequest, _ func(string)) (ModelResponse, error) {
		ready <- struct{}{}
		if strings.Contains(r.Messages[0].Content, "halt-slow") {
			<-call.Done()
			close(halted)
			return ModelResponse{}, call.Err()
		}
		select {
		case <-release:
			return ModelResponse{Content: "unaffected"}, nil
		case <-call.Done():
			return ModelResponse{}, call.Err()
		}
	}))
	chat, e := a.NewConversation(ctx, "branch cancellation")
	if e != nil {
		t.Fatal(e)
	}
	var r MemberRoster
	for _, name := range []string{"halt-slow", "keep-running"} {
		r = changeMember(t, a, MemberCommand{Action: "save", Revision: r.Revision, Member: MemberProfile{Name: name, Role: name}})
	}
	r = changeMember(t, a, MemberCommand{Action: "enable", Enabled: true, Revision: r.Revision})
	req := MemberCommand{Conversation: chat.ID, Action: "review", Targets: []string{r.Members[0].ID, r.Members[1].ID}, Prompt: "research", Request: "one", Revision: r.Revision}
	done := make(chan error, 1)
	go func() { _, err := a.MemberCommand(ctx, req); done <- err }()
	for range 2 {
		select {
		case <-ready:
		case err := <-done:
			t.Fatal("not concurrent", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	state, err := a.MemberCommand(ctx, MemberCommand{Action: "list", Conversation: chat.ID})
	if err != nil {
		t.Fatal(err)
	}
	cmd := MemberCommand{Action: "stop", Conversation: chat.ID, Request: state.(map[string]any)["latest"].(string), Targets: req.Targets[:1]}
	if _, err = a.MemberCommand(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	select {
	case <-halted:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	close(release)
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	cmd.Action = "report"
	v, err := a.MemberCommand(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	rows := v.(map[string]any)["rows"].([]reviewRow)
	if len(rows) != 2 || rows[1].Text != "unaffected" || rows[0].Status == "completed" {
		t.Fatal(rows)
	}
}

func TestMemberAutoRouting(t *testing.T) {
	for _, prompt := range []string{"普通对话", "让 dd 先查逻辑，让 verify 再看测试", "让 dd 改文件，让 verify 提交代码", "让 dd 查逻辑，让 dd 看测试", "让 dd 查逻辑，让 verify 根据结果检查"} {
		if names := namedClauses(prompt); names[0] != "" {
			t.Fatal("unsafe routing", prompt)
		}
	}
	ctx := t.Context()
	var n atomic.Int32
	a := mailboxCore(t, modelFunc(func(_ context.Context, _ ModelRequest, _ func(string)) (ModelResponse, error) {
		n.Add(1)
		return ModelResponse{Content: "done"}, nil
	}))
	chat, e := a.NewConversation(ctx, "auto")
	if e != nil {
		t.Fatal(e)
	}
	if e = a.SetSpacePermission(ctx, LocalSpaceID, PermissionAsk, false); e != nil {
		t.Fatal(e)
	}
	var r MemberRoster
	for _, name := range []string{"dd", "verify"} {
		r = changeMember(t, a, MemberCommand{Action: "save", Revision: r.Revision, Member: MemberProfile{Name: name, Role: name}})
	}
	prompt := "让 dd 查逻辑，让 verify 看测试"
	if _, e = a.SubmitInteractive(ctx, chat.ID, "off", prompt, RunOptions{}); !errors.Is(e, ErrCollaborationDisabled) || n.Load() != 0 {
		t.Fatal("off", e)
	}
	changeMember(t, a, MemberCommand{Action: "enable", Revision: r.Revision, Enabled: true})
	if _, e = a.SubmitInteractive(ctx, chat.ID, "plain", "普通对话", RunOptions{}); e != nil || n.Load() != 1 {
		t.Fatal("extra planner", e, n.Load())
	}
	for range 2 {
		v, e := a.SubmitInteractive(ctx, chat.ID, "pair", prompt, RunOptions{})
		if e != nil || v.Run.RequestKey != "pair" || n.Load() != 3 {
			t.Fatal("parallel review", e, n.Load())
		}
	}
}

func TestMemberReview(t *testing.T) {
	ctx := t.Context()
	var calls atomic.Int32
	a := mailboxCore(t, modelFunc(func(_ context.Context, r ModelRequest, _ func(string)) (ModelResponse, error) {
		calls.Add(1)
		if r.Messages[len(r.Messages)-1].Role != "tool" {
			name := "logic.txt"
			if strings.Contains(r.Messages[0].Content, "verify") {
				name = "tests.txt"
			}
			return ModelResponse{ToolCalls: []ToolCall{makeCall("check", "file_read", map[string]string{"path": name})}}, nil
		}
		return ModelResponse{Content: "reviewed"}, nil
	}))
	chat, e := a.NewConversation(ctx, "review")
	for _, name := range []string{"logic.txt", "tests.txt"} {
		if err := os.WriteFile(filepath.Join(a.Config().Workspace, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if e != nil {
		t.Fatal(e)
	}
	if e = a.SetSpacePermission(ctx, LocalSpaceID, PermissionAsk, false); e != nil {
		t.Fatal(e)
	}
	var r MemberRoster
	for _, n := range []string{"dd", "verify"} {
		r = changeMember(t, a, MemberCommand{Action: "save", Revision: r.Revision, Member: MemberProfile{Name: n, Role: n, Directory: "."}})
	}
	c := MemberCommand{Action: "review", Targets: []string{r.Members[0].ID, r.Members[1].ID}, Conversation: chat.ID, Prompt: "review both", Request: "sample", Revision: r.Revision}
	if _, err := a.MemberCommand(ctx, c); !errors.Is(err, ErrCollaborationDisabled) {
		t.Fatal(err)
	}
	r = changeMember(t, a, MemberCommand{Action: "enable", Enabled: true, Revision: r.Revision})
	c.Revision = r.Revision
	for range 2 {
		result, err := a.MemberCommand(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		rows := result.(map[string]any)["rows"].([]reviewRow)
		if len(rows) != 2 || rows[0].ID == rows[1].ID || rows[0].Text != "reviewed" || rows[1].Text != "reviewed" || len(rows[0].Evidence) != 1 || len(rows[1].Evidence) != 1 || rows[0].Evidence[0].Path == rows[1].Evidence[0].Path {
			t.Fatal(rows)
		}
	}
	if calls.Load() != 4 {
		t.Fatal("wrong call count", calls.Load())
	}
	for _, name := range []string{"logic.txt", "tests.txt"} {
		data, err := os.ReadFile(filepath.Join(a.Config().Workspace, name))
		if err != nil || string(data) != name {
			t.Fatal("workspace changed", err)
		}
	}
}

func changeMember(t *testing.T, a *TaskService, c MemberCommand) MemberRoster {
	t.Helper()
	p, err := a.MemberCommand(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	c.Digest = p.(map[string]any)["digest"].(string)
	result, err := a.MemberCommand(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	return result.(MemberRoster)
}
func TestMemberLifetime(t *testing.T) {
	ctx := t.Context()
	called := 0
	a := mailboxCore(t, modelFunc(func(_ context.Context, r ModelRequest, _ func(string)) (ModelResponse, error) {
		called++
		for _, tool := range r.Tools {
			if !strings.HasPrefix(tool.Name, "file_") || tool.Effect != EffectRead {
				t.Fatal(tool.Name)
			}
		}
		if !strings.Contains(string(mustJSON(r.Messages)), "audit-role") {
			t.Fatal("missing role")
		}
		return ModelResponse{Content: "done"}, nil
	}))
	old, e := a.NewConversation(ctx, "legacy")
	if e != nil {
		t.Fatal(e)
	}
	if e = a.SetSpacePermission(ctx, LocalSpaceID, PermissionAsk, false); e != nil {
		t.Fatal(e)
	}
	c := MemberCommand{Action: "save", Member: MemberProfile{Name: "dd", Role: "audit-role", Directory: ".", Model: "default"}}
	r := changeMember(t, a, c)
	p := r.Members[0]
	if _, err := a.MemberCommand(ctx, c); !errors.Is(err, ErrControlStaleRevision) {
		t.Fatal("stale", err)
	}
	opened, err := a.MemberCommand(ctx, MemberCommand{Action: "open", Member: p})
	if err != nil {
		t.Fatal(err)
	}
	chat := opened.(Conversation)
	if called != 0 || r.Enabled {
		t.Fatal("implicit model or collaboration")
	}
	result, err := a.Submit(ctx, chat.ID, "first", "read")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := decodeRunSnapshot(result.Run.ConfigJSON)
	if err != nil || snap.Member == nil || snap.Member.ID != p.ID {
		t.Fatal("missing binding", err)
	}
	p.Name = "reviewer"
	p.Disabled = true
	changeMember(t, a, MemberCommand{Action: "save", Member: p, Revision: r.Revision})
	if _, e = a.Submit(ctx, chat.ID, "again", "review"); !errors.Is(e, ErrPermissionRevoked) {
		t.Fatal(e)
	}
	if called != 1 || snap.Member.Name != "dd" {
		t.Fatal(called)
	}
	if id, e := a.AgentIdentity(ctx, old.ID); e != nil || id != "chat-"+old.ID {
		t.Fatal("legacy memory")
	}
}

func TestMemberRoom(t *testing.T) {
	var calls atomic.Int32
	a := mailboxCore(t, modelFunc(func(_ context.Context, r ModelRequest, _ func(string)) (ModelResponse, error) {
		calls.Add(1)
		if len(r.Tools) > 0 {
			t.Error("private tools exposed to room")
		}
		return ModelResponse{Content: "reviewed"}, nil
	}))
	var roster MemberRoster
	var ids []string
	for _, n := range []string{"dd", "verify"} {
		roster = changeMember(t, a, MemberCommand{Action: "save", Revision: roster.Revision, Member: MemberProfile{Name: n, Directory: "."}})
		ids = append(ids, roster.Members[len(ids)].ID)
	}
	roster = changeMember(t, a, MemberCommand{Action: "enable", Enabled: true, Revision: roster.Revision})
	cmd := MemberCommand{Action: "room.post", Request: "note", Prompt: "audience", Revision: roster.Revision}
	if _, err := a.MemberCommand(t.Context(), cmd); err != nil || calls.Load() != 0 {
		t.Fatal(err)
	}
	cmd.Request = "two"
	cmd.Targets = ids
	for range 2 {
		v, err := a.MemberCommand(t.Context(), cmd)
		if err != nil {
			t.Fatal(err)
		}
		replies := v.(roomMessage).Replies
		if len(replies) != 2 || replies[0].ID == replies[1].ID {
			t.Fatal("wrong recipients")
		}
	}
	if calls.Load() != 2 {
		t.Fatal("duplicate", calls.Load())
	}
}
