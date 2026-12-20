package session

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Noodle-face/drumbrain/internal/reference"
)

// In the desktop GUI a song is downloaded whole (no ffmpeg), handed to the
// browser to decode, and the analysed part comes back through ListenTo.
func TestSongIsDecodedByTheBrowser(t *testing.T) {
	s, err := New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	s.BrowserDecode = true
	var asked string
	s.Download = func(ctx context.Context, source string) ([]byte, string, error) {
		asked = source
		return []byte("opus bytes"), "Ghost - Square Hammer", nil
	}
	r, err := s.Say(context.Background(), "pull in Ghost - Square Hammer 0:30 to 0:50")
	if err != nil {
		t.Fatal(err)
	}
	if r.Listen == nil || r.Listen.Start != 30 || r.Listen.End != 50 || !strings.Contains(asked, "Square Hammer") {
		t.Fatalf("expected a listen job for 0:30-0:50, got %+v (asked %q)", r, asked)
	}
	if b, ok := s.Fetched(r.Listen.ID); !ok || string(b) != "opus bytes" {
		t.Fatal("downloaded audio not available to the browser")
	}
	takes := len(s.Takes)
	res := &reference.Result{Tempo: 130, Description: "Sounds like a rock beat.",
		Matches: []reference.Match{{StyleID: "rock", Tempo: 130}, {StyleID: "punk", Tempo: 130}},
		Changes: json.RawMessage(`{"tempo":130,"sections":[{"name":"main","style":"rock"}]}`)}
	rep := s.ListenTo(r.Listen.ID, res)
	if rep.Take == nil || len(s.Takes) != takes+1 || s.Spec.Tempo != 130 {
		t.Errorf("the reference should make a new take at 130 BPM: %+v", rep)
	}
	if !strings.Contains(rep.Text, "Square Hammer") {
		t.Errorf("reply should say which song it listened to: %q", rep.Text)
	}
	if _, ok := s.Fetched(r.Listen.ID); ok {
		t.Error("the song's audio should be forgotten after listening")
	}
}
