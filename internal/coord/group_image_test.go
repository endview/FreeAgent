package coord

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestRoomGeneratedImageBoundary(t *testing.T) {
	s := fixture(t)
	gid := s.Mailbox.CoordID
	call := func(c Command) any {
		t.Helper()
		out, e := s.Command(t.Context(), "A", c)
		if e != nil {
			t.Fatalf("%s: %v", c.Action, e)
		}
		return out
	}
	deny := func(who string, c Command) {
		t.Helper()
		if _, e := s.Command(t.Context(), who, c); e == nil {
			t.Fatalf("accepted %s from %s", c.Action, who)
		}
	}
	seat := Assistant{Kind: "agy", Web: true, ID: "ext-" + strings.Repeat("ag", 16), Name: "studio"}
	call(Command{Action: "group.configure", Target: gid, Enabled: true, Members: []string{"B"}})
	g := call(Command{Action: "group.assistants", Target: gid, Revision: 1, Assistants: []Assistant{seat}}).(GroupView)
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 5, 3))); err != nil {
		t.Fatal(err)
	}
	send := Command{Action: "group.web.assistant.send", Target: gid, Revision: g.Revision, Text: "create an image", ID: "text", Recipients: []Recipient{{ID: seat.ID}}}
	ask := func(c Command) Command {
		p := call(c).(Record)
		check := Command{Action: "group.assistant.check", Target: gid, ID: seat.ID, Revision: g.Revision, Parent: p.ID, Hash: ReviewHash(c)}
		if call(check).(ReviewInput).GenerateImage != c.Recipients[0].GenerateImage {
			t.Fatal("wrong tool grant")
		}
		check.Action = "group.assistant.reply"
		check.Image = b.Bytes()
		check.Text = "image"
		return check
	}
	deny("A", ask(send))
	send.ID = "drawing"
	send.Recipients[0].GenerateImage = true
	reply := ask(send)
	malformed := reply
	malformed.Image = []byte("<svg/>")
	deny("A", malformed)
	post := call(reply).(Record)
	if call(reply).(Record).Sequence != post.Sequence {
		t.Fatal("duplicate reply")
	}
	h := call(Command{Action: "group.web.posts", Target: gid}).(GroupHistory)
	last := h.Posts[len(h.Posts)-1]
	if last.Image == nil || last.Image.Width != 5 || last.Image.MIME != "image/png" || bytes.Contains(encode(h), []byte("iVBOR")) {
		t.Fatal("incorrect preview metadata")
	}
	read := Command{Action: "group.web.image", Target: gid, ID: post.ID, Revision: g.Revision}
	if call(read).(AnswerPart).Text != base64.StdEncoding.EncodeToString(b.Bytes()) {
		t.Fatal("wrong image")
	}
	deny("outsider", read)
	wrong := read
	wrong.Action = "group.web.answer"
	deny("A", wrong)
	read.Revision--
	deny("A", read)
}
