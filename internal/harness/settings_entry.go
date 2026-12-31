package harness

// SettingsEntryRules is the explicit, default-deny private chat policy for
// instance-level proposals. A direct candidate still needs a full diff check.
type SettingsEntryRule struct {
	TelegramPropose bool   `json:"telegram_private_propose"`
	TelegramDecide  string `json:"telegram_private_decide,omitempty"`
}

// Retain the original Telegram fields for compatibility. A card still
// requires the matching private identity, delivery and exact setting diff.
func (r SettingsEntryRule) PrivateChatDecision(source string) string {
	if !r.TelegramPropose {
		return ""
	}
	switch source {
	case SpaceSourceTelegram, SpaceSourceLark:
		if r.TelegramDecide != "" {
			return r.TelegramDecide
		}
	case "qq", "weixin":
		// No verifiable link to a particular preview in a plain reply.
	default:
		return ""
	}
	return "handoff"
}

func SettingsEntryRules(kind string) SettingsEntryRule {
	switch kind {
	case ControlSetForeground:
		return SettingsEntryRule{true, "task_concurrency"}
	case ControlSetRuntimeLimits:
		return SettingsEntryRule{true, "auto_compact_percent"}
	case ControlSetDefaultModel:
		return SettingsEntryRule{true, "same_saved_provider"}
	case ControlSetAttachmentPolicy, ControlSetAutoPolicy, ControlSetTool, ControlSetSpacePermission,
		ControlSetSkillPolicy, ControlSetExtensionPolicy, ControlSetMCPPolicy, ControlSetSearchPolicy:
		return SettingsEntryRule{TelegramPropose: true}
	default:
		return SettingsEntryRule{}
	}
}
