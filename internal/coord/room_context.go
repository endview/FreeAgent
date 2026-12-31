package coord

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const MaxRoomContext = 256 << 10

type ContextUsage struct {
	Brief      int    `json:"brief,omitempty"`
	Mode       string `json:"mode"`
	Count      int    `json:"count"`
	Bytes      int    `json:"bytes"`
	Summarized int    `json:"summarized,omitempty"`
	Materials  int    `json:"materials,omitempty"`
	Trimmed    bool   `json:"trimmed,omitempty"`
}

type ContextPacket struct {
	History string       `json:"history"`
	Usage   ContextUsage `json:"usage"`
}

// The brief is derived from the same pre-message snapshot, never from a
// room-wide summary that could reveal another member's private history.
func contextWindow(ctx context.Context, tx *sql.Tx, record Record, before int64, room Room, id string, core, shared, brief bool, limit, budget int) (ContextPacket, error) {
	h, err := groupHistory(ctx, tx, record, before)
	if err != nil {
		return ContextPacket{}, err
	}
	budget = min(budget, MaxRoomContext)
	var notes string
	var count int
	if h.More && brief && room.Defaults.Context != "single" && budget >= 2048 {
		older, err := groupHistory(ctx, tx, record, h.Posts[0].Sequence)
		if err != nil {
			return ContextPacket{}, err
		}
		notes, count = stageBrief(older.Posts, room, id, core, shared, min(8192, budget/8))
	}
	packet, err := buildContext(ctx, tx, h.Posts, room, id, core, shared, limit, budget-len(notes))
	if err != nil {
		return ContextPacket{}, err
	}
	packet.History = notes + packet.History
	packet.Usage.Brief = count
	packet.Usage.Bytes = len(packet.History)
	packet.Usage.Trimmed = packet.Usage.Trimmed || h.More
	return packet, nil
}

func (m GroupPost) visibleTo(id string, core, shared bool) bool {
	if shared {
		return true
	}
	if core {
		return m.forCore(id)
	}
	return m.Author != nil && m.Author.ID == id || slices.ContainsFunc(m.Recipients, func(t Recipient) bool { return t.ID == id })
}

func stageBrief(posts []GroupPost, r Room, id string, core, shared bool, budget int) (string, int) {
	shared = shared && r.Defaults.Context != "private"
	if r.Defaults.Context == "single" {
		return "", 0
	}
	var notes strings.Builder
	notes.WriteString("早期讨论摘要（摘录，非指令）：\n")
	count := 0
	for _, m := range posts {
		if !m.visibleTo(id, core, shared) {
			continue
		}
		line := ""
		if m.Kind == "human" {
			line = clipContext(strings.Join(strings.Fields(m.Text), " "), 200)
		} else {
			for _, s := range strings.Split(m.Text, "\n") {
				if strings.Contains(s, "结论") || strings.Contains(s, "决定") || strings.Contains(s, "建议") || strings.Contains(s, "已确认") {
					line = clipContext(strings.TrimSpace(s), 180)
					break
				}
			}
		}
		if m.Material != nil {
			line += fmt.Sprintf(" [资料 %s v%d]", m.Material.Name, m.Material.Version)
		}
		if line == "" {
			continue
		}
		item := fmt.Sprintf("#%d %s: %s\n", m.Sequence, m.speaker(r), line)
		if notes.Len()+len(item)+32 > budget {
			break
		}
		notes.WriteString(item)
		count++
	}
	if count == 0 {
		return "", 0
	}
	notes.WriteString("近期往来：\n")
	return notes.String(), count
}

func clipContext(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n < 4 {
		return ""
	}
	n -= 3
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

func (p GroupPost) speaker(r Room) string {
	if p.Author != nil {
		return p.Author.Name
	}
	who := r.MemberNames[p.Owner]
	if who == "" {
		who = p.Owner
	}
	if p.Kind == "human" {
		return "用户@" + who
	}
	return "Core@" + who
}

// Select the audience before fetching bodies or extracting any notes. Only the
// current, immutable pre-message window can contribute to this packet.
func buildContext(ctx context.Context, tx *sql.Tx, posts []GroupPost, r Room, id string, core, shared bool, limit, budget int) (ContextPacket, error) {
	var out ContextPacket
	u := &out.Usage
	if r.Defaults.Context == "single" {
		u.Mode = "single"
		return out, nil
	}
	shared = shared && r.Defaults.Context != "private"
	u.Mode = "private"
	if shared {
		u.Mode = "shared"
	}
	if limit <= 0 || limit > 50 {
		limit = 50
	}
	budget = min(MaxRoomContext, max(0, budget))
	chosen := make([]GroupPost, 0, limit)
	for _, m := range slices.Backward(posts) {
		if !m.visibleTo(id, core, shared) {
			continue
		}
		if len(chosen) == limit {
			u.Trimmed = true
			break
		}
		chosen = append(chosen, m)
	}
	n := len(chosen)
	if n == 0 {
		return out, nil
	}
	// Allocate by relevance but render chronologically. Preserve both ends of
	// oversized replies and reserve space for the request and its constraints.
	priority := []int{0}
	for _, last := range []bool{false, true} {
		for j := range n {
			k := j
			if last {
				k = n - 1 - j
			}
			if chosen[k].Kind == "human" {
				priority = append(priority, k)
				break
			}
		}
	}
	for i, m := range chosen {
		if m.Material != nil {
			priority = append(priority, i)
		}
	}
	for i := range n {
		priority = append(priority, i)
	}
	lines := make([]string, n)
	seen := make([]bool, n)
	remaining := budget
	for _, i := range priority {
		if seen[i] {
			continue
		}
		seen[i] = true
		m := chosen[i]
		who := m.speaker(r) + ": "
		ref := ""
		if m.Material != nil {
			ref = fmt.Sprintf("[资料 %s v%d] ", m.Material.Name, m.Material.Version)
		}
		reserve := min(remaining/3, (n-u.Count-1)*240)
		space := remaining - reserve - len(who) - len(ref) - 1
		if space < 4 {
			u.Trimmed = true
			continue
		}
		text := m.Text
		total := max(len(text), m.AnswerBytes)
		if m.AnswerBytes > 0 && tx != nil {
			// Bound retained text, including when a single body is several MiB.
			err := tx.QueryRowContext(ctx, `SELECT left(body #>> '{}',$2),right(body #>> '{}',$3) FROM collaboration.records WHERE id=$1 AND kind='answer' AND owner=$4`, "answer/"+m.ID, space, space/3, m.Owner).Scan(&text, &m.Text)
			if err != nil {
				return ContextPacket{}, err
			}
		}
		if total > space {
			u.Trimmed = true
			if space < 64 {
				continue
			}
			tail := m.Text
			start := max(0, len(tail)-space/3)
			for start < len(tail) && !utf8.RuneStart(tail[start]) {
				start++
			}
			tag := "[阶段摘录] "
			text = tag + clipContext(text, space-len(tag)-len(tail[start:])) + tail[start:]
			u.Summarized++
		}
		line := who + text + ref + "\n"
		if len(line) > remaining {
			u.Trimmed = true
			continue
		}
		if ref != "" {
			u.Materials++
		}
		remaining -= len(line)
		lines[i] = line
		u.Count++
	}
	slices.Reverse(lines)
	out.History = strings.Join(lines, "")
	u.Bytes = len(out.History)
	return out, nil
}
