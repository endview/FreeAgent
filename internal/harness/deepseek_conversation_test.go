package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/endview/freeagent/internal/webaccess"
)

func TestDeepSeekChatMedia(t *testing.T) {
	for _, protocol := range []string{"chat", "responses"} {
		t.Run(protocol, func(t *testing.T) {
			ctx := t.Context()
			root := t.TempDir()
			keys := NewKeyStore(filepath.Join(root, "keys.json"))
			k, err := keys.Add(KeyInput{Name: "chat fixture", Protocol: KeyProtocolOpenAICompatible, BaseURL: "https://api.deepseek.com", Source: KeySourceSaved, Secret: []byte("offline-test-credential")})
			if err != nil {
				t.Fatal(err)
			}
			key, err := keys.Resolve(k.ID)
			if err != nil {
				t.Fatal(err)
			}
			m := ModelConfig{Provider: "openai-compatible", Key: k.ID, Model: "deepseek-flash", Capabilities: ModelCapabilities{Protocol: protocol, Streaming: "none"}}
			if protocol == "responses" {
				m.Capabilities.Vision = VisionCapabilities{Enabled: true, PNG: true, JPEG: true, MaxImageBytes: 1 << 20, MaxImages: 3, MaxSide: 4096, MaxRequestBytes: 4 << 20}
			}
			var requests []string
			var uploads, deletes, transcripts int
			client := &http.Client{Transport: dsStub(func(req *http.Request) (*http.Response, error) {
				if req.URL.Host != "api.deepseek.com" {
					t.Fatal("unexpected destination")
				}
				var body string
				switch req.URL.Path {
				case "/files":
					uploads++
					if req.FormValue("purpose") != "rich_layout_recognition" || req.FormValue("expires_after[seconds]") != "3600" {
						t.Fatal("wrong document policy")
					}
					body = `{"id":"file-api-mock"}`
				case "/files/file-api-mock":
					if req.Method != "DELETE" {
						t.Fatal(req.Method)
					}
					deletes++
					body = `{"deleted":true}`
				case "/v1/tools/ocr":
					if protocol != "chat" || req.FormValue("purpose") != "text_recognition" {
						t.Fatal("unexpected ocr")
					}
					body = `{"pages":[{"index":0,"text":"fixture OCR"}]}`
				case "/v1/tools/asr":
					transcripts++
					body = `{"text":"fixture transcription"}`
				case "/responses", "/chat/completions":
					payload, err := io.ReadAll(req.Body)
					if err != nil {
						t.Fatal(err)
					}
					requests = append(requests, string(payload))
					if protocol == "chat" {
						body = `{"id":"chat","model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":"fixture answer"},"finish_reason":"stop"}]}`
					} else {
						body = `{"id":"answer","model":"deepseek-flash","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"fixture answer"}]}]}`
					}
				default:
					t.Fatalf("unexpected request: %s", req.URL.Path)
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			var adapter ModelClient
			if protocol == "chat" {
				adapter, err = NewOpenAICompatibleClient(m, key, client)
			} else {
				adapter, err = NewResponsesClient(m, key, client)
			}
			if err != nil {
				t.Fatal(err)
			}
			data, work := filepath.Join(root, "data"), filepath.Join(root, "workspace")
			if err = os.Mkdir(work, 0700); err != nil {
				t.Fatal(err)
			}
			if err = InitStore(ctx, data); err != nil {
				t.Fatal(err)
			}
			config := DefaultConfig(work)
			config.DefaultModel = "chat-model"
			config.Models = map[string]ModelConfig{"chat-model": m}
			config.Providers = map[string]bool{k.ID: true}
			if err = WriteConfig(data, config); err != nil {
				t.Fatal(err)
			}
			tasks, closeAll, err := OpenTasks(ctx, data, Adapters{Keys: keys, Model: adapter})
			if err != nil {
				t.Fatal(err)
			}
			defer closeAll()
			chat, err := tasks.NewConversation(ctx, "file discussion")
			if err != nil {
				t.Fatal(err)
			}
			pdf := "%PDF-1.7 sample"
			if _, err = tasks.UploadAttachment(ctx, chat.ID, "file.pdf", strings.NewReader(pdf)); err == nil {
				t.Fatal("ordinary uploader opted in")
			}
			upload, err := tasks.DeepSeekUpload(ctx, "chat-model")
			if err != nil {
				t.Fatal(err)
			}
			file, err := tasks.UploadAttachment(upload, chat.ID, "file.pdf", strings.NewReader(pdf))
			if err != nil || file.InputModel != "chat-model" {
				t.Fatal("document", err)
			}
			audio, err := tasks.UploadAttachment(upload, chat.ID, "speech.ogg", strings.NewReader("OggS0000OpusHead"))
			if err != nil || audio.MIME != "audio/ogg" {
				t.Fatal("voice", err)
			}
			if uploads+transcripts != 0 {
				t.Fatal("preview sent media")
			}
			picture, err := tasks.UploadAttachment(upload, chat.ID, "screenshot.png", bytes.NewReader(testPNG(t)))
			if err != nil {
				t.Fatal(err)
			}
			opt := RunOptions{Attachments: []string{file.ID, audio.ID, picture.ID}}
			for range 2 {
				result, e := tasks.SubmitWithOptions(ctx, chat.ID, "one", "compare with voice", opt)
				if e != nil || result.Run.Status != "completed" {
					t.Fatal("submit", e, result.Run.Status, result.Run.StopReason)
				}
			}
			if _, err = tasks.Submit(ctx, chat.ID, "two", "follow up"); err != nil {
				t.Fatal(err)
			}
			if len(requests) != 2 || uploads != 1 || deletes != 1 || transcripts != 1 {
				t.Fatal("unexpected request counts", len(requests), uploads, deletes, transcripts)
			}
			if !strings.Contains(requests[0], "file-api-mock") || !strings.Contains(requests[0], "fixture transcription") || !strings.Contains(requests[0], "compare with voice") {
				t.Fatal("attachments did not reach original question")
			}
			want := "fixture OCR"
			if protocol == "responses" {
				want = "data:image/png;base64,"
			}
			if !strings.Contains(requests[0], want) {
				t.Fatal("image input missing", protocol)
			}
			if strings.Contains(requests[1], "file-api-mock") || strings.Contains(requests[1], "fixture transcription") || !strings.Contains(requests[1], "fixture answer") {
				t.Fatal("missing history or repeated media")
			}
		})
	}
}

func TestDeepSeekChatScope(t *testing.T) {
	c := DefaultConfig(t.TempDir())
	search := webaccess.DefaultConfig()
	search.Mode = "auto"
	c.WebSearch = &search
	c.Tools.Network = true
	c.Providers = map[string]bool{"fixture": true}
	binding := ModelBinding{ID: "flash", BaseURL: "https://api.deepseek.com", Config: ModelConfig{Key: "fixture", Model: "deepseek-flash", Provider: "openai-compatible"}}
	s := &Service{Config: c, permission: &PermissionSelection{Mode: PermissionAsk}, bindings: []ModelBinding{binding}, Keys: NewKeyStore(filepath.Join(t.TempDir(), "keys.json")), inputAttachments: []AttachmentRef{{Source: "upload", Name: "sample.png", MIME: "image/png"}}}
	base := deniedTools{}
	tools := s.deepSeekChat(base, "run")
	defs := tools.Definitions()
	if len(defs) != 1 || defs[0].Name != deepSeekImageSearch || !json.Valid(defs[0].InputSchema) {
		t.Fatal("search not offered")
	}
	prepare := func(raw string) (PreparedTool, error) {
		return tools.Prepare(t.Context(), ToolCall{Name: deepSeekImageSearch, Arguments: json.RawMessage(raw)})
	}
	text, err := prepare(`{"query":"public photos"}`)
	if err != nil || s.needsApproval(text) {
		t.Fatal("text search", err)
	}
	image, err := prepare(`{"attachment":1}`)
	if err != nil || !s.needsApproval(image) || !strings.Contains(image.Preview, "sample.png") {
		t.Fatal("reverse search lacks confirmation", err)
	}
	for _, raw := range []string{`{"attachment":2}`, `{"attachment":0}`, `{"file":"/tmp/file"}`} {
		if _, err := prepare(raw); err == nil {
			t.Fatal("accepted unrelated attachment")
		}
	}
	s.capabilities = &CapabilitySelection{Search: "off"}
	if len(s.deepSeekChat(base, "run").Definitions()) != 0 {
		t.Fatal("ignored conversation setting")
	}
	s.capabilities = nil
	s.bindings[0].BaseURL = "https://example.org"
	if len(s.deepSeekChat(base, "run").Definitions()) != 0 {
		t.Fatal("other provider")
	}
	search.Mode = "off"
	if _, err := prepare(`{"query":"test"}`); !errors.Is(err, ErrPermissionDenied) {
		t.Fatal("ignored search revocation")
	}
	var requests int
	req := ModelRequest{Messages: []ModelMessage{{Role: "user", mediaInputs: []DeepSeekInput{{Action: "document", Data: []byte("do not send")}}}}}
	_, err = prepareDeepSeekInputs(context.Background(), &req, "https://other.example", "deepseek-flash", ResolvedKey{}, &http.Client{Transport: dsStub(func(*http.Request) (*http.Response, error) { requests++; return nil, ErrPermissionDenied })})
	if !errors.Is(err, ErrModelCapability) || requests != 0 || bytes.Contains(mustJSON(req), []byte("do not send")) {
		t.Fatal("unsafe attachment path")
	}
}
