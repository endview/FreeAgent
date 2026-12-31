package harness

import (
	"context"
	"strings"
	"time"
)

type voiceRequest struct {
	chat, model, profile string
	event                channelEvent
	expires              time.Time
}

func (s *channelSession) voiceCommand(ctx context.Context, e channelEvent, space Space, words []string) error {
	if space.ChatKind != "private" || e.Kind != "private" || e.Person == "" {
		return s.plain(ctx, e, "仅支持本人私聊转写。")
	}
	if s.download == nil || (s.source != "telegram" && s.source != "lark") {
		return s.plain(ctx, e, "此渠道暂不支持音频转写，请在 Web 的 DeepSeek 工具里选择语音文件。")
	}
	if strings.HasPrefix(strings.ToLower(words[0]), "/voice") {
		if len(e.Media) != 1 || e.Media[0].Name != "voice.ogg" || e.Media[0].Bytes > 8<<20 {
			return s.plain(ctx, e, "仅支持 8 MiB 以内的语音。")
		}
		chat, err := s.tasks.ChannelConversation(ctx, e.Target)
		if err != nil {
			return err
		}
		model, err := s.tasks.SelectedModel(ctx, chat)
		if err != nil {
			return err
		}
		id := newID()[:12]
		s.mu.Lock()
		if s.voice == nil {
			s.voice = map[string]voiceRequest{}
		}
		for k, v := range s.voice {
			if time.Now().After(v.expires) || v.event.Target == e.Target && v.event.Person == e.Person {
				delete(s.voice, k)
			}
		}
		if len(s.voice) >= 128 {
			s.mu.Unlock()
			return s.plain(ctx, e, "当前待确认语音过多，请稍后重试。")
		}
		s.voice[id] = voiceRequest{chat: chat, model: model, profile: s.tasks.Config().Models[model].Key, event: e, expires: time.Now().Add(5 * time.Minute)}
		s.mu.Unlock()
		return s.plain(ctx, e, "要将这条语音发送给 DeepSeek 转写吗？5 分钟内发送 /asr "+id+" 确认。")
	}
	if len(words) != 2 {
		return s.plain(ctx, e, "请使用原语音对应的确认指令。")
	}
	s.mu.Lock()
	pending, ok := s.voice[words[1]]
	if ok && pending.event.Target == e.Target && pending.event.Person == e.Person && time.Now().Before(pending.expires) {
		delete(s.voice, words[1])
	} else {
		ok = false
	}
	s.mu.Unlock()
	if !ok {
		return s.plain(ctx, e, "语音确认已失效，请重新发送。")
	}
	chat, err := s.tasks.ChannelConversation(ctx, e.Target)
	if err != nil {
		return err
	}
	model, err := s.tasks.SelectedModel(ctx, chat)
	if err != nil {
		return err
	}
	if pending.chat != chat || pending.model != model || pending.profile != s.tasks.Config().Models[model].Key {
		return s.plain(ctx, e, "模型或凭据已更改，请重新发送语音。")
	}
	data, err := s.download(ctx, pending.event, pending.event.Media[0], 8<<20)
	if err != nil {
		return s.plain(ctx, e, "读取语音失败，未转写。")
	}
	if s.source == "telegram" {
		if _, err := s.tasks.CheckTelegramAccess(ctx, e.Target, e.Person); err != nil {
			return err
		}
	}
	out, err := s.tasks.DeepSeekService(ctx, DeepSeekInput{Model: model, expectedProfile: pending.profile, Action: "asr", Name: "voice.ogg", Data: data})
	if err != nil {
		return s.plain(ctx, e, "转写未完成。请核对 DeepSeek 模型及音频格式（Ogg Opus 或 WAV，最长 120 秒）。")
	}
	return s.plain(ctx, e, "语音转写：\n"+string(out))
}
