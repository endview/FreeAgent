package harness

import (
	"context"
	"github.com/endview/freeagent/internal/channelwire"
	"testing"
)

func TestDeepSeekVoiceConsent(t *testing.T) {
	ctx := t.Context()
	core, _, _ := testHarness(t, EchoModel{})
	tasks := NewTaskService(core)
	target := ChannelTarget{Source: "lark", ApplicationID: "cli_demo", ChatID: "oc_fixture"}
	space, err := tasks.PairChannel(ctx, target, "private", "audio")
	if err != nil {
		t.Fatal(err)
	}
	session := newChannelSession(tasks, "lark", func(context.Context, ChannelTarget, string, string, []channelButton) (string, error) {
		return "reply", nil
	})
	session.remote = true
	downloads := 0
	session.download = func(context.Context, channelEvent, channelwire.MediaRef, int64) ([]byte, error) {
		downloads++
		return nil, ErrPermissionDenied
	}
	e := channelEvent{Person: "lark:cli_demo:t:open:user", Kind: "private", Target: target, Message: "one", Media: []channelwire.MediaRef{{Name: "voice.ogg", ID: "audio"}}}
	if err := session.voiceCommand(ctx, e, space, []string{"/voice"}); err != nil || len(session.voice) != 1 || downloads != 0 {
		t.Fatal("voice sent before consent", err)
	}
	var key string
	for id := range session.voice {
		key = id
	}
	other := e
	other.Person = "lark:cli_demo:t:open:other"
	for _, sender := range []channelEvent{other, e, e} {
		if err := session.voiceCommand(ctx, sender, space, []string{"/asr", key}); err != nil {
			t.Fatal(err)
		}
		if sender.Person == other.Person && downloads != 0 {
			t.Fatal("wrong person")
		}
	}
	if downloads != 1 {
		t.Fatal("expected one download", downloads)
	}
}
