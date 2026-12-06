package harness

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/endview/freeagent/internal/channelwire"
	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/mailbox"
	"strings"
)

type coordinationBridge struct {
	Room           string        `json:"room"`
	RoomRevision   int64         `json:"room_revision"`
	Chat           string        `json:"chat"`
	Target         ChannelTarget `json:"target"`
	AccessRevision uint64        `json:"access_revision"`
	After          int64         `json:"after"`
	Hash           string        `json:"hash"`
}

func (tasks *TaskService) coordinationBridgeCommand(ctx context.Context, c coord.Command) (any, error) {
	chat, err := tasks.core.Store.GetConversation(ctx, c.ConversationID)
	if err != nil {
		return nil, err
	}
	space, err := tasks.core.Store.GetSpace(ctx, chat.SpaceID)
	if err != nil || space.Source != SpaceSourceTelegram {
		return nil, ErrPermissionDenied
	}
	target, ok := channelTarget(space)
	if !ok {
		return nil, ErrPermissionDenied
	}
	target, err = channelConversationTarget(ctx, tasks.core.Store.db, chat.ID, target)
	if err != nil {
		return nil, err
	}
	key := "coordination/bridge/" + chat.ID
	if c.Action == "bridge.unbind" {
		_, err = tasks.core.Store.db.ExecContext(ctx, `DELETE FROM fa.meta WHERE key=$1`, key)
		return map[string]bool{"unbound": err == nil}, err
	}
	client, err := tasks.mailboxClient(ctx)
	if err != nil {
		return nil, err
	}
	var rooms []coord.Record
	if err = client.Coordinate(ctx, coord.Command{Action: "room.list"}, &rooms); err != nil {
		return nil, err
	}
	var room coord.Record
	for _, candidate := range rooms {
		if candidate.ID == c.Target {
			room = candidate
		}
	}
	var audience coord.Room
	if room.ID == "" || room.Owner != tasks.CoreID() || json.Unmarshal(room.Body, &audience) != nil || audience.Group {
		return nil, ErrPermissionDenied
	}
	grant, err := tasks.telegramDeliveryGrant(ctx, target, "", true)
	if err != nil {
		return nil, err
	}
	v := coordinationBridge{Room: room.ID, RoomRevision: room.Revision, Chat: chat.ID, Target: target, AccessRevision: grant.Revision}
	v.Hash = contentHash(mustJSON(v))
	if c.Action == "bridge.preview" {
		return map[string]any{"binding": v, "warning": "绑定后，此房间后续发言对该群/话题公开；群内触发消息也会发送给所有房间成员。仅房间所有者 Core 可绑定。"}, nil
	}
	if c.Action != "bridge.bind" || c.Hash != v.Hash {
		return nil, ErrApprovalChanged
	}
	var posts []coord.Record
	if err = client.Coordinate(ctx, coord.Command{Action: "post.list", ID: room.ID}, &posts); err != nil {
		return nil, err
	}
	for _, p := range posts {
		v.After = max(v.After, p.Sequence)
	}
	return v, metaWrite(ctx, tasks.core.Store.db, key, v)
}

type bridgeInput struct {
	Command coord.Command `json:"command"`
	Sent    bool          `json:"sent"`
}

func (s *channelSession) coordinateInbound(ctx context.Context, e channelEvent, chat string) (bool, error) {
	if !s.tasks.coordinationActive() {
		return false, nil
	}
	var binding coordinationBridge
	err := metaRead(ctx, s.tasks.core.Store.db, "coordination/bridge/"+chat, &binding)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return true, err
	}
	client, err := s.tasks.mailboxClient(ctx)
	if err != nil {
		return true, err
	}
	var rooms []coord.Record
	if err = client.Coordinate(ctx, coord.Command{Action: "room.list"}, &rooms); err != nil {
		return true, err
	}
	var room coord.Room
	valid := false
	for _, record := range rooms {
		if record.ID == binding.Room && record.Revision == binding.RoomRevision {
			_ = json.Unmarshal(record.Body, &room)
			valid = !room.Paused
		}
	}
	if !valid {
		return true, ErrPermissionRevoked
	}
	targets := []string{}
	for _, id := range append(room.Members, s.tasks.CoreID()) {
		if strings.Contains(e.Text, "@"+id) {
			targets = append(targets, id)
		}
	}
	if len(targets) == 0 {
		targets = append(targets, room.Members...)
	}
	id := "channel-" + contentHash(mustJSON([]any{binding.Room, e.Target, e.Message}))
	input := bridgeInput{Command: coord.Command{Action: "post.append", ID: id, Target: binding.Room, Text: truncateUTF8Bytes(e.Name+": "+e.Text, 16<<10), Targets: targets}}
	key := "coordination/bridge-input/" + id
	var previous bridgeInput
	if err = metaRead(ctx, s.tasks.core.Store.db, key, &previous); err == nil {
		return true, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return true, err
	}
	if err = metaWrite(ctx, s.tasks.core.Store.db, key, input); err != nil {
		return true, err
	}
	var out json.RawMessage
	if err = client.Coordinate(ctx, input.Command, &out); err == nil {
		input.Sent = true
		err = metaWrite(ctx, s.tasks.core.Store.db, key, input)
	}
	return true, err
}
func (tasks *TaskService) syncCoordinationBridges(ctx context.Context, client *mailbox.Client) error {
	rows, err := tasks.core.Store.db.QueryContext(ctx, `SELECT value FROM fa.meta WHERE starts_with(key,'coordination/bridge-input/') AND NOT (document->>'sent')::boolean LIMIT 64`)
	if err != nil {
		return err
	}
	var pending []bridgeInput
	for rows.Next() {
		var raw string
		if err = rows.Scan(&raw); err != nil {
			rows.Close()
			return err
		}
		var input bridgeInput
		if json.Unmarshal([]byte(raw), &input) != nil {
			rows.Close()
			return ErrStoreFormat
		}
		pending = append(pending, input)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, input := range pending {
		var out json.RawMessage
		if err = client.Coordinate(ctx, input.Command, &out); err != nil {
			return err
		}
		input.Sent = true
		if err = metaWrite(ctx, tasks.core.Store.db, "coordination/bridge-input/"+input.Command.ID, input); err != nil {
			return err
		}
	}
	rows, err = tasks.core.Store.db.QueryContext(ctx, `SELECT value FROM fa.meta WHERE starts_with(key,'coordination/bridge/') LIMIT 64`)
	if err != nil {
		return err
	}
	var bindings []coordinationBridge
	for rows.Next() {
		var raw string
		if err = rows.Scan(&raw); err != nil {
			rows.Close()
			return err
		}
		var v coordinationBridge
		if json.Unmarshal([]byte(raw), &v) != nil {
			rows.Close()
			return ErrStoreFormat
		}
		bindings = append(bindings, v)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	if len(bindings) == 0 {
		return nil
	}
	var rooms []coord.Record
	if err = client.Coordinate(ctx, coord.Command{Action: "room.list"}, &rooms); err != nil {
		return err
	}
	for _, binding := range bindings {
		valid := false
		for _, r := range rooms {
			if r.ID == binding.Room && r.Owner == tasks.CoreID() && r.Revision == binding.RoomRevision {
				valid = true
			}
		}
		if !valid {
			continue
		}
		grant, e := tasks.telegramDeliveryGrant(ctx, binding.Target, "", true)
		if e != nil || grant.Revision != binding.AccessRevision {
			continue
		}
		bridge := tasks.core.Store.channelBridge.Load()
		if bridge == nil {
			continue
		}
		connection, ok := bridge.connectionFor(binding.Target)
		if !ok {
			continue
		}
		var posts []coord.Record
		if err = client.Coordinate(ctx, coord.Command{Action: "post.list", ID: binding.Room, After: binding.After}, &posts); err != nil {
			return err
		}
		tx, e := tasks.core.Store.db.BeginTx(ctx, nil)
		if e != nil {
			return e
		}
		for _, record := range posts {
			var p coord.Post
			_ = json.Unmarshal(record.Body, &p)
			binding.After = max(binding.After, record.Sequence)
			if p.Kind != "agent" {
				continue
			}
			group := contentHash([]byte("room/" + binding.Chat + "/" + record.ID))
			text := []rune("[" + record.Owner + "]\n" + p.Text)
			total := (len(text) + 2999) / 3000
			for i := 0; i < total; i++ {
				id := contentHash(mustJSON([]any{group, i}))
				op := channelwire.Operation{ID: id, Connection: connection.ID, Kind: "text", Target: channelwire.Target(binding.Target), Text: string(text[i*3000 : min((i+1)*3000, len(text))]), State: "pending", CreatedAt: nowText(), ConversationID: binding.Chat, Group: "room-" + group, Sequence: i + 1, Total: total, LocalOwner: true, AccessRevision: binding.AccessRevision, FormatVersion: bridge.capabilitiesFor(binding.Target).Format}
				if _, e = tx.ExecContext(ctx, `INSERT INTO fa.meta(key,value) VALUES($1,$2) ON CONFLICT DO NOTHING`, channelOperationPrefix+connection.ID+"/"+id, string(mustJSON(op))); e != nil {
					tx.Rollback()
					return e
				}
			}
		}
		if e = metaWrite(ctx, tx, "coordination/bridge/"+binding.Chat, binding); e != nil {
			tx.Rollback()
			return e
		}
		if e = tx.Commit(); e != nil {
			return e
		}
	}
	return nil
}
