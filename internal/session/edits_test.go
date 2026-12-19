package session

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Noodle-face/drumbrain/internal/audio"
	"github.com/Noodle-face/drumbrain/internal/groove"
	"github.com/Noodle-face/drumbrain/internal/kit"
	"github.com/Noodle-face/drumbrain/internal/riff"
)

func hitAt(t *Take, tick int, v kit.Voice) *groove.Hit {
	for i, h := range t.Result.Hits {
		if h.Voice == v && h.Tick > tick-groove.PPQ/8 && h.Tick < tick+groove.PPQ/8 {
			return &t.Result.Hits[i]
		}
	}
	return nil
}

func TestGridEdits(t *testing.T) {
	s, _ := New(t.TempDir(), nil)
	first, err := s.Current() // rock beat: kick on 1 and 3, snare on 2 and 4
	if err != nil {
		t.Fatal(err)
	}
	bar := first.Result.BarTicks
	// Add a kick on the "and" of 4 in bar 2.
	r, err := s.EditHit(1, 3*groove.PPQ+groove.PPQ/2, "kick", false, "toggle")
	if err != nil {
		t.Fatal(err)
	}
	h := hitAt(r.Take, bar+3*groove.PPQ+groove.PPQ/2, kit.Kick)
	if h == nil || !h.Edit || r.Take.ID != first.ID {
		t.Fatalf("added kick %+v take %d", h, r.Take.ID)
	}
	// Remove the snare on 2 in bar 1: the same take is updated, not a new one.
	if hitAt(r.Take, groove.PPQ, kit.Snare) == nil {
		t.Fatal("expected a snare on 2")
	}
	r2, _ := s.EditHit(0, groove.PPQ, "snare", true, "toggle")
	if r2.Take.ID != r.Take.ID || hitAt(r2.Take, groove.PPQ, kit.Snare) != nil {
		t.Fatalf("snare not removed in place (take %d)", r2.Take.ID)
	}
	// Clicking the removed snare again brings it back (the edit is undone).
	r3, _ := s.EditHit(0, groove.PPQ, "snare", false, "toggle")
	if hitAt(r3.Take, groove.PPQ, kit.Snare) == nil || len(s.Spec.Sections[0].Edits) != 1 {
		t.Fatalf("snare not restored; edits %v", s.Spec.Sections[0].Edits)
	}
	// Edits survive a tempo change from the chat.
	if _, err := s.ApplyChanges([]byte(`{"tempo":150}`), ""); err != nil {
		t.Fatal(err)
	}
	if hitAt(s.current(), bar+3*groove.PPQ+groove.PPQ/2, kit.Kick) == nil {
		t.Fatal("edit lost after a tempo change")
	}
	// Clearing removes them.
	if _, err := s.ClearEdits(); err != nil {
		t.Fatal(err)
	}
	if hitAt(s.current(), bar+3*groove.PPQ+groove.PPQ/2, kit.Kick) != nil {
		t.Fatal("edit still there after clearing")
	}
	// Undo goes back to before the clearing (Clear is a real step, so it made a take).
	if _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	if hitAt(s.current(), bar+3*groove.PPQ+groove.PPQ/2, kit.Kick) == nil {
		t.Fatal("undo did not bring the edit back")
	}
}

func TestShiftRiff(t *testing.T) {
	s, _ := New(t.TempDir(), nil)
	if _, err := s.ShiftRiff(0.5); err == nil {
		t.Fatal("shifting without a riff should fail")
	}
	r := &riff.Riff{Tempo: 120, Subdivision: "16th"}
	for i := 0; i <= 16; i++ {
		r.BeatTimes = append(r.BeatTimes, float64(i)*0.5)
	}
	r.Attacks = []riff.Event{{Time: 0.25, Strength: 1}}
	for i := 1; i < 16; i++ {
		r.Attacks = append(r.Attacks, riff.Event{Time: float64(i) * 0.5, Strength: 1, Low: true})
	}
	audio.PlaceAttacks(r, r.Attacks, 4)
	if _, err := s.LoadRiff(r); err != nil {
		t.Fatal(err)
	}
	rep, err := s.ShiftRiff(1)
	if err != nil {
		t.Fatal(err)
	}
	if s.Riff.Events[0].Beat != 0 || rep.Take == nil || !strings.Contains(rep.Text, "1 beat later") {
		t.Fatalf("first event %+v reply %q", s.Riff.Events[0], rep.Text)
	}
}

func TestPartRiff(t *testing.T) {
	s, _ := New(t.TempDir(), nil)
	if _, err := s.ApplyChanges([]byte(`{"sections":[{"name":"verse","bars":4},{"name":"chorus","bars":4}]}`), ""); err != nil {
		t.Fatal(err)
	}
	// A one-bar chorus riff: chugs on 1, the "and" of 1 and 3.
	r := &riff.Riff{Tempo: 120, Beats: 4, Subdivision: "16th", Events: []riff.Event{
		{Beat: 0, Strength: 1, Low: true}, {Beat: 0.5, Strength: 1, Low: true}, {Beat: 2, Strength: 1, Low: true}}}
	rep, err := s.LoadPartRiff("Chorus", r)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Spec.Sections) != 2 || rep.Suggestions[0].Changes == nil {
		t.Fatalf("sections %d, chips %+v", len(s.Spec.Sections), rep.Suggestions)
	}
	if _, err := s.ApplyChanges(rep.Suggestions[0].Changes, ""); err != nil {
		t.Fatal(err)
	}
	// Chorus starts at bar 4: its kicks are the riff's, in every chorus bar.
	bar := s.current().Result.BarTicks
	for b := 4; b < 7; b++ { // bar 8 ends with a fill
		for _, beat := range []float64{0, 0.5, 2} {
			if hitAt(s.current(), b*bar+int(beat*float64(groove.PPQ)), kit.Kick) == nil {
				t.Fatalf("no kick at bar %d beat %v", b+1, beat+1)
			}
		}
	}
	// A new part named in the upload is added.
	if _, err := s.LoadPartRiff("bridge", r); err != nil || len(s.Spec.Sections) != 3 || s.Spec.Sections[2].Bars != 1 {
		t.Fatalf("bridge not added: %v %+v", err, s.Spec.Sections)
	}
}

func TestApplyInPlace(t *testing.T) {
	s, _ := New(t.TempDir(), nil)
	first, _ := s.Current()
	hist := len(s.History)
	for _, bpm := range []int{121, 125, 130} {
		if _, err := s.ApplyInPlace([]byte(fmt.Sprintf(`{"tempo":%d}`, bpm))); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.Takes) != 1 || s.current().ID != first.ID || s.Spec.Tempo != 130 || len(s.History) != hist {
		t.Fatalf("takes %d id %d tempo %v history %d", len(s.Takes), s.current().ID, s.Spec.Tempo, len(s.History))
	}
	if s.current().Result.Spec.Tempo != 130 || !strings.Contains(s.current().Summary, "130 BPM") {
		t.Fatalf("take not rewritten: %s", s.current().Summary)
	}
}
