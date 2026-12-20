package fetch

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Noodle-face/drumbrain/internal/appdir"
)

// DrumBrain prefers its own copy of yt-dlp, and doesn't update it again
// within a week.
func TestOwnYTDLPIsPreferred(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as a stand-in for yt-dlp")
	}
	t.Setenv("DRUMBRAIN_HOME", t.TempDir())
	own := filepath.Join(appdir.ToolsDir(), "yt-dlp")
	_ = os.MkdirAll(filepath.Dir(own), 0o755)
	marker := filepath.Join(t.TempDir(), "updated")
	_ = os.WriteFile(own, []byte("#!/bin/sh\n[ \"$1\" = -U ] && touch "+marker+"\nexit 0\n"), 0o755)
	_ = appdir.Update(func(s *appdir.Settings) { s.YTDLPUpdated = time.Now() })
	got, err := YTDLP(context.Background())
	if err != nil || got != own {
		t.Fatalf("got %q, %v; want %q", got, err, own)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("updated again within a week")
	}
	_ = appdir.Update(func(s *appdir.Settings) { s.YTDLPUpdated = time.Now().Add(-8 * 24 * time.Hour) })
	if _, err := YTDLP(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Error("a week-old copy should update itself")
	}
	if time.Since(appdir.Load().YTDLPUpdated) > time.Minute {
		t.Error("update time not saved")
	}
}
