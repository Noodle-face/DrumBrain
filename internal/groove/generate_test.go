package groove

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/Noodle-face/drumbrain/internal/kit"
	"github.com/Noodle-face/drumbrain/internal/midi"
	"github.com/Noodle-face/drumbrain/internal/riff"
	"github.com/Noodle-face/drumbrain/internal/spec"
)

func TestStylePatternsAreWellFormed(t *testing.T) {
	for _, st := range Styles() {
		total := st.PatBeats * st.Bars
		for v, p := range st.Layers {
			c := cleanPattern(p)
			if len(c) == 0 || len(c)%total != 0 {
				t.Errorf("%s/%s: length %d not divisible by %d beats", st.ID, v, len(c), total)
				continue
			}
			spq := len(c) / total
			if PPQ%spq != 0 {
				t.Errorf("%s/%s: %d steps per beat does not divide PPQ", st.ID, v, spq)
			}
			if !kit.Valid(v) {
				t.Errorf("%s: unknown voice %s", st.ID, v)
			}
			for _, ch := range c {
				if ch != '.' && charVel(ch) == 0 {
					t.Errorf("%s/%s: bad character %q", st.ID, v, ch)
				}
			}
		}
		if _, ok := st.Layers[st.TimeVoice]; !ok {
			t.Errorf("%s: time voice %s has no layer", st.ID, st.TimeVoice)
		}
		if st.Description == "" || st.Tempo[0] >= st.Tempo[1] {
			t.Errorf("%s: missing description or bad tempo range", st.ID)
		}
	}
}

func TestEveryStyleGeneratesValidMIDI(t *testing.T) {
	for _, st := range Styles() {
		sp := spec.Default()
		sp.Tempo = float64(st.Tempo[0]+st.Tempo[1]) / 2
		if st.Meter != "" {
			sp.TimeSignature = st.Meter
		}
		sp.Sections = []spec.Section{spec.DefaultSection("a", st.ID, 4)}
		sp.Sections[0].Fill.Every = 2
		res, err := Generate(sp, nil)
		if err != nil {
			t.Fatalf("%s: %v", st.ID, err)
		}
		if len(res.Hits) < 8 {
			t.Errorf("%s: only %d hits", st.ID, len(res.Hits))
		}
		b, err := res.Song.Bytes()
		if err != nil {
			t.Fatalf("%s: %v", st.ID, err)
		}
		p, err := midi.Read(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("%s: read back: %v", st.ID, err)
		}
		if len(p.Notes) != len(res.Song.Notes) {
			t.Errorf("%s: wrote %d notes, read %d", st.ID, len(res.Song.Notes), len(p.Notes))
		}
		for _, h := range res.Hits {
			if h.Tick < 0 || h.Tick >= res.Bars*res.BarTicks+PPQ {
				t.Errorf("%s: hit outside song at tick %d", st.ID, h.Tick)
			}
		}
	}
}

func TestBombBlastHasDoubleBass(t *testing.T) {
	sp := spec.Default()
	sp.Tempo = 160
	sp.Humanize = spec.Humanize{}
	sp.Sections = []spec.Section{spec.DefaultSection("a", "blast_bomb", 4)}
	sp.Sections[0].Fill = spec.Fill{}
	res, err := Generate(sp, nil)
	if err != nil {
		t.Fatal(err)
	}
	kicks := 0
	for _, h := range res.Hits {
		if h.Voice == kit.Kick {
			kicks++
		}
	}
	if kicks != 4*16 {
		t.Fatalf("expected 64 kicks (16 per bar), got %d", kicks)
	}
}

func TestDeterministic(t *testing.T) {
	sp := spec.Default()
	sp.Sections[0].Ghosts = 0.6
	a, _ := Generate(sp, nil)
	b, _ := Generate(sp, nil)
	ja, _ := json.Marshal(a.Hits)
	jb, _ := json.Marshal(b.Hits)
	if !bytes.Equal(ja, jb) {
		t.Fatal("same seed gave different results")
	}
}

func TestFollowRiffAndTempoMap(t *testing.T) {
	rf := &riff.Riff{Tempo: 120, Beats: 8, Subdivision: "16th"}
	for i := 0; i < 12; i++ {
		rf.BeatTimes = append(rf.BeatTimes, 0.5+float64(i)*0.5)
	}
	rf.Events = []riff.Event{{Beat: 0, Strength: 1, Low: true}, {Beat: 0.75, Strength: 0.8, Low: true}, {Beat: 2.5, Strength: 0.9, Low: true}, {Beat: 3, Strength: 0.2}}
	sp := spec.Default()
	sp.Humanize = spec.Humanize{}
	sp.TempoMap = "follow_riff"
	sp.Sections = []spec.Section{spec.DefaultSection("a", "breakdown", 2)}
	sp.Sections[0].Fill = spec.Fill{}
	res, err := Generate(sp, rf)
	if err != nil {
		t.Fatal(err)
	}
	if res.LeadInBars != 1 {
		t.Fatalf("expected a lead-in bar for a riff starting at 0.5s")
	}
	var kicks []int
	for _, h := range res.Hits {
		if h.Voice == kit.Kick && h.Bar == 1 {
			kicks = append(kicks, h.Tick-res.BarTicks)
		}
	}
	want := []int{0, 360, 1200}
	if len(kicks) != len(want) {
		t.Fatalf("kicks %v, want %v", kicks, want)
	}
	for i := range want {
		if kicks[i] != want[i] {
			t.Fatalf("kicks %v, want %v", kicks, want)
		}
	}
	// The first downbeat of the drums should land at the riff's first beat (0.5 s).
	if s := res.Seconds(res.BarTicks); s < 0.49 || s > 0.51 {
		t.Fatalf("drums start at %.3fs, want 0.5s", s)
	}
}

func TestCustomPatternWins(t *testing.T) {
	sp := spec.Default()
	sp.Humanize = spec.Humanize{}
	sec := spec.DefaultSection("a", "rock", 1)
	sec.Fill = spec.Fill{}
	sec.Patterns = map[string]string{"kick": "x..x..x."}
	sp.Sections = []spec.Section{sec}
	res, _ := Generate(sp, nil)
	var ticks []int
	for _, h := range res.Hits {
		if h.Voice == kit.Kick {
			ticks = append(ticks, h.Tick)
		}
	}
	want := []int{0, 720, 1440}
	if len(ticks) != 3 || ticks[0] != want[0] || ticks[1] != want[1] || ticks[2] != want[2] {
		t.Fatalf("kicks at %v, want %v", ticks, want)
	}
}

func TestMatch(t *testing.T) {
	cases := map[string]string{
		"give me a bomb blast":             "blast_bomb",
		"something like a reggae one drop": "one_drop",
		"country train beat please":        "train_beat",
		"a heavy breakdown":                "breakdown",
		"boom bap hip hop":                 "boom_bap",
	}
	for in, want := range cases {
		if s := Match(in); s == nil || s.ID != want {
			got := "nil"
			if s != nil {
				got = s.ID
			}
			t.Errorf("Match(%q) = %s, want %s", in, got, want)
		}
	}
}
