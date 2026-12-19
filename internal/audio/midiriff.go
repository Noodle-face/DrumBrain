package audio

import (
	"errors"
	"math"
	"sort"

	"github.com/Noodle-face/drumbrain/internal/midi"
	"github.com/Noodle-face/drumbrain/internal/riff"
)

// RiffFromMIDI turns a MIDI riff (for example exported from Guitar Pro or a
// DAW) into a riff. Timing is exact, so no tempo detection is needed.
func RiffFromMIDI(p *midi.Parsed, source string) (*riff.Riff, error) {
	notes := p.Notes
	nonDrum := 0
	for _, n := range notes {
		if n.Channel != midi.DrumChannel {
			nonDrum++
		}
	}
	if len(notes) == 0 {
		return nil, errors.New("the MIDI file has no notes")
	}
	r := &riff.Riff{Source: source, Tempo: math.Round(p.Tempos[0].BPM*10) / 10, Confidence: 1, Subdivision: "16th"}
	// Collapse chords: one attack per tick.
	byTick := map[int]midi.ParsedNote{}
	lowest := map[int]uint8{}
	for _, n := range notes {
		if nonDrum > 0 && n.Channel == midi.DrumChannel {
			continue
		}
		if cur, ok := byTick[n.Tick]; !ok || n.Vel > cur.Vel {
			byTick[n.Tick] = n
		}
		if l, ok := lowest[n.Tick]; !ok || n.Key < l {
			lowest[n.Tick] = n.Key
		}
	}
	ticks := make([]int, 0, len(byTick))
	for t := range byTick {
		ticks = append(ticks, t)
	}
	sort.Ints(ticks)
	es, et := 0.0, 0.0
	for _, t := range ticks {
		f := float64(t%p.PPQ) / float64(p.PPQ)
		es += math.Abs(f*4 - math.Round(f*4))
		et += math.Abs(f*3 - math.Round(f*3))
	}
	if et < es*0.5 {
		r.Subdivision = "triplet"
	}
	grid := 4.0
	if r.Subdivision == "triplet" {
		grid = 3
	}
	offbeat := 0
	for _, t := range ticks {
		n := byTick[t]
		pos := float64(t) / float64(p.PPQ)
		q := math.Round(pos*grid) / grid
		if q != math.Floor(q) {
			offbeat++
		}
		r.Events = append(r.Events, riff.Event{Beat: q, Raw: pos, Time: n.Seconds, Strength: float64(n.Vel) / 127, Low: lowest[t] < 52})
	}
	last := r.Events[len(r.Events)-1].Beat
	r.Beats = math.Floor(last) + 1
	for k := 0; k <= int(r.Beats)+1; k++ {
		r.BeatTimes = append(r.BeatTimes, midi.TickToSeconds(k*p.PPQ, p.PPQ, p.Tempos))
	}
	r.Duration = r.BeatTimes[len(r.BeatTimes)-1]
	r.Feature = features(r, offbeat, 0)
	if r.Subdivision == "triplet" {
		r.Feature.TripletScore = 1
	}
	return r, nil
}
