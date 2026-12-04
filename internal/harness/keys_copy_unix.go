//go:build !windows

package harness

import (
	"errors"
	"os"
	"syscall"
)

func validateCopyOwner(info os.FileInfo, parent bool) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("credential copy: file ownership unavailable")
	}
	if parent {
		if info.Mode().Perm()&0022 != 0 || stat.Uid != 0 && stat.Uid != uint32(os.Geteuid()) {
			return errors.New("credential copy: parent writable by another account")
		}
		return nil
	}
	if info.Mode().Perm() != 0600 || stat.Uid != uint32(os.Geteuid()) {
		return errors.New("credential copy: 0600 and service account ownership required")
	}
	return nil
}
