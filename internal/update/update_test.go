package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"v0.2.0", "v0.1.0", true},
		{"v0.10.0", "v0.9.9", true},
		{"v1.0", "v0.99.99", true},
		{"v0.2.0", "v0.2.0", false},
		{"v0.1.9", "v0.2.0", false},
		{"v0.3.0", "0.1.0-dev", false}, // development builds never update
		{"v0.3.0", "44bb2c7", false},
		{"v0.3.0-rc1", "v0.2.0", false},
	}
	for _, c := range cases {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestAssetNames(t *testing.T) {
	if AssetName("windows", "amd64") != "DrumBrain-Setup-windows-amd64.exe" || AssetName("linux", "arm64") != "drumbrain-linux-arm64.tar.gz" || AssetName("darwin", "arm64") != "" {
		t.Error("asset names changed: keep them in step with make release")
	}
}

func TestCheckFindsNewerRelease(t *testing.T) {
	asset := AssetName(runtime.GOOS, runtime.GOARCH)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/"+Repo+"/releases/latest" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"tag_name":"v0.5.0","body":"New grooves.","html_url":"https://example.com/r","assets":[{"name":%q,"browser_download_url":"https://example.com/a"}]}`, asset)
	}))
	defer ts.Close()
	old := API
	API = ts.URL
	defer func() { API = old }()
	rel, err := Check(context.Background(), "v0.4.2")
	if err != nil || rel == nil || rel.Version != "v0.5.0" || rel.Notes != "New grooves." {
		t.Fatalf("got %+v, %v", rel, err)
	}
	if asset != "" && rel.Asset != "https://example.com/a" {
		t.Errorf("asset for this computer not found: %+v", rel)
	}
	if rel, _ := Check(context.Background(), "v0.5.0"); rel != nil {
		t.Error("same version is not an update")
	}
	if rel, _ := Check(context.Background(), "0.1.0-dev"); rel != nil {
		t.Error("development builds don't update")
	}
}

func TestUnpackReplacesFiles(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range map[string]string{"drumbrain/drumbrain": "new program", "drumbrain/yt-dlp": "new yt-dlp", "drumbrain/../evil": "no", "top": "no"} {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	dir := t.TempDir()
	archive := filepath.Join(dir, "u.tar.gz")
	_ = os.WriteFile(archive, buf.Bytes(), 0o644)
	inst := filepath.Join(dir, "app")
	_ = os.MkdirAll(inst, 0o755)
	_ = os.WriteFile(filepath.Join(inst, "drumbrain"), []byte("old"), 0o755)
	if err := unpack(archive, inst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(inst, "drumbrain")); string(b) != "new program" {
		t.Errorf("program not replaced: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(inst, "yt-dlp")); string(b) != "new yt-dlp" {
		t.Errorf("yt-dlp not replaced: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "evil")); err == nil {
		t.Error("an archive path escaped the install folder")
	}
}
