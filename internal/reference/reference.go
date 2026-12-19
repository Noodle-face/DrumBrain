// Package reference turns "make it feel like this part of that song" into a
// starting point from DrumBrain's own style library. It compares averaged
// kick/snare/cymbal placement against the library and borrows only the feel
// (style, tempo, density); it never transcribes or reproduces the song's part.
package reference

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/Noodle-face/drumbrain/internal/audio"
	"github.com/Noodle-face/drumbrain/internal/groove"
	"github.com/Noodle-face/drumbrain/internal/kit"
)

// Match is one candidate style.
type Match struct {
	StyleID string  `json:"style"`
	Name    string  `json:"name"`
	Score   float64 `json:"score"` // 0..1
	Tempo   float64 `json:"tempo"` // the reference tempo, at the octave this style is usually counted
}

// Result is what the reference analysis concludes.
type Result struct {
	Start       float64         `json:"start"`
	End         float64         `json:"end"`
	Tempo       float64         `json:"tempo"`
	Feel        string          `json:"feel"` // straight or triplet
	HalfTime    bool            `json:"half_time"`
	DoubleBass  bool            `json:"double_bass"`
	CymbalRate  string          `json:"cymbal_rate"`
	Busy        float64         `json:"busy"` // 0..1
	Matches     []Match         `json:"matches"`
	Description string          `json:"description"` // plain English
	Changes     json.RawMessage `json:"changes"`     // a spec patch that sets this feel up
}

type template struct {
	k, s, c    [16]float64
	k3, s3, c3 [12]float64
	triplet    bool
}

var cymbals = map[kit.Voice]bool{kit.HiHat: true, kit.OpenHiHat: true, kit.Ride: true, kit.RideBell: true,
	kit.Crash: true, kit.China: true, kit.Cowbell: true, kit.Tambourine: true}

func fold(pat string, steps int, beats int) []float64 {
	c := []byte(strings.NewReplacer(" ", "", "|", "").Replace(pat))
	out := make([]float64, steps)
	if len(c) == 0 {
		return out
	}
	// first bar only
	perBar := len(c)
	if beats > 0 {
		perBar = len(c) * 4 / beats
		if perBar > len(c) {
			perBar = len(c)
		}
	}
	for i := 0; i < perBar; i++ {
		v := 0.0
		switch c[i] {
		case 'X':
			v = 1
		case 'x':
			v = 0.85
		case 'o':
			v = 0.6
		case 'g':
			v = 0.25
		}
		slot := i * steps / perBar
		out[slot] = math.Max(out[slot], v)
	}
	return out
}

func buildTemplate(st groove.Style) template {
	var t template
	t.triplet = st.Triplet
	beats := st.PatBeats * st.Bars
	for v, p := range st.Layers {
		f16 := fold(p, 16, beats)
		f12 := fold(p, 12, beats)
		for i := 0; i < 16; i++ {
			switch {
			case v == kit.Kick:
				t.k[i] = math.Max(t.k[i], f16[i])
			case v == kit.Snare || v == kit.SideStick || v == kit.Clap:
				t.s[i] = math.Max(t.s[i], f16[i])
			case v == kit.Ghost:
				t.s[i] = math.Max(t.s[i], f16[i]*0.5)
			case cymbals[v]:
				t.c[i] = math.Max(t.c[i], f16[i])
			}
		}
		for i := 0; i < 12; i++ {
			switch {
			case v == kit.Kick:
				t.k3[i] = math.Max(t.k3[i], f12[i])
			case v == kit.Snare || v == kit.SideStick || v == kit.Clap:
				t.s3[i] = math.Max(t.s3[i], f12[i])
			case cymbals[v]:
				t.c3[i] = math.Max(t.c3[i], f12[i])
			}
		}
	}
	return t
}

func cos(a, b []float64) float64 {
	var ab, aa, bb float64
	for i := range a {
		ab += a[i] * b[i]
		aa += a[i] * a[i]
		bb += b[i] * b[i]
	}
	if aa == 0 || bb == 0 {
		return 0
	}
	return ab / math.Sqrt(aa*bb)
}

// Analyze measures the drums between start and end and picks library styles.
func Analyze(c *audio.Clip, start, end, tempoHint float64) (*Result, error) {
	ps, err := audio.AnalyzeDrums(c, start, end, tempoHint)
	if err != nil {
		return nil, err
	}
	return pick(ps), nil
}

// AnalyzeSection measures a whole clip that was cut from a song starting at
// offset seconds (e.g. a section downloaded from a link), so the times in
// the description refer to the song, not the clip.
func AnalyzeSection(c *audio.Clip, offset, tempoHint float64) (*Result, error) {
	ps, err := audio.AnalyzeDrums(c, 0, c.Duration(), tempoHint)
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		p.Start += offset
		p.End += offset
	}
	return pick(ps), nil
}

func pick(ps []*audio.DrumProfile) *Result {
	var best *Result
	for _, p := range ps {
		r := FromProfile(p)
		// The beat as tracked comes first; other countings need a clear win.
		if p.AltGrid {
			r.Matches[0].Score *= 0.93
		}
		if best == nil || r.Matches[0].Score > best.Matches[0].Score {
			best = r
		}
	}
	return best
}

// FromProfile matches an existing profile (exported for tests).
func FromProfile(p *audio.DrumProfile) *Result {
	r := &Result{Start: p.Start, End: p.End, Tempo: p.Tempo, Feel: "straight"}
	if p.Triplet > 0.62 {
		r.Feel = "triplet"
	}
	k, s, cy := p.Kick[:], p.Snare[:], p.Cymbal[:]
	// Half time: snare on 3 clearly louder than on 2 and 4.
	r.HalfTime = s[8] > 0.6 && s[8] > 1.5*math.Max(s[4], s[12])
	// Double bass: kick strong on (almost) every 16th.
	strong := 0
	for _, v := range k {
		if v > 0.45 {
			strong++
		}
	}
	r.DoubleBass = strong >= 13
	q, e, sx := 0.0, 0.0, 0.0
	for i := 0; i < 16; i++ {
		switch {
		case i%4 == 0:
			q += cy[i]
		case i%2 == 0:
			e += cy[i]
		default:
			sx += cy[i]
		}
	}
	switch {
	case sx > 0.6*q && sx > 1:
		r.CymbalRate = "16th"
	case e > 0.5*q:
		r.CymbalRate = "8th"
	default:
		r.CymbalRate = "quarter"
	}
	busyN := 0
	for i := range k {
		if k[i] > 0.5 {
			busyN++
		}
	}
	r.Busy = float64(busyN) / 16

	for _, st := range groove.Styles() {
		if st.Meter != "" {
			continue // the reference grid assumes 4/4
		}
		t := buildTemplate(st)
		var score float64
		if t.triplet {
			score = 0.4*cos(p.Kick12[:], t.k3[:]) + 0.45*cos(p.Snare12[:], t.s3[:]) + 0.15*cos(p.Cymbal12[:], t.c3[:])
			if r.Feel != "triplet" {
				score *= 0.75
			}
		} else {
			score = 0.4*cos(k, t.k[:]) + 0.45*cos(s, t.s[:]) + 0.15*cos(cy, t.c[:])
			if r.Feel == "triplet" {
				score *= 0.75
			}
		}
		// Cosine similarity flatters flat templates: any busy-ish kick looks
		// "like" nonstop double bass. Compare how busy the kick is, too.
		if !t.triplet && DensK > 0 {
			dens := 0
			for _, v := range t.k {
				if v > 0.5 {
					dens++
				}
			}
			score *= math.Exp(-DensK * math.Abs(float64(dens)/16-r.Busy))
		}
		// Tempo plausibility for this way of counting the beat.
		tempo := p.Tempo
		dist := 0.0
		if tempo < float64(st.Tempo[0]) {
			dist = float64(st.Tempo[0]) - tempo
		} else if tempo > float64(st.Tempo[1]) {
			dist = tempo - float64(st.Tempo[1])
		}
		score *= math.Exp(-dist / 30)
		r.Matches = append(r.Matches, Match{StyleID: st.ID, Name: st.Name, Score: score, Tempo: math.Round(tempo)})
	}
	sort.Slice(r.Matches, func(i, j int) bool { return r.Matches[i].Score > r.Matches[j].Score })
	if len(r.Matches) > 3 {
		r.Matches = r.Matches[:3]
	}
	best := r.Matches[0]

	// Spec changes: only general settings, never the measured pattern itself.
	sec := map[string]any{"name": "main", "style": best.StyleID, "intensity": math.Round((0.55+0.4*p.Loudness)*100) / 100}
	st, _ := groove.Lookup(best.StyleID)
	if r.DoubleBass && st != nil && !st.DoubleBass {
		sec["kick"] = "16ths"
	}
	if r.HalfTime && st != nil && !strings.Contains(strings.Join(st.Tags, " "), "half") && st.Layers[kit.Snare] != "" &&
		groovesSnareOn24(st) {
		sec["snare"] = "halftime"
	}
	changes := map[string]any{"tempo": best.Tempo, "sections": []any{sec}}
	r.Changes, _ = json.Marshal(changes)

	var parts []string
	parts = append(parts, fmt.Sprintf("around %.0f BPM", best.Tempo))
	if r.Feel == "triplet" {
		parts = append(parts, "a triplet/shuffle feel")
	}
	if r.HalfTime {
		parts = append(parts, "a half-time snare on beat 3")
	} else if s[4] > 0.5 && s[12] > 0.5 {
		parts = append(parts, "the snare on 2 and 4")
	}
	if r.DoubleBass {
		parts = append(parts, "nonstop double bass")
	} else if r.Busy > 0.5 {
		parts = append(parts, "a busy kick")
	}
	parts = append(parts, "cymbals on "+map[string]string{"quarter": "quarter notes", "8th": "8th notes", "16th": "16th notes"}[r.CymbalRate])
	alt := ""
	if len(r.Matches) > 1 {
		alt = fmt.Sprintf(" Close alternatives: %s", r.Matches[1].Name)
		if len(r.Matches) > 2 {
			alt += " or " + r.Matches[2].Name
		}
		alt += "."
	}
	r.Description = fmt.Sprintf("From %s to %s the drums feel like %s, with %s. I'll start from my %s groove at that tempo (borrowing the feel, not the part).%s",
		clock(p.Start), clock(p.End), article(best.Name), strings.Join(parts, ", "), best.Name, alt)
	if best.Score < 0.75 {
		// Intros, quiet parts and busy mixes: say the guess is shaky.
		r.Description += " I'm not very sure about this one: the drums in that part are hard to pick out (intros often have few or no drums). A part where the whole band plays, like a chorus, usually works better."
	}
	return r
}

func groovesSnareOn24(st *groove.Style) bool {
	f := fold(st.Layers[kit.Snare], 16, st.PatBeats*st.Bars)
	return f[4] > 0 || f[12] > 0
}

func article(name string) string {
	l := strings.ToLower(name)
	if strings.IndexAny(l[:1], "aeiou") == 0 {
		return "an " + l
	}
	return "a " + l
}

func clock(s float64) string {
	m := int(s) / 60
	return fmt.Sprintf("%d:%04.1f", m, s-float64(m*60))
}

// ParseClock reads "1:32", "92", "1:32.5" or "01:02:03" into seconds.
func ParseClock(s string) (float64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty time")
	}
	parts := strings.Split(s, ":")
	total := 0.0
	for _, p := range parts {
		var v float64
		if _, err := fmt.Sscanf(p, "%g", &v); err != nil || v < 0 {
			return 0, fmt.Errorf("can't read the time %q (use m:ss)", s)
		}
		total = total*60 + v
	}
	return total, nil
}

var DensK = 0.3
