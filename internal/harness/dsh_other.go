//go:build !windows

package harness

func confirmDesktopAccess(string) bool { return false }
