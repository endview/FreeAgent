package chatui

import (
	"encoding/base64"
	"net/http"
	"strings"
	"time"

	"github.com/endview/freeagent/internal/connectors/weixin"
	"github.com/endview/freeagent/internal/harness"
	"github.com/skip2/go-qrcode"
)

type weixinScan struct {
	ID, QR, Origin, Owner string
	Expires               time.Time
}

func (s *Server) weixinLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "POST" || !s.isInteractiveAttachRequest(r) {
		s.fail(w, harness.ErrPermissionDenied)
		return
	}
	ctx := r.Context()
	owner := "local"
	if remote, ok := publicRequestFrom(ctx); ok {
		release, e := harness.BeginPublicSettingsDecision(ctx, true)
		if e != nil {
			s.fail(w, e)
			return
		}
		release()
		owner = "public:" + remote.Session.AccountID
	}
	var q struct {
		ID   string `json:"id"`
		Code string `json:"code"`
	}
	if !s.readBody(w, r, &q) {
		return
	}
	if len(q.Code) > 16 {
		s.writeError(w, 400, "code", "验证码格式不正确")
		return
	}
	s.mu.Lock()
	scan := s.wxScan
	s.mu.Unlock()
	if q.ID == "" {
		scan = weixinScan{ID: NewToken(), Owner: owner, Origin: weixin.Origin, Expires: time.Now().Add(5 * time.Minute)}
	} else if q.ID != scan.ID || owner != scan.Owner || time.Now().After(scan.Expires) {
		s.writeError(w, 409, "expired", "二维码已过期，请重新获取。")
		return
	}
	reply, e := (weixin.LoginClient{Origin: scan.Origin}).Login(ctx, scan.QR, q.Code)
	if e != nil {
		s.writeError(w, 502, "weixin", "微信登录服务暂不可用")
		return
	}
	if q.ID == "" {
		if reply.QR == "" || reply.Content == "" || len(reply.QR) > 4096 || len(reply.Content) > 2048 {
			s.writeError(w, 502, "qr", "没有可用的登录二维码")
			return
		}
		img, e := qrcode.Encode(reply.Content, qrcode.Medium, 288)
		if e != nil {
			s.writeError(w, 502, "qr", "二维码生成失败")
			return
		}
		scan.QR = reply.QR
		s.mu.Lock()
		s.wxScan = scan
		s.mu.Unlock()
		s.writeJSON(w, 200, map[string]string{"id": scan.ID, "image": "data:image/png;base64," + base64.StdEncoding.EncodeToString(img), "status": "wait"})
		return
	}
	s.mu.Lock()
	if s.wxScan.ID != scan.ID || time.Now().After(scan.Expires) {
		s.mu.Unlock()
		s.writeError(w, 409, "expired", "请重新获取二维码")
		return
	}
	switch reply.Status {
	case "scaned_but_redirect":
		if dest := "https://" + reply.Redirect; weixin.OriginOK(dest) {
			s.wxScan.Origin = dest
		} else {
			reply.Status = "expired"
		}
	case "confirmed", "expired", "binded_redirect", "verify_code_blocked":
		s.wxScan = weixinScan{}
	}
	s.mu.Unlock()
	if reply.Status != "confirmed" {
		s.writeJSON(w, 200, map[string]string{"status": reply.Status})
		return
	}
	if reply.Origin == "" {
		reply.Origin = scan.Origin
	}
	if !weixin.OriginOK(reply.Origin) || reply.Token == "" || reply.Bot == "" || len(reply.Bot) > 160 || strings.ContainsAny(reply.Bot, "/:\r\n") {
		s.writeError(w, 502, "login", "微信未返回有效的登录信息")
		return
	}
	control, e := s.tasks.Control()
	if e != nil {
		s.fail(w, e)
		return
	}
	profiles, rev, e := control.CredentialSettingsSnapshot(ctx, "channels")
	if e != nil {
		s.fail(w, e)
		return
	}
	name := "weixin-" + scan.ID[:12]
	for _, c := range s.tasks.Config().Channels.Connections {
		if c.Source == "weixin" && c.ApplicationID == reply.Bot {
			for _, profile := range profiles {
				if profile.ID == c.Credential && profile.Protocol == "weixin" {
					name = profile.Name
				}
			}
		}
	}
	secret := []byte(reply.Token)
	defer clear(secret)
	req := harness.KeyControlRequest{Namespace: "channels", ExpectedRevision: rev, Input: harness.KeyInput{Name: name, Protocol: "weixin", BaseURL: reply.Origin, Source: harness.KeySourceSaved, Secret: secret}}
	for _, profile := range profiles {
		if profile.Name == name && profile.Protocol == "weixin" {
			req.Ref = profile.ID
		}
	}
	result, e := s.applyDirectKeyControl(ctx, req)
	if e != nil {
		s.fail(w, e)
		return
	}
	if !result.Applied {
		s.writeError(w, 409, "credential", "微信凭据未保存")
		return
	}
	profile, e := s.tasks.ChannelKeys().Find(name)
	if e != nil {
		s.fail(w, e)
		return
	}
	s.writeJSON(w, 200, map[string]string{"status": "confirmed", "application_id": reply.Bot, "id": profile.ID, "name": profile.Name})
}
