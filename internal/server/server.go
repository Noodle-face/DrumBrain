// Package server runs DrumBrain's local GUI: a small HTTP server on
// 127.0.0.1 that serves an embedded web app and a JSON API.
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Noodle-face/drumbrain/internal/audio"
	"github.com/Noodle-face/drumbrain/internal/fetch"
	"github.com/Noodle-face/drumbrain/internal/groove"
	"github.com/Noodle-face/drumbrain/internal/kit"
	"github.com/Noodle-face/drumbrain/internal/midi"
	"github.com/Noodle-face/drumbrain/internal/reference"
	"github.com/Noodle-face/drumbrain/internal/riff"
	"github.com/Noodle-face/drumbrain/internal/session"
	"github.com/Noodle-face/drumbrain/internal/spec"
)

// Server wires the session to HTTP.
type Server struct {
	S       *session.Session
	Model   string
	Version string
	// NoSongLinks is set by the web version, which can't run yt-dlp: song
	// links in chat get a plain-English answer instead of a download.
	NoSongLinks bool
	// Desktop marks the desktop app (AI setup panel and update checks are
	// registered on it with Handle by internal/desktop).
	Desktop bool
	mux     *http.ServeMux
	addrMu  sync.Mutex
	addr    string
}

// Handle adds an endpoint (used by internal/desktop). It goes through the
// same localhost and same-origin checks as everything else.
func (srv *Server) Handle(pattern string, h http.HandlerFunc) { srv.mux.HandleFunc(pattern, h) }

// Addr is the address Run listens on (e.g. 127.0.0.1:41234), once it does.
func (srv *Server) Addr() string {
	srv.addrMu.Lock()
	defer srv.addrMu.Unlock()
	return srv.addr
}

// NoSongLinksText answers song links in the web version.
const NoSongLinksText = "Song links work in the desktop version of DrumBrain. Here you can load an audio file of the song instead: press 🎧 Reference song and pick the file."

// New builds the handler.
func New(s *session.Session, model, version string) *Server {
	srv := &Server{S: s, Model: model, Version: version, mux: http.NewServeMux()}
	sub, _ := fs.Sub(webFS, "web")
	srv.mux.Handle("/", http.FileServer(http.FS(sub)))
	srv.mux.HandleFunc("/api/state", srv.state)
	srv.mux.HandleFunc("/api/chat", srv.chat)
	srv.mux.HandleFunc("/api/chat/clear", srv.chatClear)
	srv.mux.HandleFunc("/api/session/new", srv.sessionNew)
	srv.mux.HandleFunc("/api/edit", srv.editHit)
	srv.mux.HandleFunc("/api/riff/shift", srv.riffShift)
	srv.mux.HandleFunc("/api/edit/clear", srv.editClear)
	srv.mux.HandleFunc("/api/apply", srv.apply)
	srv.mux.HandleFunc("/api/riff/audio", srv.riffAudio)
	srv.mux.HandleFunc("/api/riff/midi", srv.riffMIDI)
	srv.mux.HandleFunc("/api/riff/clear", srv.riffClear)
	srv.mux.HandleFunc("/api/reference", srv.reference)
	srv.mux.HandleFunc("/api/reference/link", srv.referenceLink)
	srv.mux.HandleFunc("/api/fetched", srv.fetchedSong)
	srv.mux.HandleFunc("/api/rate", srv.rate)
	srv.mux.HandleFunc("/api/revert", srv.revert)
	srv.mux.HandleFunc("/api/undo", srv.undo)
	srv.mux.HandleFunc("/api/take/", srv.download)
	srv.mux.HandleFunc("/api/session", srv.sessionFile)
	return srv
}

// InProcess returns the handler without the localhost Host and Origin
// checks, for the web version, where requests never leave the page (they are
// handed straight to Go inside the browser tab, not sent over a network).
func (srv *Server) InProcess() http.Handler { return srv.mux }

func (srv *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Only this machine may talk to the app, and only from our own pages.
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host != "127.0.0.1" && host != "localhost" && host != "::1" && host != "[::1]" {
		http.Error(w, "DrumBrain only answers on localhost", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet && r.Header.Get("Origin") != "" && !strings.HasPrefix(r.Header.Get("Origin"), "http://"+r.Host) {
		http.Error(w, "cross-origin request refused", http.StatusForbidden)
		return
	}
	srv.mux.ServeHTTP(w, r)
}

// Run listens on addr (e.g. 127.0.0.1:0), optionally opens the browser, and
// blocks until ctx is cancelled.
func (srv *Server) Run(ctx context.Context, addr string, openBrowser bool) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	url := "http://" + ln.Addr().String() + "/"
	srv.addrMu.Lock()
	srv.addr = ln.Addr().String()
	srv.addrMu.Unlock()
	log.Printf("DrumBrain is running at %s (press Ctrl+C to quit)", url)
	if openBrowser {
		go func() {
			time.Sleep(300 * time.Millisecond)
			if err := OpenBrowser(url); err != nil {
				log.Printf("open %s in your browser (%v)", url, err)
			}
		}()
	}
	hs := &http.Server{Handler: srv, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sh, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = hs.Shutdown(sh)
	}()
	if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// OpenBrowser opens a URL in the default browser on Linux, Windows or macOS.
func OpenBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Start()
}

// ---------- views ----------

type hitView struct {
	T    float64   `json:"t"`            // seconds in the exported MIDI
	RT   *float64  `json:"rt,omitempty"` // seconds aligned to the riff recording
	V    kit.Voice `json:"v"`
	Vel  int       `json:"vel"`
	Tick int       `json:"tick"`
	Bar  int       `json:"bar"`
	Fill bool      `json:"fill,omitempty"`
	Edit bool      `json:"edit,omitempty"` // clicked in by the user
}

type sectionView struct {
	Name     string `json:"name"`
	StartBar int    `json:"start_bar"`
	Bars     int    `json:"bars"`
	Style    string `json:"style"`
	Triplet  bool   `json:"triplet"`
}

type takeView struct {
	ID         int                  `json:"id"`
	Summary    string               `json:"summary"`
	Rating     int                  `json:"rating"`
	Tempo      float64              `json:"tempo"`
	Num        int                  `json:"num"`
	Den        int                  `json:"den"`
	PPQ        int                  `json:"ppq"`
	BarTicks   int                  `json:"bar_ticks"`
	Bars       int                  `json:"bars"`
	LeadIn     int                  `json:"lead_in_bars"`
	Length     float64              `json:"length"`
	Explain    []string             `json:"explain"`
	Warnings   []string             `json:"warnings"`
	Hits       []hitView            `json:"hits"`
	Sections   []sectionView        `json:"sections"`
	Voices     []kit.Voice          `json:"voices"`
	AllVoices  []kit.Voice          `json:"all_voices"` // every drum, in grid order
	Edits      int                  `json:"edits"`      // how many grid clicks the take carries
	VoiceLabel map[kit.Voice]string `json:"voice_labels"`
	BeatT      []float64            `json:"beat_t"`            // seconds of every quarter-note tick in the MIDI
	BeatRT     []float64            `json:"beat_rt,omitempty"` // the same beats in the riff recording's time
}

func viewTake(t *session.Take) *takeView {
	if t == nil || t.Result == nil {
		return nil
	}
	res := t.Result
	v := &takeView{ID: t.ID, Summary: t.Summary, Rating: t.Rating, Tempo: res.Spec.Tempo, Num: res.Num, Den: res.Den,
		PPQ: groove.PPQ, BarTicks: res.BarTicks, Bars: res.Bars, LeadIn: res.LeadInBars, Explain: res.Explain,
		Warnings: res.Warnings, VoiceLabel: kit.Labels, AllVoices: kit.All}
	for _, sec := range res.Spec.Sections {
		v.Edits += len(sec.Edits)
	}
	v.Length = res.Seconds(res.Bars * res.BarTicks)
	used := map[kit.Voice]bool{}
	for _, h := range res.Hits {
		hv := hitView{T: res.Seconds(h.Tick), V: h.Voice, Vel: h.Vel, Tick: h.Tick, Bar: h.Bar, Fill: h.Fill, Edit: h.Edit}
		if rt, ok := res.RiffSeconds(h.Tick); ok {
			hv.RT = &rt
		}
		v.Hits = append(v.Hits, hv)
		used[h.Voice] = true
	}
	for _, voice := range kit.All {
		if used[voice] {
			v.Voices = append(v.Voices, voice)
		}
	}
	for tick := 0; tick <= res.Bars*res.BarTicks; tick += groove.PPQ {
		v.BeatT = append(v.BeatT, res.Seconds(tick))
		if rt, ok := res.RiffSeconds(tick); ok {
			v.BeatRT = append(v.BeatRT, rt)
		}
	}
	bar := res.LeadInBars
	for _, sec := range res.Spec.Sections {
		st, _ := groove.Lookup(sec.Style)
		v.Sections = append(v.Sections, sectionView{Name: sec.Name, StartBar: bar, Bars: sec.Bars, Style: st.Name, Triplet: st.Triplet})
		bar += sec.Bars
	}
	return v
}

type styleView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Family      string `json:"family"`
	Description string `json:"description"`
	Tempo       [2]int `json:"tempo"`
	Meter       string `json:"meter,omitempty"`
}

type takeRow struct {
	ID      int       `json:"id"`
	Summary string    `json:"summary"`
	Rating  int       `json:"rating"`
	Created time.Time `json:"created"`
}

type stateView struct {
	Version     string                `json:"version"`
	Spec        spec.Spec             `json:"spec"`
	Riff        *riff.Riff            `json:"riff,omitempty"`
	PartRiffs   map[string]*riff.Riff `json:"part_riffs,omitempty"`
	Reference   *reference.Result     `json:"reference,omitempty"`
	Takes       []takeRow             `json:"takes"`
	Current     *takeView             `json:"current"`
	History     []session.Turn        `json:"history"`
	Model       map[string]any        `json:"model"`
	Styles      []styleView           `json:"styles"`
	Options     map[string][]string   `json:"options"`
	Suggestions []session.Chip        `json:"suggestions"`
	Dir         string                `json:"dir"`
	Desktop     bool                  `json:"desktop"`
}

func (srv *Server) buildState(ctx context.Context) (*stateView, error) {
	cur, err := srv.S.Current()
	if err != nil {
		return nil, err
	}
	ok, note := srv.S.ModelStatus(ctx)
	st := &stateView{Version: srv.Version, Current: viewTake(cur), Model: map[string]any{"ok": ok, "note": note, "name": srv.S.ModelName()}, Desktop: srv.Desktop}
	srv.S.View(func(s *session.Session) {
		st.Spec = s.Spec
		st.Riff = s.Riff
		st.Reference = s.Ref
		st.History = s.History
		st.PartRiffs = s.PartRiffs
		st.Dir = s.Dir
		for _, t := range s.Takes {
			st.Takes = append(st.Takes, takeRow{ID: t.ID, Summary: t.Summary, Rating: t.Rating, Created: t.Created})
		}
	})
	st.Suggestions = srv.S.NextSteps()
	for _, s := range groove.Styles() {
		st.Styles = append(st.Styles, styleView{s.ID, s.Name, s.Family, s.Description, s.Tempo, s.Meter})
	}
	st.Options = map[string][]string{"kick": spec.KickModes, "snare": spec.SnareModes, "cymbal": spec.CymbalVoices,
		"cymbal_rate": spec.CymbalRates, "fill": spec.FillTypes}
	return st, nil
}

type replyView struct {
	Reply *session.Reply `json:"reply"`
	State *stateView     `json:"state"`
}

func (srv *Server) respond(w http.ResponseWriter, r *http.Request, rep *session.Reply, err error) {
	if err != nil {
		jsonErr(w, err, http.StatusBadRequest)
		return
	}
	st, err := srv.buildState(r.Context())
	if err != nil {
		jsonErr(w, err, http.StatusInternalServerError)
		return
	}
	writeJSON(w, replyView{Reply: rep, State: st})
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

func needPost(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		jsonErr(w, errors.New("use POST"), http.StatusMethodNotAllowed)
		return false
	}
	return true
}

// ---------- handlers ----------

func (srv *Server) state(w http.ResponseWriter, r *http.Request) {
	st, err := srv.buildState(r.Context())
	if err != nil {
		jsonErr(w, err, http.StatusInternalServerError)
		return
	}
	writeJSON(w, st)
}

func (srv *Server) chat(w http.ResponseWriter, r *http.Request) {
	if !needPost(w, r) {
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in); err != nil {
		jsonErr(w, err, http.StatusBadRequest)
		return
	}
	if srv.NoSongLinks && fetch.FindURL(in.Text) != "" {
		srv.respond(w, r, &session.Reply{Text: NoSongLinksText, Suggestions: srv.S.NextSteps()}, nil)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	rep, err := srv.S.Say(ctx, in.Text)
	srv.respond(w, r, rep, err)
}

func (srv *Server) apply(w http.ResponseWriter, r *http.Request) {
	if !needPost(w, r) {
		return
	}
	var in struct {
		Changes json.RawMessage `json:"changes"`
		Note    string          `json:"note"`
		InPlace bool            `json:"in_place"` // quick controls: update the current take quietly
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		jsonErr(w, err, http.StatusBadRequest)
		return
	}
	var rep *session.Reply
	var err error
	if in.InPlace {
		rep, err = srv.S.ApplyInPlace(in.Changes)
	} else {
		rep, err = srv.S.ApplyChanges(in.Changes, in.Note)
	}
	srv.respond(w, r, rep, err)
}

func floatParam(r *http.Request, k string) float64 {
	v, _ := strconv.ParseFloat(r.URL.Query().Get(k), 64)
	return v
}

// riffAudio receives mono float32 PCM decoded by the browser.
func (srv *Server) riffAudio(w http.ResponseWriter, r *http.Request) {
	if !needPost(w, r) {
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 512<<20))
	if err != nil {
		jsonErr(w, err, http.StatusBadRequest)
		return
	}
	clip, err := audio.FromFloat32LE(body, int(floatParam(r, "rate")))
	if err != nil {
		jsonErr(w, err, http.StatusBadRequest)
		return
	}
	name := filepath.Base(r.URL.Query().Get("name"))
	if start, end := floatParam(r, "start"), floatParam(r, "end"); end > start {
		clip = clip.Slice(start, end)
	}
	hint := floatParam(r, "tempo")
	if hint == 0 && r.URL.Query().Get("part") != "" {
		// A riff for one part is played at the song's tempo (or half/double it).
		hint = srv.S.SongTempo()
	}
	rf, err := audio.AnalyzeRiff(clip, audio.Options{TempoHint: hint, Source: name})
	if err != nil {
		jsonErr(w, err, http.StatusBadRequest)
		return
	}
	rep, err := srv.loadRiff(r, rf)
	srv.respond(w, r, rep, err)
}

// loadRiff loads rf for the whole song, or for one part with ?part=NAME.
func (srv *Server) loadRiff(r *http.Request, rf *riff.Riff) (*session.Reply, error) {
	if part := strings.TrimSpace(r.URL.Query().Get("part")); part != "" {
		return srv.S.LoadPartRiff(part, rf)
	}
	return srv.S.LoadRiff(rf)
}

func (srv *Server) riffMIDI(w http.ResponseWriter, r *http.Request) {
	if !needPost(w, r) {
		return
	}
	p, err := midi.Read(io.LimitReader(r.Body, 16<<20))
	if err != nil {
		jsonErr(w, err, http.StatusBadRequest)
		return
	}
	rf, err := audio.RiffFromMIDI(p, filepath.Base(r.URL.Query().Get("name")))
	if err != nil {
		jsonErr(w, err, http.StatusBadRequest)
		return
	}
	rep, err := srv.loadRiff(r, rf)
	srv.respond(w, r, rep, err)
}

func (srv *Server) riffClear(w http.ResponseWriter, r *http.Request) {
	if !needPost(w, r) {
		return
	}
	srv.S.ClearRiff()
	srv.respond(w, r, &session.Reply{Text: "Riff removed. The drums now play on their own."}, nil)
}

func (srv *Server) reference(w http.ResponseWriter, r *http.Request) {
	if !needPost(w, r) {
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<30))
	if err != nil {
		jsonErr(w, err, http.StatusBadRequest)
		return
	}
	clip, err := audio.FromFloat32LE(body, int(floatParam(r, "rate")))
	if err != nil {
		jsonErr(w, err, http.StatusBadRequest)
		return
	}
	var res *reference.Result
	if r.URL.Query().Has("offset") {
		// A part already cut from a song (a downloaded song the browser
		// decoded): offset is where it starts in the song, for the description.
		res, err = reference.AnalyzeSection(clip, floatParam(r, "offset"), floatParam(r, "tempo"))
	} else {
		res, err = reference.Analyze(clip, floatParam(r, "start"), floatParam(r, "end"), floatParam(r, "tempo"))
	}
	if err != nil {
		jsonErr(w, err, http.StatusBadRequest)
		return
	}
	if id := r.URL.Query().Get("fetched"); id != "" {
		srv.respond(w, r, srv.S.ListenTo(id, res), nil)
		return
	}
	srv.respond(w, r, srv.S.LoadReference(res), nil)
}

// fetchedSong hands a song the user asked for (downloaded by yt-dlp) to the
// browser, which decodes it: the desktop app needs no ffmpeg that way.
func (srv *Server) fetchedSong(w http.ResponseWriter, r *http.Request) {
	data, ok := srv.S.Fetched(r.URL.Query().Get("id"))
	if !ok {
		jsonErr(w, errors.New("that song is no longer here; ask for it again"), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// referenceLink pulls part of a song from a link or a song name (through
// yt-dlp) because the user asked for it in the reference dialog.
func (srv *Server) referenceLink(w http.ResponseWriter, r *http.Request) {
	if !needPost(w, r) {
		return
	}
	var in struct {
		Source string  `json:"source"`
		Start  float64 `json:"start"`
		End    float64 `json:"end"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in); err != nil {
		jsonErr(w, err, http.StatusBadRequest)
		return
	}
	if srv.NoSongLinks {
		jsonErr(w, errors.New(NoSongLinksText), http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Minute)
	defer cancel()
	rep, err := srv.S.ReferenceFromSource(ctx, in.Source, in.Start, in.End)
	if err != nil {
		jsonErr(w, err, http.StatusBadRequest)
		return
	}
	srv.respond(w, r, rep, nil)
}

func (srv *Server) rate(w http.ResponseWriter, r *http.Request) {
	if !needPost(w, r) {
		return
	}
	var in struct {
		ID     int    `json:"id"`
		Rating int    `json:"rating"`
		Note   string `json:"note"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in); err != nil {
		jsonErr(w, err, http.StatusBadRequest)
		return
	}
	if err := srv.S.Rate(in.ID, in.Rating, in.Note); err != nil {
		jsonErr(w, err, http.StatusBadRequest)
		return
	}
	msg := "Noted, I'll keep that in mind."
	if in.Rating > 0 {
		msg = fmt.Sprintf("Glad you like take %d. I'll steer towards that.", in.ID)
	} else if in.Rating < 0 {
		msg = fmt.Sprintf("Got it, take %d isn't it. Tell me what bugs you about it, or tap an idea below.", in.ID)
	}
	srv.respond(w, r, &session.Reply{Text: msg, Suggestions: srv.S.NextSteps()}, nil)
}

func (srv *Server) revert(w http.ResponseWriter, r *http.Request) {
	if !needPost(w, r) {
		return
	}
	var in struct {
		ID int `json:"id"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in); err != nil {
		jsonErr(w, err, http.StatusBadRequest)
		return
	}
	rep, err := srv.S.Revert(in.ID)
	srv.respond(w, r, rep, err)
}

// editHit handles a click on the drum grid.
func (srv *Server) editHit(w http.ResponseWriter, r *http.Request) {
	if !needPost(w, r) {
		return
	}
	var in struct {
		Bar     int    `json:"bar"`
		Tick    int    `json:"tick"`
		Voice   string `json:"voice"`
		Present bool   `json:"present"`
		Mode    string `json:"mode"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in); err != nil {
		jsonErr(w, err, http.StatusBadRequest)
		return
	}
	if in.Mode == "" {
		in.Mode = "toggle"
	}
	rep, err := srv.S.EditHit(in.Bar, in.Tick, in.Voice, in.Present, in.Mode)
	srv.respond(w, r, rep, err)
}

func (srv *Server) riffShift(w http.ResponseWriter, r *http.Request) {
	if !needPost(w, r) {
		return
	}
	var in struct {
		Beats float64 `json:"beats"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in); err != nil {
		jsonErr(w, err, http.StatusBadRequest)
		return
	}
	rep, err := srv.S.ShiftRiff(in.Beats)
	srv.respond(w, r, rep, err)
}

func (srv *Server) editClear(w http.ResponseWriter, r *http.Request) {
	if !needPost(w, r) {
		return
	}
	rep, err := srv.S.ClearEdits()
	srv.respond(w, r, rep, err)
}

func (srv *Server) sessionNew(w http.ResponseWriter, r *http.Request) {
	if !needPost(w, r) {
		return
	}
	if err := srv.S.NewSession(); err != nil {
		jsonErr(w, err, http.StatusInternalServerError)
		return
	}
	srv.respond(w, r, &session.Reply{Suggestions: srv.S.NextSteps()}, nil)
}

func (srv *Server) chatClear(w http.ResponseWriter, r *http.Request) {
	if !needPost(w, r) {
		return
	}
	srv.respond(w, r, &session.Reply{Suggestions: srv.S.NextSteps()}, srv.S.ClearChat())
}

func (srv *Server) undo(w http.ResponseWriter, r *http.Request) {
	if !needPost(w, r) {
		return
	}
	rep, err := srv.S.Undo()
	srv.respond(w, r, rep, err)
}

// download serves /api/take/{id}.mid
func (srv *Server) download(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/api/take/")
	id, err := strconv.Atoi(strings.TrimSuffix(name, ".mid"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	t, err := srv.S.TakeByID(id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	b, err := t.Result.Song.Bytes()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "audio/midi")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="drumbrain_take_%03d.mid"`, id))
	http.ServeContent(w, r, name, t.Created, bytes.NewReader(b))
}

func (srv *Server) sessionFile(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		b, err := srv.S.Snapshot()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", `attachment; filename="drumbrain_session.json"`)
		_, _ = w.Write(b)
	case http.MethodPost:
		b, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
		if err == nil {
			err = srv.S.Restore(b)
		}
		srv.respond(w, r, &session.Reply{Text: "Session opened."}, err)
	default:
		jsonErr(w, errors.New("use GET or POST"), http.StatusMethodNotAllowed)
	}
}
