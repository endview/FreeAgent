package chatui

import (
	"bytes"
	"errors"
	"io/fs"
	"net/http"
	"strings"

	"github.com/endview/freeagent/internal/harness"
	"github.com/endview/freeagent/internal/publicweb"
)

// ConfigureWebUI is called once, before the service starts accepting clients.
// An empty mode preserves pre-existing installs and desktop launch bridges.
func (s *Server) ConfigureWebUI(mode string) error {
	switch mode {
	case "":
		return nil
	case "off":
		s.webDisabled = true
		return nil
	case "on":
	default:
		return errors.New("invalid WebUI mode")
	}
	policy := func() harness.PublicWebConfig {
		c := s.tasks.Config().PublicWeb.Effective()
		c.Enabled = true
		c.Origin = s.origin
		return c
	}
	auth, err := publicweb.NewAuth(s.ctx, s.tasks.DataDir(), policy, s.tasks)
	if err != nil {
		return err
	}
	s.webLogin = &PublicServer{local: s, auth: auth, origin: s.origin}
	return nil
}

// Called only after the numeric loopback Host and Origin checks. Never
// synthesize a trusted proxy context, or accept a cookie from another port.
func (s *Server) browserRequest(w http.ResponseWriter, r *http.Request) bool {
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		if s.webDisabled {
			http.NotFound(w, r)
			return true
		}
		if s.webLogin == nil || r.URL.Path != "/" || (r.Method != "GET" && r.Method != "HEAD") {
			return false
		}
		raw, err := fs.ReadFile(Assets(), "index.html")
		if err != nil {
			http.NotFound(w, r)
			return true
		}
		raw = bytes.Replace(raw, []byte("<head>"), []byte(`<head><meta name="freeagent-webui" content="password">`), 1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.Method == "GET" {
			_, _ = w.Write(raw)
		}
		return true
	}
	if r.Header.Get("X-FreeAgent-WebUI") != "1" {
		return false
	}
	if s.webLogin == nil || r.Header.Get("X-FreeAgent-Key") != "" || r.Header.Get("X-FreeAgent-Attach") != "" {
		http.NotFound(w, r)
		return true
	}
	c := s.tasks.Config().PublicWeb.Effective()
	s.webLogin.serveSession(w, r, c, "127.0.0.1", "http://"+r.Host, true)
	return true
}

const webSession = "X-FreeAgent-Web-Session"
const webChallenge = "X-FreeAgent-Web-Challenge"
