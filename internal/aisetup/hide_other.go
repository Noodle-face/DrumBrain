//go:build !windows

package aisetup

import "os/exec"

func hideWindow(*exec.Cmd) {}
