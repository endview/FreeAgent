package harness

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// Proposal is a one-shot, non-executing request. No tool on a child can invoke it.
type memberProposal struct {
	Assignments []struct {
		ID    string `json:"id"`
		Task  string `json:"task"`
		After string `json:"after,omitempty"`
	} `json:"assignments"`
}

func (t *TaskService) proposeMembers(ctx context.Context, chat string, q MentionRequest, r MemberRoster, s *Service) (any, error) {
	if !r.Enabled || s.permission.Mode == PermissionNone || strings.TrimSpace(q.Prompt) == "" || len(q.Prompt) > 8192 {
		return nil, ErrPermissionDenied
	}
	d, e := t.mentionDirectory(ctx, chat, r, s)
	if e != nil {
		return nil, e
	}
	allowed := map[string]mentionEntry{}
	for _, m := range d.Members {
		if m.ID != defaultMember && m.Reason == "" && !m.External {
			allowed[m.ID] = m
		}
	}
	if len(allowed) == 0 {
		return nil, ErrCollaborationDisabled
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	release, e := s.acquireConversation(chat)
	if e != nil {
		return nil, e
	}
	defer release()
	id, e := t.SelectedModel(ctx, chat)
	if e != nil {
		return nil, e
	}
	if id == "auto" {
		id = s.Config.DefaultModel
	}
	binding, e := s.newBinding(s.Config, id)
	if e != nil {
		return nil, e
	}
	s.callOverride = &binding
	client, e := s.modelClient()
	if e != nil {
		return nil, e
	}
	search := false
	req := ModelRequest{Purpose: "planning", ModelID: id, ModelRevision: binding.Revision, WebSearch: &search, MaxOutputTokens: min(s.Config.MaxOutputTokens, 2048),
		Messages: []ModelMessage{{Role: "system", Content: executionInvariant + "\n仅提议，不执行。按职责为目标分工，最多六人，不可重复，after 只能引用排在前面的成员。只输出 JSON：{\"assignments\":[{\"id\":\"成员ID\",\"task\":\"任务\",\"after\":\"\"}]}。"},
			{Role: "user", Content: string(mustJSON(map[string]any{"goal": q.Prompt, "members": allowed}))}}}
	if q.Leader && binding.Config.Capabilities.Tools != "none" {
		req.Tools = []ToolDefinition{{Name: "propose_assignments", Description: "提交分工预览给用户，不能执行或再次委派。", Effect: EffectRead, InputSchema: json.RawMessage(`{"type":"object","properties":{"assignments":{"type":"array","maxItems":6,"items":{"type":"object","properties":{"id":{"type":"string"},"task":{"type":"string"},"after":{"type":"string"}},"required":["id","task"],"additionalProperties":false}}},"required":["assignments"],"additionalProperties":false}`)}}
	}
	free, e := s.Store.acquireModel(ctx, binding.Config.Provider)
	if e != nil {
		return nil, e
	}
	defer free()
	response, e := client.Generate(ctx, req, func(string) {})
	if e != nil {
		return nil, e
	}
	raw := []byte(response.Content)
	if len(response.ToolCalls) > 0 {
		if len(req.Tools) != 1 || len(response.ToolCalls) != 1 || response.ToolCalls[0].Name != req.Tools[0].Name {
			return nil, ErrPermissionDenied
		}
		raw = response.ToolCalls[0].Arguments
	}
	var plan memberProposal
	if len(raw) > 16384 || strictDecode(raw, &plan) != nil || len(plan.Assignments) == 0 || len(plan.Assignments) > 6 {
		return nil, ErrRequestKey
	}
	var members []mentionEntry
	var tasks []string
	seen := map[string]bool{}
	after := map[string]string{}
	for _, a := range plan.Assignments {
		item, ok := allowed[a.ID]
		if !ok || seen[a.ID] || strings.TrimSpace(a.Task) == "" || len(a.Task) > 2048 || a.After != "" && !seen[a.After] {
			return nil, ErrRequestKey
		}
		seen[a.ID] = true
		members = append(members, item)
		tasks = append(tasks, strings.TrimSpace(a.Task))
		if a.After != "" {
			after[a.ID] = a.After
		}
	}
	return map[string]any{"members": members, "revision": r.Revision, "tasks": tasks, "after": after}, nil
}
