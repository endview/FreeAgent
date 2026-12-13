package instancehost

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/endview/freeagent/internal/corename"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

type displayName struct {
	Responsibility string `json:"responsibility,omitempty"`
	RoleRevision   uint64 `json:"role_revision,omitempty"`
	AvatarID       string `json:"avatar_id,omitempty"`
	AvatarRevision uint64 `json:"avatar_revision,omitempty"`
	Name           string `json:"name"`
	Revision       uint64 `json:"revision"`
}

// Keep new metadata out of the host journal: older binaries read it strictly.
func namesPath(journal string) string {
	return filepath.Join(filepath.Dir(journal), "core-display-names.json")
}
func loadDisplayNames(journal string) (map[string]displayName, error) {
	path := namesPath(journal)
	names := map[string]displayName{}
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return names, nil
	}
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
		return nil, fail("storage", "实例显示名记录不可用")
	}
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &names) != nil || names == nil {
		return nil, fail("storage", "实例显示名记录不可用")
	}
	return names, nil
}

func validResponsibility(s string) bool {
	return utf8.RuneCountInString(s) <= 64 && strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

func (m *Manager) Rename(ctx context.Context, c Command, a Actor) error {
	j, path, release, err := m.load()
	if err != nil {
		return err
	}
	defer release()
	if a.Public && (!j.Settings.PublicEnabled || j.Settings.CoreID != m.CoreID || a.AccountID == "" || a.Epoch == "") {
		return fail("disabled", "公网主机管理未开启")
	}
	rows, err := m.Backend.List(ctx)
	if err != nil {
		return err
	}
	found := false
	for _, v := range rows {
		v.Current = v.CoreID == m.CoreID
		if c.ID != "" && v.CoreID == c.ID && v.Name == c.Target && visible(j.Settings, v, a) {
			found = true
		}
	}
	if !found {
		return fail("target", "实例不在管理范围内")
	}
	names, err := loadDisplayNames(path)
	if err != nil {
		return err
	}
	old := names[c.ID]
	if c.Action == "responsibility" {
		if c.Responsibility == nil || !validResponsibility(*c.Responsibility) {
			return fail("input", "职责限 64 个可显示字符")
		}
		if c.Revision != old.RoleRevision {
			return fail("stale_revision", "成员职责已变化，请刷新后重试")
		}
		old.Responsibility = strings.TrimSpace(*c.Responsibility)
		old.RoleRevision++
		names[c.ID] = old
		return saveState(namesPath(path), names)
	}
	if c.Action == "avatar" {
		if c.AvatarID == nil || !corename.ValidAvatar(*c.AvatarID) {
			return fail("input", "请选择内置头像")
		}
		if c.Revision != old.AvatarRevision {
			return fail("stale_revision", "头像已变化，请刷新后重试")
		}
		if old.AvatarID == *c.AvatarID {
			return nil
		}
		old.AvatarID = *c.AvatarID
		old.AvatarRevision++
		names[c.ID] = old
		return saveState(namesPath(path), names)
	}
	if c.Revision != old.Revision {
		return fail("stale_revision", "显示名已变化，请刷新后重试")
	}
	if c.DisplayName == nil {
		return fail("input", "缺少显示名")
	}
	name, valid := corename.Normalize(*c.DisplayName)
	if !valid {
		return fail("input", "限 1–32 个中英文字、数字、短横线或下划线")
	}
	for _, v := range rows {
		if name != "" && v.CoreID != c.ID && (strings.EqualFold(v.Name, name) || strings.EqualFold(names[v.CoreID].Name, name) || strings.EqualFold(v.CoreID, name)) {
			return fail("duplicate_member_name", "此显示名不可用，请换一个名字")
		}
	}
	if old.Name == name {
		return nil
	}
	old.Name = name
	old.Revision++
	names[c.ID] = old
	return saveState(namesPath(path), names)
}
