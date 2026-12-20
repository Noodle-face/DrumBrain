// Package aisetup gets the free local AI (Ollama plus a model) going from
// inside DrumBrain, for people who have never used a terminal: it checks
// what's there, installs Ollama with its official installer, starts it, and
// downloads a model with a progress bar. Everything here runs only when the
// user presses a button in the setup panel.
package aisetup

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Models offered in the setup panel.
var Models = []Model{
	{Name: "qwen2.5:7b", Size: "4.7 GB", About: "Best results. Needs about 8 GB of free memory; a graphics card makes it quick."},
	{Name: "qwen2.5:3b", Size: "1.9 GB", About: "Smaller and faster, for older or slower computers. Follows requests less well."},
}

// Model is one choice in the setup panel.
type Model struct {
	Name  string `json:"name"`
	Size  string `json:"size"`
	About string `json:"about"`
}

// Official download locations.
const (
	WindowsInstaller = "https://ollama.com/download/OllamaSetup.exe"
	LinuxScript      = "https://ollama.com/install.sh"
	LinuxCommand     = "curl -fsSL https://ollama.com/install.sh | sh"
)

// Status is what the setup panel shows.
type Status struct {
	Local      bool     `json:"local"`       // the model server is Ollama on this computer (else setup can't help)
	Installed  bool     `json:"installed"`   // the ollama program is here
	Running    bool     `json:"running"`     // Ollama answers
	Models     []string `json:"models"`      // models Ollama has
	Want       string   `json:"want"`        // the model DrumBrain is set to use
	HasWant    bool     `json:"has_want"`    // ...and Ollama has it
	CanInstall bool     `json:"can_install"` // DrumBrain can install Ollama itself
	Manual     string   `json:"manual"`      // otherwise, how to install it
	Busy       string   `json:"busy"`        // what's happening now ("" = idle)
	Progress   float64  `json:"progress"`    // 0..1, or -1 when unknown
	Error      string   `json:"error"`       // the last thing that went wrong
	Choices    []Model  `json:"choices"`
}

// Setup is safe for concurrent use. One job (install or download) runs at a time.
type Setup struct {
	base string // Ollama's own API, e.g. http://localhost:11434
	// OnModel is called after a model finishes downloading.
	OnModel func(name string)

	mu       sync.Mutex
	busy     string
	progress float64
	err      string
}

// New returns a Setup for the OpenAI-compatible URL DrumBrain talks to
// (http://localhost:11434/v1 for Ollama).
func New(modelURL string) *Setup {
	u, err := url.Parse(modelURL)
	if err != nil {
		return &Setup{}
	}
	host := u.Hostname()
	if host != "localhost" && host != "127.0.0.1" && host != "::1" {
		return &Setup{}
	}
	return &Setup{base: u.Scheme + "://" + u.Host}
}

// Status checks Ollama. want is the model DrumBrain is set to use.
func (s *Setup) Status(ctx context.Context, want string) Status {
	st := Status{Local: s.base != "", Want: want, Choices: Models, Progress: -1}
	s.mu.Lock()
	st.Busy, st.Error = s.busy, s.err
	if s.busy != "" {
		st.Progress = s.progress
	}
	s.mu.Unlock()
	if !st.Local {
		return st
	}
	st.Installed = findOllama() != ""
	st.CanInstall, st.Manual = canInstall()
	if models, err := s.tags(ctx); err == nil {
		st.Running, st.Installed, st.Models = true, true, models
		for _, m := range models {
			if m == want || strings.TrimSuffix(m, ":latest") == want {
				st.HasWant = true
			}
		}
	}
	return st
}

func (s *Setup) tags(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.base+"/api/tags", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(resp.Status)
	}
	var out struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	var names []string
	for _, m := range out.Models {
		names = append(names, m.Name)
	}
	return names, nil
}

// findOllama returns the ollama program's path, or "".
func findOllama() string {
	if p, err := exec.LookPath("ollama"); err == nil {
		return p
	}
	if runtime.GOOS == "windows" {
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			if p := filepath.Join(d, "Programs", "Ollama", "ollama.exe"); fileExists(p) {
				return p
			}
		}
	}
	for _, p := range []string{"/usr/local/bin/ollama", "/usr/bin/ollama"} {
		if fileExists(p) {
			return p
		}
	}
	return ""
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

// canInstall says whether DrumBrain can run Ollama's installer here, and if
// not, what the user can do instead.
func canInstall() (bool, string) {
	switch runtime.GOOS {
	case "windows":
		return true, "Download and run the installer from https://ollama.com/download"
	case "linux":
		_, e1 := exec.LookPath("pkexec")
		_, e2 := exec.LookPath("curl")
		if e1 == nil && e2 == nil {
			return true, "Or in a terminal run: " + LinuxCommand
		}
		return false, "Open a terminal and run: " + LinuxCommand + " (or install the ollama package from your distribution)"
	}
	return false, "Download Ollama from https://ollama.com/download"
}

func (s *Setup) start(job string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy != "" {
		return false
	}
	s.busy, s.progress, s.err = job, -1, ""
	return true
}

func (s *Setup) set(job string, progress float64) {
	s.mu.Lock()
	s.busy, s.progress = job, progress
	s.mu.Unlock()
}

func (s *Setup) finish(err error) {
	s.mu.Lock()
	s.busy, s.progress = "", 0
	if err != nil {
		s.err = err.Error()
	}
	s.mu.Unlock()
}

// ErrBusy means another setup step is still running.
var ErrBusy = errors.New("DrumBrain is already busy setting up; wait for it to finish")

// Install installs Ollama in the background with its official installer.
func (s *Setup) Install() error {
	if s.base == "" {
		return errors.New("DrumBrain is set to use a model server on another computer, so there's nothing to install here")
	}
	if ok, how := canInstall(); !ok {
		return errors.New(how)
	}
	if !s.start("Getting Ollama…") {
		return ErrBusy
	}
	go func() {
		err := s.install()
		if err == nil {
			err = s.waitRunning(60 * time.Second)
		}
		s.finish(err)
	}()
	return nil
}

func (s *Setup) install() error {
	switch runtime.GOOS {
	case "windows":
		dir, err := os.MkdirTemp("", "drumbrain-ollama-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		exe := filepath.Join(dir, "OllamaSetup.exe")
		if err := s.download(WindowsInstaller, exe, "Downloading Ollama"); err != nil {
			return fmt.Errorf("couldn't download Ollama: %w", err)
		}
		s.set("Installing Ollama (follow its installer window)…", -1)
		cmd := exec.Command(exe, "/SILENT", "/SUPPRESSMSGBOXES", "/NORESTART")
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("the Ollama installer stopped (%v)", err)
		}
	default:
		s.set("Installing Ollama: type your password in the window that pops up…", -1)
		cmd := exec.Command("pkexec", "sh", "-c", LinuxCommand)
		out, err := cmd.CombinedOutput()
		if err != nil {
			msg := strings.TrimSpace(string(out))
			if len(msg) > 300 {
				msg = "…" + msg[len(msg)-300:]
			}
			return fmt.Errorf("installing Ollama didn't finish (%v). %s", err, msg)
		}
	}
	return nil
}

// waitRunning starts Ollama if it isn't answering and waits for it.
func (s *Setup) waitRunning(limit time.Duration) error {
	ctx := context.Background()
	if _, err := s.tags(ctx); err == nil {
		return nil
	}
	s.set("Starting Ollama…", -1)
	bin := findOllama()
	if bin == "" {
		return errors.New("Ollama was installed but I can't find it yet; restart DrumBrain")
	}
	cmd := exec.Command(bin, "serve")
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("couldn't start Ollama (%v)", err)
	}
	go func() { _ = cmd.Wait() }()
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(time.Second) {
		if _, err := s.tags(ctx); err == nil {
			return nil
		}
	}
	return errors.New("Ollama didn't start; try restarting your computer")
}

// Start starts an installed Ollama that isn't running.
func (s *Setup) Start() error {
	if !s.start("Starting Ollama…") {
		return ErrBusy
	}
	go func() { s.finish(s.waitRunning(30 * time.Second)) }()
	return nil
}

// Pull downloads a model in the background, with progress.
func (s *Setup) Pull(model string) error {
	ok := false
	for _, m := range Models {
		ok = ok || m.Name == model
	}
	if !ok {
		return fmt.Errorf("unknown model %q", model)
	}
	if !s.start("Downloading the AI model…") {
		return ErrBusy
	}
	go func() {
		err := s.pull(model)
		if err == nil && s.OnModel != nil {
			s.OnModel(model)
		}
		s.finish(err)
	}()
	return nil
}

func (s *Setup) pull(model string) error {
	body := strings.NewReader(fmt.Sprintf(`{"model":%q,"stream":true}`, model))
	resp, err := http.Post(s.base+"/api/pull", "application/json", body)
	if err != nil {
		return fmt.Errorf("Ollama isn't answering (%v)", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		return fmt.Errorf("Ollama couldn't download %s (%s %s)", model, resp.Status, strings.TrimSpace(string(b)))
	}
	total, done := map[string]int64{}, map[string]int64{}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		var ev struct {
			Status    string `json:"status"`
			Digest    string `json:"digest"`
			Total     int64  `json:"total"`
			Completed int64  `json:"completed"`
			Error     string `json:"error"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue
		}
		if ev.Error != "" {
			return fmt.Errorf("Ollama couldn't download %s (%s)", model, ev.Error)
		}
		if ev.Digest != "" && ev.Total > 0 {
			total[ev.Digest], done[ev.Digest] = ev.Total, ev.Completed
		}
		var t, d int64
		for k, v := range total {
			t += v
			d += done[k]
		}
		if t > 0 {
			s.set(fmt.Sprintf("Downloading the AI model: %.1f of %.1f GB…", float64(d)/1e9, float64(t)/1e9), float64(d)/float64(t))
		}
		if ev.Status == "success" {
			return nil
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("the download stopped (%v); press the button again to carry on", err)
	}
	return errors.New("the download stopped before it finished; press the button again to carry on")
}

// download saves url to path, reporting progress as "<label> 42%".
func (s *Setup) download(url, path, label string) error {
	resp, err := http.Get(url)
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
	pr := &progressReader{r: resp.Body, total: resp.ContentLength, fn: func(p float64) {
		s.set(fmt.Sprintf("%s: %d%%…", label, int(p*100)), p)
	}}
	if _, err := io.Copy(f, pr); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

type progressReader struct {
	r     io.Reader
	total int64
	n     int64
	fn    func(float64)
	last  time.Time
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.n += int64(n)
	if p.total > 0 && time.Since(p.last) > 200*time.Millisecond {
		p.last = time.Now()
		p.fn(float64(p.n) / float64(p.total))
	}
	return n, err
}
