package roomcli

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/endview/freeagent/internal/roomimage"
)

func testRaster(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 8, 6))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestAntigravityImage(t *testing.T) {
	data := testRaster(t)
	enc := base64.StdEncoding.EncodeToString(data)
	const head = `{"id":1,"result":{"agentInfo":{"name":"Antigravity ACP Server"},"protocolVersion":1}}
{"id":2,"result":{"sessionId":"s1"}}
`
	const start = `{"method":"session/update","params":{"sessionId":"s1","update":{"sessionUpdate":"tool_call","kind":"other","title":"generate_image","toolCallId":"a"}}}
`
	finish := `{"method":"session/update","params":{"sessionId":"s1","update":{"sessionUpdate":"tool_call_update","toolCallId":"a","status":"completed","content":[{"type":"content","content":{"type":"image","data":"` + enc + `"}}]}}}
`
	const end = `{"id":3,"result":{"stopReason":"end_turn"}}`
	inline := `{"method":"session/update","params":{"sessionId":"s1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"image","data":"` + enc + `"}}}}
`
	for _, c := range []struct {
		name, body string
		off        bool
		want       error
	}{
		{"inline", inline, false, nil},
		{"native", start + finish, false, nil},
		{"not requested", start + finish, true, ErrUnsafe},
		{"wrong tool", strings.Replace(start, "generate_image", "run_command", 1) + finish, false, ErrUnsafe},
		{"other session", strings.Replace(inline, "s1", "s2", 1), false, ErrProtocol},
		{"bad payload", strings.Replace(inline, enc, "AAAA", 1), false, roomimage.ErrInvalid},
		{"no result", "", false, ErrImageMissing},
		{"failed", start + strings.Replace(finish, "completed", "failed", 1), false, ErrImageMissing},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := nativeWire(head+c.body+end, false)
			if !c.off {
				w.options.Image = &GeneratedImage{}
			}
			_, err := w.acp("draw", "/work", "antigravity", "")
			if !errors.Is(err, c.want) || err == nil && !bytes.Equal(w.options.Image.Data, data) {
				t.Fatalf("result %v, want %v", err, c.want)
			}
		})
	}
}

func TestSessionImageFiles(t *testing.T) {
	home := t.TempDir()
	const id = "a2222222-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	data := testRaster(t)
	var a acpGeneration
	a.prepare(home, id)
	if a.home == "" {
		t.Fatal("cannot prepare")
	}
	a.id, a.done = "tool", true
	for _, dir := range []string{a.dir, filepath.Join("generated_images", id)} {
		dest := filepath.Join(home, dir)
		if e := os.MkdirAll(dest, 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(filepath.Join(dest, "out.png"), data, 0600); e != nil {
			t.Fatal(e)
		}
	}
	var g GeneratedImage
	if e := a.finish(&g); e != nil || !bytes.Equal(g.Data, data) {
		t.Fatal(e)
	}
	var stale acpGeneration
	stale.prepare(home, id)
	if stale.home != "" {
		t.Fatal("accepted previous media")
	}
	w := wire{authFile: filepath.Join(home, "auth.json")}
	w.options.Image = &GeneratedImage{}
	if e := w.codexImage(id, "", filepath.Join(home, a.dir, "out.png")); e != ErrUnsafe {
		t.Fatal(e)
	}
	if e := w.codexImage(id, "", filepath.Join(home, "generated_images", id, "out.png")); e != nil {
		t.Fatal(e)
	}
	if e := w.options.Image.accept(data); e != ErrUnsafe {
		t.Fatal("second image must fail")
	}
}

func TestImageGeneratorTargetBinding(t *testing.T) {
	for _, tc := range []struct {
		start, finish string
		ok            bool
	}{
		{"image-generator", "image-generator", true},
		{"image-generator", "other", false},
		{"other", "image-generator", false},
		{"", "", false},
	} {
		var call acpGeneration
		var image GeneratedImage
		event := func(start bool, status, agent string) error {
			return call.update(&image, start, "1", "other", "invoke_subagent", "Run invoke_subagent", status, []byte(`{"TypeName":"`+agent+`"}`), nil)
		}
		success := event(true, "in_progress", tc.start) == nil && event(false, "completed", tc.finish) == nil && call.done
		if success != tc.ok {
			t.Fatalf("unexpected target handling: %+v", tc)
		}
	}
}
