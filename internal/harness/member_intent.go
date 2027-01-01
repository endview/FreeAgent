package harness

import (
	"context"
	"regexp"
	"strings"
)

// A conservative fast path: two explicit, independent read-only assignments.
// No extra classifier or planner call on ordinary messages.
var memberClause = regexp.MustCompile(`^(?:请)?让\s*([\p{L}\p{N}_-]{1,48}?)\s*(?:只读)?(核对|审查|评审|检查|分析|查找|查|看|找)([\p{L}\p{N}._/ -]{1,120})$`)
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

func (t *TaskService) suggestMentions(ctx context.Context, chat, prompt string, r MemberRoster, core *Service) (any, error) {
	names := namedClauses(prompt)
	if names[0] == "" || !r.Enabled {
		return nil, nil
	}
	d, err := t.mentionDirectory(ctx, chat, r, core)
	if err != nil {
		return nil, err
	}
	var matches []mentionEntry
	for _, name := range names {
		for _, m := range d.Members {
			if !m.External && m.Reason == "" && strings.EqualFold(name, m.Name) {
				matches = append(matches, m)
			}
		}
	}
	if len(matches) != 2 {
		return nil, nil
	}
	parts := splitClauses.Split(strings.TrimSpace(prompt), -1)
	return map[string]any{"members": matches, "revision": r.Revision, "tasks": []string{strings.TrimSpace(strings.SplitN(parts[0], names[0], 2)[1]), strings.TrimSpace(strings.SplitN(parts[1], names[1], 2)[1])}}, nil
}

func (t *TaskService) SubmitInteractive(ctx context.Context, chat, key, prompt string, options RunOptions) (RunResult, error) {
	// Only structured, confirmed tags may start a collaboration.
	return t.SubmitWithOptions(ctx, chat, key, prompt, options)
}
