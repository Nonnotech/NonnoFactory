package runner

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
)

// killTree makes cancellation kill the command together with every process
// it started, so children of a timed-out check do not survive.
func killTree(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
	cmd.Cancel = func() error {
		// Absolute path: never resolve taskkill through a PATH a check could influence.
		taskkill := filepath.Join(os.Getenv("SystemRoot"), "System32", "taskkill.exe")
		if err := exec.Command(taskkill, "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run(); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
}

// killSurvivors does nothing on Windows: once the parent has exited, its
// descendants can no longer be found through it. See Run.
func killSurvivors(int) {}

func containerUser() string { return "" }
