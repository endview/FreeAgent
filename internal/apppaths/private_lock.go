package apppaths

import (
	"errors"
	"os"
	"path/filepath"
)

// LockPrivateState serializes host-owned journals across CLI and Owner processes.
// The filename is fixed by callers, never accepted from an HTTP request.
func LockPrivateState(name string) (func(), error) {
	if name == "" || filepath.Base(name) != name {
		return nil, errors.New("invalid private lock name")
	}
	root, err := InstanceRoot()
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	return lockInstanceIndex(filepath.Join(root, name+".lock"))
}
