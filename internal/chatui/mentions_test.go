package chatui

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/endview/freeagent/internal/harness"
)

func TestMentionPublicProjection(t *testing.T) {
	f := newPublicFixture(t, harness.EchoModel{})
	chat := f.ui.create(t)
	ctx := t.Context()
	if e := f.ui.tasks.SetSpacePermission(ctx, harness.LocalSpaceID, harness.PermissionAsk, false); e != nil {
		t.Fatal(e)
	}
	apply := func(c harness.MemberCommand) harness.MemberRoster {
		v, e := f.ui.tasks.MemberCommand(ctx, c)
		if e != nil {
			t.Fatal(e)
		}
		c.Digest = v.(map[string]any)["digest"].(string)
		v, e = f.ui.tasks.MemberCommand(ctx, c)
		if e != nil {
			t.Fatal(e)
		}
		return v.(harness.MemberRoster)
	}
	r := apply(harness.MemberCommand{Action: "save", Member: harness.MemberProfile{Name: "审核", Role: "private-role", Directory: "private-directory"}})
	r = apply(harness.MemberCommand{Action: "enable", Revision: r.Revision, Enabled: true})
	path := "/api/chats/" + chat + "/mentions"
	dir := `{"action":"directory"}`
	if w := f.request(t, "POST", path, strings.NewReader(dir), nil); w.Code != 401 {
		t.Fatal(w.Code)
	}
	f.login(t)
	if w := f.request(t, "POST", path, strings.NewReader(dir), map[string]string{"X-FreeAgent-CSRF": ""}); w.Code != 403 {
		t.Fatal(w.Code)
	}
	w := f.request(t, "POST", path, strings.NewReader(dir), nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "审核") || strings.Contains(w.Body.String(), "private-") || strings.Contains(w.Body.String(), `"files":true`) {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = f.request(t, "POST", path, strings.NewReader(`{"action":"enable","enabled":true}`), nil); w.Code < 400 {
		t.Fatal(w.Code)
	}
	id := r.Members[0].ID
	raw, _ := json.Marshal(harness.MentionRequest{Action: "send", Key: "test", Revision: r.Revision, Parts: []harness.MentionPart{{ID: id, Text: "@审核"}, {Text: " 评估风险"}}, Preview: []harness.MentionPart{{ID: id, Text: "评估风险"}}})
	w = f.request(t, "POST", path, bytes.NewReader(raw), nil)
	if w.Code != 202 {
		t.Fatal(w.Code, w.Body.String())
	}
	run, found, e := f.ui.tasks.RequestStatus(ctx, chat, "mention-test")
	if e != nil || !found || run.Prompt != "@审核 评估风险" {
		t.Fatal(e, found)
	}
}

func TestMentionBrowser(t *testing.T) {
	runPublicBrowser(t, "browser-public-mentions.cjs", fixtureModel(func(ctx context.Context, r harness.ModelRequest, _ func(string)) (harness.ModelResponse, error) {
		return harness.ModelResponse{Content: "已检查发布方案，建议分两批验证。"}, nil
	}), func(f *publicFixture) {
		chat := f.ui.create(t)
		t.Setenv("FREEAGENT_TEST_SPACE_CHAT", chat)
		ctx := t.Context()
		if e := f.ui.tasks.SetSpacePermission(ctx, harness.LocalSpaceID, harness.PermissionAsk, false); e != nil {
			t.Fatal(e)
		}
		var rev uint64
		for _, name := range []string{"架构师", "评审员", ""} {
			cmd := harness.MemberCommand{Action: "save", Revision: rev, Member: harness.MemberProfile{Name: name, Avatar: "review"}}
			if name == "" {
				cmd.Action = "enable"
				cmd.Enabled = true
			}
			resp, e := f.ui.tasks.MemberCommand(ctx, cmd)
			if e != nil {
				t.Fatal(e)
			}
			cmd.Digest = resp.(map[string]any)["digest"].(string)
			result, e := f.ui.tasks.MemberCommand(ctx, cmd)
			if e != nil {
				t.Fatal(e)
			}
			rev = result.(harness.MemberRoster).Revision
		}
	})
}
