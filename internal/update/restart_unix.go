//go:build !windows

package update

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// Restart replaces this process with the freshly installed DrumBrain, with
// the given arguments. DRUMBRAIN_UPDATED=1 tells it not to open another
// browser tab (the open one reconnects).
func Restart(args []string) error {
	exe := filepath.Join(exeDir(), "drumbrain")
	return syscall.Exec(exe, append([]string{exe}, args...), append(os.Environ(), "DRUMBRAIN_UPDATED=1"))
}

func runInstaller(string) error { return errors.New("installers are for Windows") }
