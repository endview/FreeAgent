package harness

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// The Telegram key and its numeric User are part of the existing on-disk contract.
func adminBindingKey(target ChannelTarget) string {
	if target.Source == SpaceSourceTelegram {
		return telegramAdminKey(target.ApplicationID)
	}
	return "connector/" + target.Source + "/" + contentHash([]byte(target.ApplicationID)) + "/admin-binding"
}

func adminUser(target ChannelTarget, person string) (string, bool) {
	if target.validate() != nil || !validChannelPart(person) {
		return "", false
	}
	switch target.Source {
	case SpaceSourceTelegram:
		id := strings.TrimPrefix(person, "telegram:user:")
		return id, person == "telegram:user:"+id && telegramNumeric(id, true)
	case "qq":
		return person, strings.HasPrefix(target.ChatID, "c2c:") && person == "qq:"+target.ApplicationID+":"+target.ChatID
	case "weixin":
		return person, person == "weixin:"+target.ApplicationID+":"+target.ChatID
	case "lark":
		app, tenant, _ := strings.Cut(target.ApplicationID, ":")
		parts := strings.Split(person, ":")
		return person, len(parts) == 5 && parts[0] == "lark" && parts[1] == app && parts[2] != "" && (tenant == "" || tenant == parts[2]) && parts[3] == "open" && parts[4] != ""
	}
	return "", false
}

type ChannelAdminView struct {
	Core        string `json:"core"`
	Application string `json:"application"`
	Site        string `json:"site,omitempty"`
	State       string `json:"state"`
	User        string `json:"user,omitempty"`
	Revision    int64  `json:"revision"`
	Code        string `json:"code,omitempty"`
	Expires     string `json:"expires,omitempty"`
}
type adminInvite struct {
	Digest, Account, Epoch, Site string
	Revision                     int64
	Expires                      time.Time
	Failures                     int
}

func (invite adminInvite) valid(id AdministratorEpoch, site string, revision int64) bool {
	return invite.Account == id.AccountID && invite.Epoch == id.Epoch && invite.Site == site && invite.Revision == revision && time.Now().Before(invite.Expires) && invite.Failures < 5
}

func (tasks *TaskService) adminConnection(id string) (ChannelTarget, string, error) {
	for _, c := range tasks.Config().Channels.Connections {
		if c.ID != id {
			continue
		}
		target := ChannelTarget{Source: c.Source, ApplicationID: c.ApplicationID}
		if !c.Enabled {
			return target, "", ErrPermissionDenied
		}
		if c.Source == "lark" {
			profile, err := tasks.ChannelKeys().Find(c.Credential)
			if err != nil || profile.Protocol != "lark" {
				return target, "", ErrPermissionDenied
			}
			return target, strings.TrimSuffix(profile.BaseURL, "/"), nil
		}
		return target, "", nil
	}
	return ChannelTarget{}, "", ErrPermissionDenied
}

func (tasks *TaskService) adminSite(target ChannelTarget) (string, error) {
	if target.Source == SpaceSourceTelegram {
		return "", nil
	}
	for _, c := range tasks.Config().Channels.Connections {
		if c.Enabled && c.Source == target.Source && c.ApplicationID == target.ApplicationID {
			_, site, err := tasks.adminConnection(c.ID)
			return site, err
		}
	}
	return "", ErrPermissionDenied
}

func (b telegramAdminBinding) current(id AdministratorEpoch, site string) bool {
	return b.State == "active" && b.Account == id.AccountID && b.Epoch == id.Epoch && b.Site == site
}

func saveAdminBinding(ctx context.Context, tx *sql.Tx, key string, next telegramAdminBinding, source, reason string) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO fa.meta(key,value) VALUES($1,$2) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, string(mustJSON(next))); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM fa.meta WHERE key=$1`, key+"/invite"); err != nil {
		return err
	}
	return appendPublicSecurityEvent(ctx, tx, PublicSecurityEvent{At: nowText(), Source: source, Reason: reason})
}

// ChannelAdministrator is for interactive Web callers only. The client selects
// a connection, never an account epoch, sender or application to impersonate.
func (tasks *TaskService) ChannelAdministrator(ctx context.Context, connection, action string, revision int64) (ChannelAdminView, error) {
	var out ChannelAdminView
	target, site, err := tasks.adminConnection(connection)
	if err != nil {
		return out, err
	}
	done, err := BeginPublicSettingsDecision(ctx, action != "")
	if err != nil {
		return out, err
	}
	defer done()
	id, release, err := tasks.lockAdministrator()
	if err != nil {
		return out, err
	}
	defer release()
	entry := "local:"
	if _, public := PublicEntryFrom(ctx); public {
		admin, ok := publicAdministratorFrom(ctx)
		if !ok || admin.id != id.AccountID {
			return out, ErrPermissionDenied
		}
		entry = "public:"
	}
	store := tasks.core.Store
	store.telegramMu.Lock()
	defer store.telegramMu.Unlock()
	b, err := tasks.channelAdminBinding(ctx, target)
	if err != nil {
		return out, err
	}
	out = ChannelAdminView{Core: tasks.CoreID(), Application: target.ApplicationID, Site: site, User: b.User, State: b.State, Revision: b.Revision}
	if out.State == "active" && !b.current(id, site) {
		out.State = "paused"
	}
	if action == "" {
		if b.State == "unbound" {
			var raw string
			var invite adminInvite
			err := store.db.QueryRowContext(ctx, `SELECT value FROM fa.meta WHERE key=$1`, adminBindingKey(target)+"/invite").Scan(&raw)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return out, err
			}
			if err == nil && json.Unmarshal([]byte(raw), &invite) == nil && invite.valid(id, site, b.Revision) {
				out.Expires = invite.Expires.Format(time.RFC3339Nano)
			}
		}
		return out, nil
	}
	if revision != b.Revision {
		return out, ErrControlStaleRevision
	}
	key := adminBindingKey(target)
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	switch action {
	case "issue":
		if b.State != "unbound" {
			return out, ErrPermissionDenied
		}
		code := rand.Text()
		invite := adminInvite{Digest: contentHash([]byte(code)), Account: id.AccountID, Epoch: id.Epoch, Revision: b.Revision, Site: site, Expires: time.Now().UTC().Add(10 * time.Minute)}
		if _, err = tx.ExecContext(ctx, `INSERT INTO fa.meta(key,value) VALUES($1,$2) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key+"/invite", string(mustJSON(invite))); err != nil {
			return out, err
		}
		if err = appendPublicSecurityEvent(ctx, tx, PublicSecurityEvent{At: nowText(), Source: entry + id.AccountID, Reason: "channel_admin_issue:" + connection}); err != nil {
			return out, err
		}
		out.Code, out.Expires = code, invite.Expires.Format(time.RFC3339Nano)
	case "pause", "revoke":
		if action == "pause" {
			if b.State != "active" {
				return out, ErrPermissionDenied
			}
			b.State = "paused"
		} else {
			b = telegramAdminBinding{State: "unbound", Revision: b.Revision}
		}
		b.Revision++
		if err = saveAdminBinding(ctx, tx, key, b, entry+id.AccountID, "channel_admin_"+action+":"+connection); err != nil {
			return out, err
		}
		out.State, out.User, out.Revision = b.State, b.User, b.Revision
	default:
		return out, ErrRequestKey
	}
	if err = tx.Commit(); err != nil {
		return ChannelAdminView{}, errors.Join(ErrUnknownResult, err)
	}
	return out, nil
}
func adminCommand(text string) string {
	parts := strings.Fields(text)
	if len(parts) == 0 {
		return ""
	}
	switch strings.ToLower(strings.SplitN(parts[0], "@", 2)[0]) {
	case "/su", "/admin":
		return "su"
	case "/whoami":
		return "whoami"
	}
	return ""
}

func (s *channelSession) adminMessage(ctx context.Context, e channelEvent) error {
	tasks := s.tasks
	msg := "绑定码无效、已过期或当前账号不可用。"
	parts := strings.Fields(e.Text)
	if !e.Trigger || e.Callback != "" || !validChannelPart(e.Message) || len(e.Text) > 32<<10 {
		return ErrPermissionDenied
	}
	if e.Kind != "private" || e.Target.ThreadID != "" {
		if adminCommand(e.Text) == "whoami" && len(parts) == 1 {
			return s.plain(ctx, e, s.describeAdmin(ctx, e))
		}
		msg = "请在机器人私聊中管理绑定。"
		return s.plain(ctx, e, msg)
	}
	if adminCommand(e.Text) == "whoami" {
		if len(parts) != 1 {
			return s.plain(ctx, e, "用法：/whoami")
		}
		return s.plain(ctx, e, s.describeAdmin(ctx, e))
	}
	user, valid := adminUser(e.Target, e.Person)
	if e.Target.Source == "telegram" && user != e.Target.ChatID {
		valid = false
	}
	if valid && len(parts) == 2 {
		err := tasks.redeemAdmin(ctx, e.Target, user, parts[1])
		if err == nil {
			msg = "已绑定当前 Core 管理员。发送 /whoami 查看身份。"
			if parts[1] == "off" {
				msg = "已解除管理员绑定，聊天与历史记录保留。"
			}
		} else if !errors.Is(err, ErrPermissionDenied) {
			return err
		}
	} else {
		msg = "用法：/su 绑定码，或 /su off。请勿发送密码。"
	}
	return s.adminReply(ctx, e, msg)
}

func (s *channelSession) adminDecisionNotice(ctx context.Context, e channelEvent) string {
	if e.Kind != "private" && e.Kind != "group" {
		return ""
	}
	control, err := s.tasks.Control()
	if err != nil {
		return "暂时无法核实管理提案，未执行。"
	}
	op, ok := control.pendingAdmin(ctx, e.Target, e.Person)
	if !ok {
		if control.hasChatProposal(e.Target) {
			return "只能由原提案人处理当前有效的管理提案。"
		}
		return ""
	}
	if e.Kind == "group" {
		return "请由原发起人使用本群原卡片确认或取消。"
	}
	if op.LocalApproval {
		return "本次未修改。请在服务器本机核对并处理原提案。"
	}
	return "无法核对这条回复对应的预览，未修改设置。请使用原卡片按钮或认证管理页面。" + adminProposalLink(s.tasks.core.currentPublicPolicy(), op.ID)
}

func (s *channelSession) adminReply(ctx context.Context, e channelEvent, msg string) error {
	if admission, _ := ctx.Value(channelAdmissionKey{}).(bool); admission {
		if _, err := s.tasks.CheckTelegramAccess(ctx, e.Target, e.Person); err != nil {
			_, err = s.send(ctx, e.Target, e.Message, msg, nil)
			if isChannelQueued(err) {
				return nil
			}
			return err
		}
		ctx = context.WithValue(ctx, channelAdmissionKey{}, false)
	}
	return s.plain(ctx, e, msg)
}

func (tasks *TaskService) redeemAdmin(ctx context.Context, target ChannelTarget, user, code string) error {
	site, err := tasks.adminSite(target)
	if err != nil {
		return err
	}
	id, release, err := tasks.lockAdministrator()
	if err != nil {
		return ErrPermissionDenied
	}
	defer release()
	store := tasks.core.Store
	store.telegramMu.Lock()
	defer store.telegramMu.Unlock()
	b, err := tasks.channelAdminBinding(ctx, target)
	if err != nil {
		return err
	}
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	key := adminBindingKey(target)
	reason := "bind"
	if code == "off" {
		if b.User != user || b.Account != id.AccountID || b.Site != site || b.State == "unbound" {
			return ErrPermissionDenied
		}
		b = telegramAdminBinding{State: "unbound", Revision: b.Revision + 1}
		reason = "revoke"
	} else {
		if b.State != "unbound" {
			return ErrPermissionDenied
		}
		var raw string
		err = tx.QueryRowContext(ctx, `SELECT value FROM fa.meta WHERE key=$1 FOR UPDATE`, key+"/invite").Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrPermissionDenied
		}
		if err != nil {
			return err
		}
		var invite adminInvite
		if json.Unmarshal([]byte(raw), &invite) != nil || !invite.valid(id, site, b.Revision) {
			return ErrPermissionDenied
		}
		if invite.Digest != contentHash([]byte(code)) {
			invite.Failures++
			if _, err = tx.ExecContext(ctx, `UPDATE fa.meta SET value=$1 WHERE key=$2`, string(mustJSON(invite)), key+"/invite"); err != nil {
				return err
			}
			if err = tx.Commit(); err != nil {
				return err
			}
			return ErrPermissionDenied
		}
		space, err := tasks.bindChannelTx(ctx, tx, target, "private", target.Source+" "+target.ChatID)
		if err != nil {
			return err
		}
		if space.ChatKind != "private" {
			return ErrPermissionDenied
		}
		if target.Source == "telegram" {
			if !store.telegramBots[target.ApplicationID] {
				return ErrPermissionDenied
			}
			grant, _, err := telegramAccessRaw(ctx, tx, target)
			if err != nil {
				return err
			}
			person := "telegram:user:" + user
			if grant.Revision == 0 {
				grant = TelegramAccess{Target: target, SpaceID: space.ID, Kind: "private", Enabled: true, Members: []string{person}, Revision: 1, UpdatedAt: nowText()}
				if _, err = tx.ExecContext(ctx, `INSERT INTO fa.meta(key,value) VALUES($1,$2)`, telegramAccessKey(target), string(mustJSON(grant))); err != nil {
					return err
				}
			} else if !grant.Enabled || grant.SpaceID != space.ID || grant.Kind != "private" || len(grant.Members) != 1 || grant.Members[0] != person {
				return ErrPermissionDenied
			}
		}
		b = telegramAdminBinding{State: "active", User: user, Account: id.AccountID, Epoch: id.Epoch, Site: site, Revision: b.Revision + 1}
	}
	if err = saveAdminBinding(ctx, tx, key, b, "channel:"+id.AccountID, "channel_admin_"+reason+":"+target.Source); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return errors.Join(ErrUnknownResult, err)
	}
	return nil
}

func (s *channelSession) isAdminChat(ctx context.Context, e channelEvent) bool {
	user, ok := adminUser(e.Target, e.Person)
	if !ok {
		return false
	}
	if e.Target.Source == "telegram" {
		if e.Kind == "private" && user != e.Target.ChatID {
			return false
		}
		if _, err := s.tasks.CheckTelegramAccess(ctx, e.Target, e.Person); err != nil {
			return false
		}
	}
	site, err := s.tasks.adminSite(e.Target)
	if err != nil {
		return false
	}
	id, unlock, err := s.tasks.lockAdministrator()
	if err != nil {
		return false
	}
	defer unlock()
	b, err := s.tasks.channelAdminBinding(ctx, e.Target)
	return err == nil && b.current(id, site) && b.User == user
}

func (s *channelSession) describeAdmin(ctx context.Context, e channelEvent) string {
	space, err := s.tasks.ChannelSpace(ctx, e.Target)
	if err != nil {
		return "尚未配对，未获得管理员权限。"
	}
	admin := s.isAdminChat(ctx, e)
	role := "普通成员"
	if admin {
		role = "管理员"
	}
	if e.Kind != "private" || space.ChatKind != "private" {
		return role + " · 群内不显示私有配置。"
	}
	text := fmt.Sprintf("%s · %s\nCore：%s\n空间：%s", role, s.source, s.tasks.CoreID(), space.Title)
	chat, chatErr := s.tasks.ChannelConversation(ctx, e.Target)
	_, selection, permErr := s.tasks.EffectiveExecutionProfile(ctx, chat)
	person, personErr := s.tasks.PersonPermission(ctx, e.Person)
	if chatErr == nil && permErr == nil && personErr == nil {
		text += fmt.Sprintf("\n实际权限：%s", lowerPermission(selection.Mode, person.Mode))
	} else {
		text += "\n实际权限：暂时无法核实"
	}
	if !admin {
		return text + "\n无管理员权限。"
	}
	control, err := s.tasks.Control()
	if err != nil {
		return text + "\n无法读取提案。"
	}
	if op, ok := control.pendingAdmin(ctx, e.Target, e.Person); ok {
		return text + "\n待确认：" + op.Kind + "。请核对原预览。"
	}
	return text + "\n没有待确认的管理提案。"
}
