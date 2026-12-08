//go:build !unix && !windows

package runner

import "os/exec"

func killTree(*exec.Cmd) {}

func killSurvivors(int) {}

func containerUser() string { return "" }
