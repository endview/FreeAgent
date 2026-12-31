package harness

import "encoding/json"

// Channel requests can switch existing capabilities, never register a process,
// a workspace trust rule, a credential or a new API destination.
func adminSettingArgs(run Run, kind string, raw json.RawMessage) (json.RawMessage, error) {
	switch kind {
	case ControlSetSkillPolicy, ControlSetExtensionPolicy, ControlSetMCPPolicy:
		var a struct {
			ID      string `json:"id"`
			Enabled *bool  `json:"enabled"`
		}
		if decodeControlJSON(raw, &a) != nil || a.ID == "" || a.Enabled == nil {
			return nil, ErrPermissionDenied
		}
		return mustJSON(a), nil
	case ControlSetSpacePermission:
		var a struct {
			Mode    PermissionMode `json:"mode"`
			SpaceID string         `json:"space_id"`
		}
		if run.Permission == nil || decodeControlJSON(raw, &a) != nil || a.Mode == "" || a.SpaceID != "" && a.SpaceID != run.Permission.SpaceID {
			return nil, ErrPermissionDenied
		}
		a.SpaceID = run.Permission.SpaceID
		return mustJSON(a), nil
	case ControlSetSearchPolicy:
		if !oneSettingArg(raw, "mode") {
			return nil, ErrPermissionDenied
		}
	}
	return raw, nil
}
