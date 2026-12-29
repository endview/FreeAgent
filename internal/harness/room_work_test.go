package harness

import (
	"errors"
	"testing"
)

func TestRoomWorkToolBoundary(t *testing.T) {
	w := &roomWorkClient{}
	w.seat.Options.SearchOff = true
	defs := []ToolDefinition{{Name: "control_propose"}, {Name: "command_run"}, {Name: "file_read"}, {Name: "mcp_tool"}, {Name: "skill_load"}, {Name: "web_search"}, {Name: "reply_expression"}}
	w.filter(defs)
	for _, d := range defs {
		response, e := w.parseReply(`{"tool":"` + d.Name + `","arguments":{}}`)
		if d.Name == "file_read" || d.Name == "command_run" {
			if e != nil || len(response.ToolCalls) != 1 || response.ToolCalls[0].Name != d.Name {
				t.Fatal(d.Name, e)
			}
		} else if !errors.Is(e, ErrPermissionDenied) {
			t.Fatal("unexpected grant", d.Name)
		}
	}
	if r, e := w.parseReply(`example: {"tool":"command_run","arguments":{}}`); e != nil || len(r.ToolCalls) != 0 {
		t.Fatal("parsed example")
	}
	w.q.Skills = []string{"review"}
	w.q.MCP = []string{"docs"}
	w.filter(defs)
	if !w.allowed("mcp_tool") || !w.allowed("skill_load") {
		t.Fatal("selected capabilities missing")
	}
	w.filter(nil)
	if w.allowed("file_read") {
		t.Fatal("revoked tool")
	}
}
