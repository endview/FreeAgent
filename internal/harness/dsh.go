package harness

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Only the dedicated profile may request app-level permission. There must be
// an outstanding, local tool call. No passwords, URLs or arbitrary forms.
type dshConsent struct {
	active     atomic.Bool
	generation atomic.Uint64
}

func isDesktopProfile(name string, c MCPServerConfig) bool {
	if strings.EqualFold(name, "dsh_cua") {
		return true
	}
	for _, arg := range c.Args {
		if strings.Contains(strings.ToLower(arg), "cua-mcp") {
			return true
		}
	}
	return false
}
func validDesktopProfile(c MCPServerConfig) bool {
	if !strings.EqualFold(filepath.Base(c.Command), "dsh.exe") || len(c.Args) != 2 || c.Args[0] != "--profile" || c.Args[1] != "cua-mcp" || c.TrustReadOnlyHint || len(c.EnvFrom) > 0 {
		return false
	}
	for k, v := range c.Env {
		if strings.EqualFold(k, "DSH_CUA_CONSENT") && v != "elicit" {
			return false
		}
	}
	return true
}
func (g *dshConsent) ask(ctx context.Context, r *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
	generation := g.generation.Load()
	deny := &mcp.ElicitResult{Action: "decline"}
	if !g.active.Load() || r == nil || r.Params == nil || r.Params.Mode == "url" || r.Params.Message == "" || len(r.Params.Message) > 1024 || ctx.Err() != nil {
		return deny, nil
	}
	var schema struct {
		Type       string
		Properties map[string]struct{ Type string }
	}
	if json.Unmarshal(mustJSON(r.Params.RequestedSchema), &schema) != nil || schema.Type != "object" || len(schema.Properties) > 1 {
		return deny, nil
	}
	content := map[string]any{}
	for key, p := range schema.Properties {
		if p.Type != "boolean" || (key != "allow" && key != "approved" && key != "confirm") {
			return deny, nil
		}
		content[key] = true
	}
	if !confirmDesktopAccess(r.Params.Message) || !g.active.Load() || g.generation.Load() != generation || ctx.Err() != nil {
		return deny, nil
	}
	return &mcp.ElicitResult{Action: "accept", Content: content}, nil
}
