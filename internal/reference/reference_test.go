package reference

import (
	"math"
	"math/rand"
	"testing"

	"github.com/Noodle-face/drumbrain/internal/audio"
	"github.com/Noodle-face/drumbrain/internal/groove"
	"github.com/Noodle-face/drumbrain/internal/preview"
	"github.com/Noodle-face/drumbrain/internal/spec"
)

// fakeSong renders a library groove plus a droning "guitar" so the analyser
// has to dig the drums out of a mix.
func fakeSong(t *testing.T, style string, bpm float64) *audio.Clip {
	t.Helper()
	sp := spec.Default()
	sp.Tempo = bpm
	sec := spec.DefaultSection("a", style, 12)
	sec.Fill = spec.Fill{}
	// Groove only: phrase crashes make some grooves (skank) read as other
	// tempos; see the reference note in CLAUDE.md.
	sec.CrashEvery = 0
	sp.Sections = []spec.Section{sec}
	res, err := groove.Generate(sp, nil)
	if err != nil {
		t.Fatal(err)
	}
	var hits []preview.Hit
	for _, h := range res.Hits {
		hits = append(hits, preview.Hit{Time: res.Seconds(h.Tick) + 0.5, Voice: h.Voice, Vel: h.Vel})
	}
	const sr = 22050
	length := res.Seconds(res.Bars*res.BarTicks) + 1
	mix := preview.Render(hits, length, sr)
	rng := rand.New(rand.NewSource(5))
	for i := range mix {
		tt := float64(i) / sr
		g := 0.12 * math.Tanh(3*math.Sin(2*math.Pi*110*tt)+0.5*rng.NormFloat64())
		mix[i] = mix[i]*0.8 + float32(g)
	}
	return &audio.Clip{Samples: mix, SampleRate: sr}
}

func TestReferenceMatchesFeel(t *testing.T) {
	cases := []struct {
		style string
		bpm   float64
	}{
		{"rock", 120},
		{"blast_bomb", 170},
		{"halftime", 90},
		{"shuffle", 110},
		{"four_on_floor", 124},
		{"skank", 180},
		{"dnb", 172},
	}
	hits := 0
	for _, c := range cases {
		clip := fakeSong(t, c.style, c.bpm)
		r, err := Analyze(clip, 2, 14, 0)
		if err != nil {
			t.Fatalf("%s: %v", c.style, err)
		}
		found := false
		var names []string
		for _, m := range r.Matches {
			names = append(names, m.StyleID)
			if m.StyleID == c.style {
				found = true
			}
		}
		if found {
			hits++
		}
		t.Logf("%-14s %3.0f BPM -> tempo %.0f matches %v | %s", c.style, c.bpm, r.Tempo, names, r.Description)
		if math.Abs(r.Tempo-c.bpm) > 0.06*c.bpm && math.Abs(r.Tempo*2-c.bpm) > 0.06*c.bpm && math.Abs(r.Tempo/2-c.bpm) > 0.06*c.bpm {
			t.Errorf("%s: tempo %.1f far from %.0f", c.style, r.Tempo, c.bpm)
		}
	}
	if hits < len(cases)-1 {
		t.Errorf("the right style was in the top 3 for only %d of %d references", hits, len(cases))
	}
}

func TestParseClock(t *testing.T) {
	for in, want := range map[string]float64{"1:32": 92, "92": 92, "0:05.5": 5.5, "1:00:00": 3600} {
		got, err := ParseClock(in)
		if err != nil || got != want {
			t.Errorf("ParseClock(%q) = %v, %v", in, got, err)
		}
	}
}
