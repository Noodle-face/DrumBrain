package audio

import (
	"fmt"
	"math"
)

// DrumProfile summarises how the drums behave in a section of a full song:
// the average strength of kick-, snare- and cymbal-like attacks at each 16th
// (and each triplet) position of a 4/4 bar. It deliberately keeps only these
// averages, not the notes themselves.
type DrumProfile struct {
	Start, End float64
	Tempo      float64
	Confidence float64
	Bars       int
	Kick       [16]float64
	Snare      [16]float64
	Cymbal     [16]float64
	Kick12     [12]float64
	Snare12    [12]float64
	Cymbal12   [12]float64
	Triplet    float64 // 0..1, how much better a triplet grid explains the attacks
	Loudness   float64 // 0..1 rough overall level
	// AltGrid is set for the other ways of counting the beat (half, double,
	// off-beat); the matcher wants a clear win before trusting those.
	AltGrid bool
}

// AnalyzeDrums measures the drum feel between start and end seconds of a mix.
// Because a beat can be counted at half or double speed, it returns one
// profile per plausible counting; the caller picks the one that fits best.
func AnalyzeDrums(c *Clip, start, end, tempoHint float64) ([]*DrumProfile, error) {
	if end <= 0 || end > c.Duration() {
		end = c.Duration()
	}
	if start < 0 {
		start = 0
	}
	if end-start < 3 {
		return nil, fmt.Errorf("pick at least 3 seconds (a couple of bars) of the song; got %.1f s", end-start)
	}
	seg := c.Slice(start, end)
	x, rate := resample(seg.Samples, seg.SampleRate, 22050)
	peak, rms := 0.0, 0.0
	for _, v := range x {
		a := math.Abs(float64(v))
		rms += a * a
		if a > peak {
			peak = a
		}
	}
	if peak < 1e-4 {
		return nil, fmt.Errorf("that part of the song is silent")
	}
	rms = math.Sqrt(rms / float64(len(x)))
	// Measure the drums only: strip sustained instruments first.
	full := stft(x, rate, 1024, 256)
	// Snare and cymbals from the drum-like part only; the kick from the full
	// sound (a kick's low thump rings long enough to count as "sustained").
	sp := full.percussive(17, 9)
	fs := sp.frameSec
	kick := normalizeOnset(full.bandFlux(30, 110), fs)
	snLow := sp.bandFlux(170, 330)
	snHigh := sp.bandFlux(1500, 4500)
	sn := make([]float64, len(snLow))
	for i := range sn {
		sn[i] = snLow[i] + 0.6*snHigh[i]
	}
	snare := normalizeOnset(sn, fs)
	hiRaw := sp.bandFlux(6500, 11000)
	cym := normalizeOnset(hiRaw, fs)
	all := make([]float64, len(kick))
	for i := range all {
		all[i] = kick[i] + snare[i] + 0.5*cym[i]
	}
	onset := normalizeOnset(all, fs)

	best, _ := estimateTempo(onset, fs, tempoHint)
	beats := trackBeats(onset, fs, best.BPM)
	if len(beats) < 8 {
		return nil, fmt.Errorf("could not find a steady beat in that part of the song")
	}
	bt := make([]float64, len(beats))
	for i, b := range beats {
		bt[i] = float64(b) * fs
	}
	env := envs{kick: kick, snare: snare, cym: cym, onset: onset, fs: fs}
	var out []*DrumProfile
	variants := [][]float64{bt}
	// The tracker sometimes locks onto the off-beats; also try the grid
	// shifted by half a beat.
	var shifted []float64
	for i := 0; i+1 < len(bt); i++ {
		shifted = append(shifted, (bt[i]+bt[i+1])/2)
	}
	variants = append(variants, shifted)
	if best.BPM*2 <= 260 && tempoHint == 0 {
		var dbl []float64
		for i := 0; i+1 < len(bt); i++ {
			dbl = append(dbl, bt[i], (bt[i]+bt[i+1])/2)
		}
		dbl = append(dbl, bt[len(bt)-1])
		variants = append(variants, dbl)
	}
	if best.BPM/2 >= 55 && tempoHint == 0 {
		for ph := 0; ph < 2; ph++ {
			var half []float64
			for i := ph; i < len(bt); i += 2 {
				half = append(half, bt[i])
			}
			if len(half) >= 8 {
				variants = append(variants, half)
			}
		}
	}
	for vi, v := range variants {
		// Kick and snare bleed into each other's bands; which way depends on
		// the mix, so offer both readings and let the matcher pick.
		for _, kickIntoSnare := range []bool{false, true} {
			p := profileFromBeats(env, v, kickIntoSnare)
			p.Start, p.End, p.Loudness, p.AltGrid = start, end, math.Min(1, rms*4), vi > 0
			out = append(out, p)
		}
	}
	return out, nil
}

type envs struct {
	kick, snare, cym, onset []float64
	fs                      float64
}

func profileFromBeats(env envs, bt []float64, kickIntoSnare bool) *DrumProfile {
	kick, snare, cym, onset, fs := env.kick, env.snare, env.cym, env.onset, env.fs
	var ibis []float64
	for i := 1; i < len(bt); i++ {
		ibis = append(ibis, bt[i]-bt[i-1])
	}
	p := &DrumProfile{Tempo: math.Round(600/median(ibis)) / 10, Confidence: 1}

	win := math.Min(0.022, median(ibis)/14)
	nwin := math.Min(0.012, median(ibis)/28)
	peakIn := func(env []float64, t, halfWidth float64) float64 {
		center := t / fs
		w := halfWidth / fs
		a, b := int(math.Floor(center-w)), int(math.Ceil(center+w))
		m := 0.0
		for i := a; i <= b; i++ {
			if i >= 0 && i < len(env) && env[i] > m {
				m = env[i]
			}
		}
		return m
	}
	narrow := func(env []float64, t float64) float64 { return peakIn(env, t, nwin) }
	sample := func(env []float64, t float64) float64 {
		center := t / fs
		w := win / fs
		a, b := int(math.Floor(center-w)), int(math.Ceil(center+w))
		m := 0.0
		for i := a; i <= b; i++ {
			if i >= 0 && i < len(env) && env[i] > m {
				m = env[i]
			}
		}
		return m
	}
	// Per-beat accumulation for 4 bar phases; pick the phase that looks most
	// like a bar line (kick on 1, snare on a backbeat or beat 3).
	type acc struct {
		k, s, c    [16]float64
		k3, s3, c3 [12]float64
		n          [4]int
	}
	var ph [4]acc
	var errS, errT float64
	for bi := 0; bi+1 < len(bt); bi++ {
		t0 := bt[bi]
		t1 := bt[bi+1]
		d := t1 - t0
		var k4, s4, c4 [4]float64
		for j := 0; j < 4; j++ {
			t := t0 + float64(j)/4*d
			k4[j], s4[j], c4[j] = sample(kick, t), sample(snare, t), sample(cym, t)
		}
		var k3, s3, c3 [3]float64
		for j := 0; j < 3; j++ {
			t := t0 + float64(j)/3*d
			k3[j], s3[j], c3[j] = sample(kick, t), sample(snare, t), sample(cym, t)
		}
		// Which grid explains the off-beat energy better? Sampled with a
		// narrow window so neighbouring 16th and triplet positions don't blur.
		errS += (narrow(onset, t0+d/3) + narrow(onset, t0+2*d/3)) / 2
		errT += (narrow(onset, t0+d/4) + narrow(onset, t0+d/2) + narrow(onset, t0+3*d/4)) / 3
		for phase := 0; phase < 4; phase++ {
			pos := (bi + phase) % 4
			a := &ph[phase]
			for j := 0; j < 4; j++ {
				a.k[pos*4+j] += k4[j]
				a.s[pos*4+j] += s4[j]
				a.c[pos*4+j] += c4[j]
			}
			for j := 0; j < 3; j++ {
				a.k3[pos*3+j] += k3[j]
				a.s3[pos*3+j] += s3[j]
				a.c3[pos*3+j] += c3[j]
			}
			a.n[pos]++
		}
	}
	bestPhase, bestScore := 0, math.Inf(-1)
	for phase := 0; phase < 4; phase++ {
		a := ph[phase]
		backbeat := a.s[4] + a.s[12]
		half := 2 * a.s[8]
		sc := a.k[0] + 0.5*a.k[8] + math.Max(backbeat, half) - 0.7*a.s[0]
		if sc > bestScore {
			bestScore, bestPhase = sc, phase
		}
	}
	a := ph[bestPhase]
	norm16 := func(v [16]float64) [16]float64 {
		for i := range v {
			n := a.n[i/4]
			if n > 0 {
				v[i] /= float64(n)
			}
		}
		return unit16(v)
	}
	norm12 := func(v [12]float64) [12]float64 {
		for i := range v {
			n := a.n[i/3]
			if n > 0 {
				v[i] /= float64(n)
			}
		}
		mx, mn := 0.0, math.Inf(1)
		for _, x := range v {
			mx = math.Max(mx, x)
			mn = math.Min(mn, x)
		}
		if mx-mn > 1e-9 {
			for i := range v {
				v[i] = (v[i] - mn) / (mx - mn)
			}
		}
		return v
	}
	p.Kick, p.Snare, p.Cymbal = norm16(a.k), norm16(a.s), norm16(a.c)
	p.Kick12, p.Snare12, p.Cymbal12 = norm12(a.k3), norm12(a.s3), norm12(a.c3)
	p.Bars = (len(bt) - 1) / 4
	if errS+errT > 0 {
		// errS is energy at triplet positions, errT at straight off-beats.
		p.Triplet = errS / (errS + errT)
	}
	// A kick also sounds in the snare's bands (the beater click, the drum's
	// body), so kicks on 1 and 3 under a 2-and-4 snare read as "snare on
	// every beat". Snares put little energy below 110 Hz, so the bleed goes
	// the other way: take the kick's share out of the snare, not the reverse
	// (which erased real kicks and left the bass guitar).
	if !kickIntoSnare {
		// Snares and toms reach down into the kick band: remove the part of
		// the kick that just mirrors the snare.
		for i := range p.Kick {
			p.Kick[i] = math.Max(0, p.Kick[i]-0.45*p.Snare[i])
		}
		p.Kick = unit16(p.Kick)
		for i := range p.Kick12 {
			p.Kick12[i] = math.Max(0, p.Kick12[i]-0.45*p.Snare12[i])
		}
		return p
	}
	for i := range p.Snare {
		p.Snare[i] = math.Max(0, p.Snare[i]-0.6*p.Kick[i])
	}
	p.Snare = unit16(p.Snare)
	for i := range p.Snare12 {
		p.Snare12[i] = math.Max(0, p.Snare12[i]-0.6*p.Kick12[i])
	}
	return p
}

// unit16 stretches a profile to 0..1 so a constant bleed floor (other
// instruments leaking into the band) doesn't look like a hit everywhere.
func unit16(v [16]float64) [16]float64 {
	mx, mn := 0.0, math.Inf(1)
	for _, x := range v {
		mx = math.Max(mx, x)
		mn = math.Min(mn, x)
	}
	if mx-mn > 1e-9 {
		for i := range v {
			v[i] = (v[i] - mn) / (mx - mn)
		}
	}
	return v
}
