package desktop

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Noodle-face/drumbrain/internal/aisetup"
	"github.com/Noodle-face/drumbrain/internal/appdir"
	"github.com/Noodle-face/drumbrain/internal/llm"
	"github.com/Noodle-face/drumbrain/internal/server"
	"github.com/Noodle-face/drumbrain/internal/session"
	"github.com/Noodle-face/drumbrain/internal/update"
)

func call(t *testing.T, h http.Handler, method, path, body string, out any) int {
	t.Helper()
	req := httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(body))
	req.Host = "127.0.0.1"
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if out != nil {
		_ = json.Unmarshal(w.Body.Bytes(), out)
	}
	return w.Code
}

// The setup panel downloads a model through Ollama's API with progress, then
// switches DrumBrain to it and remembers the choice.
func TestSetupPullsAModel(t *testing.T) {
	t.Setenv("DRUMBRAIN_HOME", t.TempDir())
	var mu sync.Mutex
	have := []string{}
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/tags":
			var ms []string
			for _, m := range have {
				ms = append(ms, fmt.Sprintf(`{"name":%q}`, m))
			}
			fmt.Fprintf(w, `{"models":[%s]}`, strings.Join(ms, ","))
		case "/api/pull":
			fmt.Fprintln(w, `{"status":"pulling manifest"}`)
			fmt.Fprintln(w, `{"status":"downloading","digest":"sha256:a","total":1000,"completed":500}`)
			fmt.Fprintln(w, `{"status":"success"}`)
			have = append(have, "qwen2.5:3b")
		default:
			http.NotFound(w, r)
		}
	}))
	defer ollama.Close()
	cfg := llm.DefaultConfig()
	cfg.BaseURL = ollama.URL + "/v1"
	s, err := session.New(t.TempDir(), llm.New(cfg))
	if err != nil {
		t.Fatal(err)
	}
	srv := server.New(s, cfg.Model, "v0.1.0")
	app := &App{S: s, Version: "v0.1.0", Setup: aisetup.New(cfg.BaseURL)}
	app.Register(srv)

	var st aisetup.Status
	call(t, srv, "GET", "/api/setup", "", &st)
	if !st.Local || !st.Running || st.HasWant {
		t.Fatalf("fresh Ollama: %+v", st)
	}
	if code := call(t, srv, "POST", "/api/setup", `{"action":"pull","model":"qwen2.5:3b"}`, &st); code != 200 {
		t.Fatalf("pull refused: %d", code)
	}
	for i := 0; i < 50 && s.ModelName() != "qwen2.5:3b"; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if s.ModelName() != "qwen2.5:3b" || appdir.Load().Model != "qwen2.5:3b" {
		t.Fatalf("model not switched/remembered: %q %q", s.ModelName(), appdir.Load().Model)
	}
	call(t, srv, "GET", "/api/setup", "", &st)
	if !st.HasWant || st.Busy != "" {
		t.Errorf("after the download: %+v", st)
	}
	if code := call(t, srv, "POST", "/api/setup", `{"action":"pull","model":"something-else"}`, nil); code == 200 {
		t.Error("only the offered models can be downloaded")
	}
}

// A newer release shows up once; "skip this version" hides it.
func TestUpdateCheckAndSkip(t *testing.T) {
	t.Setenv("DRUMBRAIN_HOME", t.TempDir())
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"v0.9.0","body":"Better fills.","html_url":"https://example.com","assets":[{"name":%q,"browser_download_url":"https://example.com/x"}]}`,
			update.AssetName(runtime.GOOS, runtime.GOARCH))
	}))
	defer gh.Close()
	old := update.API
	update.API = gh.URL
	defer func() { update.API = old }()

	s, _ := session.New(t.TempDir(), nil)
	srv := server.New(s, "", "v0.1.0")
	(&App{S: s, Version: "v0.1.0", CheckUpdates: true}).Register(srv)
	var v updateView
	call(t, srv, "GET", "/api/update", "", &v)
	if v.Release == nil || v.Release.Version != "v0.9.0" || v.Release.Notes != "Better fills." {
		t.Fatalf("no update offered: %+v", v)
	}
	call(t, srv, "POST", "/api/update", `{"action":"skip"}`, nil)
	call(t, srv, "GET", "/api/update", "", &v)
	if v.Release != nil {
		t.Error("a skipped version should not pop up again")
	}
	call(t, srv, "GET", "/api/update?force=1", "", &v)
	if v.Release == nil {
		t.Error("Check for updates should still show it")
	}

	// With checks turned off, start-up doesn't ask GitHub.
	s2, _ := session.New(t.TempDir(), nil)
	srv2 := server.New(s2, "", "v0.1.0")
	(&App{S: s2, Version: "v0.1.0"}).Register(srv2)
	call(t, srv2, "GET", "/api/update", "", &v)
	if v.Release != nil {
		t.Error("update check ran although it is turned off")
	}
}
