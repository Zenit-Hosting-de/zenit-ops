//go:build windows

package pipeline

import (
	"os/exec"
	"strconv"
)

func configureHookProcessGroup(cmd *exec.Cmd) {
	// On Windows, child process tree termination is handled via taskkill /T /F.
}

func killHookProcessGroup(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	pid := cmd.Process.Pid
	if pid <= 0 {
		return nil
	}
	killCmd := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
	if err := killCmd.Run(); err != nil {
		return cmd.Process.Kill()
	}
	return nil
}
