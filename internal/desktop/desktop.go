// Package desktop adds what only the installed app has: the AI setup panel
// (/api/setup) and update checks (/api/update). The web version doesn't
// import it.
package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"runtime"
	"sync"
	"time"

	"github.com/Noodle-face/drumbrain/internal/aisetup"
	"github.com/Noodle-face/drumbrain/internal/appdir"
	"github.com/Noodle-face/drumbrain/internal/server"
	"github.com/Noodle-face/drumbrain/internal/session"
	"github.com/Noodle-face/drumbrain/internal/update"
)

// App holds the desktop-only state.
type App struct {
	S       *session.Session
	Version string
	Setup   *aisetup.Setup
	// CheckUpdates allows the one request to GitHub at start-up.
	CheckUpdates bool
	// AfterUpdate runs once an update is in place: save work, then restart
	// (Linux) or exit so the installer can finish (Windows).
	AfterUpdate func()

	mu       sync.Mutex
	checked  bool
	rel      *update.Release
	busy     bool
	progress float64
	err      string
	done     bool
}

// Register adds the endpoints to srv and marks it as the desktop app.
func (a *App) Register(srv *server.Server) {
	srv.Desktop = true
	if a.Setup != nil {
		a.Setup.OnModel = func(name string) {
			a.S.SetModel(name)
			_ = appdir.Update(func(s *appdir.Settings) { s.Model = name })
		}
	}
	srv.Handle("/api/setup", a.setup)
	srv.Handle("/api/update", a.update)
}

// ---------- AI setup ----------

func (a *App) setup(w http.ResponseWriter, r *http.Request) {
	if a.Setup == nil {
		jsonErr(w, errors.New("the AI is turned off (-no-llm)"), http.StatusBadRequest)
		return
	}
	if r.Method == http.MethodPost {
		var in struct {
			Action string `json:"action"`
			Model  string `json:"model"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in); err != nil {
			jsonErr(w, err, http.StatusBadRequest)
			return
		}
		var err error
		switch in.Action {
		case "install":
			err = a.Setup.Install()
		case "start":
			err = a.Setup.Start()
		case "pull":
			err = a.Setup.Pull(in.Model)
		case "use":
			if in.Model == "" {
				err = errors.New("which model?")
			} else {
				a.Setup.OnModel(in.Model)
			}
		default:
			err = errors.New("unknown action")
		}
		if err != nil {
			jsonErr(w, err, http.StatusBadRequest)
			return
		}
	}
	a.S.RecheckModel()
	writeJSON(w, a.Setup.Status(r.Context(), a.S.ModelName()))
}

// ---------- updates ----------

type updateView struct {
	Release  *update.Release `json:"release"`
	Busy     bool            `json:"busy"`
	Progress float64         `json:"progress"`
	Error    string          `json:"error"`
	Done     bool            `json:"done"`
	SameTab  bool            `json:"same_tab"` // the app restarts in place (Linux), so the page reconnects
}

func (a *App) view() updateView {
	return updateView{Release: a.rel, Busy: a.busy, Progress: a.progress, Error: a.err, Done: a.done, SameTab: runtime.GOOS != "windows"}
}

func (a *App) update(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		force := r.URL.Query().Get("force") != ""
		a.checkOnce(r.Context(), force)
		a.mu.Lock()
		v := a.view()
		a.mu.Unlock()
		if !force && v.Release != nil && !v.Busy && !v.Done && appdir.Load().SkipVersion == v.Release.Version {
			v.Release = nil
		}
		writeJSON(w, v)
		return
	}
	var in struct {
		Action string `json:"action"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in); err != nil {
		jsonErr(w, err, http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.rel == nil {
		jsonErr(w, errors.New("there's no update to install"), http.StatusBadRequest)
		return
	}
	switch in.Action {
	case "skip":
		v := a.rel.Version
		_ = appdir.Update(func(s *appdir.Settings) { s.SkipVersion = v })
	case "install":
		if !a.busy && !a.done {
			a.busy, a.progress, a.err = true, 0, ""
			go a.install(a.rel)
		}
	default:
		jsonErr(w, errors.New("unknown action"), http.StatusBadRequest)
		return
	}
	writeJSON(w, a.view())
}

// checkOnce asks GitHub about a newer release, once per run (or again when
// the user picks "Check for updates": force).
func (a *App) checkOnce(ctx context.Context, force bool) {
	a.mu.Lock()
	if a.busy || a.done || (!force && (a.checked || !a.CheckUpdates)) {
		a.mu.Unlock()
		return
	}
	a.checked = true
	a.mu.Unlock()
	rel, err := update.Check(ctx, a.Version)
	if err != nil {
		log.Printf("update check: %v", err)
		return
	}
	a.mu.Lock()
	a.rel = rel
	a.mu.Unlock()
}

func (a *App) install(rel *update.Release) {
	err := update.Install(context.Background(), rel, func(p float64) {
		a.mu.Lock()
		a.progress = p
		a.mu.Unlock()
	})
	a.mu.Lock()
	a.busy = false
	if err != nil {
		a.err = err.Error()
		a.mu.Unlock()
		return
	}
	a.done, a.progress = true, 1
	a.mu.Unlock()
	if a.AfterUpdate != nil {
		// Give the page a moment to hear "done" before DrumBrain restarts.
		time.AfterFunc(1500*time.Millisecond, a.AfterUpdate)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func jsonErr(w http.ResponseWriter, err error, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}
