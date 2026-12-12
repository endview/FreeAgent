package chatui

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/harness"
	"github.com/endview/freeagent/internal/mailbox"
)

func (s *Server) groupRoomAPI(w http.ResponseWriter, r *http.Request) bool {
	var op string
	var q harness.GroupRoomRequest
	switch r.URL.Path {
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
				Upload     *coord.MaterialInput `json:"upload,omitempty"`
				MaterialID string               `json:"material_id,omitempty"`
				UseTools   bool                 `json:"use_tools,omitempty"`
				GroupID    string               `json:"group_id"`
				Revision   int64                `json:"revision"`
				RequestID  string               `json:"request_id"`
				Text       string               `json:"text"`
				Targets    []string             `json:"targets"`
			}
			if !s.readBody(w, r, &post) {
				return true
			}
			op = "send"
			q = harness.GroupRoomRequest{GroupID: post.GroupID, Revision: post.Revision, RequestID: post.RequestID, Text: post.Text, Targets: post.Targets}
			q.Upload, q.MaterialID, q.UseTools = post.Upload, post.MaterialID, post.UseTools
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
				GroupID  string   `json:"group_id"`
				Revision int64    `json:"revision"`
				Members  []string `json:"members"`
				Web      bool     `json:"web"`
			}
			if !s.readBody(w, r, &settings) {
				return true
			}
			op = "configure"
			q = harness.GroupRoomRequest{GroupID: settings.GroupID, Revision: settings.Revision, Members: settings.Members, Web: settings.Web}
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
	case err == nil:
		s.writeJSON(w, 200, result)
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
