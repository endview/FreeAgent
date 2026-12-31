package harness

import (
	"context"
	"strings"
)

// A reply is only a way to select an already delivered button. The original
// approval still checks the application, session, actor, scope and revisions.
func (s *channelSession) replyAdminDecision(ctx context.Context, e channelEvent, fallback string) error {
	if e.ReplyTo == "" || (s.source != SpaceSourceTelegram && s.source != SpaceSourceLark) {
		return s.plain(ctx, e, fallback)
	}
	c, err := s.tasks.Control()
	if err != nil {
		return err
	}
	op, ok := c.pendingAdmin(ctx, e.Target, e.Person)
	if !ok {
		return s.plain(ctx, e, fallback)
	}
	approved := strings.TrimSpace(e.Text) == "确认"
	token := ""
	s.mu.Lock()
	for k, v := range s.callbacks {
		if v.Confirmation.ControlOperationID == op.ID && v.Person == e.Person && v.Target == e.Target && v.Message == e.ReplyTo && v.Generation == s.generation && v.Approved == approved && !v.Withdraw {
			token = k
			break
		}
	}
	s.mu.Unlock()
	if token == "" {
		return s.plain(ctx, e, fallback)
	}
	var feedback string
	e.Callback, e.CallbackMessage = token, e.ReplyTo
	err = s.callback(WithChannelFeedback(ctx, &feedback), e)
	if feedback == "" {
		if err != nil {
			return s.plain(ctx, e, "无法验证原提案，请核对操作记录。")
		}
		feedback = "已处理，请核对操作记录。"
	}
	return s.plain(ctx, e, feedback)
}
