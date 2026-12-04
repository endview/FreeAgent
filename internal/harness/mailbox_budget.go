package harness

import (
	"context"
	"database/sql"
	"errors"
)

type mailboxBudget struct {
	Output map[string]int `json:"output"`
}
type mailboxGuard struct {
	binding        string
	perCall, total int
}

func (g mailboxGuard) load(ctx context.Context, tx *sql.Tx) (mailboxBudget, error) {
	if _, err := lockMailboxTx(ctx, tx); err != nil {
		return mailboxBudget{}, err
	}
	var b MailboxBinding
	if err := metaRead(ctx, tx, g.binding, &b); err != nil {
		return mailboxBudget{}, err
	}
	if b.State != "running" || b.ResultID != "" {
		return mailboxBudget{}, ErrControlledRun
	}
	var usage mailboxBudget
	err := metaRead(ctx, tx, "mailbox/budget/"+g.binding[len(mailboxBindingPrefix):], &usage)
	if errors.Is(err, sql.ErrNoRows) {
		usage.Output = map[string]int{}
		err = nil
	}
	return usage, err
}
func (g mailboxGuard) Reserve(ctx context.Context, tx *sql.Tx, a Attempt) error {
	usage, err := g.load(ctx, tx)
	if err != nil {
		return err
	}
	sum := 0
	for _, bytes := range usage.Output {
		sum += bytes
	}
	if sum+g.perCall > g.total {
		return ErrChildBudget
	}
	return nil
}
func (g mailboxGuard) Record(ctx context.Context, tx *sql.Tx, a Attempt, size int, _ bool) error {
	usage, err := g.load(ctx, tx)
	if err != nil {
		return err
	}
	usage.Output[a.ID] = max(size, usage.Output[a.ID])
	sum := 0
	for _, bytes := range usage.Output {
		sum += bytes
	}
	if err = metaWrite(ctx, tx, "mailbox/budget/"+g.binding[len(mailboxBindingPrefix):], usage); err != nil {
		return err
	}
	if size > g.perCall || sum > g.total {
		return ErrChildBudget
	}
	return nil
}
