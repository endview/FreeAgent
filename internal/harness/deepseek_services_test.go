package harness

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"io"
	"net/http"
	"strings"
	"testing"
)

type dsStub func(*http.Request) (*http.Response, error)

func (s dsStub) RoundTrip(r *http.Request) (*http.Response, error) { return s(r) }
func TestDeepSeekApplicationServices(t *testing.T) {
	const synthetic = "not-a-live-credential"
	deleted, uploads, queries := 0, 0, 0
	var bad bool
	d := deepSeekService{key: ResolvedKey{secret: synthetic}, client: &http.Client{Transport: dsStub(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.deepseek.com" || r.URL.Scheme != "https" || r.Header.Get("Authorization") != "Bearer "+synthetic {
			t.Fatal("incorrect service origin or authorization")
		}
		respond := func(status int, text string) (*http.Response, error) {
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(text)), Header: make(http.Header)}, nil
		}
		switch r.URL.Path {
		case "/files":
			if r.FormValue("purpose") != "rich_layout_recognition" || r.FormValue("expires_after[seconds]") != "3600" {
				t.Fatal("unbounded file")
			}
			uploads++
			return respond(200, `{"id":"file-api-example"}`)
		case "/files/file-api-example":
			if r.Method != "DELETE" {
				t.Fatal("expected cleanup")
			}
			deleted++
			return respond(200, `{"deleted":true}`)
		case "/chat/completions":
			b, _ := io.ReadAll(r.Body)
			if !bytes.Contains(b, []byte("file-api-example")) {
				t.Fatal("missing file")
			}
			if bad {
				return respond(429, synthetic)
			}
			return respond(200, `{"choices":[{"message":{"content":"report"}}]}`)
		case "/v1/tools/ocr":
			if r.FormValue("purpose") != "text_recognition" {
				t.Fatal("wrong OCR mode")
			}
			return respond(200, `{"pages":[{"index":0,"text":"hello","finish_reason":"length"}]}`)
		case "/v1/tools/asr":
			if r.FormValue("purpose") != "" {
				t.Fatal("unexpected ASR option")
			}
			return respond(200, `{"text":"voice"}`)
		case "/v1/tools/tts":
			return respond(200, "RIFF1234WAVEdata")
		case "/v1/tools/search":
			var q struct {
				Type  string
				Image *struct{ Base64 string }
			}
			if json.NewDecoder(r.Body).Decode(&q) != nil || (q.Type == "image_to_image") != (q.Image != nil) {
				t.Fatal("wrong search type")
			}
			queries++
			return respond(200, `{"results":[{"title":"example","url":"https://example.org","image":{"originurl":"https://example.org/a.jpg"}}]}`)
		case "/v1/tools/fetch":
			return respond(200, `{"content":"public-page"}`)
		}
		return respond(500, synthetic)
	})}}
	for _, v := range []struct{ action, name, data, text, want string }{
		{"document", "report.pdf", "%PDF", "", "report"}, {"asr", "audio.wav", "RIFF1234WAVE", "", "voice"}, {"ocr", "report.pdf", "%PDF", "", "hello"}, {"tts", "", "", "朗读", "WAVE"}, {"images", "", "", "test", "a.jpg"}, {"images", "image.png", "\x89PNG\r\n\x1a\n", "", "example.org"}, {"fetch", "", "", "https://1.1.1.1", "public-page"},
	} {
		out, err := d.run(t.Context(), DeepSeekInput{Action: v.action, Name: v.name, Data: []byte(v.data), Text: v.text})
		if err != nil || !strings.Contains(string(out), v.want) {
			t.Fatal(v.action, err)
		}
	}
	bad = true
	_, err := d.run(t.Context(), DeepSeekInput{Action: "document", Name: "report.pdf", Data: []byte("fixture")})
	if err == nil || strings.Contains(err.Error(), synthetic) || deleted != 2 || uploads != 2 || queries != 2 {
		t.Fatal("cleanup or secrecy incomplete")
	}
	if _, err = d.run(t.Context(), DeepSeekInput{Action: "fetch", Text: "http://127.0.0.1:5000"}); err == nil {
		t.Fatal("local destination")
	}
	for _, address := range []string{"https://api.deepseek.com.other", "https://api.deepseek.com:444", "https://api.deepseek.com/foo", "https://other@api.deepseek.com", "http://api.deepseek.com"} {
		if OfficialDeepSeekEndpoint(address) {
			t.Fatal("unexpected endpoint", address)
		}
	}
}
func TestDeepSeekToolDiscovery(t *testing.T) {
	w := responsesRequest{Model: "deepseek-flash"}
	for i := 0; i < 40; i++ {
		w.Tools = append(w.Tools, responsesTool{Type: "function", Name: fmt.Sprintf("tool_%02d", i), Description: strings.Repeat("extended description ", 15)})
	}
	full := len(mustJSON(w))
	web := w
	web.Tools = append(web.Tools, responsesTool{Type: "deepseek_web_search"})
	if prepareDeepSeekTools(&web, ModelRequest{}, "https://api.deepseek.com") != nil {
		t.Fatal("mixed native and tool search")
	}
	catalog := prepareDeepSeekTools(&w, ModelRequest{}, "https://api.deepseek.com")
	if len(catalog) != 40 || len(w.Tools) != 1 || len(mustJSON(w)) >= full {
		t.Fatal("tool discovery missing")
	}
	t.Logf("request bytes, full %d, deferred %d", full, len(mustJSON(w)))
	call := json.RawMessage(`{"type":"tool_search_call","execution":"client","arguments":{"query":"tool_37"},"call_id":"a"}`)
	out, ok, err := discoveredTools(ModelResponse{ProviderItems: []json.RawMessage{call}}, catalog)
	if err != nil || !ok || !bytes.Contains(out[0], []byte("tool_37")) || bytes.Contains(out[0], []byte("tool_36")) {
		t.Fatal("unexpected tool selection")
	}
}
func TestDeepSeekStreamingPCM(t *testing.T) {
	d := deepSeekService{key: ResolvedKey{secret: "fixture"}, client: &http.Client{Transport: dsStub(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		if !bytes.Contains(b, []byte(`"format":"pcm"`)) {
			t.Fatal("wrong format")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"audio/pcm"}}, Body: io.NopCloser(strings.NewReader(strings.Repeat("12", 16000)))}, nil
	})}}
	n, chunks := 0, 0
	_, err := d.run(t.Context(), DeepSeekInput{Action: "tts", Text: "test", StreamPCM: func(b []byte) error { n += len(b); chunks++; return nil }})
	if err != nil || n != 32000 || chunks < 2 {
		t.Fatal(n, chunks, err)
	}
}

func TestDSHGuard(t *testing.T) {
	c := MCPServerConfig{Command: "dsh.exe", Args: []string{"--profile", "cua-mcp"}}
	if !validDesktopProfile(c) || !isDesktopProfile("dsh", c) {
		t.Fatal("profile not found")
	}
	c.Env = map[string]string{"DSH_CUA_CONSENT": "allow"}
	if validDesktopProfile(c) {
		t.Fatal("unattended profile")
	}
	g := &dshConsent{}
	for _, active := range []bool{false, true} {
		g.active.Store(active)
		r, err := g.ask(t.Context(), &mcp.ElicitRequest{Params: &mcp.ElicitParams{Mode: "url", Message: "not a form"}})
		if err != nil || r.Action != "decline" {
			t.Fatal("untrusted request")
		}
	}
}
