//go:build windows

package devstack

import (
	"fmt"
	"os/exec"
	"strings"
)

func shellCommand(command string) *exec.Cmd {
	return exec.Command("cmd", "/C", command)
}

func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	pidStr := fmt.Sprintf("%d", pid)
	out, err := exec.Command("tasklist", "/FI", "PID eq "+pidStr).Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), pidStr)
}
