// Package weixin implements the iLink login exchange, independent of the channel process.
package weixin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const Origin = "https://ilinkai.weixin.qq.com"

func OriginOK(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Scheme == "https" && u.User == nil && (u.Path == "" || u.Path == "/") && u.RawQuery == "" && u.Fragment == "" && u.Port() == "" && strings.HasSuffix(u.Host, ".weixin.qq.com") && strings.HasPrefix(u.Host, "ilink")
}

type LoginClient struct {
	Origin string
	Client *http.Client
}

type LoginResult struct {
	QR       string `json:"qrcode"`
	Content  string `json:"qrcode_img_content"`
	Status   string `json:"status"`
	Redirect string `json:"redirect_host"`
	Token    string `json:"bot_token"`
	Bot      string `json:"ilink_bot_id"`
	Origin   string `json:"baseurl"`
}

func SetHeaders(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("iLink-App-Id", "bot")
	req.Header.Set("iLink-App-ClientVersion", strconv.Itoa(2<<16|4<<8|10))
}

func HTTPClient(base *http.Client) *http.Client {
	var client http.Client
	if base != nil {
		client = *base
	}
	client.Timeout = 45 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	return &client
}

func (a LoginClient) Login(ctx context.Context, qr, code string) (LoginResult, error) {
	var out LoginResult
	path := "get_bot_qrcode?bot_type=3"
	if qr != "" {
		path = "get_qrcode_status?qrcode=" + url.QueryEscape(qr)
		if code != "" {
			path += "&verify_code=" + url.QueryEscape(code)
		}
	}

	fail := errors.New("weixin: login unavailable")
	if !OriginOK(a.Origin) {
		return out, fail
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(a.Origin, "/")+"/ilink/bot/"+path, nil)
	if err != nil {
		return out, fail
	}
	SetHeaders(req)
	resp, err := HTTPClient(a.Client).Do(req)
	if err != nil {
		return out, fail
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out, fail
	}
	buf, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	var status struct{ Ret, ErrCode int }
	if err != nil || len(buf) > 65536 || json.Unmarshal(buf, &status) != nil || status.Ret != 0 || status.ErrCode != 0 || json.Unmarshal(buf, &out) != nil {
		return LoginResult{}, fail
	}
	return out, nil
}
