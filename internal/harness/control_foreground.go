package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

const ControlSetForeground = "runtime.set_foreground"
const foregroundResource = "runtime.foreground"

type foregroundView struct {
	Concurrent      int   `json:"concurrent"`
	ModelConcurrent int   `json:"model_concurrent"`
	ModelLimit      int   `json:"effective_model_concurrent"`
	Revision        int64 `json:"revision"`
}

func (l ForegroundLimits) controlView() foregroundView {
	return foregroundView{l.Concurrent, l.ModelConcurrent, l.modelLimit(), l.Revision}
}
func (service *ControlService) buildForeground(ctx context.Context, record *controlRecord) error {
	if _, remote := PublicEntryFrom(ctx); remote {
		return ErrPermissionDenied
	}
	var args struct {
		Concurrent int `json:"concurrent"`
	}
	if !oneSettingArg(record.Arguments, "concurrent") || json.Unmarshal(record.Arguments, &args) != nil || args.Concurrent < 1 || args.Concurrent > 32 {
		return ErrForegroundSettings
	}
	l := NewTaskService(service.core).ForegroundLimits()
	before := l.controlView()
	if l.Concurrent == args.Concurrent {
		return ErrForegroundSettings
	}
	l.Concurrent = args.Concurrent
	l.Revision++
	after := l.controlView()
	model := fmt.Sprintf("%d（手动，不变）", before.ModelLimit)
	if before.ModelConcurrent == 0 {
		model = fmt.Sprintf("%d → %d（自动跟随）", before.ModelLimit, after.ModelLimit)
	}
	record.Operation.ResourceIDs = []string{foregroundResource}
	record.Before = map[string]json.RawMessage{foregroundResource: mustJSON(before)}
	record.After = map[string]json.RawMessage{foregroundResource: mustJSON(after)}
	record.Operation.Preview = fmt.Sprintf("当前 Core · 最大任务并发 %d → %d\n模型调用并发 %s\nProvider 限额、等待队列和排队时长不变。已运行的任务不会中断。", before.Concurrent, after.Concurrent, model)
	return nil
}
func (service *ControlService) applyForeground(ctx context.Context, record *controlRecord) error {
	var before, after foregroundView
	if json.Unmarshal(record.Before[foregroundResource], &before) != nil || json.Unmarshal(record.After[foregroundResource], &after) != nil {
		return ErrStoreFormat
	}
	tasks := NewTaskService(service.core)
	l := tasks.ForegroundLimits()
	if l.controlView() != before {
		return ErrControlStaleRevision
	}
	l.Concurrent = after.Concurrent
	// The control service holds the administrator session, binding and
	// original proposal locks here. Never accept public configuration input.
	if _, remote := PublicEntryFrom(ctx); remote {
		admin, ok := publicAdministratorFrom(ctx)
		op := record.Operation
		if !ok || !isAdminEntry(op.RequestEntry) || op.RequestedBy != "account:"+admin.id || !op.Detached || op.Authorization != ControlModelProposed || service.supersededLocked(*record) {
			return ErrPermissionDenied
		}
	}
	saved, err := tasks.saveForegroundLimits(ctx, l)
	if errors.Is(err, ErrApprovalChanged) {
		return ErrControlStaleRevision
	}
	if err != nil {
		return err
	}
	if saved.controlView() != after {
		return ErrUnknownResult
	}
	record.ResultData = mustJSON(after)
	service.core.event(Event{Kind: EventInputChanged})
	return nil
}
func foregroundReceipt(tasks *TaskService, record controlRecord) string {
	var expected foregroundView
	actual := tasks.ForegroundLimits().controlView()
	if json.Unmarshal(record.After[foregroundResource], &expected) != nil || actual != expected {
		return "已保存，当前生效状态待核对。"
	}
	return fmt.Sprintf("已生效：最大任务并发 %d，模型调用并发 %d。", actual.Concurrent, actual.ModelLimit)
}
