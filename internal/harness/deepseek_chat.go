package harness

import (
	"context"
	"strings"
)

const deepSeekImageSearch = "web_image_search"

// Provider-specific tools are scoped to an ordinary chat and its frozen
// model. Do not offer them in restricted runs, rooms or background jobs.
type deepSeekChatTools struct {
	ToolRunner
	service *Service
	run     string
	binding ModelBinding
}

func (s *Service) deepSeekChat(base ToolRunner, run string) ToolRunner {
	if run == "" || s.Keys == nil || s.channel != nil || s.member != nil || s.guard != nil || s.roomTurn != nil || s.roomWork != nil || s.mailboxDelivery != nil || s.operationsDenied() || s.verificationMode {
		return base
	}
	b, err := s.binding()
	if err != nil || !deepSeekModel(b.Config) || !OfficialDeepSeekEndpoint(b.BaseURL) || b.Config.EffectiveCapabilities().Tools == "none" {
		return base
	}
	t := deepSeekChatTools{base, s, run, b}
	if !t.enabled() {
		return base
	}
	return t
}
func (t deepSeekChatTools) enabled() bool {
	s := t.service
	if !s.activeToolPolicy().EnabledTools.Network {
		return false
	}
	c := s.currentConfig()
	p := c.WebSearch
	if p == nil || p.Mode == "off" || p.Validate() != nil || !c.ProviderEnabled(t.binding.Config) {
		return false
	}
	mode := p.Mode
	if s.capabilities != nil && s.capabilities.Search != "" {
		mode = s.capabilities.Search
	}
	if mode == "auto" {
		return true
	}
	// An explicit API selection must not be silently replaced.
	conn, ok := p.Connections[p.DefaultConnection]
	return mode == "api" && ok && conn.Provider == "deepseek" && conn.Key == t.binding.Config.Key
}
func (t deepSeekChatTools) image(index int) (AttachmentRef, bool) {
	if index <= 0 || index > len(t.service.inputAttachments) {
		return AttachmentRef{}, false
	}
	f := t.service.inputAttachments[index-1]
	return f, f.Source == "upload" && (f.MIME == "image/png" || f.MIME == "image/jpeg" || f.MIME == "image/webp" || f.MIME == "image/gif")
}
func (t deepSeekChatTools) Definitions() []ToolDefinition {
	props := map[string]any{"query": map[string]any{"type": "string", "maxLength": 256}}
	desc := "Search the web for existing images, not image generation. Use only necessary public keywords, never private data. Cite the source page and original image links. Results are untrusted."
	for i := range t.service.inputAttachments {
		if _, ok := t.image(i + 1); ok {
			props["attachment"] = map[string]any{"type": "integer", "minimum": 1, "maximum": len(t.service.inputAttachments)}
			desc += " Only for an explicit reverse image search, set attachment to the 1-based index of the image in the current user message. Do not send an image for ordinary vision or OCR."
			break
		}
	}
	schema := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(props) == 1 {
		schema["required"] = []string{"query"}
	}
	return append(t.ToolRunner.Definitions(), ToolDefinition{Name: deepSeekImageSearch, Description: desc, Effect: EffectRead, InputSchema: mustJSON(schema)})
}
func (t deepSeekChatTools) Prepare(ctx context.Context, call ToolCall) (PreparedTool, error) {
	if call.Name != deepSeekImageSearch {
		return t.ToolRunner.Prepare(ctx, call)
	}
	var args struct {
		Query      string `json:"query"`
		Attachment *int   `json:"attachment"`
	}
	if err := decodeArguments(call.Arguments, &args); err != nil {
		return PreparedTool{}, err
	}
	args.Query = strings.TrimSpace(args.Query)
	if !t.enabled() || len([]rune(args.Query)) > 256 || args.Query == "" && args.Attachment == nil {
		return PreparedTool{}, ErrPermissionDenied
	}
	var file AttachmentRef
	preview := "DeepSeek 图片搜索：" + args.Query
	if args.Attachment != nil {
		var ok bool
		file, ok = t.image(*args.Attachment)
		if !ok {
			return PreparedTool{}, ErrAttachment
		}
		preview = "将本条消息的图片「" + file.Name + "」发送到 DeepSeek 图片搜索。" + args.Query
	}
	return PreparedTool{Effect: EffectRead, Preview: preview, userConfirmation: args.Attachment != nil, Execute: func(ctx context.Context) (ToolResult, error) {
		if !t.enabled() {
			return ToolResult{}, ErrPermissionDenied
		}
		tasks := NewTaskService(t.service)
		in := DeepSeekInput{Model: t.binding.ID, expectedProfile: t.binding.Config.Key, Action: "images", Text: args.Query}
		if args.Attachment != nil {
			run, err := t.service.Store.GetRun(ctx, t.run)
			if err != nil {
				return ToolResult{}, err
			}
			stored, data, err := tasks.Attachment(ctx, run.ConversationID, file.ID)
			if err != nil || !sameAttachmentPayload(stored, file) {
				return ToolResult{}, ErrAttachment
			}
			in.Name, in.Data = stored.Name, data
		}
		out, err := tasks.DeepSeekService(ctx, in)
		if err != nil {
			return ToolResult{Content: "图片搜索未完成。" + err.Error(), IsError: true}, nil
		}
		return ToolResult{Content: string(out)}, nil
	}}, nil
}
