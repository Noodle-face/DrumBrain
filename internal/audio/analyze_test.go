package audio

import (
	"bytes"
	"math"
	"math/rand"
	"testing"
)

// synthRiff renders a palm-muted-ish guitar riff: a distorted low saw burst per
// note. pattern is one bar of 16ths (or triplets if steps=3) repeated; drift
// makes the player speed up and slow down by up to drift (fraction) over the take.
func synthRiff(bpm float64, pattern string, steps int, bars int, drift float64, lead float64) *Clip {
	const sr = 44100
	rng := rand.New(rand.NewSource(3))
	beatsPerBar := len(pattern) / steps
	totalBeats := bars * beatsPerBar
	// time of each beat with drift
	times := make([]float64, totalBeats+1)
	t := lead
	for b := 0; b <= totalBeats; b++ {
		times[b] = t
		local := bpm * (1 + drift*math.Sin(2*math.Pi*float64(b)/float64(totalBeats)))
		t += 60 / local
	}
	n := int((t + 1) * sr)
	out := make([]float32, n)
	for bar := 0; bar < bars; bar++ {
		for i, c := range pattern {
			if c == '.' {
				continue
			}
			beat := bar*beatsPerBar + i/steps
			frac := float64(i%steps) / float64(steps)
			start := times[beat] + frac*(times[beat+1]-times[beat])
			start += rng.NormFloat64() * 0.004
			freq := 82.4 // low E
			amp := 0.8
			if c == 'h' { // higher, brighter note
				freq = 196
				amp = 0.5
			}
			dur := 0.12
			s0 := int(start * sr)
			for k := 0; k < int(dur*sr) && s0+k < n; k++ {
				tt := float64(k) / sr
				saw := 2*math.Mod(tt*freq, 1) - 1
				v := math.Tanh(4*saw) * amp * math.Exp(-tt*18)
				v += 0.15 * rng.NormFloat64() * math.Exp(-tt*120)
				out[s0+k] += float32(v)
			}
		}
	}
	return &Clip{Samples: out, SampleRate: sr}
}

func TestTempoWithDrift(t *testing.T) {
	cases := []struct {
		bpm     float64
		pattern string
		steps   int
	}{
		{150, "x.xxx.xxx.xxx.xx", 4}, // gallop
		{120, "x..x..x.x.x.x...", 4},
		{100, "x.xx.xx.xx.x", 3}, // shuffle
	}
	for _, c := range cases {
		clip := synthRiff(c.bpm, c.pattern, c.steps, 8, 0.03, 0.4)
		r, err := AnalyzeRiff(clip, Options{})
		if err != nil {
			t.Fatal(err)
		}
		ok := math.Abs(r.Tempo-c.bpm) < 0.04*c.bpm
		for _, a := range r.TempoAlt {
			_ = a
		}
		if !ok {
			t.Errorf("%v BPM riff: detected %.1f (alts %v, conf %.2f)", c.bpm, r.Tempo, r.TempoAlt, r.Confidence)
			continue
		}
		if r.Stability < 1 {
			t.Errorf("%v BPM riff: expected some measured drift, got %.2f", c.bpm, r.Stability)
		}
		want := "16th"
		if c.steps == 3 {
			want = "triplet"
		}
		if r.Subdivision != want {
			t.Errorf("%v BPM riff: subdivision %s, want %s", c.bpm, r.Subdivision, want)
		}
		t.Logf("%v BPM: got %.1f ±%.1f conf %.2f, %d events, bar1 %s", c.bpm, r.Tempo, r.Stability, r.Confidence, len(r.Events), r.GridString(0, 4))
	}
}

func TestGallopGrid(t *testing.T) {
	clip := synthRiff(140, "x.xxx.xxx.xxx.xx", 4, 6, 0.02, 0.25)
	r, err := AnalyzeRiff(clip, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(r.Tempo-140) > 5 {
		t.Fatalf("tempo %.1f", r.Tempo)
	}
	// Bars 2-5 should read as gallops (bar 1 may lose its first note to the downbeat guess).
	matches := 0
	for b := 1; b < 5; b++ {
		g := r.GridString(b, 4)
		clean := ""
		for _, ch := range g {
			switch ch {
			case ' ':
			case '.':
				clean += "."
			default:
				clean += "x"
			}
		}
		if clean == "x.xxx.xxx.xxx.xx" {
			matches++
		} else {
			t.Logf("bar %d: %s", b+1, g)
		}
	}
	if matches < 3 {
		t.Fatalf("only %d of 4 bars read as a gallop", matches)
	}
	if r.Feature.GallopScore < 0.6 {
		t.Fatalf("gallop score %.2f", r.Feature.GallopScore)
	}
	if r.Beats < 23 || r.Beats > 25 {
		t.Fatalf("riff length %.0f beats, want 24", r.Beats)
	}
}

func TestTempoHint(t *testing.T) {
	clip := synthRiff(200, "xxxxxxxxxxxxxxxx", 4, 6, 0.01, 0.2)
	r, err := AnalyzeRiff(clip, Options{TempoHint: 200})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(r.Tempo-200) > 6 {
		t.Fatalf("with a 200 BPM hint got %.1f", r.Tempo)
	}
}

func TestWAVRoundTrip(t *testing.T) {
	in := []float32{0, 0.5, -0.5, 0.25}
	var b bytes.Buffer
	if err := EncodeWAV(&b, in, 22050); err != nil {
		t.Fatal(err)
	}
	c, err := DecodeWAV(&b)
	if err != nil {
		t.Fatal(err)
	}
	if c.SampleRate != 22050 || len(c.Samples) != 4 || math.Abs(float64(c.Samples[1])-0.5) > 1e-3 {
		t.Fatalf("round trip mismatch: %+v", c)
	}
}
