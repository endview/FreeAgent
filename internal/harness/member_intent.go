package harness

import (
	"context"
	"errors"
	"regexp"
	"strings"
)

// A conservative fast path: two explicit, independent read-only assignments.
// No extra classifier or planner call on ordinary messages.
var memberClause = regexp.MustCompile(`^(?:请)?(?:让\s*\x40?|\x40)([\p{L}\p{N}_-]{1,48}?)\s*(?:只读)?(核对|审查|评审|检查|分析|查找|查|看|找)([\p{L}\p{N}._/ -]{1,120})$`)
var splitClauses = regexp.MustCompile(`[，,；;。\n]`)

func namedClauses(prompt string) [2]string {
	var empty [2]string
	if len(prompt) > 1024 {
		return empty
	}
	s := strings.TrimSpace(prompt)
	s = strings.TrimRight(s, "。.")
	for _, suffix := range []string{"，先不要改文件", "，先不要改代码", "，只读"} {
		s = strings.TrimSuffix(s, suffix)
	}
	parts := splitClauses.Split(s, -1)
	if len(parts) != 2 {
		return empty
	}
	for _, bad := range []string{"先", "再", "然后", "之后", "根据", "依赖", "前者", "后者", "结果", "写", "改", "提交", "安装", "删除", "执行", "设置", "发送", "上传", "转发", "命令", "运行", "共享", "外发", "切换", "授权", "配置", "密码", "密钥"} {
		if strings.Contains(s, bad) {
			return empty
		}
	}
	var names [2]string
	for i, part := range parts {
		m := memberClause.FindStringSubmatch(strings.TrimSpace(part))
		if len(m) != 4 {
			return empty
		}
		names[i] = m[1]
	}
	if strings.EqualFold(names[0], names[1]) {
		return empty
	}
	return names
}

func (t *TaskService) SubmitInteractive(ctx context.Context, chat, key, prompt string, options RunOptions) (RunResult, error) {
	names := namedClauses(prompt)
	_, public := PublicEntryFrom(ctx)
	if names[0] == "" || public || chat == "" || options.channel != nil || options.analysisOnly || options.inputKey != "" || options.roomTurn != nil || len(options.Attachments) > 0 || options.ModelID != "" || options.Memory != nil || options.Capabilities != nil {
		return t.SubmitWithOptions(ctx, chat, key, prompt, options)
	}
	r, err := roster(ctx, t.core.Store.db)
	if err != nil {
		return RunResult{}, err
	}
	targets := make([]string, 2)
	for i, name := range names {
		for _, p := range r.Members {
			if !p.Archived && strings.EqualFold(p.Name, name) {
				targets[i] = p.ID
			}
		}
	}
	if targets[0] == "" && targets[1] == "" {
		return t.SubmitWithOptions(ctx, chat, key, prompt, options)
	}
	if targets[0] == "" || targets[1] == "" {
		return RunResult{}, errors.New("请核对第二位成员的名称，未派发任务")
	}
	if !r.Enabled {
		return RunResult{}, ErrCollaborationDisabled
	}
	perm, e := t.SelectedPermission(ctx, chat)
	perm.Mode = t.Config().effectiveSpaceMode(perm.Mode)
	if e != nil || perm.Mode == PermissionNone || options.Permission != "" && options.Permission != perm.Mode {
		return RunResult{}, ErrPermissionDenied
	}
	var parent Run
	_, err = t.memberReview(ctx, MemberCommand{Action: "review", Conversation: chat, Request: key, Targets: targets, Prompt: prompt, Revision: r.Revision, accepted: func(run Run) {
		parent = run
		if options.Accepted != nil {
			options.Accepted(run)
		}
	}}, r)
	if parent.ID == "" {
		return RunResult{}, err
	}
	saved, e := t.core.Store.GetRun(ctx, parent.ID)
	if e != nil {
		return RunResult{Run: parent}, e
	}
	return RunResult{Run: saved, Answer: saved.Output}, err
}
