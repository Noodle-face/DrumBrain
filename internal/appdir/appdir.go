// Package appdir holds DrumBrain's per-user folder (settings and the tools it
// keeps up to date) and a small settings file.
package appdir

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Dir is the per-user DrumBrain folder: ~/.config/DrumBrain on Linux,
// %AppData%\DrumBrain on Windows. DRUMBRAIN_HOME overrides it (tests).
func Dir() string {
	if d := os.Getenv("DRUMBRAIN_HOME"); d != "" {
		return d
	}
	d, err := os.UserConfigDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "DrumBrain")
}

// ToolsDir holds DrumBrain's own, self-updating copy of yt-dlp.
func ToolsDir() string { return filepath.Join(Dir(), "tools") }

// ExeDir is the folder of the running program (where a release keeps the
// bundled yt-dlp), or "".
func ExeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return filepath.Dir(exe)
}

// Settings are remembered between runs.
type Settings struct {
	// Model is the AI model picked in the setup panel (flags and
	// DRUMBRAIN_MODEL still win).
	Model string `json:"model,omitempty"`
	// SkipVersion is a release the user said "skip this version" to.
	SkipVersion string `json:"skip_version,omitempty"`
	// YTDLPUpdated is when DrumBrain last updated its copy of yt-dlp.
	YTDLPUpdated time.Time `json:"ytdlp_updated,omitempty"`
	// Resume is a session folder to reopen once, right after an update.
	Resume   string    `json:"resume,omitempty"`
	ResumeAt time.Time `json:"resume_at,omitempty"`
}

var mu sync.Mutex

func path() string { return filepath.Join(Dir(), "settings.json") }

// Load reads the settings (empty if there are none).
func Load() Settings {
	mu.Lock()
	defer mu.Unlock()
	return load()
}

func load() Settings {
	var s Settings
	if b, err := os.ReadFile(path()); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

// Update changes the settings and saves them.
func Update(fn func(*Settings)) error {
	mu.Lock()
	defer mu.Unlock()
	s := load()
	fn(&s)
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path())
}
