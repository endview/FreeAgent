package roomcli

import (
	"context"
	"encoding/json"
	"os"
	"runtime"
	"strings"
)

// ACP permissions are not a sandbox. Bind only the agent and the system
// runtime; no shell, host home, workspace, service secrets or client tools.
func (p profile) antigravity(ctx context.Context, prompt string, text *string) error {
	if runtime.GOOS != "linux" {
		return ErrSandbox
	}
	return p.runSandbox(ctx, "/usr/bin/bwrap", prompt, text)
}

func (p profile) runSandbox(ctx context.Context, bwrap, prompt string, text *string) error {
	if st, e := os.Stat(bwrap); e != nil || !st.Mode().IsRegular() {
		return ErrSandbox
	}
	args := []string{"--die-with-parent", "--new-session", "--unshare-all", "--share-net", "--ro-bind", p.path, "/bin/agy", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--dir", "/work", "--chdir", "/work", "--setenv", "PATH", "/bin", "--setenv", "HOME", "/tmp", "--setenv", "TMPDIR", "/tmp", "--setenv", "GEMINI_HOME", "/tmp"}
	for _, path := range []string{"/lib", "/lib64", "/usr/lib", "/etc/ssl/certs", "/etc/resolv.conf", "/etc/hosts", "/etc/nsswitch.conf"} {
		args = append(args, "--ro-bind-try", path, path)
	}
	method := "gemini-api-key"
	if p.googleHome != "" {
		args = append(args, "--bind", p.googleHome, "/profile", "--setenv", "HOME", "/profile", "--setenv", "GEMINI_HOME", "/profile")
		// Reuse only an already authenticated profile. Never launch OAuth from a review.
		method = ""
	}
	args = append(args, "/bin/agy", "acp", "--disable-telemetry")
	if p.login {
		args = append(args, "--login")
	} else {
		args = append(args, "--process-per-session", "--sandbox")
	}
	p.path = bwrap
	return p.process(ctx, args, func(w *wire) error {
		if p.login {
			return p.google.loginPrompt(ctx, w)
		}
		var err error
		*text, err = w.acp(prompt, "/work", "antigravity", method)
		return err
	})
}

// Only the adapter chooses the executable, sandbox and expected agent.
func (w *wire) acp(prompt, cwd, agent, method string) (string, error) {
	var init struct {
		ProtocolVersion int
		AgentInfo       struct{ Name string }
		AuthMethods     []struct{ ID string }
	}
	if e := w.call(1, "initialize", object{"protocolVersion": 1, "clientCapabilities": object{}, "clientInfo": object{"name": "FreeAgent", "version": "1.0.0"}}, &init); e != nil {
		return "", e
	}
	if init.ProtocolVersion != 1 || agent == "" || !strings.Contains(strings.ToLower(init.AgentInfo.Name), agent) {
		return "", ErrUnsafe
	}
	if method != "" && len(init.AuthMethods) > 0 {
		allowed := false
		for _, m := range init.AuthMethods {
			if m.ID == method {
				allowed = true
				break
			}
		}
		if !allowed {
			return "", ErrLogin
		}
		var ack object
		if e := w.call(4, "authenticate", object{"methodId": method}, &ack); e != nil {
			return "", ErrLogin
		}
	}
	var session acpSession
	if e := w.call(2, "session/new", object{"cwd": cwd, "mcpServers": []any{}}, &session); e != nil {
		return "", e
	}
	if session.SessionID == "" {
		return "", ErrProtocol
	}
	if err := w.configureACP(session); err != nil {
		return "", err
	}
	if prompt == "" {
		return "", nil
	}
	if e := w.send(3, "session/prompt", object{"sessionId": session.SessionID, "prompt": []object{{"type": "text", "text": w.instructions() + "\n" + prompt}}}); e != nil {
		return "", e
	}
	w.onInterrupt(func() { _ = w.send(0, "session/cancel", object{"sessionId": session.SessionID}) })
	var b strings.Builder
	searchIDs := map[string]bool{}
	for {
		msg, e := w.read()
		if e != nil {
			return "", e
		}
		if msg.Method == "session/update" {
			var v struct {
				SessionID string
				Update    struct {
					SessionUpdate                         string
					ToolCallID, Kind, Title, Status, Name string
					Content                               struct{ Type, Text string }
				}
			}
			if json.Unmarshal(msg.Params, &v) != nil || v.SessionID != session.SessionID {
				return "", ErrProtocol
			}
			switch v.Update.SessionUpdate {
			case "tool_call", "tool_call_update":
				u := v.Update
				if w.options.Search == nil || u.ToolCallID == "" {
					return "", ErrUnsafe
				}
				if u.SessionUpdate == "tool_call" {
					if u.Kind != "search" || searchIDs[u.ToolCallID] {
						return "", ErrUnsafe
					}
					searchIDs[u.ToolCallID] = true
				}
				if !searchIDs[u.ToolCallID] || u.Kind != "" && u.Kind != "search" {
					return "", ErrUnsafe
				}
				name := strings.ToLower(strings.TrimSpace(u.Name))
				if name == "" && u.SessionUpdate == "tool_call" {
					name = strings.ToLower(strings.TrimSpace(u.Title))
				}
				switch name {
				case "search_web", "web_search", "web search", "search web", "google_search", "google search", "websearch":
				case "":
					if u.SessionUpdate == "tool_call" {
						return "", ErrUnsafe
					}
				default:
					return "", ErrUnsafe
				}
				if u.Status == "completed" {
					w.options.Search.Used = true
					delete(searchIDs, u.ToolCallID)
				}
				if u.Status == "failed" {
					delete(searchIDs, u.ToolCallID)
				}
			case "agent_message_chunk":
				if v.Update.Content.Type == "text" {
					if w.delta != nil {
						w.delta(v.Update.Content.Text)
					}
					b.WriteString(v.Update.Content.Text)
				}
			}
		} else if msg.Method == "" {
			var end struct{ StopReason string }
			if string(msg.ID) != "3" || json.Unmarshal(msg.Result, &end) != nil || end.StopReason != "end_turn" || b.Len() == 0 {
				return "", ErrProtocol
			}
			return b.String(), nil
		}
	}
}
