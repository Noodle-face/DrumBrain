// Package riff holds what the generator needs to know about a recorded riff,
// independent of how it was analysed (audio or MIDI).
package riff

import (
	"fmt"
	"math"
	"strings"
)

// Event is one note attack in the riff, placed in musical time.
type Event struct {
	Beat     float64 `json:"beat"`     // quarter-note beats from the first downbeat, snapped to the grid
	Raw      float64 `json:"raw"`      // unsnapped position in beats
	Time     float64 `json:"time"`     // seconds in the original recording
	Strength float64 `json:"strength"` // 0..1 relative loudness of the attack
	Low      bool    `json:"low"`      // dominated by low frequencies (palm-muted chug, low note)
}

// Riff is an analysed riff.
type Riff struct {
	Source        string    `json:"source"`
	Duration      float64   `json:"duration"` // seconds
	Tempo         float64   `json:"tempo"`    // average BPM, quarter-note pulse
	TempoAlt      []float64 `json:"tempo_alternatives"`
	Confidence    float64   `json:"confidence"`     // 0..1 how sure the tempo estimate is
	Stability     float64   `json:"stability"`      // standard deviation of the local tempo, BPM
	BeatTimes     []float64 `json:"beat_times"`     // seconds of each tracked beat
	DownbeatIndex int       `json:"downbeat_index"` // index into BeatTimes treated as beat 1 of bar 1
	Subdivision   string    `json:"subdivision"`    // "16th" or "triplet"
	Events        []Event   `json:"events"`
	Beats         float64   `json:"beats"` // length in beats from the downbeat
	Questions     []string  `json:"questions,omitempty"`
	Notes         []string  `json:"notes,omitempty"` // plain-English observations
	Feature       Features  `json:"features"`
	// Every note attack found (including any before beat 1), so beat 1 can be
	// moved later without the audio. Shift is how far beat 1 was moved from
	// what the analysis found, in beats; Base keeps the analysis's own grid.
	Attacks []Event `json:"attacks,omitempty"`
	Shift   float64 `json:"shift,omitempty"`
	Base    *Base   `json:"base,omitempty"`
}

// Base is the beat grid as first analysed.
type Base struct {
	BeatTimes     []float64 `json:"beat_times"`
	DownbeatIndex int       `json:"downbeat_index"`
	Attacks       []Event   `json:"attacks"`
}

// Features are coarse descriptors used to suggest grooves.
type Features struct {
	NotesPerBeat float64 `json:"notes_per_beat"`
	LowRatio     float64 `json:"low_ratio"`     // share of attacks that are low/chugs
	GallopScore  float64 `json:"gallop_score"`  // 0..1 how often 8th+two 16ths appears
	TripletScore float64 `json:"triplet_score"` // 0..1 how triplet-based the timing is
	Syncopation  float64 `json:"syncopation"`   // 0..1 share of attacks off the beat
	GapRatio     float64 `json:"gap_ratio"`     // 0..1 share of 16th slots that are silent
	TremoloScore float64 `json:"tremolo_score"` // 0..1 continuous fast picking
}

// SecondsAtBeat maps a quarter-note beat position (0 = the downbeat) to
// the time it happens in the recording, following the player's timing.
func (r *Riff) SecondsAtBeat(b float64) float64 {
	bt := r.BeatTimes
	if len(bt) < 2 || r.Tempo <= 0 {
		return b * 60 / math.Max(r.Tempo, 1)
	}
	i := r.DownbeatIndex + int(math.Floor(b))
	frac := b - math.Floor(b)
	switch {
	case i < 0:
		period := bt[1] - bt[0]
		return bt[0] + (float64(i)+frac)*period
	case i+1 < len(bt):
		return bt[i] + frac*(bt[i+1]-bt[i])
	default:
		last := len(bt) - 1
		period := 60 / r.Tempo
		return bt[last] + (float64(i-last)+frac)*period
	}
}

// BeatAt is the inverse of SecondsAtBeat: where in musical time (beats from the
// downbeat) a moment of the recording falls.
func (r *Riff) BeatAt(t float64) float64 {
	bt := r.BeatTimes
	if len(bt) < 2 {
		return t * math.Max(r.Tempo, 1) / 60
	}
	d := r.DownbeatIndex
	if t < bt[0] {
		return float64(0-d) + (t-bt[0])/(bt[1]-bt[0])
	}
	for i := 0; i+1 < len(bt); i++ {
		if t < bt[i+1] {
			return float64(i-d) + (t-bt[i])/(bt[i+1]-bt[i])
		}
	}
	last := len(bt) - 1
	return float64(last-d) + (t-bt[last])/(bt[last]-bt[last-1])
}

// GridString renders the attacks of one bar as a 16th (or triplet) grid:
// X strong low, x strong, o weak, . silent. Used in prompts and the CLI.
func (r *Riff) GridString(bar, beatsPerBar int) string {
	steps := 4
	if r.Subdivision == "triplet" {
		steps = 3
	}
	n := beatsPerBar * steps
	cells := make([]byte, n)
	for i := range cells {
		cells[i] = '.'
	}
	start := float64(bar * beatsPerBar)
	for _, e := range r.Events {
		pos := (e.Beat - start) * float64(steps)
		idx := int(math.Round(pos))
		if idx < 0 || idx >= n || math.Abs(pos-float64(idx)) > 0.01 {
			continue
		}
		c := byte('o')
		if e.Strength >= 0.45 {
			c = 'x'
			if e.Low {
				c = 'X'
			}
		}
		if rank(c) > rank(cells[idx]) {
			cells[idx] = c
		}
	}
	var sb strings.Builder
	for i, c := range cells {
		if i > 0 && i%steps == 0 {
			sb.WriteByte(' ')
		}
		sb.WriteByte(c)
	}
	return sb.String()
}

func rank(c byte) int {
	return strings.IndexByte(".oxX", c)
}

// Summary is a compact description for prompts and logs.
func (r *Riff) Summary(beatsPerBar int) string {
	if beatsPerBar <= 0 {
		beatsPerBar = 4
	}
	bars := int(math.Ceil(r.Beats / float64(beatsPerBar)))
	var sb strings.Builder
	fmt.Fprintf(&sb, "riff %q: %.1fs, about %.0f BPM (confidence %.0f%%, drift ±%.1f BPM), %s feel, %d bars of %d beats\n",
		r.Source, r.Duration, r.Tempo, r.Confidence*100, r.Stability, r.Subdivision, bars, beatsPerBar)
	f := r.Feature
	fmt.Fprintf(&sb, "notes/beat %.1f, low chugs %.0f%%, gallop %.0f%%, triplet %.0f%%, syncopation %.0f%%, tremolo %.0f%%, gaps %.0f%%\n",
		f.NotesPerBeat, f.LowRatio*100, f.GallopScore*100, f.TripletScore*100, f.Syncopation*100, f.TremoloScore*100, f.GapRatio*100)
	show := bars
	if show > 8 {
		show = 8
	}
	for b := 0; b < show; b++ {
		fmt.Fprintf(&sb, "bar %d: %s\n", b+1, r.GridString(b, beatsPerBar))
	}
	if bars > show {
		fmt.Fprintf(&sb, "(%d more bars)\n", bars-show)
	}
	return sb.String()
}
