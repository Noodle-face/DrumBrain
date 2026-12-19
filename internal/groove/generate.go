// Package groove turns a spec (and optionally an analysed riff) into drum hits.
package groove

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"

	"github.com/Noodle-face/drumbrain/internal/kit"
	"github.com/Noodle-face/drumbrain/internal/midi"
	"github.com/Noodle-face/drumbrain/internal/riff"
	"github.com/Noodle-face/drumbrain/internal/spec"
)

// PPQ is the MIDI resolution used everywhere (ticks per quarter note).
const PPQ = 480

const s16 = PPQ / 4

func init() {
	spec.StyleExists = func(id string) bool { _, ok := Lookup(id); return ok }
	spec.StyleClosest = Closest
}

// Hit is one drum stroke.
type Hit struct {
	Tick    int       `json:"tick"`
	Voice   kit.Voice `json:"voice"`
	Vel     int       `json:"vel"`
	Bar     int       `json:"bar"`     // 0-based bar in the song (including any lead-in)
	Section int       `json:"section"` // index into spec.Sections
	Fill    bool      `json:"fill,omitempty"`
	Edit    bool      `json:"edit,omitempty"` // added by the user in the grid
}

// Result is a generated drum part.
type Result struct {
	Spec       spec.Spec `json:"spec"`
	Hits       []Hit     `json:"hits"`
	Song       midi.Song `json:"-"`
	BarTicks   int       `json:"bar_ticks"`
	Bars       int       `json:"bars"` // including lead-in
	LeadInBars int       `json:"lead_in_bars"`
	Num        int       `json:"num"`
	Den        int       `json:"den"`
	Explain    []string  `json:"explain"`
	Warnings   []string  `json:"warnings"`
	riff       *riff.Riff
}

// Seconds returns when a tick plays in the exported MIDI (through its tempo map).
func (r *Result) Seconds(tick int) float64 {
	return midi.TickToSeconds(tick, PPQ, r.Song.Tempos)
}

// RiffSeconds returns when a tick lines up with the loaded riff's own timing,
// following the player's tempo drift. ok is false when no riff is loaded.
func (r *Result) RiffSeconds(tick int) (float64, bool) {
	if r.riff == nil {
		return 0, false
	}
	b := float64(tick-r.LeadInBars*r.BarTicks) / PPQ
	return r.riff.SecondsAtBeat(b), true
}

type gen struct {
	sp       spec.Spec
	rf       *riff.Riff
	parts    map[string]*riff.Riff // riffs loaded for single parts, by lower-case part name
	rng      *rand.Rand
	num, den int
	barTicks int
	hits     []Hit
	warn     []string
	explain  []string
	crashAlt int
}

// Generate builds the drum part. The spec is normalized first.
func Generate(sp spec.Spec, rf *riff.Riff) (*Result, error) {
	return GenerateParts(sp, rf, nil)
}

// GenerateParts is Generate with extra riffs for single parts ("the verse
// riff"), keyed by part name. A part's own riff is what its kick follows,
// looped over the part; the whole-song riff rf still drives the tempo map.
func GenerateParts(sp spec.Spec, rf *riff.Riff, parts map[string]*riff.Riff) (*Result, error) {
	sp = sp.Clone()
	problems := sp.Normalize()
	num, den, err := sp.Meter()
	if err != nil {
		return nil, err
	}
	g := &gen{sp: sp, rf: rf, parts: parts, rng: rand.New(rand.NewSource(sp.Seed)), num: num, den: den,
		barTicks: num * PPQ * 4 / den}
	g.warn = append(g.warn, problems...)
	if rf != nil && len(rf.Events) == 0 {
		g.warn = append(g.warn, "the riff has no detectable notes, so nothing can follow it")
	}

	bar := 0
	for si, sec := range sp.Sections {
		st, _ := Lookup(sec.Style)
		g.section(si, sec, st, bar)
		bar += sec.Bars
	}
	totalBars := bar

	g.applySwing()
	g.humanize()
	hits := applyEdits(dedupe(g.hits), sp.Sections, g.barTicks)

	res := &Result{Spec: sp, BarTicks: g.barTicks, Num: num, Den: den, riff: rf, Warnings: g.warn, Explain: g.explain}

	// Tempo map.
	tempos := []midi.TempoEvent{{Tick: 0, BPM: sp.Tempo}}
	if sp.TempoMap == "follow_riff" {
		if rf == nil || len(rf.BeatTimes) < 2 {
			res.Warnings = append(res.Warnings, "tempo map 'follow_riff' needs a riff; using a steady tempo")
		} else {
			lead, tm := followTempoMap(rf, g.barTicks, totalBars)
			tempos = tm
			if lead {
				res.LeadInBars = 1
				for i := range hits {
					hits[i].Tick += g.barTicks
					hits[i].Bar++
				}
				res.Explain = append(res.Explain, "Bar 1 is an empty count-in so the drums line up with your recording when both start at zero.")
			}
		}
	}
	res.Bars = totalBars + res.LeadInBars
	res.Hits = hits

	m, err := kit.Lookup(sp.DrumMap)
	if err != nil {
		res.Warnings = append(res.Warnings, err.Error()+"; using General MIDI")
		m = kit.GM
	}
	song := midi.Song{Name: "DrumBrain drums", PPQ: PPQ, Num: num, Den: den, Channel: midi.DrumChannel, Tempos: tempos}
	for _, h := range hits {
		key, ok := m.Notes[h.Voice]
		if !ok {
			continue
		}
		dur := PPQ / 8
		switch h.Voice {
		case kit.Crash, kit.Crash2, kit.China, kit.Splash, kit.OpenHiHat, kit.Ride, kit.RideBell:
			dur = PPQ / 2
		}
		song.Notes = append(song.Notes, midi.Note{Tick: h.Tick, Key: key, Vel: uint8(clampVel(h.Vel)), Dur: dur})
	}
	res.Song = song
	return res, nil
}

// followTempoMap builds a tempo map that follows the riff's beat times.
// It reports whether an empty lead-in bar was added to absorb any silence
// before the first downbeat.
func followTempoMap(rf *riff.Riff, barTicks, bars int) (bool, []midi.TempoEvent) {
	var tm []midi.TempoEvent
	t0 := rf.SecondsAtBeat(0)
	lead := t0 > 0.03
	offset := 0
	if lead {
		quarters := float64(barTicks) / PPQ
		tm = append(tm, midi.TempoEvent{Tick: 0, BPM: quarters * 60 / t0})
		offset = barTicks
	}
	maxBeats := int(math.Ceil(rf.Beats))
	last := -1.0
	for k := 0; k <= maxBeats && k*PPQ < bars*barTicks; k++ {
		d := rf.SecondsAtBeat(float64(k+1)) - rf.SecondsAtBeat(float64(k))
		if d <= 0 {
			continue
		}
		bpm := 60 / d
		if math.Abs(bpm-last) < 0.05 {
			continue
		}
		tm = append(tm, midi.TempoEvent{Tick: offset + k*PPQ, BPM: bpm})
		last = bpm
	}
	end := offset + (maxBeats+1)*PPQ
	if end < offset+bars*barTicks {
		tm = append(tm, midi.TempoEvent{Tick: end, BPM: rf.Tempo})
	}
	if len(tm) == 0 || tm[0].Tick != 0 {
		tm = append([]midi.TempoEvent{{Tick: 0, BPM: rf.Tempo}}, tm...)
	}
	return lead, tm
}

// ---------- pattern helpers ----------

func cleanPattern(p string) []byte {
	out := make([]byte, 0, len(p))
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch c {
		case ' ', '|', '\t', '\n':
		case '-', '_':
			out = append(out, '.')
		default:
			out = append(out, c)
		}
	}
	return out
}

// charVel turns a pattern character into a base velocity (0 = rest).
func charVel(c byte) int {
	switch c {
	case 'X', 'A', '!':
		return 122
	case 'x', '1', 'n':
		return 102
	case 'o', 'O':
		return 78
	case 'g', 'G', '(':
		return 40
	}
	return 0
}

func clampVel(v int) int {
	if v < 1 {
		return 1
	}
	if v > 127 {
		return 127
	}
	return v
}

// scaleVel applies section intensity to a base velocity. Ghost notes stay quiet.
func scaleVel(base int, intensity float64, v kit.Voice) int {
	if base <= 45 || v == kit.Ghost {
		return base
	}
	f := 0.72 + 0.3*intensity
	return clampVel(int(math.Round(float64(base) * f)))
}

func (g *gen) add(h Hit) { g.hits = append(g.hits, h) }

// styleLane places one style layer in a bar.
func (g *gen) styleLane(v kit.Voice, pat []byte, st *Style, barInSec, barStart, bar, si int, intensity float64) {
	total := st.PatBeats * st.Bars
	if len(pat) == 0 || len(pat)%total != 0 {
		return
	}
	spq := len(pat) / total // steps per quarter
	stepTicks := PPQ / spq
	perBar := len(pat) / st.Bars
	start := (barInSec % st.Bars) * perBar
	n := g.barTicks / stepTicks
	for i := 0; i < n; i++ {
		c := pat[start+(i%perBar)]
		if bv := charVel(c); bv > 0 {
			g.add(Hit{Tick: barStart + i*stepTicks, Voice: v, Vel: scaleVel(bv, intensity, v), Bar: bar, Section: si})
		}
	}
}

// customLane spreads one bar of a user pattern evenly across the bar.
func (g *gen) customLane(v kit.Voice, pat []byte, barStart, bar, si int, intensity float64) {
	n := len(pat)
	for i, c := range pat {
		if bv := charVel(c); bv > 0 {
			t := barStart + int(math.Round(float64(i)*float64(g.barTicks)/float64(n)))
			g.add(Hit{Tick: t, Voice: v, Vel: scaleVel(bv, intensity, v), Bar: bar, Section: si})
		}
	}
}

// every places a voice every step ticks starting at offset, accenting quarter notes.
func (g *gen) every(v kit.Voice, step, offset, barStart, bar, si int, intensity float64, base int) {
	for t := offset; t < g.barTicks; t += step {
		vel := base
		if t%PPQ == 0 {
			vel = base + 14
		}
		if t == 0 {
			vel = base + 18
		}
		g.add(Hit{Tick: barStart + t, Voice: v, Vel: scaleVel(vel, intensity, v), Bar: bar, Section: si})
	}
}

func (g *gen) barQuarters() float64 { return float64(g.barTicks) / PPQ }

// ---------- section rendering ----------

func (g *gen) section(si int, sec spec.Section, st *Style, firstBar int) {
	if st == nil {
		st, _ = Lookup("rock")
	}
	timeVoice := st.TimeVoice
	if sec.Cymbal != "style" {
		if sec.Cymbal == "none" {
			timeVoice = ""
		} else {
			timeVoice = kit.Voice(sec.Cymbal)
		}
	}
	srf, partRiff := g.rf, false
	if pr := g.parts[strings.ToLower(sec.Name)]; pr != nil && len(pr.Events) > 0 {
		srf, partRiff = pr, true
	}
	followRiff := sec.Kick == "follow_riff" || (sec.Kick == "style" && st.FollowRiff && srf != nil && len(srf.Events) > 0)
	if sec.Kick == "follow_riff" && (srf == nil || len(srf.Events) == 0) {
		g.warn = append(g.warn, fmt.Sprintf("%s: 'follow the riff' needs a riff, so the style's own kick pattern was used", sec.Name))
		followRiff = false
	}
	customs := map[kit.Voice][]byte{}
	for k, p := range sec.Patterns {
		v := kit.Voice(strings.ToLower(k))
		if !kit.Valid(v) {
			g.warn = append(g.warn, fmt.Sprintf("%s: unknown drum %q in patterns", sec.Name, k))
			continue
		}
		customs[v] = cleanPattern(p)
	}
	triplet := st.Triplet

	for b := 0; b < sec.Bars; b++ {
		bar := firstBar + b
		barStart := bar * g.barTicks
		isFill := sec.Fill.Every > 0 && (b+1)%sec.Fill.Every == 0 || (sec.Fill.End && b == sec.Bars-1)
		mark := len(g.hits)

		// Base layers from the style (sorted so a seed always gives the same result).
		for _, v := range sortedVoices(st.Layers) {
			p := st.Layers[v]
			if _, ok := customs[v]; ok {
				continue
			}
			lane := v
			if v == st.TimeVoice {
				if timeVoice == "" {
					continue
				}
				if sec.CymbalRate != "style" {
					continue // regenerated below
				}
				lane = timeVoice
			}
			if v == kit.Kick && (sec.Kick != "style" || followRiff) {
				continue
			}
			if (v == kit.Snare || v == kit.SideStick) && sec.Snare != "style" && v == mainSnare(st) {
				continue
			}
			if v == kit.Ghost && sec.Ghosts == 0 {
				continue
			}
			g.styleLane(lane, cleanPattern(p), st, b, barStart, bar, si, sec.Intensity)
		}
		// Time-keeping cymbal at a new rate.
		if timeVoice != "" && sec.CymbalRate != "style" {
			if _, ok := customs[timeVoice]; !ok {
				g.cymbalRate(timeVoice, sec.CymbalRate, barStart, bar, si, sec.Intensity)
			}
		}
		// Kick.
		if _, ok := customs[kit.Kick]; !ok {
			switch {
			case followRiff:
				src := bar
				if partRiff {
					src = bar - firstBar // a part's riff starts with the part
				}
				g.followRiff(srf, barStart, src, bar, si, sec.Intensity)
			case sec.Kick != "style":
				g.kickMode(sec.Kick, triplet, barStart, bar, si, sec.Intensity)
			}
		}
		// Snare.
		if _, ok := customs[kit.Snare]; !ok && sec.Snare != "style" {
			g.snareMode(sec.Snare, mainSnare(st), barStart, bar, si, sec.Intensity)
		}
		// Extra ghost notes.
		if sec.Ghosts > 0 {
			g.addGhosts(sec.Ghosts, triplet, barStart, bar, si, mark)
		}
		// Exact user patterns win over everything.
		for _, v := range sortedVoices(customs) {
			g.customLane(v, customs[v], barStart, bar, si, sec.Intensity)
		}
		// Crashes.
		accent := st.Accent
		if accent == "" {
			accent = kit.Crash
		}
		crashBar := b == 0 || (sec.CrashEvery > 0 && b%sec.CrashEvery == 0)
		prevFill := b > 0 && (sec.Fill.Every > 0 && b%sec.Fill.Every == 0)
		if (crashBar || prevFill) && !sec.NoCrashes {
			beats := sec.CrashOn
			if len(beats) == 0 || (!crashBar && prevFill) {
				beats = []float64{1}
			}
			for _, cb := range beats {
				t := int(math.Round((cb - 1) * PPQ * 4 / float64(g.den)))
				if t < 0 || t >= g.barTicks {
					continue
				}
				g.crash(accent, timeVoice, barStart+t, bar, si, sec.Intensity)
			}
		}
		// Fill.
		if isFill {
			g.fill(sec, st, triplet, barStart, bar, si, b == sec.Bars-1)
		}
	}
	g.explainSection(si, sec, st, firstBar, followRiff)
}

func sortedVoices[T any](m map[kit.Voice]T) []kit.Voice {
	out := make([]kit.Voice, 0, len(m))
	for v := range m {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func mainSnare(st *Style) kit.Voice {
	if _, ok := st.Layers[kit.Snare]; ok {
		return kit.Snare
	}
	if _, ok := st.Layers[kit.SideStick]; ok {
		return kit.SideStick
	}
	return kit.Snare
}

func (g *gen) cymbalRate(v kit.Voice, rate string, barStart, bar, si int, inten float64) {
	switch rate {
	case "quarter":
		g.every(v, PPQ, 0, barStart, bar, si, inten, 92)
	case "half":
		g.every(v, 2*PPQ, 0, barStart, bar, si, inten, 96)
	case "8th":
		g.every(v, PPQ/2, 0, barStart, bar, si, inten, 86)
	case "16th":
		g.every(v, s16, 0, barStart, bar, si, inten, 78)
	case "triplet":
		g.every(v, PPQ/3, 0, barStart, bar, si, inten, 82)
	case "offbeat":
		g.every(v, PPQ, PPQ/2, barStart, bar, si, inten, 92)
	}
}

func (g *gen) kickMode(mode string, triplet bool, barStart, bar, si int, inten float64) {
	k := kit.Kick
	switch mode {
	case "quarters":
		g.every(k, PPQ, 0, barStart, bar, si, inten, 100)
	case "1_and_3":
		g.every(k, 2*PPQ, 0, barStart, bar, si, inten, 104)
	case "8ths":
		g.every(k, PPQ/2, 0, barStart, bar, si, inten, 96)
	case "16ths":
		g.every(k, s16, 0, barStart, bar, si, inten, 94)
	case "triplets":
		g.every(k, PPQ/3, 0, barStart, bar, si, inten, 94)
	case "32nd_bursts":
		g.every(k, s16, 0, barStart, bar, si, inten, 94)
		last := g.barTicks - PPQ
		for t := last + s16/2; t < g.barTicks; t += s16 {
			g.add(Hit{Tick: barStart + t, Voice: k, Vel: scaleVel(88, inten, k), Bar: bar, Section: si})
		}
	case "gallop", "reverse_gallop":
		offs := []int{0, 2 * s16, 3 * s16}
		if mode == "reverse_gallop" {
			offs = []int{0, s16, 2 * s16}
		}
		if triplet {
			offs = []int{0, 2 * PPQ / 3}
		}
		for beat := 0; beat*PPQ < g.barTicks; beat++ {
			for i, o := range offs {
				t := beat*PPQ + o
				if t >= g.barTicks {
					continue
				}
				vel := 92
				if i == 0 {
					vel = 106
				}
				g.add(Hit{Tick: barStart + t, Voice: k, Vel: scaleVel(vel, inten, k), Bar: bar, Section: si})
			}
		}
	case "sparse":
		g.add(Hit{Tick: barStart, Voice: k, Vel: scaleVel(110, inten, k), Bar: bar, Section: si})
	}
}

func (g *gen) snareMode(mode string, v kit.Voice, barStart, bar, si int, inten float64) {
	switch mode {
	case "backbeat":
		g.every(v, 2*PPQ, PPQ, barStart, bar, si, inten, 104)
	case "halftime":
		t := int(math.Floor(g.barQuarters()/2)) * PPQ
		if g.barQuarters() < 2 {
			t = 0
		}
		g.add(Hit{Tick: barStart + t, Voice: v, Vel: scaleVel(120, inten, v), Bar: bar, Section: si})
	case "every_beat":
		g.every(v, PPQ, 0, barStart, bar, si, inten, 100)
	case "offbeats":
		g.every(v, PPQ, PPQ/2, barStart, bar, si, inten, 104)
	case "8ths":
		g.every(v, PPQ/2, 0, barStart, bar, si, inten, 96)
	case "16ths":
		g.every(v, s16, 0, barStart, bar, si, inten, 86)
	case "blast_alternate":
		g.every(v, PPQ/2, s16, barStart, bar, si, inten, 100)
	case "one_drop":
		t := int(math.Floor(g.barQuarters()/2)) * PPQ
		g.add(Hit{Tick: barStart + t, Voice: v, Vel: scaleVel(118, inten, v), Bar: bar, Section: si})
	}
}

// followRiff puts kicks on the riff's attacks. Long songs loop the riff.
func (g *gen) followRiff(rf *riff.Riff, barStart, src, bar, si int, inten float64) {
	bq := g.barQuarters()
	riffBars := int(math.Max(1, math.Ceil(rf.Beats/bq-1e-6)))
	srcBar := src % riffBars
	lo := float64(srcBar) * bq
	hi := lo + bq
	for _, e := range rf.Events {
		if e.Beat < lo-1e-6 || e.Beat >= hi-1e-6 {
			continue
		}
		if !e.Low && e.Strength < 0.5 {
			continue // bright, weak notes are usually melody, not rhythm
		}
		t := int(math.Round((e.Beat - lo) * PPQ))
		vel := 84 + int(36*e.Strength)
		g.add(Hit{Tick: barStart + t, Voice: kit.Kick, Vel: scaleVel(vel, inten, kit.Kick), Bar: bar, Section: si})
	}
}

func (g *gen) addGhosts(amount float64, triplet bool, barStart, bar, si, mark int) {
	occupied := map[int]bool{}
	for _, h := range g.hits[mark:] {
		if h.Voice == kit.Snare || h.Voice == kit.Ghost {
			occupied[h.Tick-barStart] = true
		}
	}
	step := s16
	if triplet {
		step = PPQ / 3
	}
	for t := step; t < g.barTicks; t += step {
		if t%PPQ == 0 || occupied[t] || occupied[t-step] && occupied[t+step] {
			continue
		}
		if g.rng.Float64() < amount*0.45 {
			g.add(Hit{Tick: barStart + t, Voice: kit.Ghost, Vel: 34 + g.rng.Intn(14), Bar: bar, Section: si})
		}
	}
}

func (g *gen) crash(accent, timeVoice kit.Voice, tick, bar, si int, inten float64) {
	v := accent
	if accent == kit.Crash && g.sp.TwoCrashes {
		if g.crashAlt%2 == 1 {
			v = kit.Crash2
		}
		g.crashAlt++
	}
	// The hand that keeps time moves to the crash.
	if timeVoice != "" && timeVoice != v {
		for i := range g.hits {
			if g.hits[i].Tick == tick && g.hits[i].Voice == timeVoice {
				g.hits[i].Vel = 0
			}
		}
	}
	g.add(Hit{Tick: tick, Voice: v, Vel: scaleVel(122, inten, v), Bar: bar, Section: si})
	hasKick := false
	for i := len(g.hits) - 1; i >= 0 && g.hits[i].Bar == bar; i-- {
		if g.hits[i].Tick == tick && g.hits[i].Voice == kit.Kick && g.hits[i].Vel > 0 {
			hasKick = true
			break
		}
	}
	if !hasKick {
		g.add(Hit{Tick: tick, Voice: kit.Kick, Vel: scaleVel(112, inten, kit.Kick), Bar: bar, Section: si})
	}
}

// ---------- fills ----------

func (g *gen) pickFill(want string, st *Style) string {
	if want != "auto" && want != "" {
		return want
	}
	base := st.FillType
	if base == "" {
		base = "toms"
	}
	r := g.rng.Float64()
	switch st.Family {
	case "metal":
		switch {
		case r < 0.5:
			return base
		case r < 0.7:
			return "toms"
		case r < 0.85:
			return "kick_snare"
		case st.DoubleBass:
			return "double_bass_toms"
		default:
			return "linear"
		}
	case "jazz", "blues":
		if r < 0.7 {
			return base
		}
		return "triplet_toms"
	default:
		if r < 0.7 {
			return base
		}
		if base == "toms" {
			return "snare"
		}
		return "toms"
	}
}

func (g *gen) fill(sec spec.Section, st *Style, triplet bool, barStart, bar, si int, sectionEnd bool) {
	beats := sec.Fill.Beats
	if beats == 0 {
		beats = 1
		if sectionEnd {
			beats = 2
		}
		if g.sp.Tempo < 80 {
			beats = math.Min(beats, 1)
		}
	}
	length := int(math.Round(beats * PPQ))
	if length > g.barTicks {
		length = g.barTicks
	}
	start := g.barTicks - length
	typ := g.pickFill(sec.Fill.Type, st)

	// Clear what the fill replaces. Double-bass styles keep their feet going.
	keepKick := st.DoubleBass && typ != "crash_stop" && typ != "triplet_toms" && typ != "kick_snare" && typ != "linear" && typ != "double_bass_toms"
	for i := range g.hits {
		h := &g.hits[i]
		if h.Bar != bar || h.Tick < barStart+start || h.Vel == 0 {
			continue
		}
		if h.Voice == kit.Kick && keepKick {
			continue
		}
		if h.Voice == kit.PedalHiHat {
			continue
		}
		h.Vel = 0
	}

	step := s16
	switch {
	case triplet || typ == "triplet_toms":
		step = PPQ / 3
	case g.sp.Tempo > 190:
		step = PPQ / 2
	}
	add := func(t int, v kit.Voice, vel int) {
		g.add(Hit{Tick: barStart + t, Voice: v, Vel: scaleVel(vel, sec.Intensity, v), Bar: bar, Section: si, Fill: true})
	}
	n := length / step
	if n < 1 {
		n = 1
	}
	ramp := func(i int) int { return 92 + int(28*float64(i)/math.Max(1, float64(n-1))) }
	toms := []kit.Voice{kit.Snare, kit.TomHi, kit.TomMid, kit.TomLow, kit.TomFloor}

	switch typ {
	case "snare":
		for i := 0; i < n; i++ {
			add(start+i*step, kit.Snare, 70+int(50*float64(i)/math.Max(1, float64(n-1))))
		}
	case "toms":
		for i := 0; i < n; i++ {
			grp := i * len(toms) / n
			add(start+i*step, toms[grp], ramp(i))
		}
	case "triplet_toms":
		seq := []kit.Voice{kit.TomHi, kit.TomMid, kit.Kick, kit.TomLow, kit.TomFloor, kit.Kick}
		for i := 0; i < n; i++ {
			add(start+i*step, seq[i%len(seq)], ramp(i))
		}
	case "kick_snare":
		for i := 0; i < n; i++ {
			v := kit.Snare
			if i%2 == 1 {
				v = kit.Kick
			}
			if i >= n*3/4 && i%2 == 0 {
				v = kit.TomFloor
			}
			add(start+i*step, v, ramp(i))
		}
	case "blast":
		for i := 0; i < n; i++ {
			if i%2 == 0 {
				add(start+i*step, kit.Kick, 100)
				add(start+i*step, kit.Ride, 90)
			} else {
				add(start+i*step, kit.Snare, 104)
			}
		}
	case "linear":
		// One limb at a time, never two together: hands around the kit with
		// kicks in the gaps. A modern prog and metal sound.
		seq := []kit.Voice{kit.Snare, kit.TomHi, kit.Kick, kit.TomMid, kit.Snare, kit.TomLow, kit.Kick, kit.TomFloor}
		for i := 0; i < n; i++ {
			add(start+i*step, seq[i%len(seq)], ramp(i))
		}
	case "double_bass_toms":
		// Nonstop 16th double bass under 8th-note hands running down the toms.
		for i := 0; i < n; i++ {
			add(start+i*step, kit.Kick, 104)
			if i%2 == 0 {
				add(start+i*step, toms[min(len(toms)-1, i*len(toms)/n)], ramp(i))
			}
		}
	case "crash_stop":
		add(start, kit.China, 124)
		add(start, kit.Kick, 120)
		add(start, kit.Snare, 118)
	}
}

// ---------- feel ----------

func (g *gen) applySwing() {
	type sw struct {
		ratio float64
		unit  string
		on    bool
	}
	per := map[int]sw{}
	for si, sec := range g.sp.Sections {
		st, _ := Lookup(sec.Style)
		r := g.sp.Swing
		if r == 0 && st != nil {
			r = st.Swing
		}
		per[si] = sw{ratio: r / 100, unit: g.sp.SwingUnit, on: r > 50.5 && st != nil && !st.Triplet}
	}
	for i := range g.hits {
		h := &g.hits[i]
		s := per[h.Section]
		if !s.on {
			continue
		}
		off := h.Tick % PPQ
		if s.unit == "8th" {
			if off == PPQ/2 {
				h.Tick += int(math.Round((2*s.ratio - 1) * PPQ / 2))
			}
		} else if off == s16 || off == 3*s16 {
			h.Tick += int(math.Round((2*s.ratio - 1) * s16))
		}
	}
}

func (g *gen) humanize() {
	hz := g.sp.Humanize
	ticksPerMS := g.sp.Tempo / 60 * PPQ / 1000
	maxShift := float64(s16) / 4
	for i := range g.hits {
		h := &g.hits[i]
		if h.Vel <= 0 {
			continue
		}
		if hz.TimingMS > 0 {
			sigma := hz.TimingMS * ticksPerMS
			if h.Voice == kit.Kick {
				sigma *= 0.6 // feet are usually the tightest part in heavy music
			}
			d := g.rng.NormFloat64() * sigma
			d = math.Max(-maxShift, math.Min(maxShift, d))
			h.Tick += int(math.Round(d))
			if h.Tick < 0 {
				h.Tick = 0
			}
		}
		if hz.Velocity > 0 && h.Voice != kit.Ghost {
			h.Vel = clampVel(h.Vel + int(math.Round(g.rng.NormFloat64()*float64(hz.Velocity)/2)))
		}
	}
}

func dedupe(hits []Hit) []Hit {
	type key struct {
		t int
		v kit.Voice
	}
	best := map[key]int{}
	for i, h := range hits {
		if h.Vel <= 0 {
			continue
		}
		k := key{h.Tick, h.Voice}
		if j, ok := best[k]; !ok || hits[j].Vel < h.Vel {
			best[k] = i
		}
	}
	out := make([]Hit, 0, len(best))
	open := map[int]bool{}
	for _, i := range best {
		if hits[i].Voice == kit.OpenHiHat {
			open[hits[i].Tick] = true
		}
	}
	for _, i := range best {
		h := hits[i]
		if h.Voice == kit.HiHat && open[h.Tick] {
			continue
		}
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Tick != out[j].Tick {
			return out[i].Tick < out[j].Tick
		}
		return out[i].Voice < out[j].Voice
	})
	return out
}

// ---------- explanations ----------

var kickWords = map[string]string{
	"quarters": "kick on every beat", "1_and_3": "kick on beats 1 and 3", "8ths": "kick on every 8th note",
	"16ths": "nonstop 16th-note double bass", "triplets": "rolling triplet double bass",
	"32nd_bursts": "16th double bass with 32nd-note bursts", "gallop": "galloping kick (da-da-dum)",
	"reverse_gallop": "reverse gallop on the kick (da-da-dum backwards)", "sparse": "one kick per bar", "none": "no kick",
}

var snareWords = map[string]string{
	"backbeat": "snare on 2 and 4", "halftime": "half-time snare on beat 3", "every_beat": "snare on every beat",
	"offbeats": "snare on the 'and's", "8ths": "snare on every 8th", "16ths": "snare roll on 16ths",
	"blast_alternate": "snare between the kicks (blast style)", "one_drop": "snare on beat 3 only", "none": "no snare",
}

func (g *gen) explainSection(si int, sec spec.Section, st *Style, firstBar int, followRiff bool) {
	var parts []string
	switch {
	case followRiff:
		parts = append(parts, "kick follows your riff's chugs")
	case sec.Kick != "style" && kickWords[sec.Kick] != "":
		parts = append(parts, kickWords[sec.Kick])
	}
	if sec.Snare != "style" {
		parts = append(parts, snareWords[sec.Snare])
	}
	if sec.Cymbal != "style" || sec.CymbalRate != "style" {
		c := sec.Cymbal
		if c == "style" {
			c = string(st.TimeVoice)
		}
		r := sec.CymbalRate
		if r == "style" {
			r = "the usual rhythm"
		}
		parts = append(parts, fmt.Sprintf("%s on %s", strings.ReplaceAll(c, "_", " "), r))
	}
	if len(sec.Patterns) > 0 {
		var ks []string
		for k := range sec.Patterns {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		parts = append(parts, "your exact pattern for "+strings.Join(ks, ", "))
	}
	switch {
	case sec.NoCrashes:
		parts = append(parts, "no crashes")
	case sec.CrashEvery == 1:
		parts = append(parts, "a crash every bar")
	case sec.CrashEvery > 1 && sec.CrashEvery < sec.Bars:
		parts = append(parts, fmt.Sprintf("a crash every %d bars", sec.CrashEvery))
	}
	if sec.Fill.Every > 0 {
		parts = append(parts, fmt.Sprintf("a fill every %d bars", sec.Fill.Every))
	} else if sec.Fill.End {
		parts = append(parts, "a fill at the end")
	}
	extra := ""
	if len(parts) > 0 {
		extra = " Changes: " + strings.Join(parts, "; ") + "."
	}
	g.explain = append(g.explain, fmt.Sprintf("Bars %d-%d (%s): %s. %s%s",
		firstBar+1, firstBar+sec.Bars, sec.Name, st.Name, st.Description, extra))
}
