//go:build !windows

// Package procgroup starts child commands in their own process group and
// terminates the whole group, so grandchildren (shells, test workers) never linger.
package procgroup

import (
	"os/exec"
	"syscall"
	"time"
)

// Configure makes cmd the leader of a new process group. Call before Start.
func Configure(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
}

func pid(cmd *exec.Cmd) int {
	if cmd == nil || cmd.Process == nil {
		return 0
	}
	return cmd.Process.Pid
}

// Terminate asks the process group to exit (SIGTERM).
func Terminate(cmd *exec.Cmd) error {
	p := pid(cmd)
	if p <= 0 {
		return nil
	}
	return syscall.Kill(-p, syscall.SIGTERM)
}

// Kill force-kills the process group immediately (SIGKILL).
func Kill(cmd *exec.Cmd) error {
	p := pid(cmd)
	if p <= 0 {
		return nil
	}
	return syscall.Kill(-p, syscall.SIGKILL)
}

// Stop sends SIGTERM to the group, waits briefly, then force-kills what is left.
func Stop(cmd *exec.Cmd) error {
	p := pid(cmd)
	if p <= 0 {
		return nil
	}
	_ = syscall.Kill(-p, syscall.SIGTERM)
	time.Sleep(150 * time.Millisecond)
	if err := syscall.Kill(-p, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
		return cmd.Process.Kill()
	}
	return nil
}
