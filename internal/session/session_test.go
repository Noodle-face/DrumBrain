package session

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Noodle-face/drumbrain/internal/audio"
	"github.com/Noodle-face/drumbrain/internal/groove"
	"github.com/Noodle-face/drumbrain/internal/llm"
	"github.com/Noodle-face/drumbrain/internal/preview"
	"github.com/Noodle-face/drumbrain/internal/riff"
	"github.com/Noodle-face/drumbrain/internal/spec"
)

func TestFallbackUnderstandsCommonRequests(t *testing.T) {
	s, err := New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	r, err := s.Say(ctx, "I want a blast beat drum beat at 160 bpm 4/4 with cymbal accents on the 1 and 3 and double bass")
	if err != nil {
		t.Fatal(err)
	}
	if r.Take == nil {
		t.Fatalf("expected a take, got reply %q %v", r.Text, r.Questions)
	}
	sec := s.Spec.Sections[0]
	if s.Spec.Tempo != 160 || sec.Style != "blast_bomb" {
		t.Fatalf("got tempo %.0f style %s kick %s", s.Spec.Tempo, sec.Style, sec.Kick)
	}
	if len(sec.CrashOn) != 2 || sec.CrashOn[0] != 1 || sec.CrashOn[1] != 3 || sec.CrashEvery != 1 {
		t.Fatalf("crash_on %v every %d", sec.CrashOn, sec.CrashEvery)
	}
	if _, err := os.Stat(r.Take.File); err != nil {
		t.Fatalf("MIDI file not written: %v", err)
	}

	r, _ = s.Say(ctx, "make it heavier and add fills every 4 bars")
	if s.Spec.Sections[0].Fill.Every != 4 || r.Take == nil {
		t.Fatalf("fills not applied: %+v", s.Spec.Sections[0].Fill)
	}
	r, _ = s.Say(ctx, "add a chorus with a breakdown, 4 bars")
	if len(s.Spec.Sections) != 2 || s.Spec.Sections[1].Name != "chorus" || s.Spec.Sections[1].Style != "breakdown" || s.Spec.Sections[1].Bars != 4 {
		t.Fatalf("new part not added: %+v", s.Spec.Sections)
	}
	r, _ = s.Say(ctx, "what is a china?")
	if r.Take != nil || !strings.Contains(strings.ToLower(r.Text), "cymbal") {
		t.Fatalf("glossary answer wrong: %q", r.Text)
	}
	r, _ = s.Say(ctx, "asdf qwerty")
	if len(r.Questions) == 0 {
		t.Fatal("expected a clarifying question for gibberish")
	}
	if len(s.NextSteps()) == 0 {
		t.Fatal("expected next-step suggestions")
	}
}

func TestModelPathAndRetry(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "test-model"}}})
			return
		}
		calls++
		var content string
		if calls == 1 {
			// First answer has a bad style id; the session should ask for a fix.
			content = `{"reply":"Going heavy.","changes":{"tempo":95,"sections":[{"name":"main","style":"mega_blast"}]},"generate":true}`
		} else {
			content = "Sure!\n```json\n" + `{"reply":"A half-time breakdown at 95 that hits with your chugs.","changes":{"tempo":95,"sections":[{"name":"main","style":"breakdown","kick":"follow_riff"}]},"generate":true,"suggestions":["Add double bass","Faster"],"likes":["heavy breakdowns"]}` + "\n```"
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": content}}}})
	}))
	defer srv.Close()
	cl := llm.New(llm.Config{BaseURL: srv.URL + "/v1", Model: "test-model", Timeout: 5 * time.Second})
	s, _ := New(t.TempDir(), cl)
	s.Riff = &riff.Riff{Tempo: 95, Beats: 8, Subdivision: "16th", BeatTimes: []float64{0, 0.63, 1.26, 1.9, 2.5, 3.2, 3.8, 4.4, 5.1},
		Events: []riff.Event{{Beat: 0, Strength: 1, Low: true}, {Beat: 1.5, Strength: 0.9, Low: true}}}
	r, err := s.Say(context.Background(), "at 95, and the kick follows my riff")
	if err != nil {
		t.Fatal(err)
	}
	if !r.UsedModel || r.Take == nil || calls != 2 {
		t.Fatalf("used model %v take %v calls %d warnings %v", r.UsedModel, r.Take != nil, calls, r.Warnings)
	}
	if s.Spec.Sections[0].Style != "breakdown" || s.Spec.Sections[0].Kick != "follow_riff" || s.Spec.Tempo != 95 {
		t.Fatalf("spec not applied: %+v", s.Spec.Sections[0])
	}
	if len(s.Likes) != 1 || len(r.Suggestions) != 2 {
		t.Fatalf("likes %v suggestions %v", s.Likes, r.Suggestions)
	}
}

func TestLoadRiffMakesFirstTake(t *testing.T) {
	s, _ := New(t.TempDir(), nil)
	r := &riff.Riff{Tempo: 150, Beats: 16, Subdivision: "16th", Feature: riff.Features{GallopScore: 0.8}}
	for b := 0; b < 17; b++ {
		r.BeatTimes = append(r.BeatTimes, float64(b)*0.4)
	}
	rep, err := s.LoadRiff(r)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Take == nil || s.Spec.Sections[0].Style != "gallop" || s.Spec.Sections[0].Bars != 4 || s.Spec.Tempo != 150 {
		t.Fatalf("got %s %d bars %.0f BPM: %s", s.Spec.Sections[0].Style, s.Spec.Sections[0].Bars, s.Spec.Tempo, rep.Text)
	}
	if len(rep.Suggestions) < 2 {
		t.Fatal("expected more ideas")
	}
	if _, err := s.Undo(); err == nil {
		t.Fatal("undo with one take should fail")
	}
}

// A model that keeps putting a song name into drum_map must not leave the
// session stuck with a bad map (and a warning on every later take).
func TestModelBadDrumMapIsDropped(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "test-model"}}})
			return
		}
		calls++
		content := `{"reply":"Heavier, like that song.","changes":{"drum_map":"Some Band Some Song","tempo":230,"sections":[{"name":"main","style":"blast_hammer"}]},"generate":true}`
		json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": content}}}})
	}))
	defer srv.Close()
	cl := llm.New(llm.Config{BaseURL: srv.URL + "/v1", Model: "test-model", Timeout: 5 * time.Second})
	s, _ := New(t.TempDir(), cl)
	r, err := s.Say(context.Background(), "heavier, like some song")
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("expected a retry after the bad drum map, got %d calls", calls)
	}
	if r.Take == nil || s.Spec.DrumMap != "gm" || s.Spec.Sections[0].Style != "blast_hammer" {
		t.Fatalf("take %v drum map %q style %q", r.Take != nil, s.Spec.DrumMap, s.Spec.Sections[0].Style)
	}
	if len(r.Take.Result.Warnings) != 0 {
		t.Fatalf("generator still warns: %v", r.Take.Result.Warnings)
	}
}

// fakeDrumClip renders a library groove so a fake downloader has something to analyse.
func fakeDrumClip(t *testing.T, style string, bpm, seconds float64) *audio.Clip {
	t.Helper()
	sp := spec.Default()
	sp.Tempo = bpm
	sec := spec.DefaultSection("a", style, 8)
	sec.Fill = spec.Fill{}
	sp.Sections = []spec.Section{sec}
	res, err := groove.Generate(sp, nil)
	if err != nil {
		t.Fatal(err)
	}
	var hits []preview.Hit
	for _, h := range res.Hits {
		hits = append(hits, preview.Hit{Time: res.Seconds(h.Tick), Voice: h.Voice, Vel: h.Vel})
	}
	return &audio.Clip{Samples: preview.Render(hits, seconds, 22050), SampleRate: 22050}
}

func TestSongByLinkAndByName(t *testing.T) {
	var got []string
	s, _ := New(t.TempDir(), nil)
	s.Fetch = func(ctx context.Context, source string, start, end float64) (*audio.Clip, string, error) {
		got = append(got, fmt.Sprintf("%s|%.0f|%.0f", source, start, end))
		return fakeDrumClip(t, "rock", 120, end-start), "Some Song", nil
	}
	ctx := context.Background()

	// A link with times is fetched straight away.
	r, err := s.Say(ctx, "borrow the feel of https://youtu.be/abc from 1:32 to 1:50")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "https://youtu.be/abc|92|110" || s.Ref == nil || !strings.Contains(r.Text, "Some Song") || !strings.Contains(r.Text, "1:32") {
		t.Fatalf("fetches %v reply %q", got, r.Text)
	}

	// A name without times asks which part, then the times alone finish the job.
	r, _ = s.Say(ctx, "pull in Hypocrisy - Roswell 47")
	if len(got) != 1 || len(r.Questions) != 1 {
		t.Fatalf("expected a question, got fetches %v reply %q", got, r.Text)
	}
	r, _ = s.Say(ctx, "1:00 to 1:20")
	if len(got) != 2 || got[1] != "Hypocrisy - Roswell 47|60|80" {
		t.Fatalf("fetches %v reply %q", got, r.Text)
	}

	// Ordinary requests never reach the internet.
	for _, msg := range []string{"grab a blast beat at 200", "a groove like a blast beat by a death metal band"} {
		if _, err := s.Say(ctx, msg); err != nil {
			t.Fatal(err)
		}
	}
	if len(got) != 2 {
		t.Fatalf("unexpected fetches %v", got)
	}
}

// The owner's real conversation (2026-12-19): a song named by title and
// artist, "the intro", and times pointing back at an earlier link.
func TestSongConversation(t *testing.T) {
	var got []string
	s, _ := New(t.TempDir(), nil)
	s.Fetch = func(ctx context.Context, source string, start, end float64) (*audio.Clip, string, error) {
		got = append(got, fmt.Sprintf("%s|%.0f|%.0f", source, start, end))
		return fakeDrumClip(t, "rock", 120, end-start), "Some Song", nil
	}
	ctx := context.Background()
	first, _ := s.Current()

	// Naming the song and the intro is enough.
	r, _ := s.Say(ctx, "Can you do something like the intro drumming to Square Hammer by Ghost")
	if len(got) != 1 || got[0] != "Ghost - Square Hammer|0|30" {
		t.Fatalf("fetches %v reply %q", got, r.Text)
	}
	// The borrowed feel becomes a new take straight away.
	if r.Take == nil || r.Take.ID == first.ID || s.Spec.Sections[0].Style != s.Ref.Matches[0].StyleID {
		t.Fatalf("reference not applied: take %v style %s", r.Take, s.Spec.Sections[0].Style)
	}

	// A link, then "the intro" answers "which part?".
	r, _ = s.Say(ctx, "https://www.youtube.com/watch?v=abc&list=x This song, not whatever you're doing")
	if len(r.Questions) != 1 {
		t.Fatalf("expected a question: %q", r.Text)
	}
	s.Say(ctx, "The intro")
	if len(got) != 2 || !strings.HasSuffix(got[1], "|0|30") || !strings.Contains(got[1], "watch?v=abc") {
		t.Fatalf("fetches %v", got)
	}
	// Later, times for "that youtube link".
	s.Say(ctx, "0:30-0:50 from that youtube link")
	if len(got) != 3 || !strings.HasSuffix(got[2], "|30|50") {
		t.Fatalf("fetches %v", got)
	}
	// Asking for a part it can't find keeps the song and asks for times.
	s.Say(ctx, "pull in Ghost - Mary on a Cross")
	r, _ = s.Say(ctx, "the chorus")
	if len(got) != 3 || len(r.Questions) != 1 {
		t.Fatalf("fetches %v reply %q", got, r.Text)
	}
	s.Say(ctx, "1:00 to 1:20")
	if len(got) != 4 || got[3] != "Ghost - Mary on a Cross|60|80" {
		t.Fatalf("fetches %v", got)
	}
}

func TestCleanQuery(t *testing.T) {
	for in, want := range map[string]string{
		"Roswell 47 by Hypocrisy from 1:32 to 1:50": "Roswell 47 by Hypocrisy",
		`"Hypocrisy - Roswell 47", 2:10 - 2:30`:     "Hypocrisy - Roswell 47",
		"Hypocrisy - Roswell 47":                    "Hypocrisy - Roswell 47",
	} {
		if got := cleanQuery(in); got != want {
			t.Errorf("cleanQuery(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestModelCanAskForASong(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "test-model"}}})
			return
		}
		content := `{"reply":"Let me listen.","changes":{},"generate":false,"reference":{"search":"Some Band - Some Song","from":"2:00","to":"2:20"}}`
		json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": content}}}})
	}))
	defer srv.Close()
	s, _ := New(t.TempDir(), llm.New(llm.Config{BaseURL: srv.URL + "/v1", Model: "test-model", Timeout: 5 * time.Second}))
	var got string
	s.Fetch = func(ctx context.Context, source string, start, end float64) (*audio.Clip, string, error) {
		got = fmt.Sprintf("%s|%.0f|%.0f", source, start, end)
		return fakeDrumClip(t, "rock", 120, end-start), "Some Song", nil
	}
	if _, err := s.Say(context.Background(), "can you grab some song by some band, the bit at two minutes"); err != nil {
		t.Fatal(err)
	}
	if got != "Some Band - Some Song|120|140" || s.Ref == nil {
		t.Fatalf("fetched %q ref %v", got, s.Ref != nil)
	}
}

func TestClearChatKeepsTakes(t *testing.T) {
	s, _ := New(t.TempDir(), nil)
	if _, err := s.Say(context.Background(), "blast beat at 200"); err != nil {
		t.Fatal(err)
	}
	s.pendingRef = "Some Song"
	if err := s.ClearChat(); err != nil {
		t.Fatal(err)
	}
	if len(s.History) != 0 || s.pendingRef != "" || len(s.Takes) == 0 || s.Spec.Tempo != 200 {
		t.Fatalf("history %d pending %q takes %d tempo %v", len(s.History), s.pendingRef, len(s.Takes), s.Spec.Tempo)
	}
}

func TestNewSessionStartsFreshInANewFolder(t *testing.T) {
	root := t.TempDir()
	s, _ := New(root+"/first", nil)
	if _, err := s.Say(context.Background(), "blast beat at 200"); err != nil {
		t.Fatal(err)
	}
	old := s.Dir
	if err := s.NewSession(); err != nil {
		t.Fatal(err)
	}
	if s.Dir == old || len(s.Takes) != 0 || len(s.History) != 0 || s.Spec.Tempo != 120 {
		t.Fatalf("dir %s takes %d history %d tempo %v", s.Dir, len(s.Takes), len(s.History), s.Spec.Tempo)
	}
	if _, err := os.Stat(old + "/session.json"); err != nil {
		t.Fatalf("old session should stay on disk: %v", err)
	}
	if _, err := s.Current(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.Dir + "/take_001.mid"); err != nil {
		t.Fatalf("first take not written in the new folder: %v", err)
	}
}

// Fills and crashes can be switched off and on in plain words.
func TestFillsAndCrashesOnOff(t *testing.T) {
	s, err := New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	steps := []struct {
		say            string
		fills, crashes bool
	}{
		{"rock beat at 120", false, true},
		{"add a fill", true, true},
		{"no crashes please", true, false},
		{"turn off the fills", false, false},
		{"crashes on", false, true},
		{"fill at the end", true, true},
		{"get rid of the crash", true, false},
		{"crash every 2 bars", true, true},
	}
	for _, st := range steps {
		if _, err := s.Say(ctx, st.say); err != nil {
			t.Fatal(err)
		}
		sec := s.Spec.Sections[0]
		fills := sec.Fill.End || sec.Fill.Every > 0
		if fills != st.fills || !sec.NoCrashes != st.crashes {
			t.Errorf("%q: fills %v crashes %v, want %v %v", st.say, fills, !sec.NoCrashes, st.fills, st.crashes)
		}
	}
}
