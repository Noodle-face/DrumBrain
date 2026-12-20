// Command drumbrain writes drum parts (MIDI) for guitarists and bassists who
// don't play drums. Run it with no arguments to open the GUI.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/Noodle-face/drumbrain/internal/aisetup"
	"github.com/Noodle-face/drumbrain/internal/appdir"
	"github.com/Noodle-face/drumbrain/internal/audio"
	"github.com/Noodle-face/drumbrain/internal/desktop"
	"github.com/Noodle-face/drumbrain/internal/fetch"
	"github.com/Noodle-face/drumbrain/internal/groove"
	"github.com/Noodle-face/drumbrain/internal/llm"
	"github.com/Noodle-face/drumbrain/internal/midi"
	"github.com/Noodle-face/drumbrain/internal/preview"
	"github.com/Noodle-face/drumbrain/internal/reference"
	"github.com/Noodle-face/drumbrain/internal/riff"
	"github.com/Noodle-face/drumbrain/internal/server"
	"github.com/Noodle-face/drumbrain/internal/session"
	"github.com/Noodle-face/drumbrain/internal/spec"
	"github.com/Noodle-face/drumbrain/internal/update"
)

var version = "0.1.0-dev"

const usage = `DrumBrain %s: drum parts for people who don't play drums.

Usage:
  drumbrain [gui]                    open the app in your browser (default)
  drumbrain chat                     talk to it in the terminal
  drumbrain gen "PROMPT"             make one MIDI file and exit
  drumbrain analyze RIFF             show what DrumBrain hears in a riff (WAV, MIDI, or MP3/FLAC with ffmpeg)
  drumbrain reference SONG FROM TO   borrow the feel of part of a song, e.g. song.wav 1:32 1:50
                                     (SONG can also be a link or "Artist - Title"; needs yt-dlp and, here, ffmpeg)
  drumbrain styles                   list the built-in grooves
  drumbrain version

Common options (put them after the command):
  -model NAME     language model (default qwen2.5:7b, env DRUMBRAIN_MODEL)
  -llm-url URL    OpenAI-compatible endpoint (default http://localhost:11434/v1, env DRUMBRAIN_LLM_URL)
  -no-llm         skip the language model; use the built-in phrase parser
  -dir DIR        where takes are saved (default ~/DrumBrain/sessions/<date-time>)

GUI options:
  -port N  -no-browser  -no-update-check (or env DRUMBRAIN_NO_UPDATE_CHECK=1)

Run "drumbrain COMMAND -h" for the options of a command.
`

type common struct {
	model, url, dir string
	noLLM           bool
}

func (c *common) register(fs *flag.FlagSet) {
	def := llm.DefaultConfig()
	fs.StringVar(&c.model, "model", def.Model, "language model name")
	fs.StringVar(&c.url, "llm-url", def.BaseURL, "OpenAI-compatible endpoint")
	fs.BoolVar(&c.noLLM, "no-llm", false, "don't use a language model")
	fs.StringVar(&c.dir, "dir", "", "folder for takes")
}

func (c *common) session() (*session.Session, error) {
	dir := c.dir
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		dir = filepath.Join(home, "DrumBrain", "sessions", time.Now().Format("2006-01-02_150405"))
	}
	var cl *llm.Client
	if !c.noLLM {
		cfg := llm.DefaultConfig()
		cfg.Model, cfg.BaseURL = c.model, c.url
		cl = llm.New(cfg)
	}
	return session.New(dir, cl)
}

func main() {
	args := os.Args[1:]
	cmd := "gui"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "gui":
		err = runGUI(args)
	case "chat":
		err = runChat(args)
	case "gen":
		err = runGen(args)
	case "analyze":
		err = runAnalyze(args)
	case "reference", "ref":
		err = runReference(args)
	case "styles":
		runStyles()
	case "version", "--version":
		fmt.Println("drumbrain", version)
	case "help", "-h", "--help":
		fmt.Printf(usage, version)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", cmd)
		fmt.Printf(usage, version)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt)
}

func runGUI(args []string) error {
	fs := flag.NewFlagSet("gui", flag.ExitOnError)
	var c common
	c.register(fs)
	port := fs.Int("port", 0, "port to listen on (0 = any free port)")
	noBrowser := fs.Bool("no-browser", false, "don't open the browser automatically")
	noUpdate := fs.Bool("no-update-check", false, "don't ask GitHub whether a newer DrumBrain is out")
	_ = fs.Parse(args)
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	settings := appdir.Load()
	// The model picked in the AI setup panel, unless a flag or env says otherwise.
	if !set["model"] && os.Getenv("DRUMBRAIN_MODEL") == "" && settings.Model != "" {
		c.model = settings.Model
	}
	// Right after an update, reopen the session that was open.
	resume := ""
	if !set["dir"] && settings.Resume != "" && time.Since(settings.ResumeAt) < 15*time.Minute {
		if _, err := os.Stat(filepath.Join(settings.Resume, "session.json")); err == nil {
			c.dir, resume = settings.Resume, settings.Resume
		}
	}
	if settings.Resume != "" {
		_ = appdir.Update(func(st *appdir.Settings) { st.Resume = "" })
	}
	s, err := c.session()
	if err != nil {
		return err
	}
	if resume != "" {
		if b, err := os.ReadFile(filepath.Join(resume, "session.json")); err == nil {
			if err := s.Restore(b); err != nil {
				fmt.Println("Note: couldn't reopen your last session:", err)
			}
		}
	}
	s.BrowserDecode = true // song links work without ffmpeg: the browser decodes
	ctx, cancel := signalContext()
	defer cancel()
	if ok, note := s.ModelStatus(ctx); !ok {
		fmt.Println("Note:", note)
	}
	fmt.Println("Takes are saved in", s.Dir)
	srv := server.New(s, c.model, version)
	app := &desktop.App{S: s, Version: version, CheckUpdates: !*noUpdate && os.Getenv("DRUMBRAIN_NO_UPDATE_CHECK") == ""}
	if !c.noLLM {
		app.Setup = aisetup.New(c.url)
	}
	app.AfterUpdate = func() {
		// Reopen this session in the new version, on the same address so the
		// open page reconnects.
		_ = appdir.Update(func(st *appdir.Settings) { st.Resume, st.ResumeAt = s.Dir, time.Now() })
		again := append([]string{"gui"}, args...)
		if _, p, err := net.SplitHostPort(srv.Addr()); err == nil {
			again = append(again, "-port", p, "-no-browser")
		}
		if err := update.Restart(again); err != nil {
			fmt.Println("Updated. Please start DrumBrain again:", err)
		}
		os.Exit(0)
	}
	app.Register(srv)
	if runtime.GOOS == "windows" {
		fmt.Println("Keep this window open while you use DrumBrain. Close it to quit.")
	}
	open := !*noBrowser && os.Getenv("DRUMBRAIN_UPDATED") == ""
	return srv.Run(ctx, fmt.Sprintf("127.0.0.1:%d", *port), open)
}

// loadRiffFile analyses a WAV/MP3/... or MIDI riff.
func loadRiffFile(path string, tempo float64) (*riff.Riff, *audio.Clip, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".mid" || ext == ".midi" {
		f, err := os.Open(path)
		if err != nil {
			return nil, nil, err
		}
		defer f.Close()
		p, err := midi.Read(f)
		if err != nil {
			return nil, nil, err
		}
		r, err := audio.RiffFromMIDI(p, filepath.Base(path))
		return r, nil, err
	}
	clip, err := audio.Load(path)
	if err != nil {
		return nil, nil, err
	}
	r, err := audio.AnalyzeRiff(clip, audio.Options{TempoHint: tempo, Source: filepath.Base(path)})
	return r, clip, err
}

func printReply(r *session.Reply) {
	if r == nil {
		return
	}
	if r.Text != "" {
		fmt.Println("\nDrumBrain:", r.Text)
	}
	for _, q := range r.Questions {
		fmt.Println("  ?", q)
	}
	for _, w := range r.Warnings {
		fmt.Println("  !", w)
	}
	for _, e := range r.Explain {
		fmt.Println("  ·", e)
	}
	if r.Take != nil {
		fmt.Printf("  → take %d saved: %s\n", r.Take.ID, r.Take.File)
	}
	if len(r.Suggestions) > 0 {
		var labels []string
		for i, c := range r.Suggestions {
			labels = append(labels, fmt.Sprintf("[%d] %s", i+1, c.Label))
		}
		fmt.Println("  ideas:", strings.Join(labels, "  "))
	}
}

func writePreview(path string, t *session.Take, clip *audio.Clip, rf *riff.Riff) error {
	res := t.Result
	var hits []preview.Hit
	length := res.Seconds(res.Bars * res.BarTicks)
	useRiff := clip != nil && rf != nil
	for _, h := range res.Hits {
		tm := res.Seconds(h.Tick)
		if useRiff {
			if rt, ok := res.RiffSeconds(h.Tick); ok {
				tm = rt
			}
		}
		hits = append(hits, preview.Hit{Time: tm, Voice: h.Voice, Vel: h.Vel})
		if tm+2 > length {
			length = tm + 2
		}
	}
	const rate = 44100
	mix := preview.Render(hits, length, rate)
	if useRiff {
		x := clip.Samples
		step := float64(clip.SampleRate) / rate
		for i := range mix {
			j := int(float64(i) * step)
			if j >= len(x) {
				break
			}
			mix[i] = mix[i]*0.75 + x[j]*0.6
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return audio.EncodeWAV(f, mix, rate)
}

const chatHelp = `Type what you want in plain words, or a number to use an idea. Commands:
  /riff FILE [BPM]       load a riff (WAV or MIDI; MP3/FLAC need ffmpeg)
  /ref FILE FROM TO      borrow the feel of part of a song (e.g. /ref song.wav 1:32 1:50)
  /preview [FILE]        write a WAV of the current take (with your riff if loaded)
  /takes                 list takes        /back N     return to take N
  /like N  /dislike N    rate a take       /undo       previous take
  /settings              show the settings /styles     list grooves
  /quit`

func runChat(args []string) error {
	fs := flag.NewFlagSet("chat", flag.ExitOnError)
	var c common
	c.register(fs)
	_ = fs.Parse(args)
	s, err := c.session()
	if err != nil {
		return err
	}
	ctx, cancel := signalContext()
	defer cancel()
	ok, note := s.ModelStatus(ctx)
	if ok {
		fmt.Println("DrumBrain chat (" + note + "). Type /help for commands.")
	} else {
		fmt.Println("DrumBrain chat in basic mode:", note)
		fmt.Println("Type /help for commands.")
	}
	fmt.Println("Takes are saved in", s.Dir)
	var clip *audio.Clip
	var last []session.Chip
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 64*1024), 1<<20)
	for {
		fmt.Print("\nyou> ")
		if !in.Scan() {
			return nil
		}
		line := strings.TrimSpace(in.Text())
		if line == "" {
			continue
		}
		var rep *session.Reply
		var err error
		fields := strings.Fields(line)
		if n, convErr := strconv.Atoi(line); convErr == nil && n >= 1 && n <= len(last) {
			ch := last[n-1]
			if len(ch.Changes) > 0 {
				rep, err = s.ApplyChanges(ch.Changes, ch.Label+".")
			} else {
				rep, err = s.Say(ctx, ch.Say)
			}
		} else if strings.HasPrefix(line, "/") {
			switch fields[0] {
			case "/quit", "/exit", "/q":
				return nil
			case "/help":
				fmt.Println(chatHelp)
				continue
			case "/riff":
				if len(fields) < 2 {
					fmt.Println("usage: /riff FILE [BPM]")
					continue
				}
				tempo := 0.0
				if len(fields) > 2 {
					tempo, _ = strconv.ParseFloat(fields[2], 64)
				}
				var r *riff.Riff
				r, clip, err = loadRiffFile(fields[1], tempo)
				if err == nil {
					rep, err = s.LoadRiff(r)
				}
			case "/ref":
				if len(fields) < 4 {
					fmt.Println("usage: /ref FILE FROM TO")
					continue
				}
				rep, err = referenceInto(s, fields[1], fields[2], fields[3])
			case "/preview":
				path := filepath.Join(s.Dir, "preview.wav")
				if len(fields) > 1 {
					path = fields[1]
				}
				t, e := s.Current()
				if e == nil {
					var rf *riff.Riff
					s.View(func(ss *session.Session) { rf = ss.Riff })
					e = writePreview(path, t, clip, rf)
				}
				if e != nil {
					fmt.Println("error:", e)
				} else {
					fmt.Println("wrote", path)
				}
				continue
			case "/takes":
				s.View(func(ss *session.Session) {
					for _, t := range ss.Takes {
						mark := " "
						if t.Rating > 0 {
							mark = "+"
						} else if t.Rating < 0 {
							mark = "-"
						}
						fmt.Printf("%s %3d  %s\n", mark, t.ID, t.Summary)
					}
				})
				continue
			case "/back":
				if len(fields) < 2 {
					fmt.Println("usage: /back N")
					continue
				}
				n, _ := strconv.Atoi(fields[1])
				rep, err = s.Revert(n)
			case "/undo":
				rep, err = s.Undo()
			case "/like", "/dislike":
				if len(fields) < 2 {
					fmt.Println("usage:", fields[0], "N [why]")
					continue
				}
				n, _ := strconv.Atoi(fields[1])
				rating := 1
				if fields[0] == "/dislike" {
					rating = -1
				}
				err = s.Rate(n, rating, strings.Join(fields[2:], " "))
				if err == nil {
					fmt.Println("noted.")
				}
			case "/settings":
				s.View(func(ss *session.Session) { fmt.Println(ss.Spec.JSON()) })
				continue
			case "/styles":
				runStyles()
				continue
			default:
				fmt.Println("unknown command; /help lists them")
				continue
			}
		} else {
			rep, err = s.Say(ctx, line)
		}
		if err != nil {
			fmt.Println("error:", err)
			continue
		}
		printReply(rep)
		if rep != nil && len(rep.Suggestions) > 0 {
			last = rep.Suggestions
		}
	}
}

func referenceInto(s *session.Session, path, from, to string) (*session.Reply, error) {
	start, err := reference.ParseClock(from)
	if err != nil {
		return nil, err
	}
	end, err := reference.ParseClock(to)
	if err != nil {
		return nil, err
	}
	if isSongSource(path) {
		return s.ReferenceFromSource(context.Background(), path, start, end)
	}
	clip, err := audio.Load(path)
	if err != nil {
		return nil, err
	}
	res, err := reference.Analyze(clip, start, end, 0)
	if err != nil {
		return nil, err
	}
	return s.LoadReference(res), nil
}

func runGen(args []string) error {
	fs := flag.NewFlagSet("gen", flag.ExitOnError)
	var c common
	c.register(fs)
	riffPath := fs.String("riff", "", "riff to fit the drums to")
	tempo := fs.Float64("tempo", 0, "tempo hint for the riff")
	out := fs.String("o", "drums.mid", "output MIDI file")
	prev := fs.String("preview", "", "also write a WAV preview here")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, `usage: drumbrain gen [options] "what you want"`)
		fs.PrintDefaults()
	}
	_ = fs.Parse(args)
	prompt := strings.Join(fs.Args(), " ")
	if c.dir == "" {
		c.dir = filepath.Join(os.TempDir(), fmt.Sprintf("drumbrain-%d", time.Now().UnixNano()))
	}
	s, err := c.session()
	if err != nil {
		return err
	}
	ctx, cancel := signalContext()
	defer cancel()
	var clip *audio.Clip
	var rf *riff.Riff
	if *riffPath != "" {
		rf, clip, err = loadRiffFile(*riffPath, *tempo)
		if err != nil {
			return err
		}
		rep, err := s.LoadRiff(rf)
		if err != nil {
			return err
		}
		printReply(rep)
	}
	if prompt != "" {
		rep, err := s.Say(ctx, prompt)
		if err != nil {
			return err
		}
		printReply(rep)
	} else if rf == nil {
		return errors.New(`say what you want, e.g. drumbrain gen "blast beat at 160 with double bass"`)
	}
	t, err := s.Current()
	if err != nil {
		return err
	}
	b, err := t.Result.Song.Bytes()
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		return err
	}
	fmt.Println("\nwrote", *out)
	if *prev != "" {
		if err := writePreview(*prev, t, clip, rf); err != nil {
			return err
		}
		fmt.Println("wrote", *prev)
	}
	return nil
}

func runAnalyze(args []string) error {
	fs := flag.NewFlagSet("analyze", flag.ExitOnError)
	tempo := fs.Float64("tempo", 0, "tempo hint (BPM)")
	meter := fs.String("time", "4/4", "time signature for the bar display")
	_ = fs.Parse(args)
	if fs.NArg() < 1 {
		return errors.New("usage: drumbrain analyze RIFF")
	}
	r, _, err := loadRiffFile(fs.Arg(0), *tempo)
	if err != nil {
		return err
	}
	num, _, err := spec.ParseMeter(*meter)
	if err != nil {
		return err
	}
	fmt.Print(r.Summary(num))
	for _, n := range r.Notes {
		fmt.Println("note:", n)
	}
	for _, q := range r.Questions {
		fmt.Println("question:", q)
	}
	fmt.Println("grooves that would fit:")
	for _, c := range session.RiffIdeas(r) {
		fmt.Printf("  - %s: %s\n", c.Label, c.Why)
	}
	return nil
}

func runReference(args []string) error {
	fs := flag.NewFlagSet("reference", flag.ExitOnError)
	_ = fs.Parse(args)
	if fs.NArg() < 3 {
		return errors.New("usage: drumbrain reference SONG FROM TO   (SONG is a file, a link, or a song name in quotes; times like 1:32)")
	}
	start, err := reference.ParseClock(fs.Arg(1))
	if err != nil {
		return err
	}
	end, err := reference.ParseClock(fs.Arg(2))
	if err != nil {
		return err
	}
	var res *reference.Result
	if isSongSource(fs.Arg(0)) {
		clip, title, err := fetch.Section(context.Background(), fs.Arg(0), start, end)
		if err != nil {
			return err
		}
		if res, err = reference.AnalyzeSection(clip, start, 0); err != nil {
			return err
		}
		fmt.Printf("Listened to %q.\n", title)
	} else {
		clip, err := audio.Load(fs.Arg(0))
		if err != nil {
			return err
		}
		if res, err = reference.Analyze(clip, start, end, 0); err != nil {
			return err
		}
	}
	fmt.Println(res.Description)
	for i, m := range res.Matches {
		fmt.Printf("  %d. %s (%s) at %.0f BPM, match %.0f%%\n", i+1, m.Name, m.StyleID, m.Tempo, m.Score*100)
	}
	return nil
}

// isSongSource reports whether arg should be fetched (a link, or a song name
// that isn't a file on disk) rather than opened as a file.
func isSongSource(arg string) bool {
	if fetch.IsURL(arg) {
		return true
	}
	_, err := os.Stat(arg)
	return err != nil && strings.Contains(arg, " ")
}

func runStyles() {
	fam := ""
	for _, st := range groove.Styles() {
		if st.Family != fam {
			fam = st.Family
			fmt.Printf("\n%s\n", strings.ToUpper(fam))
		}
		meter := ""
		if st.Meter != "" {
			meter = " " + st.Meter
		}
		fmt.Printf("  %-20s %d-%d BPM%s  %s\n", st.ID, st.Tempo[0], st.Tempo[1], meter, st.Description)
	}
}
