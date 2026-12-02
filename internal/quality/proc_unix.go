//go:build !windows

package quality

import (
	"os/exec"
	"syscall"
	"time"
)

// configureProcessGroup isolates the quality check command in its own process group
// and terminates the entire group (-pid) on timeout or context cancellation so child
// test workers (e.g. vitest, jest, go test subprocesses) never linger.
func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
	cmd.Cancel = func() error {
		if cmd.Process == nil || cmd.Process.Pid <= 0 {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 2 * time.Second
}
