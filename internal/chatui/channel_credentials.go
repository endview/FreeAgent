package chatui

import (
	"context"
	"net/http"
	"strings"
	"time"

	tgpolicy "github.com/endview/freeagent/internal/connectors/telegram"
	"github.com/endview/freeagent/internal/connectors/weixin"
	"github.com/endview/freeagent/internal/harness"
)

func officialLarkOrigin(base string) bool {
	switch strings.TrimSuffix(base, "/") {
	case "https://open.feishu.cn", "https://open.larksuite.com":
		return true
	}
	return false
}

func (server *Server) channelCredentials(w http.ResponseWriter, r *http.Request) {
	if !server.isInteractiveAttachRequest(r) {
		server.writeError(w, 403, "user_interaction_required", "渠道凭据需要本机用户交互。")
		return
	}
	if r.URL.Path == "/api/channels/credentials/test" {
		server.testTelegramCredential(w, r)
		return
	}
	_, remote := publicRequestFrom(r.Context())
	if r.Method == http.MethodGet {
		control, err := server.tasks.Control()
		if err != nil {
			server.fail(w, err)
			return
		}
		views, revision, err := control.CredentialSettingsSnapshot(r.Context(), "channels")
		format := func(profiles any) any {
			if r.URL.Query().Get("revision") == "1" {
				return map[string]any{"profiles": profiles, "revision": revision}
			}
			return profiles
		}
		if err != nil {
			server.fail(w, err)
		} else if remote {
			references := make([]map[string]string, 0, len(views))
			for _, view := range views {
				ref := map[string]string{"id": view.ID, "name": view.Name, "protocol": view.Protocol}
				if view.Protocol == harness.KeyProtocolLark && officialLarkOrigin(view.BaseURL) && view.Source == harness.KeySourceSaved {
					ref["base_url"] = strings.TrimSuffix(view.BaseURL, "/")
				}
				references = append(references, ref)
			}
			server.writeJSON(w, 200, format(references))
		} else {
			server.writeJSON(w, 200, format(views))
		}
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	var body struct {
		ExpectedRevision uint64 `json:"expected_revision,omitempty"`
		ID               string `json:"id"`
		Remove           bool   `json:"remove"`
		Name             string `json:"name"`
		Protocol         string `json:"protocol"`
		BaseURL          string `json:"base_url"`
		Source           string `json:"source"`
		EnvName          string `json:"env_name"`
		Secret           string `json:"secret"`
	}
	if !server.readBody(w, r, &body) {
		return
	}
	secret := []byte(body.Secret)
	body.Secret = ""
	defer clear(secret)
	if remote && body.ID != "" {
		current, err := server.tasks.ChannelKeys().Find(body.ID)
		official := current.Protocol == harness.KeyProtocolQQ && strings.TrimRight(current.BaseURL, "/") == "https://api.sgroup.qq.com" ||
			current.Protocol == harness.KeyProtocolLark && officialLarkOrigin(current.BaseURL) &&
				(body.Remove || strings.TrimSuffix(current.BaseURL, "/") == strings.TrimSuffix(body.BaseURL, "/")) ||
			current.Protocol == harness.KeyProtocolTelegram && strings.TrimRight(current.BaseURL, "/") == tgpolicy.APIOrigin ||
			current.Protocol == harness.KeyProtocolWeixin && body.Remove && weixin.OriginOK(current.BaseURL)
		if err != nil || current.Source != harness.KeySourceSaved || !official || (!body.Remove && current.Protocol != body.Protocol) {
			server.fail(w, harness.ErrPermissionDenied)
			return
		}
		body.ID = current.ID
	}
	if remote && !body.Remove && (body.Protocol == harness.KeyProtocolQQ || body.Protocol == harness.KeyProtocolLark) {
		allowed := body.Protocol == harness.KeyProtocolQQ && strings.TrimRight(body.BaseURL, "/") == "https://api.sgroup.qq.com" ||
			body.Protocol == harness.KeyProtocolLark && officialLarkOrigin(body.BaseURL)
		if body.Source != harness.KeySourceSaved || !allowed || body.EnvName != "" || len(secret) == 0 {
			server.fail(w, harness.ErrPermissionDenied)
			return
		}
	} else if remote {
		if !body.Remove && (body.Protocol != harness.KeyProtocolTelegram || body.Source != harness.KeySourceSaved ||
			strings.TrimRight(body.BaseURL, "/") != tgpolicy.APIOrigin || body.EnvName != "" || len(secret) == 0) {
			server.writeError(w, 400, "telegram_credential", "请使用对应渠道的官方地址和保存型凭据。")
			return
		}
		if !body.Remove {
			bot, err := tgpolicy.TokenBotID(string(secret))
			if err != nil {
				server.writeError(w, 400, "telegram_credential", "Telegram Bot Token 格式无效。")
				return
			}
			if body.ID != "" {
				for _, connection := range server.tasks.Config().Channels.Connections {
					if connection.Credential == body.ID && connection.ApplicationID != bot {
						server.writeError(w, 409, "telegram_bot_mismatch", "新 Token 对应另一个 Bot。现有连接和凭据未修改。")
						return
					}
				}
			}
		}
	}
	result, err := server.applyDirectKeyControl(r.Context(), harness.KeyControlRequest{Namespace: "channels", Ref: body.ID, Remove: body.Remove,
		ExpectedRevision: body.ExpectedRevision, Input: harness.KeyInput{Name: body.Name, Protocol: body.Protocol, BaseURL: body.BaseURL, Source: body.Source, EnvName: body.EnvName, Secret: secret}})
	if err != nil {
		server.fail(w, err)
		return
	}
	server.writeJSON(w, 200, result)
}

// Check the newly entered Token against the connector's official endpoint.
func (server *Server) testTelegramCredential(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if !server.readBody(w, r, &body) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	release, err := harness.BeginPublicSettingsDecision(ctx, true)
	if err != nil {
		server.fail(w, err)
		return
	}
	defer release()
	bot, err := tgpolicy.ProbeBot(ctx, body.Token, nil)
	if err != nil {
		server.writeError(w, 400, "telegram_probe", "无法核实 Telegram Bot 身份，未保存凭据。")
		return
	}
	server.writeJSON(w, 200, bot)
}
