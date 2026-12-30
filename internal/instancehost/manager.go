package instancehost

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/endview/freeagent/internal/apppaths"
	"github.com/endview/freeagent/internal/fileops"
)

type Failure struct{ Code, Message string }

func (e *Failure) Error() string      { return e.Message }
func fail(code, message string) error { return &Failure{code, message} }

type Settings struct {
	Revision      uint64   `json:"revision"`
	CoreID        string   `json:"core_id"`
	WorkspaceRoot string   `json:"workspace_root"`
	WorkspaceID   string   `json:"workspace_id"`
	PublicEnabled bool     `json:"public_enabled"`
	PublicNames   []string `json:"public_names"`
}
type Actor struct {
	Public           bool
	AccountID, Epoch string
}
type Command struct {
	Enrollment     *EnrollmentInput `json:"enrollment,omitempty"`
	Access         *RoomAccess      `json:"room_access,omitempty"`
	Responsibility *string          `json:"responsibility,omitempty"`
	DisplayName    *string          `json:"display_name,omitempty"`
	AvatarID       *string          `json:"avatar_id,omitempty"`
	Action         string           `json:"action"`
	RequestKey     string           `json:"request_key"`
	Operation      string           `json:"operation"`
	Target         string           `json:"target"`
	Mailbox        string           `json:"mailbox"`
	ModelSource    string           `json:"model_source"`
	ID             string           `json:"id"`
	Hash           string           `json:"hash"`
	Revision       uint64           `json:"revision"`
	Settings       *Settings        `json:"settings,omitempty"`
	Wizard         *WizardOptions   `json:"wizard,omitempty"`
	Step           int              `json:"step,omitempty"`
}
type Request struct {
	ID             string    `json:"id"`
	Operation      string    `json:"operation"`
	Target         string    `json:"target"`
	Mailbox        string    `json:"mailbox,omitempty"`
	ModelSource    string    `json:"model_source,omitempty"`
	MailboxID      string    `json:"mailbox_id,omitempty"`
	Workspace      string    `json:"workspace,omitempty"`
	Hash           string    `json:"hash"`
	Revision       uint64    `json:"revision"`
	TargetRevision string    `json:"target_revision"`
	Status         string    `json:"status"`
	Created        time.Time `json:"created"`
	Expires        time.Time `json:"expires"`
	Public         bool      `json:"public"`
	AccountID      string    `json:"account_id,omitempty"`
	Epoch          string    `json:"epoch,omitempty"`
	Reason         string    `json:"reason,omitempty"`
}
type Snapshot struct {
	Enrollment *EnrollmentSnapshot `json:"enrollment,omitempty"`
	Supported  bool                `json:"supported"`
	Enabled    bool                `json:"enabled"`
	Local      bool                `json:"local"`
	Revision   uint64              `json:"revision"`
	Instances  []View              `json:"instances"`
	Requests   []Request           `json:"requests"`
	Settings   *Settings           `json:"settings,omitempty"`
	Mailboxes  []Mailbox           `json:"mailboxes,omitempty"`
	Wizards    []Wizard            `json:"wizards,omitempty"`
	Defaults   *WizardDefaults     `json:"defaults,omitempty"`
}
type journal struct {
	Settings Settings  `json:"settings"`
	Requests []Request `json:"requests"`
	Wizards  []Wizard  `json:"wizards,omitempty"`
}
type Manager struct {
	CoreID  string
	Backend Backend
	// Optional trusted default on the primary Owner. Never supplied by HTTP.
	AdminWorkspaceRoot string
	// Authority returns the current host administrator binding, never a password.
	Authority func() (string, string, error)
}

func (m *Manager) load() (journal, string, func(), error) {
	release, err := apppaths.LockPrivateState("host-management")
	if err != nil {
		return journal{}, "", nil, err
	}
	root, err := apppaths.InstanceRoot()
	if err != nil {
		release()
		return journal{}, "", nil, err
	}
	path := filepath.Join(root, "host-management.json")
	j := journal{}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return j, path, release, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16<<20 {
		release()
		return j, "", nil, fail("storage", "主机管理记录不可用")
	}
	f, err := os.Open(path)
	if err != nil {
		release()
		return j, "", nil, err
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, 16<<20))
	d.DisallowUnknownFields()
	if err = d.Decode(&j); err != nil || d.Decode(new(any)) != io.EOF {
		release()
		return j, "", nil, fail("storage", "主机管理记录损坏，未放宽权限")
	}
	if j.Settings.CoreID != "" && j.Settings.CoreID != m.CoreID {
		release()
		return j, "", nil, fail("wrong_host", "请从已登记的主管理 Core 办理")
	}
	return j, path, release, nil
}
func save(path string, j journal) error {
	return saveState(path, j)
}
func saveState(path string, state any) error {
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".host-management-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(raw)
	}
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err == nil {
		err = fileops.Rename(f.Name(), path)
	}
	return err
}
func hash(v any) string {
	raw, _ := json.Marshal(v)
	s := sha256.Sum256(raw)
	return hex.EncodeToString(s[:])
}
func visible(s Settings, v View, a Actor) bool {
	return !a.Public || v.Current || s.PublicEnabled && slices.Contains(s.PublicNames, v.Name)
}
func publicCopy(r Request) Request {
	r.Workspace = ""
	r.AccountID = ""
	r.Epoch = ""
	r.TargetRevision = ""
	return r
}
func (m *Manager) Snapshot(ctx context.Context, a Actor) (Snapshot, error) {
	j, path, release, err := m.load()
	if err != nil {
		return Snapshot{}, err
	}
	defer release()
	rows, err := m.Backend.List(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	result := Snapshot{Enabled: j.Settings.CoreID == m.CoreID && j.Settings.WorkspaceRoot != "", Local: !a.Public, Revision: j.Settings.Revision, Instances: []View{}, Requests: []Request{}}
	if a.Public && !j.Settings.PublicEnabled {
		result.Enabled = m.firstAdminRequest(j.Settings, a)
	}
	result.Supported = true
	if err := m.enrollmentSnapshot(path, j, a, rows, &result); err != nil {
		return Snapshot{}, err
	}
	names, err := loadDisplayNames(path)
	if err != nil {
		return Snapshot{}, err
	}
	for _, v := range rows {
		v.Current = v.CoreID == m.CoreID
		if visible(j.Settings, v, a) {
			v.DisplayName, v.NameRevision = names[v.CoreID].Name, names[v.CoreID].Revision
			v.AvatarID, v.AvatarRevision = names[v.CoreID].AvatarID, names[v.CoreID].AvatarRevision
			v.Responsibility, v.RoleRevision = names[v.CoreID].Responsibility, names[v.CoreID].RoleRevision
			if a.Public {
				v.MailboxID = ""
			}
			result.Instances = append(result.Instances, v)
		}
	}
	for i := len(j.Requests) - 1; i >= 0 && len(result.Requests) < 100; i-- {
		r := j.Requests[i]
		if a.Public && (!r.Public || r.AccountID != a.AccountID || r.Epoch != a.Epoch) {
			continue
		}
		if r.Status == "preview" {
			continue
		}
		if r.Status == "executing" {
			r.Status = "unverified"
			r.Reason = "上次执行未记录结果，请在本机核对；不会自动重试"
		}
		if r.Status == "pending" && time.Now().After(r.Expires) {
			r.Status = "expired"
		}
		if a.Public {
			r = publicCopy(r)
		}
		result.Requests = append(result.Requests, r)
	}
	if !a.Public {
		result.Wizards = j.Wizards
		if b, ok := m.Backend.(WizardBackend); ok {
			defaults, e := b.WizardDefaults(ctx, m.CoreID)
			if e != nil {
				return Snapshot{}, e
			}
			if j.Settings.WorkspaceRoot != "" {
				defaults.WorkspaceRoot = j.Settings.WorkspaceRoot
			}
			result.Defaults = &defaults
		}
		settings := j.Settings
		result.Settings = &settings
		if backend, ok := m.Backend.(PairBackend); ok {
			result.Mailboxes, err = backend.Mailboxes()
			if err != nil {
				return Snapshot{}, err
			}
		}
	}
	return result, nil
}

// Inspect also works after an item leaves the bounded recent-list projection.
func (m *Manager) Inspect(id string, a Actor) (Request, error) {
	j, _, release, err := m.load()
	if err != nil {
		return Request{}, err
	}
	defer release()
	for _, r := range j.Requests {
		if r.ID != id {
			continue
		}
		if a.Public && (!r.Public || r.AccountID != a.AccountID || r.Epoch != a.Epoch) {
			return Request{}, fail("not_found", "管理请求不存在")
		}
		if r.Status == "pending" && time.Now().After(r.Expires) {
			r.Status = "expired"
		}
		if r.Status == "executing" {
			r.Status = "unverified"
		}
		if a.Public {
			r = publicCopy(r)
		}
		return r, nil
	}
	return Request{}, fail("not_found", "管理请求不存在")
}
func (m *Manager) Configure(ctx context.Context, s Settings, revision uint64) error {
	j, path, release, err := m.load()
	if err != nil {
		return err
	}
	defer release()
	if j.Settings.Revision != revision {
		return fail("stale_revision", "设置已变化，请重新读取")
	}
	root, err := fileops.CanonicalPath(s.WorkspaceRoot)
	if err != nil || !filepath.IsAbs(s.WorkspaceRoot) {
		return fail("workspace", "请选择有效的工作区根目录绝对路径")
	}
	if err = validateWorkspace(root); err != nil {
		return err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return err
	}
	s.WorkspaceID, err = fileops.DirectoryIdentity(root)
	if err != nil {
		return err
	}
	rows, err := m.Backend.List(ctx)
	if err != nil {
		return err
	}
	found := false
	for _, v := range rows {
		if v.CoreID == m.CoreID && !v.Named {
			found = true
		}
	}
	if !found {
		return fail("local_only", "只有默认 Core 能登记主管理入口")
	}
	for _, name := range s.PublicNames {
		if !slices.ContainsFunc(rows, func(v View) bool { return v.Name == name }) {
			return fail("target", "公网可见实例尚未登记")
		}
	}
	s.WorkspaceRoot = root
	s.CoreID = m.CoreID
	s.Revision = revision + 1
	j.Settings = s
	return save(path, j)
}

var keyPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{8,96}$`)

func boxOperation(op string) bool { return op == "mailbox.init" || op == "mailbox.start" }
func (m *Manager) boxTarget(op, name string) (Mailbox, error) {
	backend, ok := m.Backend.(MailboxLifecycle)
	if !ok {
		return Mailbox{}, fail("unavailable", "此主机不支持邮箱管理")
	}
	b, e := backend.InspectMailbox(name)
	if e != nil {
		return Mailbox{}, e
	}
	if op == "mailbox.init" && b.State != "absent" {
		return Mailbox{}, fail("conflict", "邮箱已存在，未覆盖")
	}
	if op == "mailbox.start" && (b.CoreID == "" || b.State != "stopped") {
		return Mailbox{}, fail("state", "邮箱不存在、已运行或状态未核实")
	}
	return b, nil
}

func (m *Manager) firstAdminRequest(s Settings, a Actor) bool {
	return a.Public && a.AccountID != "" && a.Epoch != "" && m.AdminWorkspaceRoot != "" &&
		s.Revision == 0 && s.CoreID == "" && s.WorkspaceRoot == ""
}

func (m *Manager) Preview(ctx context.Context, c Command, a Actor) (Request, error) {
	if a.Public && c.Operation == "disable" {
		return Request{}, fail("local_only", "停用只限本机管理员")
	}
	if a.Public && boxOperation(c.Operation) {
		return Request{}, fail("local_only", "邮箱服务只能从本机管理")
	}
	if !keyPattern.MatchString(c.RequestKey) {
		return Request{}, fail("input", "需要稳定的请求号")
	}
	j, path, release, err := m.load()
	if err != nil {
		return Request{}, err
	}
	defer release()
	if c.Operation == "create" && m.firstAdminRequest(j.Settings, a) {
		root, e := fileops.CanonicalPath(m.AdminWorkspaceRoot)
		if e != nil || root != filepath.Clean(m.AdminWorkspaceRoot) || !filepath.IsAbs(root) || validateWorkspace(root) != nil {
			return Request{}, fail("workspace", "默认工作区根目录不可用，请检查目录位置和权限")
		}
		rows, e := m.Backend.List(ctx)
		if e != nil || !slices.ContainsFunc(rows, func(v View) bool { return !v.Named && v.CoreID == m.CoreID }) {
			return Request{}, fail("target", "请从默认 Core 发起创建申请")
		}
		if e := os.MkdirAll(root, 0700); e != nil {
			return Request{}, fail("workspace", "默认工作区根目录不可写")
		}
		id, e := fileops.DirectoryIdentity(root)
		if e != nil {
			return Request{}, e
		}
		j.Settings = Settings{CoreID: m.CoreID, WorkspaceRoot: root, WorkspaceID: id, Revision: 1, PublicEnabled: true}
	}
	if j.Settings.WorkspaceRoot == "" || a.Public && !j.Settings.PublicEnabled {
		return Request{}, fail("disabled", "请先在本机启用主机管理")
	}
	for _, r := range j.Requests {
		if r.ID == c.RequestKey {
			if r.Operation != c.Operation || r.Target != c.Target || r.Mailbox != c.Mailbox || r.ModelSource != c.ModelSource || r.Public != a.Public || r.AccountID != a.AccountID || r.Epoch != a.Epoch {
				return Request{}, fail("conflict", "同号请求的操作或身份不同")
			}
			if a.Public {
				r = publicCopy(r)
			}
			return r, nil
		}
	}
	if len(j.Requests) >= 4096 {
		return Request{}, fail("capacity", "管理记录已达上限，请在本机维护")
	}
	n := 0
	for _, r := range j.Requests {
		if (r.Status == "pending" || r.Status == "preview") && time.Now().Before(r.Expires) {
			n++
		}
	}
	if n >= 64 {
		return Request{}, fail("capacity", "待处理管理请求已满")
	}
	rows, err := m.Backend.List(ctx)
	if err != nil {
		return Request{}, err
	}
	r := Request{ID: c.RequestKey, Operation: c.Operation, Target: c.Target, Revision: j.Settings.Revision, Status: "preview", Created: time.Now().UTC(), Expires: time.Now().UTC().Add(15 * time.Minute), Public: a.Public, AccountID: a.AccountID, Epoch: a.Epoch}
	if boxOperation(c.Operation) {
		box, e := m.boxTarget(c.Operation, c.Target)
		if e != nil {
			return r, e
		}
		r.MailboxID = box.CoreID
		r.TargetRevision = hash(box)
	} else if c.Operation == "pair" {
		if a.Public {
			return r, fail("local_only", "配对只能在本机办理")
		}
		backend, ok := m.Backend.(PairBackend)
		if !ok {
			return r, fail("unavailable", "当前程序不支持配对")
		}
		at := slices.IndexFunc(rows, func(v View) bool { return v.Name == c.Target })
		if at < 0 {
			return r, fail("target", "目标不存在")
		}
		if c.ModelSource != "local" && c.ModelSource != "official" && c.ModelSource != "relay" {
			return r, fail("source", "请选择实际模型来源")
		}
		boxes, e := backend.Mailboxes()
		if e != nil {
			return r, e
		}
		atBox := slices.IndexFunc(boxes, func(b Mailbox) bool { return b.Name == c.Mailbox })
		if atBox < 0 {
			return r, fail("mailbox", "邮箱未初始化")
		}
		r.TargetRevision = rows[at].Revision
		r.Mailbox = c.Mailbox
		r.ModelSource = c.ModelSource
		r.MailboxID = boxes[atBox].CoreID
	} else if c.Operation == "create" {
		identity, e := fileops.DirectoryIdentity(j.Settings.WorkspaceRoot)
		if e != nil || identity != j.Settings.WorkspaceID {
			return r, fail("workspace", "工作区根目录身份已变化，请在本机重新登记")
		}
		if _, err = apppaths.InstanceDirectory(c.Target); err != nil {
			return r, fail("name", "实例名无效或保留")
		}
		if slices.ContainsFunc(rows, func(v View) bool { return v.Name == c.Target }) {
			return r, fail("conflict", "实例名已存在")
		}
		r.Workspace = filepath.Join(j.Settings.WorkspaceRoot, c.Target)
		actual, e := fileops.CanonicalPath(r.Workspace)
		if e != nil || actual != r.Workspace {
			return r, fail("workspace", "工作区目录身份已变化")
		}
		r.TargetRevision = "absent"
	} else if c.Operation == "start" || c.Operation == "stop" || c.Operation == "disable" {
		at := slices.IndexFunc(rows, func(v View) bool { return v.Name == c.Target })
		if at < 0 {
			return r, fail("target", "实例不可用")
		}
		v := rows[at]
		v.Current = v.CoreID == m.CoreID
		if !visible(j.Settings, v, a) {
			return r, fail("target", "实例不可用")
		}
		if !v.Named || v.Current {
			return r, fail("maintenance", "当前或默认实例只能通过宿主维护")
		}
		if c.Operation == "stop" && v.State != "running" {
			return r, fail("state", "尚未核实运行状态，未准备停止")
		}
		if c.Operation == "start" && v.State == "running" {
			return r, fail("state", "实例已在运行")
		}
		r.TargetRevision = v.Revision
	} else {
		return r, fail("operation", "不支持的主机操作")
	}
	r.Hash = hash(r)
	j.Requests = append(j.Requests, r)
	if err = save(path, j); err != nil {
		return r, err
	}
	if a.Public {
		r = publicCopy(r)
	}
	return r, nil
}
func (m *Manager) Decide(ctx context.Context, c Command, a Actor) (Request, error) {
	// Authentication always precedes the host file lock. Public mutations hold
	// their account decision guard while entering here; reversing this order
	// during local approval would deadlock with a concurrent public submission.
	account, epoch := "", ""
	var authorityErr error
	if !a.Public && m.Authority != nil {
		account, epoch, authorityErr = m.Authority()
	}
	j, path, release, err := m.load()
	if err != nil {
		return Request{}, err
	}
	defer release()
	i := slices.IndexFunc(j.Requests, func(r Request) bool { return r.ID == c.ID })
	if i < 0 {
		return Request{}, fail("not_found", "管理请求不存在")
	}
	r := j.Requests[i]
	if a.Public {
		if !r.Public || a.AccountID == "" || a.Epoch == "" || r.AccountID != a.AccountID || r.Epoch != a.Epoch {
			return Request{}, fail("not_found", "管理请求不存在")
		}
		if c.Action != "submit" && (c.Action != "approve" || !slices.Contains([]string{"create", "start", "stop"}, r.Operation)) {
			return Request{}, fail("local_only", "仅支持确认自己的创建、启动和停止请求")
		}
		if c.Operation != "" && c.Operation != r.Operation || c.Target != "" && c.Target != r.Target {
			return Request{}, fail("stale_revision", "操作与原请求不一致")
		}
		if c.Action == "approve" && r.Status == "preview" {
			return Request{}, fail("not_submitted", "请先提交原申请")
		}
	}
	if r.Hash != c.Hash || r.Revision != c.Revision {
		return Request{}, fail("stale_revision", "请核对原请求和预览摘要")
	}
	output := func() (Request, error) {
		j.Requests[i] = r
		if err = save(path, j); err != nil {
			return r, err
		}
		if a.Public {
			r = publicCopy(r)
		}
		return r, nil
	}
	// A committed execution marker is never replayed after timeout, crash or lost response.
	if r.Status != "preview" && r.Status != "pending" {
		if r.Status == "executing" {
			r.Status = "unverified"
		}
		if a.Public {
			r = publicCopy(r)
		}
		return r, nil
	}
	if time.Now().After(r.Expires) {
		r.Status = "expired"
		return output()
	}
	if c.Action == "reject" {
		r.Status = "rejected"
		return output()
	}
	if r.Revision != j.Settings.Revision {
		return r, fail("stale_revision", "主机授权已变化，必须重新预览")
	}
	if a.Public {
		if !j.Settings.PublicEnabled {
			return r, fail("disabled", "公网管理申请已关闭")
		}
		if c.Action == "submit" {
			r.Status = "pending"
			return output()
		}
	}
	if c.Action != "approve" && c.Action != "submit" {
		return r, fail("action", "无效的决定")
	}
	if r.Public && !a.Public {
		if r.Operation == "disable" {
			return r, fail("local_only", "停用只限本机管理员")
		}
		if m.Authority == nil {
			return r, fail("account", "无法核实申请人的账号")
		}
		if authorityErr != nil || account != r.AccountID || epoch != r.Epoch {
			return r, fail("account", "申请人的管理账号已变化，请重新申请")
		}
	}
	rows, err := m.Backend.List(ctx)
	if err != nil {
		return r, err
	}
	at := slices.IndexFunc(rows, func(v View) bool { return v.Name == r.Target })
	if boxOperation(r.Operation) {
		if r.Public || a.Public {
			return r, fail("local_only", "邮箱服务只能从本机管理")
		}
		box, e := m.boxTarget(r.Operation, r.Target)
		if e != nil || hash(box) != r.TargetRevision {
			return r, fail("stale_revision", "邮箱身份或状态已变化，请重新预览")
		}
	} else if r.Operation == "create" {
		if r.Public {
			state, e := readEnrollments(path)
			if e != nil {
				return r, e
			}
			if state.Grant.Enabled {
				if e = checkCapacity(state, rows, ""); e != nil {
					return r, e
				}
			}
		}
		identity, e := fileops.DirectoryIdentity(j.Settings.WorkspaceRoot)
		if e != nil || identity != j.Settings.WorkspaceID {
			return r, fail("stale_revision", "工作区根目录身份已变化")
		}
		if at >= 0 {
			return r, fail("stale_revision", "实例已存在，未覆盖")
		}
		actual, e := fileops.CanonicalPath(filepath.Join(j.Settings.WorkspaceRoot, r.Target))
		if e != nil || actual != r.Workspace {
			return r, fail("stale_revision", "工作区身份已变化")
		}
	} else if r.Operation == "pair" {
		if at < 0 || rows[at].Revision != r.TargetRevision {
			return r, fail("stale_revision", "目标实例已变化")
		}
		backend, ok := m.Backend.(PairBackend)
		if !ok {
			return r, fail("unavailable", "无法配对")
		}
		boxes, e := backend.Mailboxes()
		if e != nil || !slices.ContainsFunc(boxes, func(b Mailbox) bool { return b.Name == r.Mailbox && b.CoreID == r.MailboxID }) {
			return r, fail("stale_revision", "邮箱身份已变化")
		}
	} else {
		if at < 0 || !rows[at].Named || rows[at].CoreID == m.CoreID || rows[at].Revision != r.TargetRevision {
			return r, fail("stale_revision", "目标实例已变化，请重新预览")
		}
		if r.Public && !slices.Contains(j.Settings.PublicNames, r.Target) {
			return r, fail("target", "目标的公网授权已撤回")
		}
	}
	r.Status = "executing"
	j.Requests[i] = r
	if err = save(path, j); err != nil {
		return r, err
	}
	switch r.Operation {
	case "mailbox.init":
		_, err = m.Backend.(MailboxLifecycle).InitMailbox(ctx, r.Target)
	case "mailbox.start":
		_, err = m.Backend.(MailboxLifecycle).StartMailbox(ctx, r.Target, r.MailboxID)
	case "pair":
		err = m.Backend.(PairBackend).Pair(ctx, r.Target, r.Mailbox, r.ModelSource)
	case "create":
		if b, ok := m.Backend.(interface {
			create(context.Context, string, string, *string) error
		}); ok && r.Public {
			var id string
			err = b.create(ctx, r.Target, r.Workspace, &id)
			if err == nil {
				err = recordCreation(path, r, id)
			}
		} else {
			err = m.Backend.Create(ctx, r.Target, r.Workspace)
		}
	case "start":
		err = m.Backend.Start(ctx, r.Target)
	case "stop":
		err = m.Backend.Stop(ctx, r.Target)
	case "disable":
		if backend, ok := m.Backend.(interface {
			Disable(context.Context, string) error
		}); ok {
			err = backend.Disable(ctx, r.Target)
		} else {
			err = fail("unavailable", "此主机不支持停用")
		}
	}
	if err != nil {
		r.Status = "unverified"
		r.Reason = "未确认操作完成，请在本机核对实例；不会自动重试"
		var details *Failure
		if r.Operation == "disable" && errors.As(err, &details) {
			r.Reason = details.Message
		}
	} else {
		r.Status = "done"
	}
	return output()
}
