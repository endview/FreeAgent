package harness

import (
	"encoding/json"
	"strings"
)

func prepareDeepSeekTools(w *responsesRequest, r ModelRequest, base string) []responsesTool {
	if !OfficialDeepSeekEndpoint(base) || w.Model != "deepseek-flash" || r.DenyOperations || len(w.Tools) < 32 || r.Purpose != "" && r.Purpose != "chat" {
		return nil
	}
	for _, m := range r.Messages {
		if m.Role == "tool" || len(m.ToolCalls) != 0 {
			return nil
		}
	}
	keep := []responsesTool{}
	deferred := []responsesTool{}
	names := []string{}
	for _, tool := range w.Tools {
		if tool.Type != "function" {
			return nil
		}
		switch tool.Name {
		case "file_read", "file_search", controlReadTool, controlPlanTool, "web_search", "web_fetch":
			keep = append(keep, tool)
		default:
			deferred = append(deferred, tool)
			names = append(names, tool.Name)
		}
	}
	if len(deferred) < 16 {
		return nil
	}
	keep = append(keep, responsesTool{Type: "tool_search", Execution: "client", Description: "Find and load available tools by name or keyword. Available: " + strings.Join(names, ", "), Parameters: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}},"required":["query"]}`)})
	w.Tools = keep
	return deferred
}

func discoveredTools(r ModelResponse, catalog []responsesTool) ([]json.RawMessage, bool, error) {
	var outputs []json.RawMessage
	seen := map[string]bool{}
	for _, raw := range r.ProviderItems {
		var item struct {
			Type, Execution string
			CallID          string `json:"call_id"`
			Arguments       json.RawMessage
		}
		if json.Unmarshal(raw, &item) != nil || item.Type != "tool_search_call" {
			continue
		}
		var args struct{ Query string }
		if item.Execution != "client" || item.CallID == "" || seen[item.CallID] || len(outputs) >= 4 || len(r.ToolCalls) != 0 || json.Unmarshal(item.Arguments, &args) != nil || len(args.Query) > 512 || strings.TrimSpace(args.Query) == "" {
			return nil, false, &CallError{Certain: true, Category: "protocol", Message: "invalid or ambiguous tool discovery; no local tools dispatched"}
		}
		seen[item.CallID] = true
		matched := []responsesTool{}
		for _, t := range catalog {
			hay := strings.ToLower(t.Name + " " + t.Description)
			for _, term := range strings.Fields(strings.ToLower(args.Query)) {
				if strings.Contains(hay, term) {
					matched = append(matched, t)
					break
				}
			}
		}
		if len(matched) == 0 {
			matched = catalog
		}
		outputs = append(outputs, mustJSON(map[string]any{"type": "tool_search_output", "execution": "client", "call_id": item.CallID, "tools": matched}))
	}
	return outputs, len(outputs) > 0, nil
}
