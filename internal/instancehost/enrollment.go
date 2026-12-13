package instancehost

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/endview/freeagent/internal/apppaths"
	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/corename"
	"github.com/endview/freeagent/internal/fileops"
	"github.com/endview/freeagent/internal/postgres"
)

// A grant is set at the trusted host, separate from ordinary public creation.
// No paths, provider arguments or membership lists come from a public form.
type RoomAccess struct {
	Enabled    bool     `json:"enabled"`
	Revision   uint64   `json:"revision"`
	Mailbox    string   `json:"mailbox,omitempty"`
	Limit      int      `json:"limit"`
	AllowCopy  bool     `json:"allow_copy"`
	AllowTools bool     `json:"allow_tools"`
	FirstRoom  bool     `json:"first_room"`
	Existing   []string `json:"existing,omitempty"`
	ModelID    string   `json:"model_id,omitempty"`
}
type EnrollmentInput struct {
	Name           string `json:"name"`
	ExistingID     string `json:"existing_id,omitempty"`
	Avatar         string `json:"avatar,omitempty"`
	Responsibility string `json:"responsibility,omitempty"`
	Replies        bool   `json:"replies"`
	Tools          bool   `json:"tools"`
}
type EnrollmentView struct {
	ID        string          `json:"id"`
	Hash      string          `json:"hash"`
	Input     EnrollmentInput `json:"input"`
	CoreID    string          `json:"core_id,omitempty"`
	Model     string          `json:"model"`
	Copy      bool            `json:"copy"`
	FirstRoom bool            `json:"first_room,omitempty"`
	Step      int             `json:"step"`
	State     string          `json:"state"`
	Reason    string          `json:"reason,omitempty"`
	Expires   time.Time       `json:"expires"`
}
type EnrollmentSnapshot struct {
	Access  RoomAccess        `json:"access"`
	Members []View            `json:"members,omitempty"`
	Plans   []EnrollmentView  `json:"plans,omitempty"`
	Created map[string]string `json:"created,omitempty"`
	Reason  string            `json:"reason,omitempty"`
}
type roomGrant struct {
	RoomAccess
	Host, Account, Epoch, MailboxID, ModelPin string
	HostRevision                              uint64
}
type creationBinding struct{ ID, Account, Epoch, Name string }
type enrollmentPlan struct {
	View           EnrollmentView
	Wizard         Wizard
	Grant          uint64
	Account, Epoch string
	RoomRevision   int64
}
type enrollments struct {
	Grant   roomGrant
	Created map[string]creationBinding
	Plans   []enrollmentPlan
}

// Keep the old strict host journal readable on rollback. All access to this
// companion file shares the host-management lock.
func enrollmentPath(path string) string {
	return filepath.Join(filepath.Dir(path), "room-enrollment.json")
}
func readEnrollments(path string) (enrollments, error) {
	var s enrollments
	p := enrollmentPath(path)
	fi, e := os.Lstat(p)
	if errors.Is(e, os.ErrNotExist) {
		return s, nil
	}
	if e != nil || !fi.Mode().IsRegular() || fi.Size() > 16<<20 {
		return s, fail("storage", "接入记录不可用")
	}
	raw, e := os.ReadFile(p)
	if e != nil || json.Unmarshal(raw, &s) != nil {
		return s, fail("storage", "接入记录无法核验")
	}
	return s, nil
}
func recordCreation(path string, r Request, id string) error {
	if id == "" {
		return fail("identity", "未取得实例身份")
	}
	s, err := readEnrollments(path)
	if err != nil {
		return err
	}
	if s.Created == nil {
		s.Created = make(map[string]creationBinding)
	}
	s.Created[r.ID] = creationBinding{id, r.AccountID, r.Epoch, r.Target}
	return saveState(enrollmentPath(path), s)
}
func (g roomGrant) permits(s Settings, a Actor) bool {
	return g.Enabled && s.PublicEnabled && g.Host == s.CoreID && g.HostRevision == s.Revision &&
		a.Public && a.AccountID != "" && a.Epoch != "" && g.Account == a.AccountID && g.Epoch == a.Epoch
}
func (s enrollments) authorized(j journal, a Actor, v View) bool {
	if !v.Named || v.CoreID == "" || !s.Grant.permits(j.Settings, a) {
		return false
	}
	if slices.Contains(s.Grant.Existing, v.CoreID) {
		return true
	}
	for _, p := range s.Plans {
		if p.Account == a.AccountID && p.Epoch == a.Epoch && p.View.Input.ExistingID == "" && p.View.CoreID == v.CoreID && p.View.Input.Name == v.Name {
			return true
		}
	}
	for _, r := range j.Requests {
		b, ok := s.Created[r.ID]
		if ok && r.Public && r.Operation == "create" && r.Status == "done" && b.Account == a.AccountID && b.Epoch == a.Epoch && b.ID == v.CoreID && b.Name == v.Name && r.Target == v.Name {
			return true
		}
	}
	return false
}
func (m *Manager) enrollmentSnapshot(path string, j journal, a Actor, rows []View, out *Snapshot) error {
	s, e := readEnrollments(path)
	if e != nil {
		return e
	}
	g := s.Grant
	if !a.Public {
		out.Enrollment = &EnrollmentSnapshot{Access: g.RoomAccess}
		if g.Enabled && g.HostRevision != j.Settings.Revision {
			out.Enrollment.Reason = "主机设置已变，请重新授权"
		}
		return nil
	}
	if !g.permits(j.Settings, a) {
		return nil
	}
	info := &EnrollmentSnapshot{Access: RoomAccess{Enabled: true, Revision: g.Revision, ModelID: g.ModelID, Limit: g.Limit, AllowTools: g.AllowTools, AllowCopy: g.AllowCopy, FirstRoom: g.FirstRoom}, Created: map[string]string{}}
	names, e := loadDisplayNames(path)
	if e != nil {
		return e
	}
	for _, v := range rows {
		if !s.authorized(j, a, v) {
			continue
		}
		d := names[v.CoreID]
		for _, req := range j.Requests {
			b := s.Created[req.ID]
			if req.Public && req.Operation == "create" && req.Status == "done" && b.ID == v.CoreID && b.Name == v.Name && req.Target == v.Name && b.Account == a.AccountID && b.Epoch == a.Epoch {
				info.Created[req.ID] = v.CoreID
			}
		}
		info.Members = append(info.Members, View{Name: v.Name, CoreID: v.CoreID, State: v.State, Model: v.Model, Named: true, Paired: v.Paired, DisplayName: d.Name, AvatarID: d.AvatarID, Responsibility: d.Responsibility})
	}
	for i := len(s.Plans) - 1; i >= 0 && len(info.Plans) < 100; i-- {
		p := s.Plans[i]
		if p.Grant != g.Revision || p.Account != a.AccountID || p.Epoch != a.Epoch {
			continue
		}
		if p.View.State == "preview" && time.Now().After(p.View.Expires) {
			continue
		}
		info.Plans = append(info.Plans, p.View)
	}
	out.Enrollment = info
	return nil
}

type enrollmentBackend interface {
	WizardBackend
	enrollmentRoom(context.Context, string, *coord.Command) (coord.GroupView, error)
	InspectMailbox(string) (Mailbox, error)
	enrollStep(context.Context, *enrollmentPlan, roomGrant, int) error
}

func sourcePin(d WizardDefaults) string {
	return hash([]any{d.SourceCoreID, d.ModelID, d.Model, d.ProfileID, d.SourceRevision, d.Protocol, d.BaseURL})
}
func checkRoom(ctx context.Context, b enrollmentBackend, g roomGrant) (coord.GroupView, error) {
	box, e := b.InspectMailbox(g.Mailbox)
	if e != nil || box.State != "running" || box.CoreID == "" || box.CoreID != g.MailboxID {
		return coord.GroupView{}, fail("mailbox", "协作服务不可用或身份已变，请在本机核对")
	}
	room, e := b.enrollmentRoom(ctx, g.Host, nil)
	if e == nil && g.FirstRoom && room.State == "unconfigured" && room.GroupID == box.CoreID && room.Self == g.Host && room.Revision == 0 {
		return room, nil
	}
	if e != nil || room.GroupID != box.CoreID || room.Self != g.Host || room.State != "ready" || room.Owner != g.Host || !room.Web || room.Paused {
		return coord.GroupView{}, fail("room", "需由本机建房方开启当前讨论室的公网访问，并确认房间未暂停")
	}
	return room, nil
}

// SetRoomAccess is available only through the trusted default host.
func (m *Manager) SetRoomAccess(ctx context.Context, policy RoomAccess, a Actor) error {
	if a.Public {
		return fail("local_only", "请在主机本机设置授权")
	}
	b, ok := m.Backend.(enrollmentBackend)
	if !ok {
		return fail("disabled", "此主机不支持讨论室接入")
	}
	var account, epoch string
	if policy.Enabled {
		if m.Authority == nil {
			return fail("account", "请先设置管理账号")
		}
		var e error
		account, epoch, e = m.Authority()
		if e != nil || account == "" || epoch == "" {
			return fail("account", "请先设置管理账号")
		}
	}
	j, path, release, e := m.load()
	if e != nil {
		return e
	}
	defer release()
	s, e := readEnrollments(path)
	if e != nil {
		return e
	}
	if policy.Revision != s.Grant.Revision {
		return fail("stale_revision", "接入授权已变，请刷新")
	}
	policy.Revision++
	g := roomGrant{RoomAccess: policy, Host: m.CoreID, Account: account, Epoch: epoch, HostRevision: j.Settings.Revision}
	if policy.Enabled {
		if !j.Settings.PublicEnabled || j.Settings.WorkspaceRoot == "" || j.Settings.CoreID != m.CoreID {
			return fail("disabled", "请先登记工作区并开启公网管理")
		}
		if policy.Limit < 1 || policy.Limit > 32 {
			return fail("input", "实例上限须在 1 到 32 之间")
		}
		rows, e := m.Backend.List(ctx)
		if e != nil {
			return e
		}
		for _, id := range policy.Existing {
			if !slices.ContainsFunc(rows, func(v View) bool { return v.Named && v.CoreID == id && id != m.CoreID }) {
				return fail("target", "请重新核对授权成员")
			}
		}
		box, e := b.InspectMailbox(policy.Mailbox)
		if e != nil || box.CoreID == "" {
			return fail("mailbox", "请选择已运行的协作邮箱")
		}
		g.MailboxID = box.CoreID
		room, e := checkRoom(ctx, b, g)
		if e != nil {
			return e
		}
		g.FirstRoom = room.State == "unconfigured"
		d, e := b.WizardDefaults(ctx, m.CoreID)
		if e != nil || d.ModelID == "" || policy.ModelID != d.ModelID {
			return fail("model", "请先配置并核对默认模型")
		}
		if d.ProfileID != "" && !policy.AllowCopy {
			return fail("model", "该模型需要单独授权复制 Provider 配置")
		}
		g.ModelPin = sourcePin(d)
	} else {
		g = roomGrant{RoomAccess: RoomAccess{Revision: policy.Revision}}
	}
	s.Grant = g
	return saveState(enrollmentPath(path), s)
}

func checkCapacity(s enrollments, rows []View, except string) error {
	count := 0
	for _, v := range rows {
		if v.Named {
			count++
		}
	}
	for _, p := range s.Plans {
		if p.View.ID != except && p.View.Input.ExistingID == "" && p.View.CoreID == "" && p.View.State == "running" && p.Grant == s.Grant.Revision {
			count++
		}
	}
	if count >= s.Grant.Limit {
		return fail("capacity", "已达主机允许的实例上限")
	}
	return nil
}

func (m *Manager) Enroll(ctx context.Context, c Command, a Actor) (EnrollmentView, error) {
	var none EnrollmentView
	b, ok := m.Backend.(enrollmentBackend)
	if !ok || !a.Public {
		return none, fail("disabled", "请使用已授权的公网管理入口")
	}
	j, path, release, e := m.load()
	if e != nil {
		return none, e
	}
	defer release()
	state, e := readEnrollments(path)
	if e != nil {
		return none, e
	}
	g := state.Grant
	if !g.permits(j.Settings, a) {
		return none, fail("disabled", "接入授权不可用，请联系主机管理员")
	}
	root, e := fileops.DirectoryIdentity(j.Settings.WorkspaceRoot)
	if e != nil || root != j.Settings.WorkspaceID {
		return none, fail("workspace", "主机工作区身份已变")
	}
	if c.Action == "enroll.preview" {
		if c.Enrollment == nil || !keyPattern.MatchString(c.RequestKey) || c.Revision != g.Revision {
			return none, fail("stale_revision", "请刷新后重新预览")
		}
		in := *c.Enrollment
		in.Name = strings.TrimSpace(in.Name)
		in.Responsibility = strings.TrimSpace(in.Responsibility)
		if !corename.ValidAvatar(in.Avatar) || !validResponsibility(in.Responsibility) || in.Tools && (!in.Replies || !g.AllowTools) {
			return none, fail("input", "请核对成员信息与资料授权")
		}
		for _, p := range state.Plans {
			if p.View.ID == c.RequestKey {
				if p.Grant != g.Revision || p.View.Input != in || p.Account != a.AccountID || p.Epoch != a.Epoch {
					return none, fail("conflict", "接入请求已变化")
				}
				return p.View, nil
			}
		}
		state.Plans = slices.DeleteFunc(state.Plans, func(p enrollmentPlan) bool { return p.View.State == "preview" && time.Now().After(p.View.Expires) })
		if len(state.Plans) >= 1024 {
			return none, fail("capacity", "接入记录已满，请在主机检查")
		}
		d, e := b.WizardDefaults(ctx, m.CoreID)
		if e != nil || sourcePin(d) != g.ModelPin {
			return none, fail("stale_revision", "源模型或凭据已变，请在本机重新授权")
		}
		room, e := checkRoom(ctx, b, g)
		if e != nil {
			return none, e
		}
		rows, e := m.Backend.List(ctx)
		if e != nil {
			return none, e
		}
		if _, e = apppaths.InstanceDirectory(in.Name); e != nil {
			return none, fail("name", "实例名无效或保留")
		}
		w := Wizard{ID: postgres.ID(), Source: d, MailboxID: g.MailboxID, RootID: root, AutoWorkspace: true, SettingsRevision: g.HostRevision}
		w.Options = WizardOptions{Name: in.Name, WorkspaceRoot: j.Settings.WorkspaceRoot, Workspace: filepath.Join(j.Settings.WorkspaceRoot, in.Name), Mailbox: g.Mailbox, ModelSource: d.ModelSource, ReuseProvider: true}
		if w.Options.ModelSource == "" {
			w.Options.ModelSource = "relay"
		}
		model := d.ModelID
		if in.ExistingID == "" {
			if e = checkCapacity(state, rows, ""); e != nil {
				return none, e
			}
			if slices.ContainsFunc(rows, func(v View) bool { return v.Name == in.Name }) {
				return none, fail("conflict", "该名称不可用，请选择已有成员或更换名称")
			}
			if _, e = os.Lstat(w.Options.Workspace); !errors.Is(e, os.ErrNotExist) {
				return none, fail("workspace", "工作区已占用或不可用")
			}
		} else {
			at := slices.IndexFunc(rows, func(v View) bool { return v.CoreID == in.ExistingID && v.Name == in.Name })
			if at < 0 || !state.authorized(j, a, rows[at]) || in.Avatar != "" || in.Responsibility != "" {
				return none, fail("target", "未授权的接入目标")
			}
			if e = bindExisting(&w, rows[at]); e != nil {
				return none, e
			}
			if !w.Options.ReuseProvider {
				model = rows[at].Model
			}
		}
		if !slices.Contains(room.Members, w.CoreID) && len(room.Members) >= 33 {
			return none, fail("capacity", "讨论室已满")
		}
		v := EnrollmentView{ID: c.RequestKey, Input: in, CoreID: w.CoreID, Model: model, Copy: w.Options.ReuseProvider && d.ProfileID != "", Expires: time.Now().UTC().Add(15 * time.Minute), State: "preview"}
		v.FirstRoom = room.State == "unconfigured"
		p := enrollmentPlan{View: v, Wizard: w, Grant: g.Revision, Account: a.AccountID, Epoch: a.Epoch, RoomRevision: room.Revision}
		p.View.Hash = hash(p)
		state.Plans = append(state.Plans, p)
		return p.View, saveState(enrollmentPath(path), state)
	}
	idx := slices.IndexFunc(state.Plans, func(p enrollmentPlan) bool {
		return p.View.ID == c.ID && p.Account == a.AccountID && p.Epoch == a.Epoch && p.Grant == g.Revision
	})
	if idx < 0 {
		return none, fail("not_found", "接入计划不存在或授权已变化")
	}
	p := &state.Plans[idx]
	v := &p.View
	if c.Action != "enroll.step" || v.Hash != c.Hash || c.Step < 1 || c.Step > 8 {
		return none, fail("stale_revision", "请核对原接入计划")
	}
	if c.Step <= v.Step {
		return *v, nil
	}
	if c.Step != v.Step+1 || time.Now().After(v.Expires) {
		return none, fail("expired", "请重新预览剩余接入步骤")
	}
	if c.Step == 1 && v.Input.ExistingID == "" {
		rows, e := m.Backend.List(ctx)
		if e != nil {
			return none, e
		}
		at := slices.IndexFunc(rows, func(row View) bool { return row.Name == v.Input.Name })
		if at < 0 {
			if e = checkCapacity(state, rows, v.ID); e != nil {
				return none, e
			}
		}
	}
	if p.Wizard.Options.ReuseProvider && c.Step <= 3 {
		current, e := b.WizardDefaults(ctx, m.CoreID)
		if e != nil || sourcePin(current) != g.ModelPin {
			return none, fail("stale_revision", "模型或凭据已变化，请在本机重新授权")
		}
	}
	room, e := checkRoom(ctx, b, g)
	if e != nil {
		return none, e
	}
	if room.Revision != p.RoomRevision && !(c.Step == 8 && v.State != "preview" && room.Revision == p.RoomRevision+1 && slices.Contains(room.Members, v.CoreID)) {
		return none, fail("stale_revision", "房间成员或权限已变化，请重新预览")
	}
	v.State, v.Reason = "running", ""
	if e = saveState(enrollmentPath(path), state); e != nil {
		return none, e
	}
	e = b.enrollStep(ctx, p, g, c.Step)
	if e == nil && c.Step == 1 {
		e = saveEnrollmentIdentity(path, p)
	}
	if e != nil {
		v.State = "paused"
		v.Reason = "这一步尚未确认，请核实后继续接入"
		var f *Failure
		if errors.As(e, &f) {
			v.Reason = f.Message
		}
	} else {
		v.CoreID = p.Wizard.CoreID
		v.Step = c.Step
		if v.Step == 8 {
			v.State = "done"
		}
	}
	return *v, saveState(enrollmentPath(path), state)
}
func saveEnrollmentIdentity(path string, p *enrollmentPlan) error {
	in := p.View.Input
	if in.Avatar == "" && in.Responsibility == "" {
		return nil
	}
	names, err := loadDisplayNames(path)
	if err != nil {
		return err
	}
	id := p.Wizard.CoreID
	v := names[id]
	if in.Avatar != "" && in.Avatar != v.AvatarID {
		v.AvatarID = in.Avatar
		v.AvatarRevision++
	}
	if in.Responsibility != "" && v.Responsibility != in.Responsibility {
		v.Responsibility = in.Responsibility
		v.RoleRevision++
	}
	names[id] = v
	return saveState(namesPath(path), names)
}
