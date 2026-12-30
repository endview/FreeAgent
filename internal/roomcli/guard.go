package roomcli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"time"
)

const (
	idleWarning  = 360 * time.Second
	idleInterval = 900 * time.Second
	maxLinkBytes = 8 << 10
	repeatWindow = 8 << 10
)

var (
	ErrIdle     = errors.New("连续 900 秒无有效进展，已停止助手")
	ErrRepeat   = errors.New("检测到连续重复输出，已停止助手")
	ErrLongLink = errors.New("检测到超长链接，已停止助手")
)

// Each invocation owns its timer. Cancelling the child reaches process()'s
// existing interrupt and process-tree cleanup, never the room worker.
func watchActivity(parent context.Context, warnAt func(time.Time)) (ctx context.Context, progress, stop func()) {
	ctx, cancel := context.WithCancelCause(parent)
	timer := time.NewTimer(idleInterval)
	progress = func() {
		timer.Reset(idleInterval)
		if warnAt != nil {
			warnAt(time.Now().Add(idleWarning))
		}
	}
	if warnAt != nil {
		warnAt(time.Now().Add(idleWarning))
	}
	go func() {
		select {
		case <-timer.C:
			cancel(ErrIdle)
		case <-ctx.Done():
		}
	}()
	return ctx, progress, func() {
		timer.Stop()
		cancel(nil)
		if warnAt != nil {
			warnAt(time.Time{})
		}
	}
}

func (w *wire) progress() {
	if w.activity != nil {
		w.activity()
	}
}

func (w *wire) emit(text string) error {
	if err := w.output.add(text); err != nil {
		return err
	}
	if strings.TrimSpace(text) != "" {
		w.progress()
	}
	if w.delta != nil {
		w.delta(text)
	}
	return nil
}

// Keep a bounded suffix across arbitrarily split UTF-8 / JSON stream events.
type outputGuard struct {
	tail []byte
	link int
}

func (g *outputGuard) add(text string) error {
	for i := 0; i < len(text); i++ {
		if len(g.tail) == repeatWindow {
			g.tail = g.tail[:copy(g.tail, g.tail[repeatWindow/2:])]
		}
		c := text[i]
		g.tail = append(g.tail, c)
		n := len(g.tail)
		switch {
		case c <= ' ' || c == '<' || c == '>' || c == '"':
			g.link = 0
		case g.link != 0:
			g.link++
			if g.link > maxLinkBytes {
				return ErrLongLink
			}
		case c == '/':
			if n >= 8 && bytes.EqualFold(g.tail[n-8:], []byte("https://")) {
				g.link = 8
			} else if n >= 7 && bytes.EqualFold(g.tail[n-7:], []byte("http://")) {
				g.link = 7
			}
		}
		if n%256 == 0 && repeatedSuffix(g.tail) {
			return ErrRepeat
		}
	}
	return nil
}

// Prefix function on the reversed suffix: only flag an exact loop of at
// least six cycles spanning 1 KiB. Do not match common phrases across gaps.
func repeatedSuffix(text []byte) bool {
	if len(text) < 1024 {
		return false
	}
	var prefix [repeatWindow]int
	last := len(text) - 1
	for i := 1; i <= last; i++ {
		j := prefix[i-1]
		for j > 0 && text[last-i] != text[last-j] {
			j = prefix[j-1]
		}
		if text[last-i] == text[last-j] {
			j++
		}
		prefix[i] = j
		size := i + 1
		if size >= 1024 && size >= 6*(size-j) {
			return true
		}
	}
	return false
}

func checkAnswer(answer string) error {
	var g outputGuard
	if e := g.add(answer); e != nil {
		return e
	}
	if repeatedSuffix(g.tail) {
		return ErrRepeat
	}
	return nil
}
