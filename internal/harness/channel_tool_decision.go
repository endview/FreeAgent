package harness

import (
	"context"
	"fmt"
)

var ErrChannelRequesterConfirmation = fmt.Errorf("%w: 请由原请求人在 Telegram 原卡确认；本机可以停止本轮", ErrPermissionDenied)

// Only the connector's verified callback path can attach this authority.
// Local administrator access is not the identity of a channel requester.
type channelToolDecisionKey struct{}
type channelToolDecision struct {
	runID  string
	target ChannelTarget
	person string
}

func (tasks *TaskService) confirmChannelTool(ctx context.Context, target ChannelTarget, person string, decision Confirmation, approved bool) (RunResult, error) {
	if _, err := tasks.CheckChannelRunAction(ctx, target, person, decision.RunID, "approve"); err != nil {
		return RunResult{}, err
	}
	ctx = context.WithValue(ctx, channelToolDecisionKey{}, channelToolDecision{decision.RunID, target, person})
	return tasks.Confirm(ctx, decision.RunID, decision, approved)
}

func (tasks *TaskService) validateChannelToolDecision(ctx context.Context, run Run) error {
	origin := channelOriginFromJSON(run.ConfigJSON)
	if origin == nil || origin.Source != SpaceSourceTelegram {
		return nil
	}
	actor, ok := ctx.Value(channelToolDecisionKey{}).(channelToolDecision)
	if !ok || actor.runID != run.ID || actor.target != origin.ChannelTarget {
		return ErrChannelRequesterConfirmation
	}
	_, err := tasks.CheckChannelRunAction(ctx, actor.target, actor.person, run.ID, "approve")
	return err
}
