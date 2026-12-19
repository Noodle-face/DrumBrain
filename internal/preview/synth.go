// Package preview renders drum hits to audio with a tiny built-in synth, so a
// take can be auditioned without any drum plugin.
package preview

import (
	"math"
	"math/rand"

	"github.com/Noodle-face/drumbrain/internal/kit"
)

// Hit is one stroke placed in seconds.
type Hit struct {
	Time  float64
	Voice kit.Voice
	Vel   int
}

type voiceBank struct {
	rate   int
	sounds map[kit.Voice][]float32
}

func expEnv(n, rate int, tau float64) []float64 {
	e := make([]float64, n)
	for i := range e {
		e[i] = math.Exp(-float64(i) / (tau * float64(rate)))
	}
	return e
}

func newBank(rate int) *voiceBank {
	rng := rand.New(rand.NewSource(11))
	noise := func(n int) []float64 {
		x := make([]float64, n)
		for i := range x {
			x[i] = rng.Float64()*2 - 1
		}
		return x
	}
	hp := func(x []float64, a float64) []float64 { // one-pole high-pass
		y := make([]float64, len(x))
		prevX, prevY := 0.0, 0.0
		for i, v := range x {
			prevY = a * (prevY + v - prevX)
			prevX = v
			y[i] = prevY
		}
		return y
	}
	toF := func(x []float64, gain float64) []float32 {
		out := make([]float32, len(x))
		for i, v := range x {
			out[i] = float32(v * gain)
		}
		return out
	}
	secs := func(s float64) int { return int(s * float64(rate)) }
	b := &voiceBank{rate: rate, sounds: map[kit.Voice][]float32{}}

	{ // kick: pitch-swept sine plus click
		n := secs(0.35)
		x := make([]float64, n)
		ph := 0.0
		env := expEnv(n, rate, 0.09)
		for i := range x {
			t := float64(i) / float64(rate)
			f := 48 + 110*math.Exp(-t*35)
			ph += 2 * math.Pi * f / float64(rate)
			x[i] = math.Sin(ph)*env[i] + 0.25*(rng.Float64()*2-1)*math.Exp(-t*600)
		}
		b.sounds[kit.Kick] = toF(x, 0.95)
	}
	snare := func(tone, tau, ng float64) []float64 {
		n := secs(0.3)
		x := make([]float64, n)
		nz := hp(noise(n), 0.85)
		for i := range x {
			t := float64(i) / float64(rate)
			x[i] = 0.55*math.Sin(2*math.Pi*tone*t)*math.Exp(-t/0.04) + ng*nz[i]*math.Exp(-t/tau)
		}
		return x
	}
	b.sounds[kit.Snare] = toF(snare(185, 0.09, 0.9), 0.7)
	b.sounds[kit.Ghost] = b.sounds[kit.Snare]
	b.sounds[kit.Clap] = toF(snare(1100, 0.07, 1.0), 0.55)
	{ // side stick: short woody click
		n := secs(0.08)
		x := make([]float64, n)
		for i := range x {
			t := float64(i) / float64(rate)
			x[i] = math.Sin(2*math.Pi*1700*t) * math.Exp(-t/0.012)
		}
		b.sounds[kit.SideStick] = toF(x, 0.5)
	}
	metal := func(dur, tau, a, gain float64) []float32 {
		n := secs(dur)
		x := hp(hp(noise(n), a), a)
		e := expEnv(n, rate, tau)
		for i := range x {
			x[i] *= e[i]
		}
		return toF(x, gain)
	}
	b.sounds[kit.HiHat] = metal(0.08, 0.025, 0.97, 0.35)
	b.sounds[kit.PedalHiHat] = metal(0.06, 0.015, 0.97, 0.25)
	b.sounds[kit.OpenHiHat] = metal(0.45, 0.16, 0.96, 0.3)
	b.sounds[kit.Ride] = metal(0.7, 0.3, 0.93, 0.18)
	b.sounds[kit.RideBell] = func() []float32 {
		n := secs(0.8)
		x := make([]float64, n)
		for i := range x {
			t := float64(i) / float64(rate)
			x[i] = (math.Sin(2*math.Pi*1250*t) + 0.6*math.Sin(2*math.Pi*1874*t) + 0.4*math.Sin(2*math.Pi*2911*t)) * math.Exp(-t/0.35)
		}
		return toF(x, 0.12)
	}()
	b.sounds[kit.Crash] = metal(1.6, 0.6, 0.9, 0.3)
	b.sounds[kit.Crash2] = metal(1.4, 0.5, 0.88, 0.28)
	b.sounds[kit.China] = metal(1.0, 0.35, 0.8, 0.34)
	b.sounds[kit.Splash] = metal(0.5, 0.15, 0.9, 0.25)
	b.sounds[kit.Tambourine] = metal(0.15, 0.05, 0.98, 0.25)
	tom := func(f float64) []float32 {
		n := secs(0.5)
		x := make([]float64, n)
		ph := 0.0
		for i := range x {
			t := float64(i) / float64(rate)
			ph += 2 * math.Pi * f * (1 + 0.35*math.Exp(-t*25)) / float64(rate)
			x[i] = math.Sin(ph) * math.Exp(-t/0.16)
		}
		return toF(x, 0.75)
	}
	b.sounds[kit.TomHi] = tom(210)
	b.sounds[kit.TomMid] = tom(160)
	b.sounds[kit.TomLow] = tom(120)
	b.sounds[kit.TomFloor] = tom(90)
	{
		n := secs(0.25)
		x := make([]float64, n)
		for i := range x {
			t := float64(i) / float64(rate)
			x[i] = (math.Sin(2*math.Pi*540*t) + math.Sin(2*math.Pi*800*t)) * math.Exp(-t/0.06)
		}
		b.sounds[kit.Cowbell] = toF(x, 0.2)
	}
	return b
}

// Render mixes hits into a mono buffer of the given length (seconds) and
// normalizes it to avoid clipping.
func Render(hits []Hit, length float64, rate int) []float32 {
	b := newBank(rate)
	n := int(length*float64(rate)) + 1
	out := make([]float32, n)
	for _, h := range hits {
		s := b.sounds[h.Voice]
		if s == nil {
			continue
		}
		start := int(h.Time * float64(rate))
		if start < 0 || start >= n {
			continue
		}
		g := float32(math.Pow(float64(h.Vel)/127, 1.6))
		for i, v := range s {
			j := start + i
			if j >= n {
				break
			}
			out[j] += v * g
		}
	}
	peak := float32(0)
	for _, v := range out {
		if v > peak {
			peak = v
		} else if -v > peak {
			peak = -v
		}
	}
	if peak > 0.98 {
		k := 0.98 / peak
		for i := range out {
			out[i] *= k
		}
	}
	return out
}
