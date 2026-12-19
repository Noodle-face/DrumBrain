package audio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ErrNeedFFmpeg is returned for compressed formats when ffmpeg is not installed.
var ErrNeedFFmpeg = errors.New("this file type needs ffmpeg installed (or convert it to WAV first; the GUI can open MP3/FLAC/OGG without ffmpeg)")

// Load reads an audio file. WAV is decoded natively; anything else
// (MP3, FLAC, OGG, M4A...) is decoded through ffmpeg if it is on the PATH.
func Load(path string) (*Clip, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".wav" || ext == ".wave" {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		c, err := DecodeWAV(f)
		if err == nil {
			return c, nil
		}
		// Fall through to ffmpeg for exotic WAV encodings.
		if _, lookErr := exec.LookPath("ffmpeg"); lookErr != nil {
			return nil, err
		}
	}
	return loadFFmpeg(path)
}

func loadFFmpeg(path string) (*Clip, error) {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, ErrNeedFFmpeg
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-v", "error", "-i", path, "-ac", "1", "-ar", "44100", "-f", "wav", "-acodec", "pcm_s16le", "pipe:1")
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg could not decode %s: %v %s", filepath.Base(path), err, strings.TrimSpace(errb.String()))
	}
	return DecodeWAV(&out)
}
