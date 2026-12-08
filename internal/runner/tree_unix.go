//go:build unix

package runner

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

// killTree puts the command in its own process group and makes cancellation
// kill the whole group, so children of a timed-out check do not survive.
func killTree(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

// killSurvivors kills what is left of the process group of a command that
// has exited.
func killSurvivors(pid int) {
	if pid > 1 {
		syscall.Kill(-pid, syscall.SIGKILL)
	}
}

// containerUser runs the container as the invoking user so that files it
// creates in the mounted directory can be removed afterwards.
func containerUser() string {
	return fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
}
