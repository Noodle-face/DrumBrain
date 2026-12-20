package fetch

import (
	"context"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/Noodle-face/drumbrain/internal/appdir"
)

// UpdateEvery is how often DrumBrain updates its own copy of yt-dlp (video
// sites change often, and an old yt-dlp stops working). It only happens
// right before a song the user asked for is downloaded.
const UpdateEvery = 7 * 24 * time.Hour

func ytdlpName() string {
	if runtime.GOOS == "windows" {
		return "yt-dlp.exe"
	}
	return "yt-dlp"
}

var toolMu sync.Mutex

// YTDLP finds yt-dlp: DrumBrain's own copy in its settings folder (kept up
// to date), else the copy bundled next to the program (copied to the
// settings folder first, so it can update itself without admin rights),
// else one installed on the system.
func YTDLP(ctx context.Context) (string, error) {
	toolMu.Lock()
	defer toolMu.Unlock()
	own := filepath.Join(appdir.ToolsDir(), ytdlpName())
	bundled := ""
	if d := appdir.ExeDir(); d != "" {
		if p := filepath.Join(d, ytdlpName()); isFile(p) {
			bundled = p
		}
	}
	if !isFile(own) && bundled != "" {
		if err := copyFile(bundled, own); err != nil {
			log.Printf("couldn't copy yt-dlp to %s (%v); using the bundled one", own, err)
		}
	}
	if isFile(own) {
		updateOwn(ctx, own)
		return own, nil
	}
	if bundled != "" {
		return bundled, nil
	}
	if p, err := exec.LookPath("yt-dlp"); err == nil {
		return p, nil
	}
	return "", ErrNoYTDLP
}

// updateOwn runs "yt-dlp -U" on DrumBrain's copy about once a week.
func updateOwn(ctx context.Context, bin string) {
	if time.Since(appdir.Load().YTDLPUpdated) < UpdateEvery {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-U")
	hideWindow(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		log.Printf("yt-dlp update didn't work (%v): %s", err, out)
	}
	_ = appdir.Update(func(s *appdir.Settings) { s.YTDLPUpdated = time.Now() })
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}
