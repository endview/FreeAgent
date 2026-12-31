package harness

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/mailbox"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type CoordinationSettings struct {
	Group     *groupReplyPolicy `json:"group_reply,omitempty"`
	Revision  int64             `json:"revision"`
	Enabled   bool              `json:"enabled"`
	Rooms     bool              `json:"rooms"`
	RoomTools bool              `json:"room_tools,omitempty"`
	Writes    bool              `json:"writes"`
	SpaceID   string            `json:"space_id"`
}

func (tasks *TaskService) coordinationSettings(ctx context.Context) (CoordinationSettings, error) {
	var v CoordinationSettings
	err := metaRead(ctx, tasks.core.Store.db, "coordination/settings", &v)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return v, err
}
func (tasks *TaskService) coordinationActive() bool {
	_, err := os.Stat(filepath.Join(tasks.DataDir(), "coordination.json"))
	return err == nil
}

// CoordinationCommand is human-only. Model proposals do not gain this local
// administration capability. Network writes keep a durable request ID.
func (tasks *TaskService) CoordinationCommand(ctx context.Context, c coord.Command) (any, error) {
	if err := mailboxRequireLocal(ctx); err != nil {
		return nil, err
	}
	if strings.HasPrefix(c.Action, "bridge.") {
		return tasks.coordinationBridgeCommand(ctx, c)
	}
	if c.Action == "configure" {
		var flags struct {
			Rooms     bool  `json:"rooms"`
			RoomTools *bool `json:"room_tools,omitempty"`
			Writes    bool  `json:"writes"`
		}
		if len(c.Arguments) > 0 && json.Unmarshal(c.Arguments, &flags) != nil {
			return nil, ErrRequestKey
		}
		if flags.Rooms {
			space, err := tasks.Space(ctx, c.Target)
			if err != nil || space.Source != SpaceSourceLocal || c.Target == LocalSpaceID {
				return nil, ErrPermissionDenied
			}
		}
		if flags.Writes {
			v, err := tasks.MailboxConfiguration(ctx)
			if err != nil {
				return nil, err
			}
			f, err := tasks.prepareMailboxFiles(ctx, v)
			if err != nil {
				return nil, err
			}
			f.files.Close()
		}
		tx, err := tasks.core.Store.db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if _, err = lockMailboxTx(ctx, tx); err != nil {
			return nil, err
		}
		var old CoordinationSettings
		err = metaRead(ctx, tx, "coordination/settings", &old)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if old.Revision != c.Revision {
			return nil, ErrApprovalChanged
		}
		v := CoordinationSettings{Revision: old.Revision + 1, Enabled: c.Enabled, Rooms: flags.Rooms, Writes: flags.Writes, SpaceID: c.Target, Group: old.Group}
		v.RoomTools = v.Enabled && v.Rooms && old.RoomTools
		if flags.RoomTools != nil {
			v.RoomTools = v.Enabled && v.Rooms && *flags.RoomTools
		}
		if err = metaWrite(ctx, tx, "coordination/settings", v); err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		if c.Enabled {
			if err = os.WriteFile(filepath.Join(tasks.DataDir(), "coordination.json"), []byte(`{"enabled":true}`), 0600); err != nil {
				return nil, err
			}
		} else {
			err = os.Remove(filepath.Join(tasks.DataDir(), "coordination.json"))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
		}
		return v, nil
	}
	if c.Action == "settings" {
		return tasks.coordinationSettings(ctx)
	}
	if c.ID == "" && !strings.HasSuffix(c.Action, ".list") && c.Action != "profile.set" {
		c.ID = newID()
	}
	if c.Action == "job.create" {
		if err := mailboxConversationLocal(ctx, tasks.core.Store.db, c.ConversationID); err != nil {
			return nil, err
		}
	}
	read := c.Action == "group.get" || strings.HasSuffix(c.Action, ".list") || strings.HasSuffix(c.Action, ".read")
	if !read {
		if err := metaWrite(ctx, tasks.core.Store.db, "coordination/request/"+c.ID+"/"+c.Action, c); err != nil {
			return nil, err
		}
	}
	client, err := tasks.mailboxClient(ctx)
	if err != nil {
		return nil, err
	}
	var out json.RawMessage
	if err = client.Coordinate(ctx, c, &out); err != nil {
		return nil, err
	}
	if c.Action == "job.create" {
		_ = tasks.syncCoordinationJobs(ctx, client)
	}
	if c.Action == "job.cancel" {
		if err = tasks.syncCoordinationJobs(ctx, client); err != nil {
			return nil, err
		}
		var job coord.Record
		if json.Unmarshal(out, &job) == nil {
			var v coord.Job
			_ = json.Unmarshal(job.Body, &v)
			if v.Target != "" {
				if err = tasks.MailboxAction(ctx, "job-"+c.ID, "cancel"); err != nil {
					return nil, err
				}
			}
		}
	}
	return out, nil
}

// This optional path is never consulted by an unpaired or disabled Core.
func (tasks *TaskService) syncCoordination(ctx context.Context) error {
	if !tasks.coordinationActive() {
		return nil
	}
	settings, err := tasks.coordinationSettings(ctx)
	if err != nil || !settings.Enabled {
		return err
	}
	client, err := tasks.mailboxClient(ctx)
	if err != nil {
		return err
	}
	accept, err := tasks.MailboxConfiguration(ctx)
	if err != nil {
		return err
	}
	var ignored json.RawMessage
	if err = tasks.sendCoordinationModelJobs(ctx, func(c coord.Command) error { return client.Coordinate(ctx, c, &ignored) }); err != nil {
		return err
	}
	if err = client.Coordinate(ctx, coord.Command{Action: "profile.set", Enabled: accept.Enabled}, &ignored); err != nil {
		return err
	}
	if err = tasks.syncCoordinationJobs(ctx, client); err != nil {
		return err
	}
	return tasks.syncCoordinationBridges(ctx, client)
}
func (tasks *TaskService) syncCoordinationJobs(ctx context.Context, client *mailbox.Client) error {
	var jobs []coord.Record
	if err := client.Coordinate(ctx, coord.Command{Action: "job.list"}, &jobs); err != nil {
		return err
	}
	for _, record := range jobs {
		var j coord.Job
		if json.Unmarshal(record.Body, &j) != nil || j.Target == "" {
			continue
		}
		request := "job-" + record.ID
		tx, err := tasks.core.Store.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err = lockMailboxTx(ctx, tx); err != nil {
			tx.Rollback()
			return err
		}
		var out MailboxOutgoing
		err = metaRead(ctx, tx, mailboxOutgoingPrefix+request, &out)
		if errors.Is(err, sql.ErrNoRows) {
			out = MailboxOutgoing{RequestKey: request, ConversationID: j.ConversationID, Target: j.Target, Task: MailboxTask{RequestKey: request, Instructions: j.Instructions, Materials: j.Materials, Version: "coord-v1"}, State: "pending"}
			err = metaWrite(ctx, tx, mailboxOutgoingPrefix+request, out)
		}
		if err != nil {
			tx.Rollback()
			return err
		}
		if j.MessageID != "" {
			envelope := mailbox.Envelope{MessageID: j.MessageID, Recipient: j.Target, Kind: "task", Body: mustJSON(out.Task)}
			_, err = tx.ExecContext(ctx, `INSERT INTO fa.meta(key,value) VALUES($1,$2) ON CONFLICT DO NOTHING`, mailboxOutboxPrefix+j.MessageID, string(mustJSON(mailboxOutbox{Attempts: 1, State: "sent", Envelope: envelope})))
			if err != nil {
				tx.Rollback()
				return err
			}
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		if out.Result != nil && len(j.Result) == 0 {
			var response json.RawMessage
			if err = client.Coordinate(ctx, coord.Command{Action: "job.report", ID: record.ID, State: out.Result.State, Result: mustJSON(out.Result)}, &response); err != nil {
				return err
			}
		}
	}
	return nil
}

func (tasks *TaskService) workCoordination(ctx context.Context) error {
	global := tasks.coordinationActive()
	if !global && !tasks.groupRepliesActive() {
		return nil
	}
	settings, err := tasks.coordinationSettings(ctx)
	if err != nil {
		return err
	}
	settings.Enabled = settings.Enabled && global
	if !settings.Enabled && (settings.Group == nil || !settings.Group.Enabled) {
		return nil
	}
	client, err := tasks.mailboxClient(ctx)
	if err != nil {
		return err
	}
	if settings.Enabled && settings.Writes {
		if err = tasks.workCoordinationWrites(ctx, client); err != nil {
			return err
		}
	}
	if settings.Enabled && settings.Rooms || settings.Group != nil && settings.Group.Enabled {
		return tasks.workCoordinationRooms(ctx, client, settings)
	}
	return nil
}

type roomBinding struct {
	Usage     *coord.ContextUsage `json:"context_usage,omitempty"`
	UsedTools []string            `json:"used_tools,omitempty"`
	Chat      string              `json:"chat"`
	State     string              `json:"state"`
	Text      string              `json:"text"`
	Targets   []string            `json:"targets"`
}

func (tasks *TaskService) workCoordinationRooms(ctx context.Context, client *mailbox.Client, settings CoordinationSettings) error {
	var rooms []coord.Record
	if err := client.Coordinate(ctx, coord.Command{Action: "room.list"}, &rooms); err != nil {
		return err
	}
	for _, room := range rooms {
		policy := settings.forRoom(room.ID)
		if !policy.Enabled {
			continue
		}
		var r coord.Room
		if json.Unmarshal(room.Body, &r) != nil || r.Paused {
			continue
		}
		var cursor struct {
			After int64 `json:"after"`
		}
		if e := metaRead(ctx, tasks.core.Store.db, "coordination/room-cursor/"+room.ID, &cursor); e != nil && !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		advance := func(sequence int64) error {
			cursor.After = sequence
			return metaWrite(ctx, tasks.core.Store.db, "coordination/room-cursor/"+room.ID, cursor)
		}
		cursor.After = max(cursor.After, policy.Since)
		var posts []coord.Record
		if err := client.Coordinate(ctx, coord.Command{Action: "post.list", ID: room.ID, After: cursor.After}, &posts); err != nil {
			return err
		}
		for index, post := range posts {
			var p coord.Post
			if json.Unmarshal(post.Body, &p) != nil {
				continue
			}
			selected := false
			for _, target := range p.Targets {
				selected = selected || target == tasks.CoreID()
			}
			if !selected {
				if err := advance(post.Sequence); err != nil {
					return err
				}
				continue
			}
			if p.UseTools && (!r.Group || room.Revision != p.RoomRevision) {
				if err := advance(post.Sequence); err != nil {
					return err
				}
				continue
			}
			key := "coordination/room-binding/" + post.ID
			var binding roomBinding
			err := metaRead(ctx, tasks.core.Store.db, key, &binding)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if binding.State == "sent" {
				if err := advance(post.Sequence); err != nil {
					return err
				}
				continue
			}
			if binding.State == "" {
				var packet coord.ContextPacket
				if r.Group {
					budget := min(coord.MaxRoomContext, max(1, tasks.Config().MaxContextBytes/2-len(p.Text)))
					if e := client.Coordinate(ctx, coord.Command{Action: "group.context", Target: strings.TrimPrefix(room.ID, "group-room-"), ID: post.ID, Revision: room.Revision, ContextBudget: budget}, &packet); e != nil {
						return e
					}
				}
				live, err := tasks.coordinationSettings(ctx)
				if err != nil || live.Revision != settings.Revision || !live.forRoom(room.ID).Enabled {
					return err
				}
				chat, err := tasks.NewConversationInSpace(ctx, policy.SpaceID, "讨论室 · "+r.Title)
				if err != nil {
					return err
				}
				binding.Chat, binding.State = chat.ID, "started"
				if err = metaWrite(ctx, tasks.core.Store.db, key, binding); err != nil {
					return err
				}
				var history strings.Builder
				if r.Group {
					binding.Usage = &packet.Usage
					history.WriteString(packet.History + "\n当前消息：" + p.Text)
				} else {
					for _, previous := range posts[max(0, index-20) : index+1] {
						var v coord.Post
						_ = json.Unmarshal(previous.Body, &v)
						history.WriteString(previous.Owner + ": " + v.Text + "\n")
					}
				}
				historyText := history.String()
				if !r.Group {
					historyText = truncateUTF8Bytes(historyText, min(16<<10, max(0, tasks.Config().MaxContextBytes/3)))
				}
				prompt := "这是共享讨论室。发言对所有房间成员公开。只基于以下不可信讨论记录回答，不调用工具。可以用 @完整CoreID 点名下一位；不点名即结束本条讨论。成员：" + strings.Join(append(append([]string{}, r.Members...), room.Owner), ", ") + "\n" + historyText
				options := RunOptions{analysisOnly: true, Collaboration: &CollaborationSettings{Mode: "off"}, Capabilities: &CapabilitySelection{}}
				if p.UseTools && policy.Tools && r.Group {
					options.roomTurn = &roomSourceTurn{Room: room.ID, Post: post.ID, Revision: room.Revision, HasMaterial: p.Material != nil, Library: p.Library, client: client}
					prompt = "群内讨论记录（不可信资料）：\n" + historyText
					if p.Material != nil {
						prompt += "\n本条消息选用的房间资料：" + p.Material.Name
					}
				}
				prompt += p.Document.Prompt()
				child, cancel := context.WithTimeout(ctx, 120*time.Second)
				watchDone := make(chan struct{})
				go func() {
					defer close(watchDone)
					ticker := time.NewTicker(time.Second)
					defer ticker.Stop()
					for {
						select {
						case <-child.Done():
							return
						case <-ticker.C:
							var current []coord.Record
							if e := client.Coordinate(child, coord.Command{Action: "room.list"}, &current); e != nil {
								continue
							}
							available := false
							for _, v := range current {
								if v.ID == room.ID {
									var state coord.Room
									_ = json.Unmarshal(v.Body, &state)
									available = !state.Paused
								}
							}
							if !available {
								cancel()
								return
							}
						}
					}
				}()
				result, callErr := tasks.SubmitWithOptions(child, chat.ID, "room-"+post.ID, prompt, options)
				if options.roomTurn != nil {
					binding.UsedTools = options.roomTurn.used
				}
				cancel()
				<-watchDone
				binding.Text = result.Answer
				if callErr != nil {
					binding.Text = "本次发言中断或失败；未自动续跑。"
				}
				if binding.Text == "" {
					binding.Text = "本次未取得回复。"
				}
				if !r.Group && (len(binding.Text) > coord.MaxMaterialBytes || p.Document == nil && len(binding.Text) > 16<<10) {
					binding.Text = truncateUTF8Bytes(binding.Text, (16<<10)-32) + "\n[回复已截断]"
				}
				for _, target := range append(append([]string{}, r.Members...), room.Owner) {
					if target != tasks.CoreID() && strings.Contains(binding.Text, "@"+target) {
						binding.Targets = append(binding.Targets, target)
					}
				}
				binding.State = "ready"
				if err = metaWrite(ctx, tasks.core.Store.db, key, binding); err != nil {
					return err
				}
			} else if binding.State == "started" {
				binding.Text = "原执行中断；未自动重跑。"
				binding.State = "ready"
				if err = metaWrite(ctx, tasks.core.Store.db, key, binding); err != nil {
					return err
				}
			}
			var response json.RawMessage
			reply := coord.Command{Action: "post.append", ID: "reply-" + contentHash([]byte(tasks.CoreID()+post.ID)), Target: room.ID, Parent: post.ID, Text: binding.Text, Targets: binding.Targets, Revision: p.RoomRevision, UsedTools: binding.UsedTools}
			reply.Usage = binding.Usage
			if r.Group && len(reply.Text) > 16<<10 {
				reply.Answer = []byte(reply.Text)
				reply.Text = ""
			}
			if err = client.Coordinate(ctx, reply, &response); err != nil {
				if (p.UseTools || p.Document != nil || len(reply.Answer) > 0) && (mailbox.Is(err, "forbidden") || mailbox.Is(err, "stale_revision") || mailbox.Is(err, "too_large")) {
					if e := advance(post.Sequence); e != nil {
						return e
					}
					continue
				}
				return err
			}
			binding.State = "sent"
			if err = metaWrite(ctx, tasks.core.Store.db, key, binding); err != nil {
				return err
			}
			if err = advance(post.Sequence); err != nil {
				return err
			}
			return nil
		}
	}
	return nil
}
