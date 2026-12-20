// Package spec defines the settings that fully describe a drum part.
// The LLM, the command line and the GUI all edit a Spec; the generator
// turns a Spec (plus an optional riff analysis) into notes.
package spec

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/Noodle-face/drumbrain/internal/kit"
)

// Spec is the whole drum part.
type Spec struct {
	Tempo         float64   `json:"tempo"`          // beats per minute
	TimeSignature string    `json:"time_signature"` // e.g. "4/4", "7/8"
	Swing         float64   `json:"swing"`          // 0 = style's feel, 50 = straight, 66 = triplet swing, up to 75
	SwingUnit     string    `json:"swing_unit"`     // "16th" or "8th"
	Sections      []Section `json:"sections"`
	Humanize      Humanize  `json:"humanize"`
	DrumMap       string    `json:"drum_map"`              // "gm" or a path to a JSON map
	TempoMap      string    `json:"tempo_map"`             // "steady" or "follow_riff"
	TwoCrashes    bool      `json:"two_crashes,omitempty"` // alternate crash 1 and crash 2 (off: one crash)
	Seed          int64     `json:"seed"`
}

// Section is a run of bars that share one groove (intro, verse, chorus...).
type Section struct {
	Name       string            `json:"name"`
	Bars       int               `json:"bars"`
	Style      string            `json:"style"`                // a style id from the library
	Intensity  float64           `json:"intensity"`            // 0..1: dynamics and busyness
	Kick       string            `json:"kick"`                 // "style" or a kick mode
	Snare      string            `json:"snare"`                // "style" or a snare mode
	Cymbal     string            `json:"cymbal"`               // "style" or a voice that keeps time
	CymbalRate string            `json:"cymbal_rate"`          // "style", quarter, 8th, 16th, triplet, offbeat
	CrashOn    []float64         `json:"crash_on"`             // beats (1-based) that get a crash
	CrashEvery int               `json:"crash_every"`          // bars between those crashes; 0 = first bar only
	NoCrashes  bool              `json:"no_crashes,omitempty"` // no phrase crashes at all (the "Crashes" switch off)
	Ghosts     float64           `json:"ghosts"`               // 0..1 extra soft snare notes
	Fill       Fill              `json:"fill"`
	Patterns   map[string]string `json:"patterns,omitempty"` // exact per-voice grids, e.g. "kick": "x..x..x."
	Edits      []Edit            `json:"edits,omitempty"`    // hits the user clicked in the grid, laid over everything else
}

// Fill controls drum fills.
type Fill struct {
	Every int     `json:"every"` // fill in the last bar of every N bars; 0 = never
	End   bool    `json:"end"`   // fill at the end of the section
	Type  string  `json:"type"`  // auto, toms, snare, triplet_toms, kick_snare, blast, crash_stop
	Beats float64 `json:"beats"` // length of the fill in beats; 0 = auto
}

// Humanize adds the small timing and volume differences of a real player.
type Humanize struct {
	TimingMS float64 `json:"timing_ms"` // typical timing drift in milliseconds
	Velocity int     `json:"velocity"`  // typical velocity variation
}

// Edit is one hit the user added or removed by clicking the grid.
type Edit struct {
	Bar   int    `json:"bar"`   // bar within the section, from 0
	Tick  int    `json:"tick"`  // position in the bar, in MIDI ticks (480 per quarter note)
	Voice string `json:"voice"` // drum, e.g. "kick"
	Vel   int    `json:"vel"`   // loudness 1-127; 0 removes whatever the groove played there
}

// Kick, snare, cymbal-rate and fill vocabularies (besides "style").
var (
	KickModes    = []string{"style", "follow_riff", "quarters", "1_and_3", "8ths", "16ths", "triplets", "32nd_bursts", "gallop", "reverse_gallop", "sparse", "none"}
	SnareModes   = []string{"style", "backbeat", "halftime", "every_beat", "offbeats", "8ths", "16ths", "blast_alternate", "one_drop", "none"}
	CymbalRates  = []string{"style", "quarter", "8th", "16th", "triplet", "offbeat", "half"}
	FillTypes    = []string{"auto", "toms", "snare", "triplet_toms", "kick_snare", "blast", "crash_stop", "linear", "double_bass_toms"}
	CymbalVoices = []string{"style", "hihat", "open_hihat", "ride", "ride_bell", "crash", "china", "cowbell", "tambourine", "none"}
)

// Default returns a sensible starting point.
func Default() Spec {
	return Spec{
		Tempo:         120,
		TimeSignature: "4/4",
		Swing:         0,
		SwingUnit:     "16th",
		Sections:      []Section{DefaultSection("main", "rock", 8)},
		Humanize:      Humanize{TimingMS: 4, Velocity: 8},
		DrumMap:       "gm",
		TempoMap:      "steady",
		Seed:          1,
	}
}

// DefaultSection returns a section with every override left to the style.
func DefaultSection(name, style string, bars int) Section {
	return Section{
		Name: name, Bars: bars, Style: style, Intensity: 0.7,
		Kick: "style", Snare: "style", Cymbal: "style", CymbalRate: "style",
		// A crash on beat 1 every 4 bars marks the phrases the way drummers do.
		CrashOn: []float64{1}, CrashEvery: 4, Ghosts: -1,
		// Fills are off until asked for (the owner's choice on 2026-12-19):
		// a loop that ends in a fill every time gets tiring fast.
		Fill: Fill{Every: 0, End: false, Type: "auto"},
	}
}

// Meter parses "N/D".
func (s Spec) Meter() (num, den int, err error) {
	return ParseMeter(s.TimeSignature)
}

// ParseMeter parses a time signature string such as "4/4" or "7/8".
func ParseMeter(ts string) (int, int, error) {
	parts := strings.Split(strings.TrimSpace(ts), "/")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("time signature %q should look like 4/4", ts)
	}
	n, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	d, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil || n < 1 || n > 32 {
		return 0, 0, fmt.Errorf("time signature %q is not valid", ts)
	}
	switch d {
	case 2, 4, 8, 16:
	default:
		return 0, 0, fmt.Errorf("time signature %q: the bottom number must be 2, 4, 8 or 16", ts)
	}
	return n, d, nil
}

// TotalBars sums the bars of all sections.
func (s Spec) TotalBars() int {
	t := 0
	for _, sec := range s.Sections {
		t += sec.Bars
	}
	return t
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// StyleExists is set by the groove package so spec can validate style ids
// without an import cycle.
var StyleExists = func(string) bool { return true }

// StyleClosest is set by the groove package: the library style that best
// matches an unknown id (e.g. "blast_blast" -> a blast beat).
var StyleClosest = func(string) string { return "rock" }

// Normalize fills blanks with defaults, clamps numbers into range and returns
// a list of problems that could not be fixed silently.
func (s *Spec) Normalize() []string {
	var problems []string
	if s.Tempo == 0 {
		s.Tempo = 120
	}
	if s.Tempo < 30 || s.Tempo > 400 || math.IsNaN(s.Tempo) {
		problems = append(problems, fmt.Sprintf("tempo %.0f is outside 30-400 BPM", s.Tempo))
		s.Tempo = math.Max(30, math.Min(400, s.Tempo))
	}
	if s.TimeSignature == "" {
		s.TimeSignature = "4/4"
	}
	if _, _, err := s.Meter(); err != nil {
		problems = append(problems, err.Error())
		s.TimeSignature = "4/4"
	}
	// 0 means "use the style's own feel"; otherwise 50 (straight) to 75 (hard swing).
	if s.Swing != 0 {
		s.Swing = math.Max(50, math.Min(75, s.Swing))
	}
	if s.SwingUnit != "8th" {
		s.SwingUnit = "16th"
	}
	if s.DrumMap == "" {
		s.DrumMap = "gm"
	}
	if _, err := kit.Lookup(s.DrumMap); err != nil {
		problems = append(problems, fmt.Sprintf("drum_map %q is not a drum map (use \"gm\" or the path of a .json drum map file), so General MIDI is used", s.DrumMap))
		s.DrumMap = "gm"
	}
	if s.TempoMap != "follow_riff" {
		s.TempoMap = "steady"
	}
	if s.Humanize.TimingMS < 0 {
		s.Humanize.TimingMS = 0
	}
	if s.Humanize.TimingMS > 30 {
		s.Humanize.TimingMS = 30
	}
	if s.Humanize.Velocity < 0 {
		s.Humanize.Velocity = 0
	}
	if s.Humanize.Velocity > 40 {
		s.Humanize.Velocity = 40
	}
	if len(s.Sections) == 0 {
		s.Sections = []Section{DefaultSection("main", "rock", 8)}
	}
	for i := range s.Sections {
		problems = append(problems, s.Sections[i].normalize(i)...)
	}
	return problems
}

func (sec *Section) normalize(i int) []string {
	var p []string
	if sec.Name == "" {
		sec.Name = fmt.Sprintf("part %d", i+1)
	}
	if sec.Bars <= 0 {
		sec.Bars = 4
	}
	if sec.Bars > 512 {
		sec.Bars = 512
	}
	if sec.Style == "" {
		sec.Style = "rock"
	}
	if !StyleExists(sec.Style) {
		near := StyleClosest(sec.Style)
		p = append(p, fmt.Sprintf("section %q: unknown style %q (the closest is %q)", sec.Name, sec.Style, near))
		sec.Style = near
	}
	if sec.Intensity <= 0 || sec.Intensity > 1 {
		if sec.Intensity > 1 {
			sec.Intensity = 1
		} else {
			sec.Intensity = 0.7
		}
	}
	fix := func(field *string, list []string, what string) {
		if *field == "" || *field == "auto" || *field == "default" {
			*field = "style"
		}
		if !contains(list, *field) {
			p = append(p, fmt.Sprintf("section %q: unknown %s %q", sec.Name, what, *field))
			*field = "style"
		}
	}
	fix(&sec.Kick, KickModes, "kick mode")
	fix(&sec.Snare, SnareModes, "snare mode")
	fix(&sec.Cymbal, CymbalVoices, "cymbal")
	fix(&sec.CymbalRate, CymbalRates, "cymbal rate")
	if sec.Fill.Type == "" {
		sec.Fill.Type = "auto"
	}
	if !contains(FillTypes, sec.Fill.Type) {
		p = append(p, fmt.Sprintf("section %q: unknown fill type %q", sec.Name, sec.Fill.Type))
		sec.Fill.Type = "auto"
	}
	if sec.Fill.Every < 0 {
		sec.Fill.Every = 0
	}
	if sec.Fill.Beats < 0 || sec.Fill.Beats > 8 {
		sec.Fill.Beats = 0
	}
	if sec.CrashEvery < 0 {
		sec.CrashEvery = 0
	}
	if sec.Ghosts > 1 {
		sec.Ghosts = 1
	}
	edits := sec.Edits[:0]
	for _, e := range sec.Edits {
		if e.Bar < 0 || e.Tick < 0 || !kit.Valid(kit.Voice(e.Voice)) {
			continue
		}
		e.Vel = max(0, min(127, e.Vel))
		edits = append(edits, e)
	}
	sec.Edits = edits
	for k, pat := range sec.Patterns {
		switch {
		case strings.TrimSpace(pat) == "":
			delete(sec.Patterns, k)
		case !kit.Valid(kit.Voice(strings.ToLower(k))):
			p = append(p, fmt.Sprintf("section %q: patterns: unknown drum %q", sec.Name, k))
			delete(sec.Patterns, k)
		case !validPattern(pat):
			p = append(p, fmt.Sprintf("section %q: patterns: %q for %s is not a grid (use X x o g . like \"x..x..x.\")", sec.Name, pat, k))
			delete(sec.Patterns, k)
		}
	}
	return p
}

// validPattern: a one-bar grid of X x o g and . (spaces and | allowed as separators).
func validPattern(pat string) bool {
	steps := 0
	for _, r := range pat {
		switch r {
		case 'X', 'x', 'o', 'g', '.', '-', '_':
			steps++
		case ' ', '|':
		default:
			return false
		}
	}
	return steps > 0
}

// Clone deep-copies a spec through JSON (specs are small).
func (s Spec) Clone() Spec {
	b, _ := json.Marshal(s)
	var c Spec
	_ = json.Unmarshal(b, &c)
	return c
}

// JSON renders the spec for display or for the LLM.
func (s Spec) JSON() string {
	b, _ := json.MarshalIndent(s, "", "  ")
	return string(b)
}
