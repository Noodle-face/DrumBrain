// Package fetch pulls a short section of a song from the internet so it can
// be used as a reference. It only runs when the user asks for it (a link or
// "pull in <song>"), and it does the downloading through yt-dlp, a separate
// free program the user installs. DrumBrain itself never talks to video
// sites. The audio is written to a temporary folder, decoded, and deleted;
// only the averaged "feel" from internal/reference is kept.
package fetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/Noodle-face/drumbrain/internal/audio"
)

// MaxSection is the longest section we download, in seconds.
const MaxSection = 5 * 60

// ErrNoYTDLP explains how to get yt-dlp in plain English.
var ErrNoYTDLP = errors.New(installHint())

func installHint() string {
	how := "`pip install yt-dlp` or your package manager (e.g. `sudo pacman -S yt-dlp`, `sudo apt install yt-dlp`)"
	switch runtime.GOOS {
	case "windows":
		how = "`winget install yt-dlp` (it brings ffmpeg along)"
	case "darwin":
		how = "`brew install yt-dlp ffmpeg`"
	}
	return "to pull songs from a link or by name I need the free program yt-dlp (plus ffmpeg). Install it with " + how +
		", then try again. Or open a song file you have with the 🎧 button"
}

var urlRE = regexp.MustCompile(`https?://[^\s<>"']+`)

// FindURL returns the first web link in text, or "".
func FindURL(text string) string {
	return strings.TrimRight(urlRE.FindString(text), ".,;:!?)]")
}

// IsURL reports whether s is a web link.
func IsURL(s string) bool {
	s = strings.TrimSpace(s)
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// Target turns what the user gave (a link or a song name) into what yt-dlp
// should fetch: links are used as they are, anything else becomes a search
// for the best match.
func Target(source string) string {
	source = strings.TrimSpace(source)
	if IsURL(source) {
		return source
	}
	return "ytsearch1:" + source
}

// Fetcher downloads [start, end) seconds of source (a link or a song name)
// and returns the audio and the song's title.
type Fetcher func(ctx context.Context, source string, start, end float64) (*audio.Clip, string, error)

// Section is the Fetcher that uses yt-dlp.
func Section(ctx context.Context, source string, start, end float64) (*audio.Clip, string, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return nil, "", errors.New("give me a link or a song name")
	}
	if start < 0 || end-start < 3 {
		return nil, "", errors.New("pick at least 3 seconds of the song (times like 1:32 to 1:50)")
	}
	if end-start > MaxSection {
		return nil, "", fmt.Errorf("pick a part of the song no longer than %d minutes", MaxSection/60)
	}
	bin, err := exec.LookPath("yt-dlp")
	if err != nil {
		return nil, "", ErrNoYTDLP
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return nil, "", ErrNoYTDLP
	}
	dir, err := os.MkdirTemp("", "drumbrain-ref-")
	if err != nil {
		return nil, "", err
	}
	defer os.RemoveAll(dir)

	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	args := []string{
		"--no-playlist", "--no-progress", "--quiet", "--no-warnings",
		"--format", "bestaudio/best",
		"--extract-audio", "--audio-format", "wav",
		"--download-sections", fmt.Sprintf("*%.2f-%.2f", start, end),
		"--paths", dir, "--output", "clip.%(ext)s",
		"--print", "after_move:title", "--no-simulate",
		"--", Target(source),
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, "", errors.New("downloading that song took too long; try again or use a song file")
		}
		msg := strings.TrimSpace(errb.String())
		if i := strings.LastIndex(msg, "ERROR:"); i >= 0 {
			msg = strings.TrimSpace(msg[i+len("ERROR:"):])
		}
		if len(msg) > 300 {
			msg = msg[:300] + "…"
		}
		return nil, "", fmt.Errorf("I couldn't get that song (%s)", msg)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.wav"))
	if len(files) == 0 {
		if os.Getenv("DRUMBRAIN_DEBUG") != "" {
			log.Printf("yt-dlp %q gave no audio: stdout %q stderr %q", args, out.String(), errb.String())
		}
		return nil, "", errors.New("I couldn't find that song; try a direct link")
	}
	clip, err := audio.Load(files[0])
	if err != nil {
		return nil, "", err
	}
	title := strings.TrimSpace(out.String())
	if i := strings.LastIndex(title, "\n"); i >= 0 {
		title = strings.TrimSpace(title[i+1:])
	}
	return clip, title, nil
}

var clockRE = regexp.MustCompile(`\b(\d{1,2}:\d{2}(?:\.\d+)?|\d{1,2}:\d{2}:\d{2})\b`)

// FindTimes returns the first two clock times in text ("1:32 to 1:50").
func FindTimes(text string) (from, to string, ok bool) {
	m := clockRE.FindAllString(urlRE.ReplaceAllString(text, " "), 2)
	if len(m) < 2 {
		return "", "", false
	}
	return m[0], m[1], true
}
