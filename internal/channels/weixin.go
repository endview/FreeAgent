package channels

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"github.com/endview/freeagent/internal/connectors/weixin"
	"io"
	"net/http"
	"strconv"
	"strings"
)

type Weixin struct {
	Origin, Token string
	Client        *http.Client
}
type WXUpdate struct {
	ID      json.RawMessage `json:"message_id"`
	From    string          `json:"from_user_id"`
	To      string          `json:"to_user_id"`
	Group   string          `json:"group_id"`
	Context string          `json:"context_token"`
	Type    int             `json:"message_type"`
	Items   []struct {
		Type    int `json:"type"`
		Content struct {
			Text string `json:"text"`
		} `json:"text_item"`
	} `json:"item_list"`
}
type WXBatch struct {
	Cursor   string     `json:"get_updates_buf"`
	Messages []WXUpdate `json:"msgs"`
}

func (a Weixin) call(ctx context.Context, endpoint string, body map[string]any, out any, delivery bool) error {
	if !weixin.OriginOK(a.Origin) {
		return errors.New("weixin: invalid official origin")
	}
	if a.Token == "" {
		return errors.New("weixin: missing login")
	}
	body["base_info"] = map[string]string{"channel_version": "2.4.10"}
	raw, err := json.Marshal(body)
	if err != nil {
		return errors.New("weixin: invalid body")
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(a.Origin, "/")+"/ilink/bot/"+endpoint, bytes.NewReader(raw))
	if e != nil {
		return errors.New("weixin: invalid request")
	}
	weixin.SetHeaders(req)
	var b [4]byte
	_, _ = rand.Read(b[:])
	req.Header.Set("X-WECHAT-UIN", base64.StdEncoding.EncodeToString([]byte(strconv.FormatUint(uint64(binary.BigEndian.Uint32(b[:])), 10))))
	req.Header.Set("AuthorizationType", "ilink_bot_token")
	req.Header.Set("Authorization", "Bearer "+a.Token)
	client := weixin.HTTPClient(a.Client)
	fail := &APIError{Platform: "weixin", Uncertain: delivery}
	resp, e := client.Do(req)
	if e != nil {
		return fail
	}
	defer resp.Body.Close()
	fail.Status = resp.StatusCode
	buf, e := io.ReadAll(io.LimitReader(resp.Body, 2<<20+1))
	var reply struct{ Ret, ErrCode int }
	if e != nil || len(buf) > 2<<20 || resp.StatusCode != 200 || json.Unmarshal(buf, &reply) != nil {
		return fail
	}
	if reply.Ret != 0 || reply.ErrCode != 0 {
		fail.Uncertain = false
		fail.Code = reply.ErrCode
		if fail.Code == 0 {
			fail.Code = reply.Ret
		}
		return fail
	}
	if out != nil && json.Unmarshal(buf, out) != nil {
		return fail
	}
	return nil
}

func (a Weixin) Poll(ctx context.Context, cursor string) (out WXBatch, e error) {
	e = a.call(ctx, "getupdates", map[string]any{"get_updates_buf": cursor}, &out, false)
	return
}
func (m WXUpdate) Text(bot string) (string, string, bool) {
	id := strings.Trim(string(m.ID), "\"")
	if m.Type != 1 || m.Group != "" || !validID(id) || m.From == "" || len(m.From) > 160 || strings.ContainsAny(m.From, "/:\x00\r\n") || m.To != "" && m.To != bot || m.Context == "" || len(m.Context) > 8192 {
		return "", "", false
	}
	var parts []string
	for _, i := range m.Items {
		if i.Type == 1 {
			parts = append(parts, i.Content.Text)
		}
	}
	if len(parts) == 0 && len(m.Items) == 1 && m.Items[0].Type == 3 {
		return id, "/voice", true
	}
	s := strings.TrimSpace(strings.Join(parts, "\n"))
	return id, s, s != "" && len(s) <= 32<<10
}

func (a Weixin) Send(ctx context.Context, who, reply, text string) (string, error) {
	if who == "" || reply == "" || text == "" || len(text) > 16<<10 {
		return "", errors.New("weixin: invalid passive reply")
	}
	id := "fa-" + rand.Text()
	e := a.call(ctx, "sendmessage", map[string]any{"msg": map[string]any{"from_user_id": "", "to_user_id": who, "client_id": id, "message_type": 2, "message_state": 2, "context_token": reply, "item_list": []any{map[string]any{"type": 1, "text_item": map[string]string{"text": text}}}}}, nil, true)
	if e != nil {
		return "", e
	}
	return id, nil
}
