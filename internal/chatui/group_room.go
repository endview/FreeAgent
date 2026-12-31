package chatui

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/harness"
	"github.com/endview/freeagent/internal/mailbox"
	"github.com/endview/freeagent/internal/roomcli"
)

func (s *Server) groupRoomAPI(w http.ResponseWriter, r *http.Request) bool {
	var op string
	var q harness.GroupRoomRequest
	path := r.URL.Path
	clientID := r.Header.Get("X-FreeAgent-Client")
	_, remote := publicRequestFrom(r.Context())
	if remote && (strings.HasPrefix(path, "/api/group-room/admin/assistants") || path == "/api/group-room/replies" || path == "/api/group-room/work") {
		adminCtx, release, err := harness.BeginRoomAdministration(r.Context())
		if err != nil {
			s.adminDecisionFailure(w, err)
			return true
		}
		defer release()
		r = r.WithContext(adminCtx)
		entry, _ := harness.PublicEntryFrom(adminCtx)
		if clientID == "" || len(clientID) > 128 {
			s.writeError(w, 400, "client", "请刷新网页后重试。")
			return true
		}
		clientID = fmt.Sprintf("%x", sha256.Sum256([]byte(entry.Principal+"\x00"+clientID)))
		path = strings.Replace(path, "/admin/assistants", "/assistants", 1)
	} else if remote && strings.HasPrefix(path, "/api/group-room/assistants") {
		http.NotFound(w, r)
		return true
	}
	switch path {
	case "/api/group-room/defaults":
		if r.Method != "PUT" {
			http.NotFound(w, r)
			return true
		}
		var body struct {
			Group    string               `json:"group_id"`
			Revision int64                `json:"revision"`
			Defaults *coord.ReplyDefaults `json:"defaults"`
		}
		if !s.readBody(w, r, &body) {
			return true
		}
		op = "defaults"
		q.GroupID, q.Revision, q.Defaults = body.Group, body.Revision, body.Defaults
	case "/api/group-room/work":
		if r.Method != "POST" {
			http.NotFound(w, r)
			return true
		}
		var work harness.RoomWorkRequest
		if !s.readBody(w, r, &work) {
			return true
		}
		run, err := s.tasks.PrepareRoomWork(r.Context(), work)
		if err != nil {
			s.fail(w, err)
			return true
		}
		item, err := s.reserveContext(s.executionContext(w), work.Chat, work.Key)
		if err != nil {
			s.fail(w, err)
			return true
		}
		s.executionReceipt(w, r, work.Chat, item, run)
		return true
	case "/api/group-room/replies":
		if r.Method != "PUT" {
			http.NotFound(w, r)
			return true
		}
		var change harness.RoomReplyChange
		if !s.readBody(w, r, &change) {
			return true
		}
		v, err := s.tasks.ConfigureRoomReplies(r.Context(), change)
		if err != nil {
			s.writeError(w, 409, "group_changed", "未保存。请核对讨论室、专用空间与当前权限后重试。")
		} else {
			s.writeJSON(w, 200, v)
		}
		return true
	case "/api/group-room/assistants/account":
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != "POST" {
			http.NotFound(w, r)
			return true
		}
		var cmd roomcli.AccountRequest
		r.Body = http.MaxBytesReader(w, r.Body, 2048)
		if !s.readBody(w, r, &cmd) {
			return true
		}
		state, e := s.tasks.AssistantLogin(s.ctx, r.Context(), clientID, cmd)
		switch e {
		case nil:
			s.writeJSON(w, 200, state)
		case roomcli.ErrAccountExpired, roomcli.ErrAccountBusy, roomcli.ErrMissing, roomcli.ErrProfile, roomcli.ErrChanged, roomcli.ErrUnsafe, roomcli.ErrPath, roomcli.ErrVersion:
			s.writeError(w, 409, "assistant_login", e.Error())
		default:
			s.writeError(w, 409, "assistant_login", roomcli.ErrAccountLogin.Error())
		}
		return true
	case "/api/group-room/assistants/google":
		if r.Method != "POST" {
			http.NotFound(w, r)
			return true
		}
		var cmd roomcli.GoogleRequest
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if !s.readBody(w, r, &cmd) {
			return true
		}
		w.Header().Set("Cache-Control", "no-store")
		state, e := s.tasks.GoogleLogin(s.ctx, r.Context(), clientID, cmd)
		if e != nil {
			switch e {
			case roomcli.ErrGoogleBusy, roomcli.ErrGoogleCode, roomcli.ErrGoogleExpired, roomcli.ErrGoogleProfile, roomcli.ErrSandbox, roomcli.ErrMissing, roomcli.ErrPath, roomcli.ErrStart:
				s.writeError(w, 409, "google_login", e.Error())
			default:
				s.writeError(w, 409, "google_login", "登录未完成，请重新获取 Google 授权码。")
			}
		} else {
			s.writeJSON(w, 200, state)
		}
		return true
	case "/api/group-room/assistants/reauthorize":
		var change harness.AssistantRenewRequest
		if r.Method != "POST" && r.Method != "PUT" {
			http.NotFound(w, r)
			return true
		}
		if !s.readBody(w, r, &change) {
			return true
		}
		if change.Confirmed != (r.Method == "PUT") {
			s.writeError(w, 400, "input", "请先核对助手版本。")
			return true
		}
		result, err := s.tasks.RenewAssistant(r.Context(), clientID, change)
		switch {
		case err == nil:
			s.writeJSON(w, 200, result)
		case errors.Is(err, harness.ErrPermissionDenied):
			s.writeError(w, 403, "group_access", "请在建房 Core 以管理员身份操作。")
		case errors.Is(err, roomcli.ErrAccountBusy), errors.Is(err, roomcli.ErrGoogleBusy):
			s.writeError(w, 409, "busy", "助手正在处理任务或登录，请稍后重试。")
		case errors.Is(err, harness.ErrApprovalChanged), errors.Is(err, roomcli.ErrChanged):
			s.writeError(w, 409, "group_changed", "授权预览已失效或程序发生变化，请重新检测。")
		case errors.Is(err, roomcli.ErrLogin), errors.Is(err, roomcli.ErrGoogleMissing):
			s.writeError(w, 409, "assistant_login", "原登录不可用，请先检查助手账号。")
		default:
			s.writeError(w, 409, "assistant", "无法验证助手程序或登录状态，原授权未更新。")
		}
		return true
	case "/api/group-room/assistants":
		if r.Method == "POST" {
			var probe struct {
				Discover bool   `json:"discover,omitempty"`
				Model    string `json:"model,omitempty"`
				Account  bool   `json:"account,omitempty"`
				Kind     string `json:"kind"`
				Google   bool   `json:"google,omitempty"`
			}
			if !s.readBody(w, r, &probe) {
				return true
			}
			status, err := s.tasks.ProbeAssistantOptions(r.Context(), probe.Kind, probe.Google, probe.Account, probe.Discover, probe.Model)
			if err != nil {
				s.writeError(w, 403, "local_only", "请从本机检测助手。")
			} else {
				s.writeJSON(w, 200, status)
			}
			return true
		}
		if r.Method == "PUT" {
			var change struct {
				StartReplies   bool               `json:"start_replies,omitempty"`
				Web            bool               `json:"web,omitempty"`
				Accounts       map[string]bool    `json:"cli_accounts,omitempty"`
				Google         bool               `json:"google,omitempty"`
				GroupID        string             `json:"group_id"`
				Revision       int64              `json:"revision"`
				Assistants     *[]coord.Assistant `json:"assistants"`
				NamesRevision  int64              `json:"names_revision"`
				AvatarRevision int64              `json:"avatar_revision"`
				Confirmed      bool               `json:"confirmed"`
			}
			if !s.readBody(w, r, &change) {
				return true
			}
			if !change.Confirmed || change.Assistants == nil || remote && !change.Web {
				s.writeError(w, 400, "input", "请确认助手名单。")
				return true
			}
			if change.GroupID == "" && len(*change.Assistants) > 0 {
				if !s.tasks.MailboxPaired() && (s.hostManagement == nil || s.hostManagement.PrepareRoom(r.Context()) != nil || s.tasks.ActivateMailbox(s.ctx) != nil) {
					s.writeError(w, 409, "setup", "讨论室连接未就绪，请检查默认 Core 的连接和服务状态。")
					return true
				}
				group, e := s.tasks.GroupRoom(r.Context(), "get", q)
				if e != nil || group.(coord.GroupView).State != "unconfigured" {
					s.writeError(w, 409, "setup", "请刷新讨论室，核对当前房间。")
					return true
				}
				change.GroupID = group.(coord.GroupView).GroupID
			}
			op = "assistants"
			q.StartReplies = change.StartReplies
			q.Web = remote && change.Web
			q.Google = change.Google
			q.Accounts = change.Accounts
			q.NamesRevision, q.AvatarRevision = change.NamesRevision, change.AvatarRevision
			q.GroupID, q.Revision, q.Assistants, q.Confirmed = change.GroupID, change.Revision, *change.Assistants, true
		}
	case "/api/group-room/assistant-organize", "/api/group-room/answer", "/api/group-room/image":
		if r.Method != "POST" {
			http.NotFound(w, r)
			return true
		}
		var request struct {
			Group     string `json:"group_id"`
			Revision  int64  `json:"revision"`
			Post      string `json:"post"`
			Seat      string `json:"seat,omitempty"`
			Key       string `json:"request_id,omitempty"`
			Confirmed bool   `json:"confirmed,omitempty"`
		}
		if !s.readBody(w, r, &request) {
			return true
		}
		op = "answer"
		if path == "/api/group-room/image" {
			op = "image"
		}
		q.GroupID, q.Revision, q.RequestID = request.Group, request.Revision, request.Post
		if path == "/api/group-room/assistant-organize" {
			op = "assistant.organize"
			q.RequestID, q.SourcePost, q.MemberID, q.Confirmed = request.Key, request.Post, request.Seat, request.Confirmed
		}
	case "/api/group-room/assistant-stop", "/api/group-room/assistant-search":
		if r.Method == "POST" {
			var stop struct {
				Group    string `json:"group_id"`
				Revision int64  `json:"revision"`
				Parent   string `json:"parent"`
				Seat     string `json:"seat"`
			}
			if !s.readBody(w, r, &stop) {
				return true
			}
			op = "assistant.stop"
			if path == "/api/group-room/assistant-search" {
				op = "assistant.search"
			}
			q.GroupID, q.Revision, q.RequestID, q.MemberID = stop.Group, stop.Revision, stop.Parent, stop.Seat
		}
	case "/api/group-room":
		if r.Method == http.MethodGet {
			op = "get"
		}
	case "/api/group-room/materials":
		if r.Method == http.MethodGet {
			op, q.GroupID = "materials", r.URL.Query().Get("group_id")
			if id := r.URL.Query().Get("id"); id != "" {
				op, q.MaterialID = "material", id
			}
			if raw := r.URL.Query().Get("before"); raw != "" {
				n, e := strconv.ParseInt(raw, 10, 64)
				if e != nil || n < 0 {
					s.writeError(w, 400, "input", "无效的资料页。")
					return true
				}
				q.Before = n
			}
		}
	case "/api/group-room/posts":
		switch r.Method {
		case http.MethodGet:
			op, q.GroupID = "posts", r.URL.Query().Get("group_id")
			if raw := r.URL.Query().Get("before"); raw != "" {
				v, err := strconv.ParseInt(raw, 10, 64)
				if err != nil || v < 0 {
					s.writeError(w, 400, "input", "无效的历史页。")
					return true
				}
				q.Before = v
			}
		case http.MethodPost:
			var post struct {
				Library    bool                  `json:"library,omitempty"`
				Document   *coord.DocumentIntent `json:"document,omitempty"`
				Recipients []coord.Recipient     `json:"recipients,omitempty"`
				Confirmed  bool                  `json:"confirmed,omitempty"`
				Upload     *coord.MaterialInput  `json:"upload,omitempty"`
				MaterialID string                `json:"material_id,omitempty"`
				UseTools   bool                  `json:"use_tools,omitempty"`
				GroupID    string                `json:"group_id"`
				Revision   int64                 `json:"revision"`
				RequestID  string                `json:"request_id"`
				Text       string                `json:"text"`
				Targets    []string              `json:"targets"`
			}
			if !s.readBody(w, r, &post) {
				return true
			}
			op = "send"
			q = harness.GroupRoomRequest{GroupID: post.GroupID, Revision: post.Revision, RequestID: post.RequestID, Text: post.Text, Targets: post.Targets}
			q.Upload, q.MaterialID, q.UseTools = post.Upload, post.MaterialID, post.UseTools
			q.Document = post.Document
			q.Library = post.Library
			q.Recipients, q.Confirmed = post.Recipients, post.Confirmed
		}
	case "/api/group-room/pause":
		if r.Method == http.MethodPost {
			var change struct {
				GroupID  string `json:"group_id"`
				Revision int64  `json:"revision"`
				Paused   *bool  `json:"paused"`
			}
			if !s.readBody(w, r, &change) {
				return true
			}
			if change.Paused == nil {
				s.writeError(w, 400, "input", "缺少暂停状态。")
				return true
			}
			op, q.GroupID, q.Revision, q.Paused = "pause", change.GroupID, change.Revision, *change.Paused
		}
	case "/api/group-room/member-avatar":
		if r.Method == http.MethodPut {
			var change struct {
				GroupID        string  `json:"group_id"`
				MemberID       string  `json:"member_id"`
				AvatarID       *string `json:"avatar_id"`
				Revision       *int64  `json:"revision"`
				AvatarRevision *int64  `json:"avatar_revision"`
			}
			if !s.readBody(w, r, &change) {
				return true
			}
			if change.GroupID == "" || change.MemberID == "" || change.AvatarID == nil || change.Revision == nil || change.AvatarRevision == nil {
				s.writeError(w, 400, "input", "缺少成员、头像或修订号。")
				return true
			}
			op = "avatar"
			q = harness.GroupRoomRequest{GroupID: change.GroupID, MemberID: change.MemberID, AvatarID: *change.AvatarID, Revision: *change.Revision, AvatarRevision: *change.AvatarRevision}
		}
	case "/api/group-room/member-name":
		if r.Method == http.MethodPut {
			var change struct {
				GroupID       string  `json:"group_id"`
				MemberID      string  `json:"member_id"`
				DisplayName   *string `json:"display_name"`
				Revision      int64   `json:"revision"`
				NamesRevision *int64  `json:"names_revision"`
			}
			if !s.readBody(w, r, &change) {
				return true
			}
			if change.MemberID == "" || change.DisplayName == nil || change.NamesRevision == nil {
				s.writeError(w, 400, "input", "缺少成员、显示名或修订号。")
				return true
			}
			op = "rename"
			q = harness.GroupRoomRequest{GroupID: change.GroupID, MemberID: change.MemberID, DisplayName: *change.DisplayName, Revision: change.Revision, NamesRevision: *change.NamesRevision}
		}
	case "/api/group-room/settings":
		if r.Method == http.MethodPut {
			var settings struct {
				StartReplies bool     `json:"start_replies,omitempty"`
				GroupID      string   `json:"group_id"`
				Revision     int64    `json:"revision"`
				Members      []string `json:"members"`
				Web          bool     `json:"web"`
			}
			if !s.readBody(w, r, &settings) {
				return true
			}
			op = "configure"
			q = harness.GroupRoomRequest{StartReplies: settings.StartReplies, GroupID: settings.GroupID, Revision: settings.Revision, Members: settings.Members, Web: settings.Web}
		}
	default:
		return false
	}
	if op == "" {
		s.writeError(w, 405, "method", "此操作不可用。")
		return true
	}
	result, err := s.tasks.GroupRoom(r.Context(), op, q)
	switch {
	case errors.Is(err, harness.ErrRoomSearch):
		s.writeError(w, 409, "room_search", "未检索。请检查点名回复、专用空间权限与默认搜索 API 连接。")
	case err == nil:
		s.writeJSON(w, 200, result)
	case errors.Is(err, roomcli.ErrUnsafe):
		s.writeError(w, 409, "assistant", "助手暂不可用，请重新检测安装、登录与权限。")
	case errors.Is(err, harness.ErrApprovalChanged):
		s.writeError(w, 409, "group_changed", "成员已变更，请刷新后重试。")
	case errors.Is(err, harness.ErrPermissionDenied), mailbox.Is(err, "forbidden"), mailbox.Is(err, "unauthorized"):
		s.writeError(w, 403, "group_access", "此讨论室未开放，或当前 Core 已不在成员名单中。")
	case mailbox.Is(err, "stale_revision"), mailbox.Is(err, "conflict"):
		s.writeError(w, 409, "group_changed", "群组或成员已变化，请刷新并重新核对。")
	case mailbox.Is(err, "invalid_members"), mailbox.Is(err, "invalid_message"), mailbox.Is(err, "too_large"):
		s.writeError(w, 400, "input", "请检查成员和消息内容；单条消息不得超过 16 KiB。")
	case mailbox.Is(err, "invalid_material"):
		s.writeError(w, 400, "invalid_material", "每条消息可共享一份不超过 64 KiB 的 UTF-8 纯文本资料。")
	case mailbox.Is(err, "invalid_avatar"):
		s.writeError(w, 400, "invalid_avatar", "请选择内置头像。")
	case mailbox.Is(err, "invalid_member_name"):
		s.writeError(w, 400, "invalid_member_name", "显示名限 1–32 个字，可用中英文、数字、短横线或下划线。")
	case mailbox.Is(err, "duplicate_member_name"):
		s.writeError(w, 409, "duplicate_member_name", "房间已有同名成员，请换一个名字。")
	default:
		s.writeError(w, 503, "group_unavailable", "无法读取协作邮箱，请在本机检查连接与邮箱版本。")
	}
	return true
}
