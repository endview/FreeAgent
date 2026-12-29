package apppaths

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/endview/freeagent/internal/fileops"
)

// Instance is routing metadata, never a credential or a process lease.
type Instance struct {
	Name     string `json:"name"`
	CoreID   string `json:"core_id"`
	DataDir  string `json:"data_dir"`
	KeysFile string `json:"keys_file"`
	Named    bool   `json:"named"`
}

type instanceIndex struct {
	Version   int        `json:"version"`
	Instances []Instance `json:"instances"`
}

var instanceName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)

func InstanceRoot() (string, error) {
	dirs, err := PrivateStateDirs()
	if err != nil {
		return "", err
	}
	return fileops.CanonicalPath(dirs[0])
}

func InstanceDirectory(name string) (string, error) {
	if !instanceName.MatchString(name) || name == "default" {
		return "", errors.New("instances: use a lowercase name, starting with a letter; default is reserved")
	}
	root, err := InstanceRoot()
	if err != nil {
		return "", err
	}
	path, err := fileops.CanonicalPath(filepath.Join(root, "instances", name))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("instances: named instance must stay inside private state")
	}
	return path, nil
}

func instanceIndexPath() (string, error) {
	root, err := InstanceRoot()
	return filepath.Join(root, "instances.json"), err
}

func readInstances(path string) (instanceIndex, error) {
	index := instanceIndex{Version: 1}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return index, nil
	}
	if err != nil {
		return index, err
	}
	if !info.Mode().IsRegular() || info.Size() > 4<<20 {
		return index, errors.New("instances: damaged index file")
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return index, nil
	}
	if err != nil {
		return index, err
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, 4<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(&index); err != nil {
		return index, fmt.Errorf("instances: damaged index: %w", err)
	}
	if d.Decode(new(any)) != io.EOF || index.Version != 1 {
		return index, errors.New("instances: unsupported or damaged index")
	}
	ids, names, paths := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, item := range index.Instances {
		if err := validateNamedInstance(item); err != nil {
			return index, err
		}
		data, err := fileops.CanonicalPath(item.DataDir)
		if err != nil || data != item.DataDir || !filepath.IsAbs(item.KeysFile) || item.CoreID == "" || !instanceName.MatchString(item.Name) || ids[item.CoreID] || names[item.Name] || paths[pathKey(data)] {
			return index, errors.New("instances: conflicting or damaged index")
		}
		ids[item.CoreID], names[item.Name], paths[pathKey(data)] = true, true, true
	}
	return index, nil
}

func Instances() ([]Instance, error) {
	path, err := instanceIndexPath()
	if err != nil {
		return nil, err
	}
	index, err := readInstances(path)
	return index.Instances, err
}

func FindInstance(name string) (Instance, error) {
	items, err := Instances()
	if err != nil {
		return Instance{}, err
	}
	for _, item := range items {
		if item.Name == name {
			return item, nil
		}
	}
	return Instance{}, fmt.Errorf("instances: unknown instance %q", name)
}

// CheckRestoreTarget is a read-only preflight, not a substitute for the
// locked registration check on every writable open.
func CheckRestoreTarget(coreID, target string) error {
	dir, err := fileops.CanonicalPath(target)
	if err != nil {
		return err
	}
	items, err := Instances()
	if err != nil {
		return err
	}
	for _, item := range items {
		sameDir := pathKey(item.DataDir) == pathKey(dir)
		if (item.CoreID == coreID) != sameDir {
			return errors.New("instances: restore identity conflicts with a registered Core; use backup-verify or stop the original instance, archive its directory and restore to its original path")
		}
	}
	return nil
}

// RegisterInstance serializes validation and publication across processes.
// All writable Store entry points call this before execution recovery.
func RegisterInstance(item Instance) (Instance, error) {
	var err error
	item.DataDir, err = fileops.CanonicalPath(item.DataDir)
	if err != nil {
		return item, err
	}
	item.KeysFile, err = fileops.CanonicalPath(item.KeysFile)
	if err != nil {
		return item, err
	}
	if item.CoreID == "" {
		return item, errors.New("instances: missing core identity")
	}
	if err = validateNamedInstance(item); err != nil {
		return item, err
	}
	path, err := instanceIndexPath()
	if err != nil {
		return item, err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return item, err
	}
	unlock, err := lockInstanceIndex(path + ".lock")
	if err != nil {
		return item, err
	}
	defer unlock()
	index, err := readInstances(path)
	if err != nil {
		return item, err
	}
	for _, old := range index.Instances {
		if old.CoreID == item.CoreID || pathKey(old.DataDir) == pathKey(item.DataDir) {
			if old.CoreID != item.CoreID || pathKey(old.DataDir) != pathKey(item.DataDir) {
				return item, errors.New("instances: duplicate core identity in another directory; copied data cannot start")
			}
			if item.Name != "" && old.Name != item.Name {
				return item, errors.New("instances: directory already registered under another name")
			}
			if pathKey(old.KeysFile) != pathKey(item.KeysFile) {
				return item, errors.New("instances: registered credential path differs; refusing credential fallback")
			}
			return old, nil
		}
		if item.Name != "" && item.Name == old.Name {
			return item, errors.New("instances: name already registered")
		}
	}
	if item.Name == "" {
		item.Name = "core-" + item.CoreID
		if data, e := DataDir(); e == nil {
			if data, e = fileops.CanonicalPath(data); e == nil && pathKey(data) == pathKey(item.DataDir) {
				item.Name = "default"
			}
		}
	}
	if !instanceName.MatchString(item.Name) {
		return item, errors.New("instances: invalid name")
	}
	index.Instances = append(index.Instances, item)
	raw, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return item, err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".instances-*")
	if err != nil {
		return item, err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(append(raw, '\n'))
	}
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err == nil {
		err = fileops.Rename(tmp, path)
	}
	return item, err
}

func validateNamedInstance(item Instance) error {
	if !item.Named {
		return nil
	}
	base, err := InstanceDirectory(item.Name)
	if err != nil {
		return err
	}
	data, err := fileops.CanonicalPath(filepath.Join(base, DataFormat))
	if err != nil {
		return err
	}
	keys, err := fileops.CanonicalPath(filepath.Join(base, "keys.json"))
	if err != nil {
		return err
	}
	if pathKey(item.DataDir) != pathKey(data) || pathKey(item.KeysFile) != pathKey(keys) {
		return errors.New("instances: named instance paths must stay in their private directory")
	}
	return nil
}

func InstanceForData(data string) (Instance, bool, error) {
	data, err := fileops.CanonicalPath(data)
	if err != nil {
		return Instance{}, false, err
	}
	items, err := Instances()
	if err != nil {
		return Instance{}, false, err
	}
	for _, item := range items {
		if pathKey(data) == pathKey(item.DataDir) {
			return item, true, nil
		}
	}
	return Instance{}, false, nil
}

func KeysFileFor(data string) (string, error) {
	item, found, err := InstanceForData(data)
	if err != nil {
		return "", err
	}
	if found {
		return item.KeysFile, nil
	}
	root, err := InstanceRoot()
	if err != nil {
		return "", err
	}
	absolute, err := filepath.Abs(data)
	if err != nil {
		return "", err
	}
	resolved, err := fileops.CanonicalPath(data)
	if err != nil {
		return "", err
	}
	for _, path := range []string{absolute, resolved} {
		if filepath.Base(path) == DataFormat && pathKey(filepath.Dir(filepath.Dir(path))) == pathKey(filepath.Join(root, "instances")) {
			if _, err = os.Stat(filepath.Join(path, "postgres.json")); err == nil {
				return "", errors.New("instances: initialized named instance is missing from registry; restore its index, refusing credential fallback")
			} else if !errors.Is(err, os.ErrNotExist) {
				return "", err
			}
		}
	}
	return KeysFile()
}

func RegisteredPrivatePaths() ([]string, error) {
	items, err := Instances()
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, item := range items {
		paths = append(paths, item.DataDir, item.KeysFile)
	}
	return paths, nil
}
