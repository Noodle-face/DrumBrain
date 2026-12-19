package audio

import (
	"math"
)

// tempoCandidate is a scored tempo.
type tempoCandidate struct {
	BPM   float64
	Score float64
}

// autocorr returns the normalized autocorrelation of x for lags [0, maxLag].
func autocorr(x []float64, maxLag int) []float64 {
	n := len(x)
	if maxLag >= n {
		maxLag = n - 1
	}
	if maxLag < 1 {
		return nil
	}
	m, _ := meanStd(x)
	y := make([]float64, n)
	for i, v := range x {
		y[i] = v - m
	}
	out := make([]float64, maxLag+1)
	for lag := 0; lag <= maxLag; lag++ {
		s := 0.0
		for i := 0; i+lag < n; i++ {
			s += y[i] * y[i+lag]
		}
		out[lag] = s / float64(n-lag)
	}
	if out[0] > 0 {
		z := out[0]
		for i := range out {
			out[i] /= z
		}
	}
	return out
}

func interp(a []float64, x float64) float64 {
	if x < 0 || x >= float64(len(a)-1) {
		return 0
	}
	i := int(x)
	f := x - float64(i)
	return a[i]*(1-f) + a[i+1]*f
}

// estimateTempo scores candidate tempi from the onset envelope.
// hint > 0 narrows the search to ±15% of the hint.
func estimateTempo(onset []float64, frameSec, hint float64) (best tempoCandidate, all []tempoCandidate) {
	lo, hi := 40.0, 300.0
	if hint > 0 {
		lo, hi = hint*0.85, hint*1.15
	}
	maxLag := int(math.Ceil(4 * 60 / lo / frameSec))
	ac := autocorr(onset, maxLag)
	if ac == nil {
		return tempoCandidate{BPM: 120}, nil
	}
	for bpm := lo; bpm <= hi; bpm += 0.25 {
		lag := 60 / bpm / frameSec
		// Comb: reward periodicity at the beat and its multiples, and the half-beat.
		s := interp(ac, lag) + 0.5*interp(ac, 2*lag) + 0.25*interp(ac, 4*lag) + 0.25*interp(ac, lag/2)
		// Weak prior towards the range where most riffs are counted.
		// Prior: how players usually count riffs (centred near 130 BPM). A riff
		// that repeats every beat fits half and double tempo equally well, so
		// this is what breaks the tie; real ties become a question to the user.
		oct := math.Log2(bpm / 130)
		prior := math.Exp(-0.5 * oct * oct / (0.85 * 0.85))
		if hint > 0 {
			prior = 1
		}
		all = append(all, tempoCandidate{bpm, s * prior})
	}
	for _, c := range all {
		if c.Score > best.Score {
			best = c
		}
	}
	if best.BPM == 0 {
		best.BPM = 120
	}
	return best, all
}

func scoreAt(all []tempoCandidate, bpm float64) float64 {
	best := 0.0
	for _, c := range all {
		if math.Abs(c.BPM-bpm) <= 1.5 && c.Score > best {
			best = c.Score
		}
	}
	return best
}

// trackBeats runs dynamic-programming beat tracking (Ellis 2007): beats land
// on strong onsets while keeping near the tempo, so a player who speeds up or
// slows down is followed instead of being forced onto a rigid grid.
func trackBeats(onset []float64, frameSec, bpm float64) []int {
	n := len(onset)
	period := 60 / bpm / frameSec
	if n < 4 || period < 2 {
		return nil
	}
	// Local score: onset smoothed with a Gaussian of width period/32.
	sigma := math.Max(1, period/32)
	half := int(math.Ceil(3 * sigma))
	local := make([]float64, n)
	for i := 0; i < n; i++ {
		s := 0.0
		for k := -half; k <= half; k++ {
			j := i + k
			if j >= 0 && j < n {
				s += onset[j] * math.Exp(-0.5*float64(k*k)/(sigma*sigma))
			}
		}
		local[i] = s
	}
	const tightness = 100.0
	cum := make([]float64, n)
	back := make([]int, n)
	pMin := int(math.Round(period / 2))
	pMax := int(math.Round(period * 2))
	for i := 0; i < n; i++ {
		bestV, bestJ := math.Inf(-1), -1
		for j := i - pMax; j <= i-pMin; j++ {
			if j < 0 {
				continue
			}
			d := math.Log(float64(i-j) / period)
			v := cum[j] - tightness*d*d
			if v > bestV {
				bestV, bestJ = v, j
			}
		}
		if bestJ >= 0 && bestV > 0 {
			cum[i] = local[i] + bestV
			back[i] = bestJ
		} else {
			cum[i] = local[i]
			back[i] = -1
		}
	}
	// Start backtracking from the best-scoring frame near the end.
	start := n - int(period) - 1
	if start < 0 {
		start = 0
	}
	end := start
	for i := start; i < n; i++ {
		if cum[i] > cum[end] {
			end = i
		}
	}
	var beats []int
	for i := end; i >= 0; i = back[i] {
		beats = append(beats, i)
		if back[i] < 0 {
			break
		}
	}
	for l, r := 0, len(beats)-1; l < r; l, r = l+1, r-1 {
		beats[l], beats[r] = beats[r], beats[l]
	}
	// Extend backwards over any quiet lead-in at the found period.
	return beats
}

// pickPeaks finds onset peaks above an adaptive threshold.
func pickPeaks(onset []float64, frameSec, minGapSec float64) []int {
	n := len(onset)
	w := int(0.5 / frameSec)
	gap := int(math.Max(1, minGapSec/frameSec))
	var peaks []int
	pre := make([]float64, n+1)
	for i, v := range onset {
		pre[i+1] = pre[i] + v
	}
	global := percentile(onset, 0.95)
	for i := 1; i < n-1; i++ {
		v := onset[i]
		if v < onset[i-1] || v < onset[i+1] || v <= 0 {
			continue
		}
		a, b := i-w, i+w+1
		if a < 0 {
			a = 0
		}
		if b > n {
			b = n
		}
		mean := (pre[b] - pre[a]) / float64(b-a)
		if v < mean*1.4+0.06*global || v < 0.08 {
			continue
		}
		if len(peaks) > 0 && i-peaks[len(peaks)-1] < gap {
			if v > onset[peaks[len(peaks)-1]] {
				peaks[len(peaks)-1] = i
			}
			continue
		}
		peaks = append(peaks, i)
	}
	return peaks
}
