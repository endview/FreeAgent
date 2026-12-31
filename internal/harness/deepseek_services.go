package harness

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/endview/freeagent/internal/webaccess"
)

type DeepSeekInput struct {
	expectedProfile string
	StreamPCM       func([]byte) error
	Model           string
	Action          string
	Name            string
	Data            []byte
	Text            string
}
type deepSeekService struct {
	client *http.Client
	key    ResolvedKey
}

var errDSResponse = errors.New("DeepSeek 未返回有效结果，请核对后再试")

func (d deepSeekService) call(ctx context.Context, verb, path, mime string, data []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, verb, "https://api.deepseek.com"+path, bytes.NewReader(data))
	if err != nil {
		return nil, errDSResponse
	}
	req.Header.Set("Authorization", "Bearer "+d.key.secret)
	req.Header.Set("Content-Type", mime)
	res, err := d.client.Do(req)
	if err != nil {
		return nil, errDSResponse
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		switch res.StatusCode {
		case 401, 403:
			return nil, errors.New("DeepSeek 凭据失效或无权访问此服务")
		case 402:
			return nil, errors.New("DeepSeek 余额不足")
		case 429:
			return nil, errors.New("DeepSeek 限流，请稍后再试")
		default:
			return nil, fmt.Errorf("DeepSeek 请求未完成（HTTP %d）", res.StatusCode)
		}
	}
	const limit = 24 << 20
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(b) > limit || d.key.secret != "" && bytes.Contains(b, []byte(d.key.secret)) {
		return nil, errDSResponse
	}
	return b, nil
}
func (d deepSeekService) upload(ctx context.Context, path, purpose string, in DeepSeekInput) ([]byte, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if purpose != "" {
		if err := w.WriteField("purpose", purpose); err != nil {
			return nil, err
		}
	}
	if path == "/files" {
		if err := w.WriteField("expires_after[anchor]", "created_at"); err != nil {
			return nil, err
		}
		if err := w.WriteField("expires_after[seconds]", "3600"); err != nil {
			return nil, err
		}
	}
	f, err := w.CreateFormFile("file", "input"+strings.ToLower(filepath.Ext(in.Name)))
	if err != nil {
		return nil, err
	}
	if _, err = f.Write(in.Data); err != nil {
		return nil, err
	}
	if err = w.Close(); err != nil {
		return nil, err
	}
	return d.call(ctx, "POST", path, w.FormDataContentType(), buf.Bytes())
}
func (d deepSeekService) post(ctx context.Context, path string, data any) ([]byte, error) {
	return d.call(ctx, "POST", path, "application/json", mustJSON(data))
}

var dsFileID = regexp.MustCompile("^[A-Za-z0-9_-]{1,160}$")

func (d deepSeekService) document(ctx context.Context, in DeepSeekInput) (out []byte, err error) {
	raw, err := d.upload(ctx, "/files", "rich_layout_recognition", in)
	if err != nil {
		return nil, err
	}
	var file struct{ ID string }
	if json.Unmarshal(raw, &file) != nil || !dsFileID.MatchString(file.ID) {
		return nil, errDSResponse
	}
	defer func() {
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if _, e := d.call(clean, "DELETE", "/files/"+file.ID, "application/json", nil); e != nil {
			note := "未确认删除远端文件，上传时已请求 1 小时后过期。"
			if err != nil {
				err = fmt.Errorf("%w；%s", err, note)
			} else {
				out = append(out, []byte("\n"+note)...)
			}
		}
	}()
	body := map[string]any{"model": "deepseek-flash", "stream": false, "messages": []any{map[string]any{"role": "user", "content": []any{map[string]any{"type": "file", "file": map[string]string{"file_id": file.ID}}, map[string]string{"type": "text", "text": in.Text}}}}}
	raw, err = d.post(ctx, "/chat/completions", body)
	if err != nil {
		return nil, err
	}
	var answer struct {
		Choices []struct{ Message struct{ Content string } }
	}
	if json.Unmarshal(raw, &answer) != nil || len(answer.Choices) == 0 || answer.Choices[0].Message.Content == "" {
		return nil, errDSResponse
	}
	return []byte(answer.Choices[0].Message.Content), nil
}

func (d deepSeekService) run(ctx context.Context, in DeepSeekInput) ([]byte, error) {
	in.Text = strings.TrimSpace(in.Text)
	if len(in.Data) > 16<<20 || len(in.Text) > 60000 || utf8.RuneCountInString(in.Text) > 10000 {
		return nil, errors.New("输入超过限制")
	}
	if len(in.Data) > 0 && !regexp.MustCompile("^[.][a-zA-Z0-9]{1,6}$").MatchString(filepath.Ext(in.Name)) {
		return nil, ErrAttachment
	}
	switch in.Action {
	case "document", "asr", "ocr":
		if len(in.Data) == 0 {
			return nil, ErrAttachment
		}
		if in.Action == "document" {
			if in.Text == "" {
				in.Text = "概括文档要点，并说明关键图表的含义。"
			}
			return d.document(ctx, in)
		}
		purpose := "text_recognition"
		if in.Action == "asr" {
			if len(in.Data) > 8<<20 || !bytes.HasPrefix(in.Data, []byte("RIFF")) && !bytes.HasPrefix(in.Data, []byte("OggS")) {
				return nil, errors.New("需要 8 MiB 以内的 PCM WAV 或 Ogg Opus 音频")
			}
			purpose = ""
		}
		raw, err := d.upload(ctx, "/v1/tools/"+in.Action, purpose, in)
		if err != nil {
			return nil, err
		}
		var result struct {
			Text  string
			Pages []struct {
				Index  int
				Text   string
				Finish string `json:"finish_reason"`
			}
		}
		if json.Unmarshal(raw, &result) != nil {
			return nil, errDSResponse
		}
		var b strings.Builder
		b.WriteString(result.Text)
		for _, page := range result.Pages {
			fmt.Fprintf(&b, "第 %d 页\n%s\n", page.Index+1, page.Text)
			if page.Finish == "length" {
				b.WriteString("（该页识别不完整）\n")
			}
		}
		if b.Len() == 0 {
			return nil, errDSResponse
		}
		return []byte(b.String()), nil
	case "tts":
		if in.StreamPCM != nil && in.Text != "" {
			return nil, d.speak(ctx, in.Text, in.StreamPCM)
		}
		if in.Text == "" {
			return nil, errors.New("请选择要朗读的文字")
		}
		b, err := d.post(ctx, "/v1/tools/tts", map[string]string{"text": in.Text, "format": "wav"})
		if err != nil {
			return nil, err
		}
		if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
			return nil, errDSResponse
		}
		return b, nil
	case "fetch":
		u, err := webaccess.PublicURL(in.Text)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
		if err != nil || len(ips) == 0 {
			return nil, webaccess.ErrDestinationDenied
		}
		for _, ip := range ips {
			if !webaccess.PublicAddress(ip) {
				return nil, webaccess.ErrDestinationDenied
			}
		}
		raw, err := d.post(ctx, "/v1/tools/fetch", map[string]string{"url": u.String()})
		if err != nil {
			return nil, err
		}
		var page struct{ Title, Content string }
		if json.Unmarshal(raw, &page) != nil || page.Content == "" {
			return nil, errDSResponse
		}
		return []byte(page.Title + "\n" + u.String() + "\n" + page.Content), nil
	case "images":
		args := map[string]any{"type": "text_to_image", "count": 5}
		if in.Text != "" {
			args["query"] = in.Text
		}
		if len(in.Data) > 0 {
			if !strings.HasPrefix(http.DetectContentType(in.Data), "image/") {
				return nil, ErrAttachment
			}
			args["type"] = "image_to_image"
			args["image"] = map[string]string{"base64": base64.StdEncoding.EncodeToString(in.Data)}
		} else if in.Text == "" {
			return nil, errors.New("请输入搜图关键词或选择一张图片")
		}
		raw, err := d.post(ctx, "/v1/tools/search", args)
		if err != nil {
			return nil, err
		}
		var answer struct {
			Results []struct {
				Title, URL string
				Image      struct{ OriginURL string }
			}
		}
		if json.Unmarshal(raw, &answer) != nil || answer.Results == nil {
			return nil, errDSResponse
		}
		var b strings.Builder
		for _, r := range answer.Results {
			if _, err := webaccess.PublicURL(r.URL); err != nil {
				continue
			}
			fmt.Fprintf(&b, "%s\n来源：%s\n", r.Title, r.URL)
			if _, err := webaccess.PublicURL(r.Image.OriginURL); err == nil {
				fmt.Fprintf(&b, "原图：%s\n", r.Image.OriginURL)
			}
		}
		if b.Len() == 0 {
			return []byte("没有找到匹配图片。"), nil
		}
		return []byte(b.String()), nil
	}
	return nil, ErrPermissionDenied
}

func (d deepSeekService) speak(ctx context.Context, text string, emit func([]byte) error) error {
	raw := mustJSON(map[string]string{"text": text, "format": "pcm"})
	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.deepseek.com/v1/tools/tts", bytes.NewReader(raw))
	if err != nil {
		return errDSResponse
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+d.key.secret)
	res, err := d.client.Do(req)
	if err != nil {
		return errDSResponse
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "audio/") && !strings.HasPrefix(res.Header.Get("Content-Type"), "application/octet-stream") {
		return fmt.Errorf("语音合成失败（HTTP %d）", res.StatusCode)
	}
	buf := make([]byte, 16384)
	total := 0
	for {
		n, err := res.Body.Read(buf)
		if n > 0 {
			total += n
			if total > 86400000 {
				return errDSResponse
			}
			if e := emit(buf[:n]); e != nil {
				return e
			}
		}
		if err == io.EOF && total > 0 && total%2 == 0 {
			return nil
		}
		if err != nil {
			return errDSResponse
		}
	}
}

// This is a static configuration projection, not a successful paid probe.
func (c Config) DeepSeekStatus(model ModelConfig) map[string]string {
	out := map[string]string{"ocr": "待使用", "voice": "待使用", "files": "需 Flash", "vision": "未声明", "web": "联网已关闭", "desktop": "仅本机授权"}
	if model.Model == "deepseek-flash" {
		out["files"] = "上传前确认"
	}
	if model.Capabilities.Vision.Enabled {
		out["vision"] = "已配置"
	}
	if c.WebSearch != nil && c.WebSearch.Mode != "off" && c.Tools.Network {
		out["web"] = "已配置"
	}
	if !c.ProviderEnabled(model) {
		for k := range out {
			out[k] = "凭据已停用"
		}
	}
	return out
}

func (t *TaskService) DeepSeekService(ctx context.Context, in DeepSeekInput) ([]byte, error) {
	c := t.Config()
	if in.Model == "" {
		in.Model = c.DefaultModel
	}
	model, ok := c.Models[in.Model]
	if !ok || in.Action == "asr" && in.expectedProfile != "" && model.Key != in.expectedProfile || model.Provider != "openai-compatible" || model.Key == "" || !c.Providers[model.Key] || t.Keys() == nil {
		return nil, ErrPermissionDenied
	}
	if in.Action == "document" && model.Model != "deepseek-flash" {
		return nil, errors.New("图文问答需要选择 deepseek-flash")
	}
	if in.Action == "images" || in.Action == "fetch" {
		if !c.Tools.Network || c.WebSearch == nil || c.WebSearch.Mode == "off" {
			return nil, errors.New("请先核对联网搜索权限")
		}
	}
	key, err := t.Keys().Resolve(model.Key)
	if err != nil || key.Protocol != KeyProtocolOpenAICompatible || !OfficialDeepSeekEndpoint(key.BaseURL) || key.ProfileID != model.Key {
		return nil, ErrPermissionDenied
	}
	client := &http.Client{Timeout: 190 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return (deepSeekService{client: client, key: key}).run(ctx, in)
}
