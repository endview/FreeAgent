package harness

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestProjectScopeRebuildAndReadback(t *testing.T) {
	ctx := t.Context()
	captured := []ModelRequest{}
	s, _, _ := testHarness(t, modelFunc(func(_ context.Context, r ModelRequest, _ func(string)) (ModelResponse, error) {
		captured = append(captured, r)
		if r.Purpose == "compaction" {
			return ModelResponse{Content: "Goal: project-context-marker. Completed: old messages. Pending: more work."}, nil
		}
		return ModelResponse{Content: "fixed"}, nil
	}))
	tasks := NewTaskService(s)
	project, err := s.Store.CreateSpace(ctx, "Project", SpaceSourceLocal, "", "")
	if err != nil {
		t.Fatal(err)
	}
	chat, err := tasks.NewConversationInSpace(ctx, project.ID, "original")
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []PermissionMode{PermissionAsk, PermissionNone} {
		if err := tasks.SetSpacePermission(ctx, project.ID, mode, true); err != nil {
			t.Fatal(err)
		}
		scope := "full"
		if mode == PermissionNone {
			scope = "public_text"
		}
		if mode == PermissionAsk {
			// Exercise both the legacy single key and the channel-specific slot.
			for _, key := range []string{summaryMetaPrefix + chat.ID, summarySlotKey(chat.ID, "channel_public")} {
				bad := ConversationSummary{Scope: "channel_public", Text: "obsolete-channel-summary", CoveredThrough: 999}
				if _, err := s.Store.db.ExecContext(ctx, "INSERT INTO fa.meta(key,value) VALUES($1,$2)", key, string(mustJSON(bad))); err != nil {
					t.Fatal(err)
				}
			}
			for i := 0; i < 3; i++ {
				prompt := strings.Repeat("project-context-marker ", 32)
				if _, err := tasks.Submit(ctx, chat.ID, fmt.Sprintf("input-%d", i), prompt); err != nil {
					t.Fatal(err)
				}
			}
		}
		reader, err := tasks.contextReader(ctx, chat.ID)
		if err != nil || reader.contextScope() != scope {
			t.Fatal("wrong reader", err)
		}
		if err := NewTaskService(reader).managementOwner(); !errors.Is(err, ErrPermissionDenied) {
			t.Fatal("project history granted cross-conversation management", err)
		}
		tools := controlTools{service: reader}
		if _, err := tools.readState(ctx, controlStateQuery{Domain: "agents"}); !errors.Is(err, ErrPermissionDenied) {
			t.Fatal("project history granted agent management", err)
		}
		reader.Config.SystemPrompt = "project-system-marker"
		reader.member = &MemberProfile{Name: "Test", Role: "project-member-marker", Directory: "docs"}
		request, err := reader.buildContext(ctx, Run{ConversationID: chat.ID, Prompt: "read"})
		if err != nil {
			t.Fatal(err)
		}
		raw := string(mustJSON(request.Messages))
		for _, marker := range []string{"project-context-marker", "project-system-marker", "project-member-marker"} {
			if !strings.Contains(raw, marker) || strings.Contains(raw, "obsolete-channel-summary") {
				t.Fatal("incorrect history or missing", marker)
			}
		}

		result, err := tasks.ManageContext(ctx, chat.ID, ContextCommand{Action: "compact", SummaryBytes: 1024})
		if err != nil || !result.Changed || result.State.Scope != scope || result.State.Summary == nil || !strings.Contains(result.State.Summary.Text, "project-context-marker") {
			t.Fatalf("compact %s: %v changed=%v", scope, err, result.Changed)
		}
		messages, err := tasks.Messages(ctx, chat.ID)
		if err != nil || len(messages) == 0 {
			t.Fatal("history missing", err)
		}
		read, err := reader.contextRead(ctx, Run{ConversationID: chat.ID}, fmt.Sprintf("#m%d", messages[0].ID), "", 0, 128)
		if err != nil || !strings.Contains(read.Content, "project-context-marker") {
			t.Fatal("readback", err)
		}
		_, err = tasks.Submit(ctx, chat.ID, "next-"+scope, "Continue")
		if err != nil {
			t.Fatal(err)
		}
		raw = string(mustJSON(captured[len(captured)-1].Messages))
		if !strings.Contains(raw, "Goal: project-context-marker") || strings.Contains(raw, "obsolete-channel-summary") {
			t.Fatal("wrong summary after compaction")
		}
	}
}

func TestProjectBranchAndMoveResolveCurrentAudience(t *testing.T) {
	ctx := t.Context()
	s, _, _ := testHarness(t, EchoModel{})
	tasks := NewTaskService(s)
	project, err := s.Store.CreateSpace(ctx, "Project", SpaceSourceLocal, "", "")
	if err != nil {
		t.Fatal(err)
	}
	chat, err := tasks.NewConversationInSpace(ctx, project.ID, "Source")
	if err != nil {
		t.Fatal(err)
	}
	result, err := tasks.Submit(ctx, chat.ID, "first", "project-branch-marker")
	if err != nil {
		t.Fatal(err)
	}
	restored, err := s.forRun(result.Run)
	if err != nil || restored.contextScope() != "public_text" || restored.channel != nil {
		t.Fatal("restored ordinary project became a channel", err)
	}
	msgs, err := tasks.Messages(ctx, chat.ID)
	if err != nil || len(msgs) < 2 {
		t.Fatal("missing source turn", err)
	}
	branch, err := tasks.BranchConversation(ctx, chat.ID, BranchCommand{RequestKey: "branch", MessageID: msgs[len(msgs)-1].ID, Mode: "continue"})
	if err != nil {
		t.Fatal(err)
	}
	group, err := s.Store.CreateSpace(ctx, "Group", SpaceSourceLark, "group", "app/group")
	if err != nil {
		t.Fatal(err)
	}
	if err = tasks.MoveConversation(ctx, chat.ID, group.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.forRun(result.Run); !errors.Is(err, ErrPermissionRevoked) {
		t.Fatal("moved chat accepted stale permissions", err)
	}
	for id, want := range map[string]string{chat.ID: "channel_public", branch.Conversation.ID: "public_text"} {
		state, err := tasks.ContextState(ctx, id)
		if err != nil || state.Scope != want || state.Summary != nil {
			t.Fatalf("after move: %s want %s: %v", state.Scope, want, err)
		}
	}
	reader, err := tasks.contextReader(ctx, branch.Conversation.ID)
	if err != nil {
		t.Fatal(err)
	}
	req, err := reader.buildContext(ctx, Run{ConversationID: branch.Conversation.ID, Prompt: "next"})
	if err != nil || !strings.Contains(string(mustJSON(req.Messages)), "project-branch-marker") {
		t.Fatal("branch lost original history", err)
	}
}

func TestProjectChannelAudience(t *testing.T) {
	ctx := t.Context()
	s, _, _ := testHarness(t, EchoModel{})
	tasks := NewTaskService(s)
	for _, fixture := range []struct{ source, kind string }{{SpaceSourceTelegram, "private"}, {SpaceSourceTelegram, "group"}, {SpaceSourceLark, "group"}, {SpaceSourceQQ, "group"}} {
		t.Run(fixture.source+"/"+fixture.kind, func(t *testing.T) {
			target := ChannelTarget{Source: fixture.source, ApplicationID: "1", ChatID: "2"}
			if fixture.kind == "group" {
				target.ChatID = "-3"
			}
			space, err := s.Store.CreateSpace(ctx, "Channel", fixture.source, fixture.kind, target.key())
			if err != nil {
				t.Fatal(err)
			}
			chat, err := tasks.NewConversationInSpace(ctx, space.ID, "Channel")
			if err != nil {
				t.Fatal(err)
			}
			if err := tasks.SetSpacePermission(ctx, space.ID, PermissionAsk, true); err != nil {
				t.Fatal(err)
			}

			private := insertProjectionFixture(t, s, chat.ID, []ModelMessage{{Role: "user", Content: "private-marker", Attachments: []AttachmentRef{{Name: "private.txt", ID: "private-id"}}}})
			through := insertProjectionFixture(t, s, chat.ID, []ModelMessage{{Role: "user", Content: "visible-message", Public: true, Channel: &ChannelMessageSource{ChannelTarget: target, Purpose: "request", MessageID: "1"}}})
			reader, err := tasks.contextReader(ctx, chat.ID)
			if err != nil || reader.contextScope() != "channel_public" {
				t.Fatal("wrong audience", err)
			}
			if err := reader.bindChannel(ctx, chat.ID, nil); err != nil {
				t.Fatal(err)
			}
			reader.Config.SystemPrompt = "private-system"
			run := Run{ConversationID: chat.ID, Prompt: "chat"}
			request, err := reader.buildContext(ctx, run)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(request.Messages[0].Content, "Reply to the current external chat") {
				t.Fatal("external instruction lost")
			}
			_, _, summary, err := reader.summaryChunk(ctx, run, sourcePrefix{}, through, "", 1024)
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range []ModelRequest{request, summary} {
				raw := string(mustJSON(r.Messages))
				if strings.Contains(raw, "private-marker") || strings.Contains(raw, "private.txt") || strings.Contains(raw, "private-system") || !strings.Contains(raw, "visible-message") {
					t.Fatal("wrong channel projection")
				}
			}
			if _, err := reader.contextRead(ctx, run, fmt.Sprintf("#m%d", private), "", 0, 64); !errors.Is(err, ErrPermissionDenied) {
				t.Fatal("private readback", err)
			}
		})
	}
}
