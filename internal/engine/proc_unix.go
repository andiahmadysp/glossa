//go:build !windows

package engine

import (
	"os/exec"
	"syscall"
)

// isolate puts the tool in its own process group, so cancelling also stops its children and a
// Ctrl-C in the terminal is handled by glossa alone.
func isolate(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
