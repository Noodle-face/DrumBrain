// Package update checks GitHub for a newer DrumBrain release and installs it
// when the user says yes. The check is one small request to the GitHub API
// when the desktop GUI starts (turn it off with -no-update-check or
// DRUMBRAIN_NO_UPDATE_CHECK=1); nothing is downloaded until the user agrees.
//
// Release assets (made by `make release`):
//
//	DrumBrain-Setup-windows-amd64.exe   Windows installer (NSIS); run silently, it reopens DrumBrain
//	drumbrain-linux-amd64.tar.gz        drumbrain/ folder: drumbrain, yt-dlp, install.sh, ...
//	drumbrain-linux-arm64.tar.gz
package update

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Repo is where releases come from.
const Repo = "Noodle-face/DrumBrain"

// API is the GitHub API address. Tests (and DRUMBRAIN_UPDATE_API, for
// trying the update flow against a local fake) point it elsewhere.
var API = "https://api.github.com"

func init() {
	if v := os.Getenv("DRUMBRAIN_UPDATE_API"); v != "" {
		API = strings.TrimRight(v, "/")
	}
}

// Release is a newer version the user can install.
type Release struct {
	Version  string `json:"version"`   // e.g. v0.3.0
	Notes    string `json:"notes"`     // what's new (the release text)
	Page     string `json:"page"`      // the release page
	Asset    string `json:"-"`         // download link for this computer
	CanApply bool   `json:"can_apply"` // DrumBrain can install it itself
	Why      string `json:"why"`       // otherwise, why not
}

// AssetName is the release file for an OS and CPU ("" if there is none).
func AssetName(goos, goarch string) string {
	switch goos {
	case "windows":
		if goarch == "amd64" {
			return "DrumBrain-Setup-windows-amd64.exe"
		}
	case "linux":
		if goarch == "amd64" || goarch == "arm64" {
			return "drumbrain-linux-" + goarch + ".tar.gz"
		}
	}
	return ""
}

// Check returns the latest release if it is newer than current, else nil.
// Development builds (versions that aren't vX.Y.Z) never update.
func Check(ctx context.Context, current string) (*Release, error) {
	if _, ok := parse(current); !ok {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, API+"/repos/"+Repo+"/releases/latest", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "DrumBrain-update-check")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil // no releases yet
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(resp.Status)
	}
	var gh struct {
		Tag    string `json:"tag_name"`
		Body   string `json:"body"`
		URL    string `json:"html_url"`
		Draft  bool   `json:"draft"`
		Pre    bool   `json:"prerelease"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&gh); err != nil {
		return nil, err
	}
	if gh.Draft || gh.Pre || !Newer(gh.Tag, current) {
		return nil, nil
	}
	notes := strings.TrimSpace(gh.Body)
	if len(notes) > 2000 {
		notes = notes[:2000] + "…"
	}
	rel := &Release{Version: gh.Tag, Notes: notes, Page: gh.URL}
	want := AssetName(runtime.GOOS, runtime.GOARCH)
	for _, a := range gh.Assets {
		if a.Name == want {
			rel.Asset = a.URL
		}
	}
	rel.CanApply, rel.Why = canApply(rel.Asset)
	return rel, nil
}

func canApply(asset string) (bool, string) {
	if asset == "" {
		return false, "there's no automatic update for this kind of computer; download it from the release page"
	}
	if runtime.GOOS == "linux" {
		dir := exeDir()
		if dir == "" || !writable(dir) {
			return false, "DrumBrain is installed in a folder it can't change (" + dir + "); update it the way you installed it, or download it from the release page"
		}
	}
	return true, ""
}

// Newer reports whether version a (like v0.3.0) is newer than b.
func Newer(a, b string) bool {
	va, ok1 := parse(a)
	vb, ok2 := parse(b)
	if !ok1 || !ok2 {
		return false
	}
	for i := range va {
		if va[i] != vb[i] {
			return va[i] > vb[i]
		}
	}
	return false
}

// parse reads "v1.2.3" or "1.2" (anything after a "-" or "+" makes it a
// development build, which doesn't count).
func parse(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if v == "" || strings.ContainsAny(v, "-+") {
		return out, false
	}
	parts := strings.Split(v, ".")
	if len(parts) > 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// Install downloads the release and puts it in place. progress gets 0..1.
// On success the caller should save its work and call Restart (Linux) or
// just exit (Windows: the installer is already running and reopens
// DrumBrain when it's done).
func Install(ctx context.Context, rel *Release, progress func(float64)) error {
	if ok, why := canApply(rel.Asset); !ok {
		return errors.New(why)
	}
	dir, err := os.MkdirTemp("", "drumbrain-update-")
	if err != nil {
		return err
	}
	file := filepath.Join(dir, filepath.Base(rel.Asset))
	if err := download(ctx, rel.Asset, file, progress); err != nil {
		os.RemoveAll(dir)
		return fmt.Errorf("couldn't download the update (%v)", err)
	}
	if runtime.GOOS == "windows" {
		// The installer replaces the program once DrumBrain has closed, then
		// reopens it. Its temp folder is left for Windows to clean up.
		return runInstaller(file)
	}
	defer os.RemoveAll(dir)
	return unpack(file, exeDir())
}

func download(ctx context.Context, url, path string, progress func(float64)) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	req.Header.Set("User-Agent", "DrumBrain-update")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	var n int64
	buf := make([]byte, 256<<10)
	for {
		k, rerr := resp.Body.Read(buf)
		if k > 0 {
			if _, err := f.Write(buf[:k]); err != nil {
				f.Close()
				return err
			}
			n += int64(k)
			if progress != nil && resp.ContentLength > 0 {
				progress(float64(n) / float64(resp.ContentLength))
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			return rerr
		}
	}
	if resp.ContentLength > 0 && n != resp.ContentLength {
		f.Close()
		return errors.New("the download was cut short")
	}
	return f.Close()
}

// unpack replaces the files in dir with the ones in the release archive
// (everything under its top "drumbrain/" folder). Each file is written next
// to the old one and renamed over it, which is safe while DrumBrain runs.
func unpack(archive, dir string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	found := false
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		name := filepath.ToSlash(h.Name)
		i := strings.Index(name, "/")
		if i < 0 {
			continue
		}
		rel := name[i+1:]
		if rel == "" || strings.Contains(rel, "..") || strings.HasPrefix(rel, "/") {
			continue
		}
		dst := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		tmp := dst + ".new"
		out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(h.Mode)&0o755|0o600)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, io.LimitReader(tr, 512<<20)); err != nil {
			out.Close()
			os.Remove(tmp)
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
		if err := os.Rename(tmp, dst); err != nil {
			return err
		}
		if rel == "drumbrain" {
			found = true
		}
	}
	if !found {
		return errors.New("the update file didn't contain DrumBrain")
	}
	return nil
}

func exeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return filepath.Dir(exe)
}

func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".drumbrain-write-test-")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return true
}
