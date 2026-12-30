package roomcli

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// Only the content of recognized text blocks is user-facing. Do not flatten
// arbitrary objects: ACP also carries files, diffs and private reasoning.
func acpText(raw json.RawMessage, tool bool) string {
	if len(raw) == 0 {
		return ""
	}
	if raw[0] != '[' {
		raw = append(append([]byte{'['}, raw...), ']')
	}
	var blocks []struct {
		Type, Text string
		Content    json.RawMessage
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var b strings.Builder
	for _, block := range blocks {
		switch block.Type {
		case "text":
			b.WriteString(block.Text)
		case "content":
			var value struct{ Type, Text string }
			if tool && json.Unmarshal(block.Content, &value) == nil && value.Type == "text" {
				if b.Len() > 0 {
					b.WriteByte('\n')
				}
				b.WriteString(value.Text)
			}
		}
	}
	return strings.ReplaceAll(b.String(), "\x00", "")
}

type acpSearchCall struct {
	text     string
	finished bool
}

func (w *wire) searchStop() error {
	if r := w.options.Search; r != nil && r.Progress.Failed > 0 && r.Progress.Completed == 0 {
		return ErrSearchFailed
	}
	return ErrSearchInterrupted
}

func searchExcerpt(text string) string {
	text = strings.TrimSpace(text)
	const maxBytes = 1536
	if len(text) <= maxBytes {
		return text
	}
	// Search summaries often append their references at the end.
	head, tail := 1024, len(text)-480
	for !utf8.RuneStart(text[head]) {
		head--
	}
	for !utf8.RuneStart(text[tail]) {
		tail++
	}
	return text[:head] + "\n[…]\n" + text[tail:]
}

func (w *wire) updateSearch(calls map[string]*acpSearchCall, start bool, id, kind, name, title, status string, content, output json.RawMessage) error {
	r := w.options.Search
	if r == nil || id == "" || len(id) > 512 {
		return ErrUnsafe
	}
	c := calls[id]
	if start {
		if kind != "search" || c != nil || len(calls) >= 256 {
			return ErrUnsafe
		}
		c = &acpSearchCall{}
		calls[id] = c
		if name == "" {
			name = title
		}
	}
	if c == nil || kind != "" && kind != "search" {
		return ErrUnsafe
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "search_web", "web_search", "web search", "search web", "google_search", "google search", "websearch":
	case "":
		if start {
			return ErrUnsafe
		}
	default:
		return ErrUnsafe
	}
	if c.finished {
		return nil
	}
	if start {
		w.progress()
	}
	if status != "failed" {
		text := acpText(content, true)
		if text == "" && len(output) > 0 {
			var summary struct{ Summary string }
			if json.Unmarshal(output, &summary) == nil {
				text = summary.Summary
			}
		}
		if text != "" {
			excerpt := searchExcerpt(strings.ReplaceAll(text, "\x00", ""))
			if excerpt != "" && excerpt != c.text {
				w.progress()
			}
			c.text = excerpt
		}
	}
	switch status {
	case "completed":
		r.Used = true
		r.Progress.Completed++
		if c.text == "" && w.steps != nil {
			w.steps.missing++
			w.readSteps()
		}
		if c.text != "" && len(r.Progress.Excerpts) < 32 {
			r.Progress.Excerpts = append(r.Progress.Excerpts, c.text)
		}
	case "failed":
		r.Progress.Failed++
	case "", "pending", "in_progress":
		return nil
	default:
		return ErrProtocol
	}
	c.finished = true
	w.progress()
	c.text = ""
	if r.Checkpoint != nil && r.Checkpoint(r.Progress) != nil {
		return ErrCheckpoint
	}
	return nil
}
