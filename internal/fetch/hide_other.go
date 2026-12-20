//go:build !windows

package fetch

import "os/exec"

func hideWindow(*exec.Cmd) {}
