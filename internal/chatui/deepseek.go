package chatui

import (
	"github.com/endview/freeagent/internal/harness"
	"io"
	"net/http"
)

func (s *Server) deepSeekAction(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "POST" || !s.isInteractiveAttachRequest(r) || r.Header.Get("X-FreeAgent-DeepSeek") != "confirmed" {
		s.writeError(w, 403, "interaction_required", "需要本人确认")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 17<<20)
	if err := r.ParseMultipartForm(17 << 20); err != nil {
		s.writeError(w, 400, "invalid_input", "请检查文件大小，最大 16 MiB。")
		return
	}
	defer r.MultipartForm.RemoveAll()
	in := harness.DeepSeekInput{Action: r.PostForm.Get("action"), Model: r.PostForm.Get("model"), Text: r.PostForm.Get("text")}
	if file, head, err := r.FormFile("file"); err == nil {
		defer file.Close()
		in.Name = head.Filename
		in.Data, err = io.ReadAll(io.LimitReader(file, 16<<20+1))
		if err != nil || len(in.Data) > 16<<20 {
			s.writeError(w, 400, "invalid_input", "无法读取文件")
			return
		}
	}
	if in.Model == "" {
		s.writeError(w, 400, "bad_model", "请选择模型")
		return
	}
	streaming := r.Header.Get("X-FreeAgent-Audio") == "pcm" && in.Action == "tts"
	started := false
	if streaming {
		in.StreamPCM = func(chunk []byte) error {
			if !started {
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("X-Accel-Buffering", "no")
				started = true
			}
			if _, err := w.Write(chunk); err != nil {
				return err
			}
			return http.NewResponseController(w).Flush()
		}
	}
	b, err := s.tasks.DeepSeekService(r.Context(), in)
	if started {
		if err != nil {
			panic(http.ErrAbortHandler)
		}
		return
	}
	if err != nil {
		s.writeError(w, 400, "deepseek_unavailable", err.Error())
		return
	}
	if in.Action == "tts" {
		w.Header().Set("Content-Type", "audio/wav")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(b)
		return
	}
	s.writeJSON(w, 200, map[string]string{"text": string(b)})
}
