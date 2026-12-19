package session

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Noodle-face/drumbrain/internal/llm"
	"github.com/Noodle-face/drumbrain/internal/riff"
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
	r, err := s.Say(context.Background(), "give me a breakdown")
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
