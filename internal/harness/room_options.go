package harness

import (
	"context"
	"errors"
	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/roomcli"
	"strings"
)

var ErrRoomSearch = errors.New("room: search requires a search API and space network access")

func driverOptions(o coord.MemberOptions) roomcli.Options {
	return roomcli.Options{Model: o.Model, Effort: o.Effort, Mode: o.Mode, Fallback: o.Fallback, Budget: o.Budget, Tier: o.Tier}
}

func (t *TaskService) reviewSearch(ctx context.Context, j reviewJob, query string, execute bool) (string, error) {
	if len([]rune(query)) > 128 || strings.TrimSpace(query) == "" {
		return "", ErrRoomSearch
	}
	s, e := t.coordinationSettings(ctx)
	room := t.roomPolicy(s, "group-room-"+j.Group)
	if e != nil || room.SpaceID == "" || !room.Enabled {
		return "", ErrRoomSearch
	}
	p, e := t.SpacePermission(ctx, room.SpaceID)
	if e != nil {
		return "", ErrRoomSearch
	}
	core := t.core.runCopy()
	p.Mode = core.Config.effectiveSpaceMode(p.Mode)
	if j.Public {
		if j.Entrance != LocalPassword && !core.currentPublicPolicy().Enabled {
			return "", ErrRoomSearch
		}
		p.Mode = lowerPermission(p.Mode, lowerPermission(j.Limit, core.entryCeiling(j.Entrance)))
	}
	if p.Mode == PermissionNone || core.toolManager == nil {
		return "", ErrRoomSearch
	}
	core.permission = &p
	core.bindCurrentToolView()
	if core.toolView == nil {
		return "", ErrRoomSearch
	}
	call := ToolCall{ID: newID(), Name: "web_search", Arguments: mustJSON(map[string]any{"query": query, "count": 5})}
	prepared, e := core.toolView.Prepare(ctx, call)
	if e != nil || prepared.Effect != EffectRead || prepared.Execute == nil || core.needsApproval(prepared) {
		return "", ErrRoomSearch
	}
	if !execute {
		return "", nil
	}
	result, e := prepared.Execute(ctx)
	if e != nil || result.IsError || result.Content == "" {
		return "", ErrRoomSearch
	}
	return truncateUTF8Bytes(result.Content, 8192), nil
}
