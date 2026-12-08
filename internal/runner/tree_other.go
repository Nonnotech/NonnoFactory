//go:build !unix && !windows

package runner

import "os/exec"

func killTree(*exec.Cmd) {}

func containerUser() string { return "" }
