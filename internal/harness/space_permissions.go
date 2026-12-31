package harness

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var ErrPermissionDenied = errors.New("harness: operation is not allowed by the space and requester permissions")
var ErrPermissionRevoked = errors.New("harness: Run permission was reduced; start a new request with the current permission")

func permissionRank(mode PermissionMode) int {
	switch mode {
	case PermissionNone:
		return 0
	case PermissionAsk:
		return 1
	case PermissionWorkspace:
		return 2
	case PermissionFull:
		return 3
	default:
		return -1
	}
}

func lowerPermission(a, b PermissionMode) PermissionMode {
	if permissionRank(a) < 0 || permissionRank(b) < 0 {
		return PermissionNone
	}
	if permissionRank(a) < permissionRank(b) {
		return a
	}
	return b
}

func (store *Store) spacePermission(ctx context.Context, spaceID string) (PermissionSelection, error) {
	if _, err := store.GetSpace(ctx, spaceID); err != nil {
		return PermissionSelection{}, err
	}
	selection := PermissionSelection{SpaceID: spaceID, Source: "space", Mode: PermissionNone}
	var raw string
	err := store.db.QueryRowContext(ctx, `SELECT value FROM fa.meta WHERE key=$1`, "space/permission/"+spaceID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return selection, nil
	}
	if err != nil {
		return PermissionSelection{}, err
	}
	if json.Unmarshal([]byte(raw), &selection) != nil || selection.validateSpaceSelection() != nil ||
		selection.Source != "space" || selection.SpaceID != spaceID {
		return PermissionSelection{}, ErrStoreFormat
	}
	return selection, nil
}

func (tasks *TaskService) SpacePermission(ctx context.Context, spaceID string) (PermissionSelection, error) {
	if tasks == nil || tasks.core == nil || tasks.core.Store == nil {
		return PermissionSelection{}, ErrInvalidSpace
	}
	return tasks.core.Store.spacePermission(ctx, spaceID)
}

func (tasks *TaskService) SetSpacePermission(ctx context.Context, spaceID string, mode PermissionMode, confirmed bool) error {
	if err := mode.Validate(); err != nil && mode != PermissionInherit {
		return err
	}
	previous, err := tasks.SpacePermission(ctx, spaceID)
	if err != nil {
		return err
	}
	if mode.grantsFull() && previous.Mode != mode && !confirmed {
		return ErrFullAccessConfirmation
	}
	previous.Mode = mode
	raw, err := json.Marshal(previous)
	if err != nil {
		return err
	}
	return tasks.persistSpacePermission(ctx, spaceID, raw)
}

func (tasks *TaskService) persistSpacePermission(ctx context.Context, spaceID string, raw []byte) error {
	before, err := tasks.SpacePermission(ctx, spaceID)
	if err != nil {
		return err
	}
	var next PermissionSelection
	if json.Unmarshal(raw, &next) != nil || next.validateSpaceSelection() != nil || next.SpaceID != spaceID || next.Source != "space" {
		return ErrInvalidSpace
	}
	if next.OwnerPrivate {
		space, err := tasks.core.Store.GetSpace(ctx, spaceID)
		if err != nil || space.ChatKind != "private" {
			return ErrPermissionDenied
		}
	}
	if _, err := tasks.core.Store.db.ExecContext(ctx, `INSERT INTO fa.meta(key,value) VALUES($1,$2) ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
		"space/permission/"+spaceID, string(raw)); err != nil {
		return err
	}
	config := tasks.core.currentConfig()
	if permissionRank(config.effectiveSpaceMode(next.Mode)) < permissionRank(config.effectiveSpaceMode(before.Mode)) {
		return tasks.stopPermissionCommands(ctx, spaceID, "")
	}
	return nil
}

type PersonPermission struct {
	ID          string         `json:"id"`
	DisplayName string         `json:"display_name"`
	Mode        PermissionMode `json:"mode"`
	UpdatedAt   string         `json:"updated_at"`
}

func validPersonID(id string) bool {
	return len(id) > 0 && len(id) <= 512 && !strings.ContainsAny(id, "\x00\r\n") &&
		(strings.HasPrefix(id, "telegram:user:") || strings.HasPrefix(id, "lark:") || strings.HasPrefix(id, "qq:") || strings.HasPrefix(id, "weixin:"))
}

func (tasks *TaskService) PersonPermission(ctx context.Context, id string) (PersonPermission, error) {
	if !validPersonID(id) {
		return PersonPermission{}, ErrPermissionDenied
	}
	result := PersonPermission{ID: id, Mode: PermissionNone}
	var raw string
	err := tasks.core.Store.db.QueryRowContext(ctx, `SELECT value FROM fa.meta WHERE key=$1`, "person/"+id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	if err != nil {
		return PersonPermission{}, err
	}
	if json.Unmarshal([]byte(raw), &result) != nil || result.ID != id || result.Mode.Validate() != nil {
		return PersonPermission{}, ErrStoreFormat
	}
	return result, nil
}

func (tasks *TaskService) SetPersonPermission(ctx context.Context, id, displayName string, mode PermissionMode, confirmed bool) error {
	if !validPersonID(id) || len([]rune(displayName)) > 128 || hasControl(displayName) {
		return ErrPermissionDenied
	}
	if err := mode.Validate(); err != nil {
		return err
	}
	previous, err := tasks.PersonPermission(ctx, id)
	if err != nil {
		return err
	}
	if mode == PermissionFull && previous.Mode != PermissionFull && !confirmed {
		return ErrFullAccessConfirmation
	}
	next := PersonPermission{ID: id, DisplayName: displayName, Mode: mode, UpdatedAt: nowText()}
	_, err = tasks.core.Store.db.ExecContext(ctx, `INSERT INTO fa.meta(key,value) VALUES($1,$2) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, "person/"+id, string(mustJSON(next)))
	if err == nil && permissionRank(mode) < permissionRank(previous.Mode) {
		return tasks.stopPermissionCommands(ctx, "", id)
	}
	return err
}

// resolveRequestPermission is only called with a platform-verified sender.
// Local control operations deliberately do not invent a platform identity.
func (service *Service) resolveRequestPermission(ctx context.Context, chat, personID, entry string) error {
	if err := service.resolvePermission(ctx, chat, "", false); err != nil {
		return err
	}
	person := PersonPermission{Mode: PermissionNone}
	if personID != "" {
		var err error
		person, err = NewTaskService(service).PersonPermission(ctx, personID)
		if err != nil {
			return err
		}
	}
	service.permission.PersonID, service.permission.Entry = personID, entry
	service.permission.PersonLimit = person.Mode
	service.permission.Mode = lowerPermission(service.permission.Mode, person.Mode)
	return nil
}

func (service *Service) checkCurrentPermission(ctx context.Context, run Run) error {
	if err := NewTaskService(service).checkChannelRun(ctx, run); err != nil {
		return err
	}
	selected := service.permission
	if selected == nil || selected.SpaceID == "" {
		return nil
	}
	if run.ConversationID != "" {
		chat, err := service.Store.GetConversation(ctx, run.ConversationID)
		if err != nil {
			return err
		}
		if chat.SpaceID != selected.SpaceID {
			return ErrPermissionRevoked
		}
	}
	space, err := service.Store.spacePermission(ctx, selected.SpaceID)
	if err != nil {
		return err
	}
	if selected.OwnerPrivate && !space.OwnerPrivate {
		return ErrPermissionRevoked
	}
	c := service.currentConfig()
	if service.liveConfig != nil {
		c = service.liveConfig()
	}
	current := c.effectiveSpaceMode(space.Mode)
	if selected.RemoteLimit != "" {
		current = lowerPermission(current, lowerPermission(selected.RemoteLimit, service.entryCeiling(selected.Entrance)))
	}
	if entry, remote := PublicEntryFrom(ctx); remote {
		current = lowerPermission(current, service.entryCeiling(entry.Entrance))
	} else if service.remoteEntry != nil {
		current = lowerPermission(current, service.entryCeiling(service.remoteEntry.Entrance))
	}
	if selected.PersonID != "" {
		person, err := NewTaskService(service).PersonPermission(ctx, selected.PersonID)
		if err != nil {
			return err
		}
		current = lowerPermission(current, person.Mode)
	}
	if permissionRank(current) < permissionRank(selected.Mode) {
		return ErrPermissionRevoked
	}
	return nil
}

func (tasks *TaskService) stopPermissionCommands(ctx context.Context, spaceID, personID string) error {
	if tasks.core.commands == nil {
		return nil
	}
	commands, err := tasks.Commands(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, command := range commands {
		if command.State != "running" && command.State != "stopping" {
			continue
		}
		run, err := tasks.core.Store.GetRun(ctx, command.RunID)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		snapshot, err := decodeRunSnapshot(run.ConfigJSON)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		p := snapshot.Permission
		if p != nil && (spaceID != "" && p.SpaceID == spaceID || personID != "" && p.PersonID == personID) {
			_, err := tasks.core.commands.stop(ctx, command.ID, "permission_revoked")
			if err != nil {
				errs = append(errs, fmt.Errorf("command %s: %w", command.ID, err))
			}
		}
	}
	return errors.Join(errs...)
}

func (service *Service) operationsDenied() bool {
	return service != nil && (service.analysisOnly || service.permission != nil && service.permission.Mode == PermissionNone)
}

func (store *Store) resolveSpaceSource(ctx context.Context, p *PermissionSelection) error {
	space, err := store.GetSpace(ctx, p.SpaceID)
	if err != nil {
		return err
	}
	if err := validateSpaceSource(space.Source, space.ChatKind, space.ExternalChat); err != nil {
		return err
	}
	p.spaceSource = space.Source
	return nil
}

// Restored snapshots carry permission limits, not a trusted current audience.
// Resolve a missing source without replacing the actor's frozen grants.
func (service *Service) restoreSpaceSource(ctx context.Context, chat string) error {
	p := service.permission
	if p == nil || p.spaceSource != "" {
		return nil
	}
	conversation, err := service.Store.GetConversation(ctx, chat)
	if err != nil {
		return err
	}
	if p.SpaceID != "" && p.SpaceID != conversation.SpaceID {
		return ErrPermissionRevoked
	}
	resolved := *p
	resolved.SpaceID = conversation.SpaceID
	if err := service.Store.resolveSpaceSource(ctx, &resolved); err != nil {
		return err
	}
	// Keep serialized snapshot fields unchanged for exact continuation checks.
	resolved.SpaceID = p.SpaceID
	service.permission = &resolved
	return nil
}

func (service *Service) spaceContext() bool {
	if service == nil || service.permission == nil {
		return false
	}
	p := service.permission
	// Unresolved space selections must not acquire a wider audience.
	return service.channel != nil || p.spaceSource != SpaceSourceLocal && (p.spaceSource != "" || p.SpaceID != "")
}

func (service *Service) scopedHistory() bool {
	return service.operationsDenied() || service.spaceContext() && !service.permission.OwnerPrivate
}

// Reading the current project's history does not confer Core-wide management.
func (service *Service) restrictedManagement() bool {
	if service == nil {
		return true
	}
	p := service.permission
	return service.operationsDenied() || p != nil && !p.OwnerPrivate &&
		(service.channel != nil || p.SpaceID != "" && p.SpaceID != LocalSpaceID)
}

func publicMessages(messages []Message) []Message {
	result := make([]Message, 0, len(messages))
	for _, item := range messages {
		if item.Role != "user" && item.Role != "assistant" {
			continue
		}
		if item.Content == "" {
			continue
		}
		item.ModelMessage = ModelMessage{Role: item.Role, Content: item.Content, Channel: item.Channel, Public: item.Public, Attachments: item.Attachments}
		result = append(result, item)
	}
	return result
}

type deniedTools struct{}

func (deniedTools) Definitions() []ToolDefinition { return nil }
func (deniedTools) Prepare(context.Context, ToolCall) (PreparedTool, error) {
	return PreparedTool{}, ErrPermissionDenied
}
