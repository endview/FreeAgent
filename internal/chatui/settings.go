package chatui

import (
	"errors"
	"net/http"
	"time"

	"github.com/endview/freeagent/internal/harness"
	"github.com/endview/freeagent/internal/webaccess"
	"github.com/endview/freeagent/internal/winlaunch"
)

type settingsPatch struct {
	ExpectedRevision  string            `json:"expected_revision"`
	ExpectedRevisions map[string]uint64 `json:"expected_revisions,omitempty"`
}

type settingsFilePatch struct {
	settingsPatch
	Scope              harness.FileScope `json:"scope"`
	AllowedRoots       []string          `json:"allowed_roots"`
	GlobalBlockedPaths []string          `json:"global_blocked_paths"`
}

type settingsToolsPatch struct {
	settingsPatch
	File                  *bool     `json:"file"`
	CommandRun            *bool     `json:"command_run"`
	Network               *bool     `json:"network"`
	Memory                *bool     `json:"memory"`
	NetworkAllowedOrigins *[]string `json:"network_allowed_origins"`
}

type settingsCommandPatch struct {
	settingsPatch
	Enabled            *bool                        `json:"enabled"`
	Execution          harness.CommandExecutionMode `json:"execution"`
	Rules              []harness.CommandRule        `json:"rules"`
	AllowedExecutables []string                     `json:"allowed_executables"`
	TimeoutSeconds     int                          `json:"timeout_seconds"`
	MaxOutputBytes     int                          `json:"max_output_bytes"`
	InheritEnvironment *bool                        `json:"inherit_environment"`
	Services           *harness.ServicePolicy       `json:"services"`
}

func (server *Server) settingsAPI(writer http.ResponseWriter, request *http.Request) bool {
	path := request.URL.Path
	switch {
	case path == "/api/settings/foreground":
		if _, remote := publicRequestFrom(request.Context()); remote || !server.isInteractiveAttachRequest(request) {
			server.writeError(writer, 403, "local_only", "并发设置仅限本机管理入口。")
			return true
		}
		if request.Method == http.MethodGet {
			server.writeJSON(writer, 200, server.tasks.ForegroundLimits())
			return true
		}
		if request.Method != http.MethodPatch {
			server.writeError(writer, 405, "method", "仅支持读取或修改设置。")
			return true
		}
		var body harness.ForegroundLimits
		if !server.readBody(writer, request, &body) {
			return true
		}
		limits, err := server.tasks.SaveForegroundLimits(request.Context(), body)
		if err != nil {
			server.fail(writer, err)
			return true
		}
		server.wakeQueues()
		server.notify(harness.EventRefresh, "", "")
		server.writeJSON(writer, 200, limits)
		return true
	case path == "/api/settings/web-search/test" && request.Method == http.MethodPost:
		var body struct {
			Connection string `json:"connection"`
		}
		if !server.readBody(writer, request, &body) {
			return true
		}
		config := server.tasks.Config().WebSearch
		if config == nil {
			server.writeError(writer, 400, "input", "请先保存搜索连接。")
			return true
		}
		connection, ok := config.Connections[body.Connection]
		if !ok {
			server.writeError(writer, 400, "input", "搜索连接不存在，请先保存。")
			return true
		}
		key, err := server.tasks.Keys().Resolve(connection.Key)
		if err != nil {
			server.fail(writer, err)
			return true
		}
		if key.Protocol != harness.KeyProtocolSearch && !(connection.Provider == "deepseek" && key.Protocol == harness.KeyProtocolOpenAICompatible) {
			server.writeError(writer, 400, "input", "搜索连接的 Key 协议不匹配。")
			return true
		}
		probe, err := harness.ProbeSearchConnection(request.Context(), *config, connection, key)
		if err != nil {
			category := "network"
			var failure *webaccess.HTTPError
			if errors.As(err, &failure) {
				category = "unexpected"
				if failure.Status == 401 || failure.Status == 403 {
					category = "auth"
				}
				if failure.Status == 429 {
					category = "rate_limited"
				}
			}
			server.writeError(writer, 502, category, err.Error())
			return true
		}
		// A probe does not mutate the protected Key/config files outside the
		// control boundary. Its result is returned to the initiating client.
		server.writeJSON(writer, 200, map[string]any{"provider": probe.Provider, "retrieved_at": probe.At, "result_count": len(probe.Results)})
	case path == "/api/settings/web-search" && request.Method == http.MethodGet:
		server.writeSearchSettings(writer, request)
	case path == "/api/settings/web-search" && request.Method == http.MethodPatch:
		var body struct {
			settingsPatch
			Config webaccess.Config `json:"config"`
		}
		if !server.readBody(writer, request, &body) {
			return true
		}
		if _, err := server.applyDirectControl(request.Context(), body.ExpectedRevision, "", harness.ControlSetSearchPolicy, body.Config, body.ExpectedRevisions); err != nil {
			if validation := body.Config.Validate(); validation != nil {
				server.writeError(writer, http.StatusBadRequest, "input", validation.Error())
				return true
			}
			server.runtimePolicyFailure(writer, err)
			return true
		}
		server.writeSearchSettings(writer, request)
	case path == "/api/settings/delivery" && request.Method == http.MethodGet:
		config, revisions, err := server.settingsSnapshot()
		if err != nil {
			server.fail(writer, err)
			return true
		}
		server.writeJSON(writer, 200, struct {
			harness.DeliveryConfig
			NextSlots         map[string]time.Time `json:"next_slots,omitempty"`
			ExpectedRevisions map[string]uint64    `json:"expected_revisions"`
		}{config.Delivery, harness.NextGenerationSlots(config, time.Now()), settingsRevision(revisions, "config.delivery")})
	case path == "/api/settings/database" && request.Method == http.MethodGet:
		status, err := server.tasks.DatabaseStatus(request.Context())
		if err != nil {
			server.writeError(writer, http.StatusServiceUnavailable, "database", "PostgreSQL 状态不可用；请检查本机数据库日志。")
		} else {
			server.writeJSON(writer, http.StatusOK, status)
		}
	case path == "/api/settings" && request.Method == http.MethodGet:
		server.writeSettings(writer, request)
	case path == "/api/settings/prompt" && request.Method == http.MethodGet:
		config, revisions, err := server.settingsSnapshot()
		if err != nil {
			server.fail(writer, err)
			return true
		}
		server.writeJSON(writer, http.StatusOK, map[string]any{"system_prompt": config.SystemPrompt, "instructions": config.Instructions, "expected_revisions": settingsRevision(revisions, "config.prompt"), "revision": server.tasks.RuntimePolicy().Generation})
	case path == "/api/settings/permissions" && request.Method == http.MethodPatch:
		server.patchSettingsPermissions(writer, request)
	case path == "/api/settings/file-access" && request.Method == http.MethodPatch:
		server.patchSettingsFileAccess(writer, request)
	case path == "/api/settings/tools" && request.Method == http.MethodPatch:
		server.patchSettingsTools(writer, request)
	case path == "/api/settings/command-run" && request.Method == http.MethodPatch:
		server.patchSettingsCommand(writer, request)
	case path == "/api/settings/context" && request.Method == http.MethodPatch:
		var body struct {
			settingsPatch
			ModelRetries         *int    `json:"model_retries"`
			MaxOutputTokens      *int    `json:"max_output_tokens"`
			MaxContextBytes      *int    `json:"max_context_bytes"`
			ContextByteLimitMode *string `json:"context_byte_limit_mode"`
			TaskSummaryBytes     *int    `json:"task_summary_bytes"`
			AutoCompactAt        *int    `json:"auto_compact_percent"`
			AutomaticCompaction  *bool   `json:"automatic_compaction"`
			SummaryTargetMode    *string `json:"summary_target_mode"`
		}
		if !server.readBody(writer, request, &body) {
			return true
		}
		if body.TaskSummaryBytes == nil && body.AutoCompactAt == nil && body.ModelRetries == nil && body.MaxOutputTokens == nil && body.MaxContextBytes == nil && body.ContextByteLimitMode == nil && body.AutomaticCompaction == nil && body.SummaryTargetMode == nil {
			server.writeError(writer, http.StatusBadRequest, "input", "task_summary_bytes is required (0 disables automatic compaction)")
			return true
		}
		args := map[string]any{}
		if body.AutomaticCompaction != nil {
			args["automatic_compaction"] = *body.AutomaticCompaction
		}
		if body.SummaryTargetMode != nil {
			args["summary_target_mode"] = *body.SummaryTargetMode
		}
		if body.MaxOutputTokens != nil {
			args["max_output_tokens"] = *body.MaxOutputTokens
		}
		if body.MaxContextBytes != nil {
			args["max_context_bytes"] = *body.MaxContextBytes
		}
		if body.ContextByteLimitMode != nil {
			args["context_byte_limit_mode"] = *body.ContextByteLimitMode
		}
		if body.ModelRetries != nil {
			args["model_retries"] = *body.ModelRetries
		}
		if body.TaskSummaryBytes != nil {
			args["task_summary_bytes"] = *body.TaskSummaryBytes
		}
		if body.AutoCompactAt != nil {
			args["auto_compact_percent"] = *body.AutoCompactAt
		}
		if _, err := server.applyDirectControl(request.Context(), body.ExpectedRevision, "", harness.ControlSetRuntimeLimits, args, body.ExpectedRevisions); err != nil {
			server.runtimePolicyFailure(writer, err)
			return true
		}
		server.writeSettings(writer, request)
	case path == "/api/runtime-tools" && request.Method == http.MethodGet:
		server.writeRuntimeTools(writer, request)
	default:
		return false
	}
	return true
}

func (server *Server) writeSearchSettings(writer http.ResponseWriter, request *http.Request) {
	config, revisions, err := server.settingsSnapshot()
	if err != nil {
		server.fail(writer, err)
		return
	}
	policy := webaccess.DefaultConfig()
	legacy := config.WebSearch == nil
	if !legacy {
		policy = *config.WebSearch
	}
	server.writeJSON(writer, http.StatusOK, map[string]any{
		"config": policy, "legacy": legacy, "providers": webaccess.Providers(),
		"network_enabled":    harness.EffectiveBuiltinTools(config).Network,
		"expected_revisions": settingsRevision(revisions, "config.web_search"),
		"revision":           server.tasks.RuntimePolicy().Generation,
	})
}

func (server *Server) settingsProjection(config harness.Config, revisions map[string]uint64) map[string]any {
	policy := server.tasks.RuntimePolicy()
	tools := harness.EffectiveBuiltinTools(config)
	scope := harness.EffectiveFileScope(config)
	command := config.Commands
	commandEnabled := tools.CommandRun && command.Enabled
	facts, _ := harness.DefaultRuntimeFacts(config)
	return map[string]any{
		"schema_version":     1,
		"revision":           policy.Generation,
		"expected_revisions": settingsRevision(revisions, "config.limits"),
		"recovery":           map[string]any{"model_retries": config.ModelRetries, "tool_verification_rounds": 2, "retry_may_charge": true},
		"context":            map[string]any{"context_byte_limit_mode": harness.ContextByteLimitMode(config), "automatic": harness.AutomaticCompactionEnabled(config), "summary_target_mode": harness.SummaryTargetMode(config), "task_summary_bytes": config.TaskSummaryBytes, "auto_compact_percent": config.AutoCompactAt, "max_output_tokens": config.MaxOutputTokens, "max_context_bytes": config.MaxContextBytes},
		"default_permission_mode": func() harness.PermissionMode {
			if config.Execution.PermissionMode == "" {
				return harness.PermissionAsk
			}
			return config.Execution.PermissionMode
		}(),
		"enabled_tools": map[string]bool{
			"file": tools.File, "command_run": commandEnabled, "network": tools.Network, "memory": tools.Memory,
		},
		"file_access": map[string]any{
			"scope": scope, "allowed_roots": config.ComputerRoots,
			"global_blocked_paths": config.Execution.BlockedPaths,
			"protected_paths":      server.tasks.ProtectedPaths(),
		},
		"command_run": map[string]any{
			"enabled": commandEnabled, "available": facts.Commands.Available,
			"status": facts.Commands.Status, "backend": facts.Commands.Backend, "execution": command.Execution,
			"sandbox_supported": winlaunch.SandboxSupported(),
			"sandbox_backend":   winlaunch.SandboxBackend(),
			"rules":             command.Rules, "allowed_executables": command.AllowedExecutables,
			"timeout_seconds": command.TimeoutSecs, "max_output_bytes": command.MaxOutput, "services": command.Services,
			"inherit_environment": command.InheritEnv,
		},
		"network": map[string]any{"enabled": tools.Network && config.HTTP.Enabled, "allowed_origins": config.HTTP.AllowedOrigins,
			"mode": config.Execution.NetworkPolicy.Mode, "allowed_domains": config.Execution.NetworkPolicy.AllowedDomains},
	}
}

func commandStatus(command harness.CommandConfig, enabled bool, permission ...harness.PermissionMode) string {
	if !enabled || !command.Enabled {
		return "disabled"
	}
	if command.Execution == "" || command.Execution == harness.CommandExecutionSandboxed {
		if !winlaunch.SandboxSupported() {
			return "unsupported"
		}
		return "ready"
	}
	if len(permission) != 0 && permission[0] != harness.PermissionFull {
		return "permission_denied"
	}
	return "ready"
}

func (server *Server) writeSettings(writer http.ResponseWriter, _ *http.Request) {
	config, revisions, err := server.settingsSnapshot()
	if err != nil {
		server.fail(writer, err)
		return
	}
	server.writeJSON(writer, http.StatusOK, server.settingsProjection(config, revisions))
}

func (server *Server) writeRuntimeTools(writer http.ResponseWriter, request *http.Request) {
	config := server.tasks.Config()
	policy := server.tasks.RuntimePolicy()
	definitions := policyDefinitions(policy, server.tasks)
	server.writeJSON(writer, http.StatusOK, map[string]any{
		"revision": policy.Generation, "enabled_tools": harness.EffectiveBuiltinTools(config),
		"definitions": definitions, "active_run_uses_previous_snapshot": server.hasActiveRun(),
	})
}

func policyDefinitions(policy harness.ToolPolicy, tasks *harness.TaskService) []map[string]any {
	_ = tasks
	return []map[string]any{
		{"tool": "file", "enabled": policy.EnabledTools.File, "status": boolStatus(policy.EnabledTools.File)},
		{"tool": "command_run", "enabled": policy.EnabledTools.CommandRun && policy.Commands.Enabled, "status": commandStatus(policy.Commands, policy.EnabledTools.CommandRun, policy.Profile.PermissionMode)},
		{"tool": "network", "enabled": policy.EnabledTools.Network, "status": boolStatus(policy.EnabledTools.Network)},
		{"tool": "memory", "enabled": policy.EnabledTools.Memory, "status": boolStatus(policy.EnabledTools.Memory)},
	}
}

func boolStatus(enabled bool) string {
	if enabled {
		return "ready"
	}
	return "disabled"
}

func (server *Server) hasActiveRun() bool {
	server.mu.Lock()
	defer server.mu.Unlock()
	return len(server.running) != 0
}

func (server *Server) patchSettingsPermissions(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		settingsPatch
		DefaultPermissionMode harness.PermissionMode `json:"default_permission_mode"`
		NetworkPolicy         harness.NetworkPolicy  `json:"network_policy"`
	}
	if !server.readBody(writer, request, &body) {
		return
	}
	current := server.tasks.Config()
	mode := body.DefaultPermissionMode
	if mode == "" {
		mode = current.Execution.PermissionMode
	}
	if err := mode.Validate(); err != nil {
		server.runtimePolicyFailure(writer, err)
		return
	}
	if _, err := server.applyDirectControl(request.Context(), body.ExpectedRevision, "", harness.ControlSetPermission, map[string]any{"mode": mode}); err != nil {
		server.runtimePolicyFailure(writer, err)
		return
	}
	if body.NetworkPolicy.Mode != "" {
		if _, err := server.applyDirectControl(request.Context(), "", "", harness.ControlSetNetwork, body.NetworkPolicy); err != nil {
			server.runtimePolicyFailure(writer, err)
			return
		}
	}
	server.writeSettings(writer, request)
}

func (server *Server) patchSettingsFileAccess(writer http.ResponseWriter, request *http.Request) {
	var body settingsFilePatch
	if !server.readBody(writer, request, &body) {
		return
	}
	scope := body.Scope
	if scope == "" {
		scope = harness.FileScopeWorkspace
	}
	if err := harness.ValidateFileAccessSettings(request.Context(), server.tasks.DataDir(), scope, body.AllowedRoots, body.GlobalBlockedPaths); err != nil {
		server.runtimePolicyFailure(writer, err)
		return
	}
	_, err := server.applyDirectControl(request.Context(), body.ExpectedRevision, "", harness.ControlSetFileScope, map[string]any{
		"scope": scope, "allowed_roots": body.AllowedRoots, "blocked_paths": body.GlobalBlockedPaths,
	})
	if err != nil {
		server.runtimePolicyFailure(writer, err)
		return
	}
	server.writeSettings(writer, request)
}

func (server *Server) patchSettingsTools(writer http.ResponseWriter, request *http.Request) {
	var body settingsToolsPatch
	if !server.readBody(writer, request, &body) {
		return
	}
	tools := harness.EffectiveBuiltinTools(server.tasks.Config())
	changes := []struct {
		name    string
		enabled *bool
	}{
		{"file", body.File}, {"command_run", body.CommandRun}, {"network", body.Network}, {"memory", body.Memory},
	}
	first := body.ExpectedRevision
	// An enabled HTTP policy must already have its origins when the network
	// switch is committed. Stage that part first, then apply the tool switch.
	if body.Network != nil && *body.Network && body.NetworkAllowedOrigins != nil {
		current := server.tasks.Config().HTTP
		current.AllowedOrigins = append([]string(nil), (*body.NetworkAllowedOrigins)...)
		current.Enabled = len(current.AllowedOrigins) > 0
		if _, err := server.applyDirectControl(request.Context(), first, "", harness.ControlSetHTTPPolicy, current); err != nil {
			server.runtimePolicyFailure(writer, err)
			return
		}
		first = ""
	}
	for _, change := range changes {
		if change.enabled == nil {
			continue
		}
		if change.name == "file" {
			tools.File = *change.enabled
		} else if change.name == "command_run" {
			tools.CommandRun = *change.enabled
		} else if change.name == "network" {
			tools.Network = *change.enabled
		} else {
			tools.Memory = *change.enabled
		}
		_, err := server.applyDirectControl(request.Context(), first, "", harness.ControlSetTool, map[string]any{"tool": change.name, "enabled": *change.enabled})
		if err != nil {
			server.runtimePolicyFailure(writer, err)
			return
		}
		first = ""
	}
	if body.NetworkAllowedOrigins != nil && !(body.Network != nil && *body.Network) {
		current := server.tasks.Config().HTTP
		current.AllowedOrigins = append([]string(nil), (*body.NetworkAllowedOrigins)...)
		if !tools.Network {
			current.AllowedOrigins = nil
		}
		if _, err := server.applyDirectControl(request.Context(), first, "", harness.ControlSetHTTPPolicy, current); err != nil {
			server.runtimePolicyFailure(writer, err)
			return
		}
	}
	server.writeSettings(writer, request)
}

func (server *Server) patchSettingsCommand(writer http.ResponseWriter, request *http.Request) {
	var body settingsCommandPatch
	if !server.readBody(writer, request, &body) {
		return
	}
	commands := server.tasks.Config().Commands
	if body.Services != nil {
		commands.Services = *body.Services
	}
	if body.Enabled != nil {
		commands.Enabled = *body.Enabled
	}
	if body.Execution != "" {
		commands.Execution = body.Execution
	}
	if body.Rules != nil {
		commands.Rules = append([]harness.CommandRule(nil), body.Rules...)
	}
	if body.AllowedExecutables != nil {
		commands.AllowedExecutables = append([]string(nil), body.AllowedExecutables...)
	}
	if body.TimeoutSeconds != 0 {
		commands.TimeoutSecs = body.TimeoutSeconds
	}
	if body.MaxOutputBytes != 0 {
		commands.MaxOutput = body.MaxOutputBytes
	}
	if body.InheritEnvironment != nil {
		commands.InheritEnv = *body.InheritEnvironment
	}
	_, err := server.applyDirectControl(request.Context(), body.ExpectedRevision, "", harness.ControlSetCommandPolicy, commands)
	if err != nil {
		server.runtimePolicyFailure(writer, err)
		return
	}
	server.writeSettings(writer, request)
}
