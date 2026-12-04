package main

import (
	"golang.org/x/sys/windows"
	"os/exec"
	"syscall"
)

func detachInstance(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS}
}
