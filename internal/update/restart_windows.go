package update

import (
	"os/exec"
)

// Restart does nothing on Windows: the installer reopens DrumBrain after
// this process exits.
func Restart([]string) error { return nil }

// runInstaller starts the downloaded installer silently. /RELAUNCH makes it
// wait for DrumBrain to close, replace it, and open the new version.
func runInstaller(file string) error {
	return exec.Command(file, "/S", "/RELAUNCH").Start()
}
