package aisetup

import (
	"os/exec"
	"syscall"
)

// hideWindow starts "ollama serve" without a console window.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
