package harness

const LocalPassword = "local_password"
const NetworkPassword = "network"

// Only the password workspace uses this policy. Private Owner credentials
// and the network proxy cannot select this entry by setting request fields.
type LocalWebPolicy struct {
	Blocked       bool                 `json:"blocked"`
	MaxPermission PermissionMode       `json:"max_permission"`
	MaxSessions   int                  `json:"max_sessions"`
	IdleMinutes   int                  `json:"idle_minutes"`
	AbsoluteHours int                  `json:"absolute_hours"`
	Security      PublicSecurityPolicy `json:"security"`
}

func localWebFrom(p PublicWebConfig) *LocalWebPolicy {
	blocked := !p.Security.AllowsIP("127.0.0.1")
	p.Security.AllowlistEnabled, p.Security.DenylistEnabled = false, false
	p.Security.Allowlist, p.Security.Denylist = []string{}, []string{}
	return &LocalWebPolicy{blocked, p.MaxPermission, p.MaxSessions, p.IdleMinutes, p.AbsoluteHours, p.Security}
}

func (c Config) LocalWebPolicy() PublicWebConfig {
	local := c.LocalWeb
	if local == nil {
		local = localWebFrom(c.PublicWeb.Effective())
	}
	p := DefaultPublicWebConfig()
	p.MaxPermission, p.MaxSessions, p.IdleMinutes, p.AbsoluteHours = local.MaxPermission, local.MaxSessions, local.IdleMinutes, local.AbsoluteHours
	p.Security = local.Security
	if local.Blocked {
		p.Security.DenylistEnabled = true
		p.Security.Denylist = []string{"127.0.0.1"}
	}
	return p
}

func (s *Service) entryCeiling(entry string) PermissionMode {
	var c Config
	if s.liveConfig != nil {
		c = s.liveConfig()
	} else {
		c = s.currentConfig()
	}
	if entry == LocalPassword {
		return c.LocalWebPolicy().MaxPermission
	}
	if entry == NetworkPassword {
		return c.PublicWeb.Effective().MaxPermission
	}
	// Older snapshots and continuations spanning both entrances.
	return lowerPermission(c.PublicWeb.Effective().MaxPermission, c.LocalWebPolicy().MaxPermission)
}
