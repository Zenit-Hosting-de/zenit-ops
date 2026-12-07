//go:build windows

// Package procgroup starts child commands in their own process group and
// terminates the whole process tree, so grandchildren (shells, test workers) never linger.
package procgroup

import (
	"os/exec"
	"strconv"
	"syscall"
)

// Configure starts cmd in a new process group. Call before Start.
func Configure(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP,
	}
}

func pid(cmd *exec.Cmd) int {
	if cmd == nil || cmd.Process == nil {
		return 0
	}
	return cmd.Process.Pid
}

// Terminate asks the process tree to exit (taskkill without /F).
func Terminate(cmd *exec.Cmd) error {
	p := pid(cmd)
	if p <= 0 {
		return nil
	}
	_ = exec.Command("taskkill", "/T", "/PID", strconv.Itoa(p)).Run()
	return nil
}

// Kill force-kills the process tree, falling back to killing the process itself.
func Kill(cmd *exec.Cmd) error {
	p := pid(cmd)
	if p <= 0 {
		return nil
	}
	if err := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(p)).Run(); err != nil {
		return cmd.Process.Kill()
	}
	return nil
}

// Stop force-kills the process tree; Windows has no graceful group signal to try first.
func Stop(cmd *exec.Cmd) error {
	return Kill(cmd)
}
