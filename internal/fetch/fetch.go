// Package fetch pulls a short section of a song from the internet so it can
// be used as a reference. It only runs when the user asks for it (a link or
// "pull in <song>"), and it does the downloading through yt-dlp, a separate
// free program (public domain) that release packages bundle; DrumBrain keeps
// its own copy up to date (see tools.go). DrumBrain itself never talks to
// video sites. The audio is written to a temporary folder, decoded, and
// deleted; only the averaged "feel" from internal/reference is kept.
//
// With ffmpeg installed, Section downloads just the chosen part as WAV. The
// GUI doesn't need ffmpeg: Whole downloads the song's audio as it is and the
// browser decodes it.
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
		how = "`winget install yt-dlp`"
	case "darwin":
		how = "`brew install yt-dlp`"
	}
	return "to pull songs from a link or by name I need the free program yt-dlp, which comes with the DrumBrain download. " +
		"It's missing here: reinstall DrumBrain or install it with " + how + ", then try again. Or open a song file you have with the 🎧 button"
}

// ErrNeedFFmpeg is returned by Section (the command line) without ffmpeg.
var ErrNeedFFmpeg = errors.New("on the command line, pulling part of a song needs ffmpeg installed too; the GUI (just run drumbrain) doesn't need it")

// HaveFFmpeg reports whether ffmpeg is installed.
func HaveFFmpeg() bool {
	_, err := exec.LookPath("ffmpeg")
	return err == nil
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
	if !HaveFFmpeg() {
		return nil, "", ErrNeedFFmpeg
	}
	bin, err := YTDLP(ctx)
	if err != nil {
		return nil, "", err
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
	out, err := runYTDLP(ctx, bin, args)
	if err != nil {
		return nil, "", err
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.wav"))
	if len(files) == 0 {
		if os.Getenv("DRUMBRAIN_DEBUG") != "" {
			log.Printf("yt-dlp %q gave no audio: stdout %q", args, out)
		}
		return nil, "", errors.New("I couldn't find that song; try a direct link")
	}
	clip, err := audio.Load(files[0])
	if err != nil {
		return nil, "", err
	}
	return clip, lastLine(out), nil
}

// MaxWholeBytes caps Whole's download (a normal song's audio is 3-10 MB).
const MaxWholeBytes = 80 << 20

// Whole downloads a song's audio as it comes (no ffmpeg needed: usually
// Opus/WebM or AAC/M4A, which the browser decodes) and returns the bytes and
// the song's title. The file is deleted before returning.
func Whole(ctx context.Context, source string) ([]byte, string, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return nil, "", errors.New("give me a link or a song name")
	}
	bin, err := YTDLP(ctx)
	if err != nil {
		return nil, "", err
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
		"--max-filesize", fmt.Sprint(MaxWholeBytes),
		"--paths", dir, "--output", "song.%(ext)s",
		"--print", "after_move:title", "--no-simulate",
		"--", Target(source),
	}
	out, err := runYTDLP(ctx, bin, args)
	if err != nil {
		return nil, "", err
	}
	files, _ := filepath.Glob(filepath.Join(dir, "song.*"))
	for _, f := range files {
		if strings.HasSuffix(f, ".part") || strings.HasSuffix(f, ".ytdl") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, "", err
		}
		return b, lastLine(out), nil
	}
	if os.Getenv("DRUMBRAIN_DEBUG") != "" {
		log.Printf("yt-dlp %q gave no audio: stdout %q", args, out)
	}
	return nil, "", errors.New("I couldn't find that song (or it's longer than a normal song); try a direct link")
}

// runYTDLP runs yt-dlp and turns its errors into a short plain message.
func runYTDLP(ctx context.Context, bin string, args []string) (string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	hideWindow(cmd)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", errors.New("downloading that song took too long; try again or use a song file")
		}
		msg := strings.TrimSpace(errb.String())
		if i := strings.LastIndex(msg, "ERROR:"); i >= 0 {
			msg = strings.TrimSpace(msg[i+len("ERROR:"):])
		}
		if len(msg) > 300 {
			msg = msg[:300] + "…"
		}
		return "", fmt.Errorf("I couldn't get that song (%s)", msg)
	}
	return out.String(), nil
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, "\n"); i >= 0 {
		s = strings.TrimSpace(s[i+1:])
	}
	return s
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
