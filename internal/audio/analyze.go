package audio

import (
	"fmt"
	"math"
	"sort"

	"github.com/Noodle-face/drumbrain/internal/riff"
)

// Options tune riff analysis.
type Options struct {
	TempoHint   float64 // BPM the user says it's around; 0 = detect freely
	BeatsPerBar int     // for bar-based observations; default 4
	Source      string
}

const (
	analysisRate = 11025
	fftSize      = 512
	hopSize      = 128
)

// AnalyzeRiff finds the tempo, beats and note attacks of a guitar or bass
// recording. It tolerates a player who drifts off tempo: beats are tracked
// individually and the average tempo is reported along with the drift.
func AnalyzeRiff(c *Clip, o Options) (*riff.Riff, error) {
	if o.BeatsPerBar <= 0 {
		o.BeatsPerBar = 4
	}
	if c.Duration() < 1.0 {
		return nil, fmt.Errorf("the recording is only %.1f seconds; give me at least a couple of bars", c.Duration())
	}
	x, rate := resample(c.Samples, c.SampleRate, analysisRate)
	peak := 0.0
	for _, v := range x {
		if a := math.Abs(float64(v)); a > peak {
			peak = a
		}
	}
	if peak < 1e-4 {
		return nil, fmt.Errorf("the recording is silent")
	}
	for i := range x {
		x[i] = float32(float64(x[i]) / peak)
	}
	sp := stft(x, rate, fftSize, hopSize)
	fs := sp.frameSec
	low := sp.bandFlux(30, 250)
	mid := sp.bandFlux(250, 2000)
	high := sp.bandFlux(2000, 5400)
	raw := make([]float64, len(low))
	for i := range raw {
		raw[i] = low[i]*1.2 + mid[i] + 0.6*high[i]
	}
	onset := normalizeOnset(raw, fs)

	best, all := estimateTempo(onset, fs, o.TempoHint)
	bpm := best.BPM
	r := &riff.Riff{Source: o.Source, Duration: c.Duration(), Subdivision: "16th"}

	// Confidence: how much the winner stands out from tempos that are not
	// simple multiples of it.
	var others []float64
	for _, cand := range all {
		ratio := cand.BPM / bpm
		related := false
		for _, m := range []float64{0.5, 2. / 3, 0.75, 1, 4. / 3, 1.5, 2} {
			if math.Abs(ratio-m) < 0.04 {
				related = true
			}
		}
		if !related {
			others = append(others, cand.Score)
		}
	}
	rival := percentile(others, 0.98)
	conf := 0.0
	if best.Score > 0 {
		conf = math.Max(0, math.Min(1, (best.Score-rival)/best.Score*1.6))
	}

	// Octave alternatives.
	var alts []float64
	ambiguous := false
	for _, m := range []float64{0.5, 2} {
		ab := bpm * m
		if ab < 40 || ab > 320 {
			continue
		}
		alts = append(alts, math.Round(ab))
		if o.TempoHint == 0 && scoreAt(all, ab) > 0.85*best.Score {
			ambiguous = true
		}
	}

	beatsF := trackBeats(onset, fs, bpm)
	var bt []float64
	for _, b := range beatsF {
		bt = append(bt, float64(b)*fs+fs/2)
	}
	bt = extendBeats(bt, 60/bpm, c.Duration())
	if len(bt) >= 3 {
		var ibis []float64
		for i := 1; i < len(bt); i++ {
			ibis = append(ibis, bt[i]-bt[i-1])
		}
		bpm = 60 / median(ibis)
		var local []float64
		for i := 2; i < len(bt); i++ {
			local = append(local, 120/(bt[i]-bt[i-2]))
		}
		_, sd := meanStd(local)
		r.Stability = sd
	}
	r.Tempo = math.Round(bpm*10) / 10
	r.TempoAlt = alts
	r.Confidence = conf
	r.BeatTimes = bt

	// Note attacks.
	peaks := pickPeaks(onset, fs, math.Min(0.045, 60/bpm/6))
	if len(peaks) < 3 {
		r.Questions = append(r.Questions, "I could barely hear separate notes. Is the recording very quiet or mostly long ringing chords? A DI (dry) guitar signal works best.")
	}
	lowE := sp.bandEnergy(40, 300)
	allE := sp.bandEnergy(40, 5000)
	var ratios []float64
	type att struct {
		t, s, lr float64
	}
	var atts []att
	// Strength comes from the raw (not detrended) flux so that a note right
	// after another one isn't judged weaker than it really is.
	var peakRaw []float64
	for _, p := range peaks {
		peakRaw = append(peakRaw, raw[p])
	}
	strengthRef := percentile(peakRaw, 0.9)
	if strengthRef <= 0 {
		strengthRef = 1
	}
	for _, p := range peaks {
		k := p + 2
		if k >= len(lowE) {
			k = len(lowE) - 1
		}
		lr := lowE[k] / math.Max(1e-9, allE[k])
		ratios = append(ratios, lr)
		atts = append(atts, att{t: float64(p)*fs + fs/2, s: math.Min(1, raw[p]/strengthRef), lr: lr})
	}
	medLR := median(ratios)

	// Downbeat: riffs almost always start on beat 1, so the first strong attack
	// is treated as a beat. If the tracker locked onto an off-beat (common with
	// gallops and syncopated riffs), shift the whole grid onto that attack.
	firstStrong := -1.0
	for _, a := range atts {
		if a.s >= 0.4 {
			firstStrong = a.t
			break
		}
	}
	if firstStrong >= 0 && len(bt) >= 2 {
		i := 0
		for i+1 < len(bt) && bt[i+1] <= firstStrong {
			i++
		}
		period := 60 / bpm
		if i+1 < len(bt) {
			period = bt[i+1] - bt[i]
		}
		f := (firstStrong - bt[i]) / period
		if f > 0.12 && f < 0.88 {
			shift := f * period
			if f > 0.5 {
				shift = -(1 - f) * period
			}
			for k := range bt {
				bt[k] += shift
			}
			bt = extendBeats(trimBeats(bt, c.Duration()), period, c.Duration())
			r.BeatTimes = bt
		}
	}
	r.DownbeatIndex = 0
	if firstStrong >= 0 && len(bt) > 0 {
		bi := 0
		for i, b := range bt {
			if math.Abs(b-firstStrong) < math.Abs(bt[bi]-firstStrong) {
				bi = i
			}
		}
		r.DownbeatIndex = bi
	}

	// Place attacks in musical time and decide straight vs triplet.
	var attacks []riff.Event
	for _, a := range atts {
		attacks = append(attacks, riff.Event{Time: a.t, Strength: a.s, Low: a.lr >= medLR*0.85})
	}
	r.Attacks = attacks
	PlaceAttacks(r, attacks, o.BeatsPerBar)

	// Plain-English notes and questions.
	if ambiguous {
		r.Questions = append(r.Questions, fmt.Sprintf(
			"I hear about %.0f BPM, but it could also be counted at %.0f or %.0f. Which feels right when you tap your foot?",
			r.Tempo, alts[0], alts[len(alts)-1]))
	} else if conf < 0.25 && o.TempoHint == 0 {
		r.Questions = append(r.Questions, fmt.Sprintf("I'm not confident about the tempo (my best guess is %.0f BPM). Roughly what tempo were you playing?", r.Tempo))
	}
	if r.Stability > 2.5 {
		r.Notes = append(r.Notes, fmt.Sprintf(
			"Your timing drifts by about ±%.0f BPM, which is normal without a click. I used the average, %.0f BPM. If you want the drums to follow your exact timing, choose the 'follow my riff' tempo map.",
			r.Stability, r.Tempo))
	}
	if c.Clipped {
		r.Notes = append(r.Notes, "The recording clips (hits full volume); lowering the input level a bit will make note detection more accurate.")
	}
	if r.Subdivision == "triplet" {
		r.Notes = append(r.Notes, "The riff sounds triplet-based (shuffle or 6/8-style), so I'll lean towards triplet grooves.")
	}
	return r, nil
}

func trimBeats(bt []float64, dur float64) []float64 {
	out := bt[:0]
	for _, b := range bt {
		if b >= 0 && b <= dur+1 {
			out = append(out, b)
		}
	}
	return out
}

// extendBeats continues the beat grid over silence before the first and after
// the last tracked beat.
func extendBeats(bt []float64, period, dur float64) []float64 {
	if len(bt) == 0 {
		for t := 0.0; t < dur; t += period {
			bt = append(bt, t)
		}
		return bt
	}
	var pre []float64
	for t := bt[0] - period; t >= -period*0.25; t -= period {
		pre = append([]float64{math.Max(0, t)}, pre...)
	}
	out := append(pre, bt...)
	for t := out[len(out)-1] + period; t < dur+period; t += period {
		out = append(out, t)
	}
	return out
}

func features(r *riff.Riff, _, tripBetter int) riff.Features {
	var f riff.Features
	beats := int(math.Max(1, r.Beats))
	f.NotesPerBeat = float64(len(r.Events)) / float64(beats)
	low := 0
	slots := map[int]map[int]bool{} // beat -> 16th slots
	onBeat := map[int]bool{}
	for _, e := range r.Events {
		if e.Low {
			low++
		}
		b := int(math.Floor(e.Beat + 1e-9))
		s := int(math.Round((e.Beat - float64(b)) * 4))
		if s == 4 {
			b, s = b+1, 0
		}
		if slots[b] == nil {
			slots[b] = map[int]bool{}
		}
		slots[b][s] = true
		if s == 0 {
			onBeat[b] = true
		}
	}
	// Syncopation: notes between beats that are not followed by a note on the
	// next beat, i.e. they push ahead instead of leading into the beat.
	off, sync := 0, 0
	for _, e := range r.Events {
		b := math.Floor(e.Beat + 1e-9)
		if e.Beat-b < 1e-6 {
			continue
		}
		off++
		if !onBeat[int(b)+1] {
			sync++
		}
	}
	if n := len(r.Events); n > 0 {
		f.LowRatio = float64(low) / float64(n)
		f.Syncopation = float64(sync) / float64(n)
	}
	if off > 0 {
		f.TripletScore = float64(tripBetter) / float64(off)
	}
	gallop, trem, active, filled := 0, 0, 0, 0
	for _, s := range slots {
		active++
		filled += len(s)
		if s[0] && !s[1] && s[2] && s[3] {
			gallop++
		}
		if s[0] && s[1] && s[2] && s[3] {
			trem++
		}
	}
	if active > 0 {
		f.GallopScore = float64(gallop) / float64(active)
		f.TremoloScore = float64(trem) / float64(active)
	}
	f.GapRatio = 1 - float64(filled)/float64(beats*4)
	if f.GapRatio < 0 {
		f.GapRatio = 0
	}
	return f
}

// PlaceAttacks puts note attacks (Time, Strength, Low) into musical time on
// r's beat grid: it decides straight 16ths vs triplets, snaps each attack to
// the grid, drops anything before beat 1 (count-ins, pickups), merges
// attacks that land on the same slot and updates Events, Beats and Feature.
func PlaceAttacks(r *riff.Riff, atts []riff.Event, beatsPerBar int) {
	if beatsPerBar <= 0 {
		beatsPerBar = 4
	}
	type placed struct {
		pos float64
		a   riff.Event
	}
	var pl []placed
	for _, a := range atts {
		pl = append(pl, placed{pos: r.BeatAt(a.Time), a: a})
	}
	errStraight, errTrip, offbeat, tripBetter := 0.0, 0.0, 0, 0
	for _, p := range pl {
		frac := p.pos - math.Floor(p.pos)
		es := math.Abs(frac*4 - math.Round(frac*4))
		et := math.Abs(frac*3 - math.Round(frac*3))
		errStraight += es * p.a.Strength / 4
		errTrip += et * p.a.Strength / 3
		if math.Round(frac*4) != 0 && math.Round(frac*4) != 4 {
			offbeat++
			if et/3 < es/4*0.6 {
				tripBetter++
			}
		}
	}
	r.Subdivision = "16th"
	if len(pl) > 4 && errTrip < errStraight*0.7 {
		r.Subdivision = "triplet"
	}
	grid := 4.0
	if r.Subdivision == "triplet" {
		grid = 3
	}
	r.Events = nil
	for _, p := range pl {
		q := math.Round(p.pos*grid) / grid
		r.Events = append(r.Events, riff.Event{Beat: q, Raw: p.pos, Time: p.a.Time, Strength: p.a.Strength, Low: p.a.Low})
	}
	// Drop anything before the downbeat by more than a beat (count-ins, noise).
	kept := r.Events[:0]
	for _, e := range r.Events {
		if e.Beat >= -0.01 {
			kept = append(kept, e)
		}
	}
	r.Events = kept
	sort.Slice(r.Events, func(i, j int) bool { return r.Events[i].Beat < r.Events[j].Beat })
	// Merge attacks that snapped to the same grid slot.
	merged := r.Events[:0]
	for _, e := range r.Events {
		if n := len(merged); n > 0 && math.Abs(merged[n-1].Beat-e.Beat) < 1e-6 {
			if e.Strength > merged[n-1].Strength {
				merged[n-1] = e
			}
			continue
		}
		merged = append(merged, e)
	}
	r.Events = merged
	r.Beats = 0
	if len(r.Events) > 0 {
		r.Beats = math.Floor(r.Events[len(r.Events)-1].Beat) + 1
	}
	if r.Beats < 1 {
		r.Beats = float64(beatsPerBar)
	}
	r.Feature = features(r, offbeat, tripBetter)
}

// ShiftDownbeat moves beat 1 of the riff by beats (positive = later, e.g.
// 0.5 when the riff starts with an 8th-note pickup) relative to what the
// analysis found, and re-places the notes. Shifts are absolute: calling it
// with 0 goes back to the analysis. Riffs analysed before attacks were kept
// use their events instead.
func ShiftDownbeat(r *riff.Riff, beats float64, beatsPerBar int) {
	if r.Base == nil {
		atts := r.Attacks
		if len(atts) == 0 {
			atts = append([]riff.Event(nil), r.Events...)
		}
		r.Base = &riff.Base{BeatTimes: append([]float64(nil), r.BeatTimes...), DownbeatIndex: r.DownbeatIndex, Attacks: atts}
	}
	b := r.Base
	r.Shift = beats
	k := int(math.Floor(beats))
	f := beats - float64(k)
	bt := b.BeatTimes
	if len(bt) >= 2 && f > 1e-9 {
		nb := make([]float64, len(bt))
		for i := range bt {
			if i+1 < len(bt) {
				nb[i] = bt[i] + f*(bt[i+1]-bt[i])
			} else {
				nb[i] = bt[i] + f*(bt[i]-bt[i-1])
			}
		}
		bt = nb
	} else {
		bt = append([]float64(nil), bt...)
	}
	r.BeatTimes = bt
	d := b.DownbeatIndex + k
	if d < 0 {
		// Beat 1 before the first tracked beat: extend the grid backwards.
		period := 60 / math.Max(r.Tempo, 1)
		if len(bt) >= 2 {
			period = bt[1] - bt[0]
		}
		for ; d < 0; d++ {
			r.BeatTimes = append([]float64{r.BeatTimes[0] - period}, r.BeatTimes...)
		}
	}
	if d >= len(r.BeatTimes) {
		d = len(r.BeatTimes) - 1
	}
	r.DownbeatIndex = d
	PlaceAttacks(r, b.Attacks, beatsPerBar)
}
