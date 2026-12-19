package audio

import (
	"math"
	"math/cmplx"
	"sort"
)

// fft is an in-place iterative radix-2 FFT. len(x) must be a power of two.
type fft struct {
	n       int
	twiddle []complex128
	rev     []int
}

func newFFT(n int) *fft {
	f := &fft{n: n, twiddle: make([]complex128, n/2), rev: make([]int, n)}
	for i := range f.twiddle {
		f.twiddle[i] = cmplx.Exp(complex(0, -2*math.Pi*float64(i)/float64(n)))
	}
	bits := 0
	for 1<<bits < n {
		bits++
	}
	for i := 0; i < n; i++ {
		r := 0
		for b := 0; b < bits; b++ {
			if i&(1<<b) != 0 {
				r |= 1 << (bits - 1 - b)
			}
		}
		f.rev[i] = r
	}
	return f
}

func (f *fft) transform(x []complex128) {
	n := f.n
	for i := 0; i < n; i++ {
		if j := f.rev[i]; i < j {
			x[i], x[j] = x[j], x[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		half := size / 2
		step := n / size
		for start := 0; start < n; start += size {
			for k := 0; k < half; k++ {
				t := f.twiddle[k*step] * x[start+k+half]
				x[start+k+half] = x[start+k] - t
				x[start+k] += t
			}
		}
	}
}

// resample decimates by an integer factor with a short windowed-sinc
// low-pass filter. It is fast and plenty for rhythm analysis.
func resample(in []float32, rate, target int) ([]float32, int) {
	factor := int(math.Round(float64(rate) / float64(target)))
	if factor <= 1 {
		out := make([]float32, len(in))
		copy(out, in)
		return out, rate
	}
	taps := factor*8 + 1
	h := make([]float64, taps)
	fc := 0.5 / float64(factor) * 0.9
	mid := taps / 2
	sum := 0.0
	for i := range h {
		x := float64(i - mid)
		s := 2 * fc
		if x != 0 {
			s = math.Sin(2*math.Pi*fc*x) / (math.Pi * x)
		}
		w := 0.54 - 0.46*math.Cos(2*math.Pi*float64(i)/float64(taps-1))
		h[i] = s * w
		sum += h[i]
	}
	for i := range h {
		h[i] /= sum
	}
	n := len(in) / factor
	out := make([]float32, n)
	for o := 0; o < n; o++ {
		c := o * factor
		acc := 0.0
		for k := 0; k < taps; k++ {
			j := c + k - mid
			if j >= 0 && j < len(in) {
				acc += h[k] * float64(in[j])
			}
		}
		out[o] = float32(acc)
	}
	return out, rate / factor
}

// spectrogram holds log-magnitude frames.
type spectrogram struct {
	frames   [][]float32 // [frame][bin]
	rate     int         // audio sample rate after resampling
	hop      int
	size     int
	frameSec float64 // seconds per hop
}

func (s *spectrogram) binHz(b int) float64 { return float64(b) * float64(s.rate) / float64(s.size) }

func (s *spectrogram) binRange(lo, hi float64) (int, int) {
	a := int(math.Ceil(lo * float64(s.size) / float64(s.rate)))
	b := int(math.Floor(hi * float64(s.size) / float64(s.rate)))
	if a < 1 {
		a = 1
	}
	if b > s.size/2 {
		b = s.size / 2
	}
	return a, b
}

func stft(x []float32, rate, size, hop int) *spectrogram {
	f := newFFT(size)
	win := make([]float64, size)
	for i := range win {
		win[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(size))
	}
	nFrames := 0
	if len(x) >= size {
		nFrames = 1 + (len(x)-size)/hop
	}
	sp := &spectrogram{frames: make([][]float32, nFrames), rate: rate, hop: hop, size: size, frameSec: float64(hop) / float64(rate)}
	buf := make([]complex128, size)
	for fi := 0; fi < nFrames; fi++ {
		off := fi * hop
		for i := 0; i < size; i++ {
			buf[i] = complex(float64(x[off+i])*win[i], 0)
		}
		f.transform(buf)
		row := make([]float32, size/2+1)
		for b := 0; b <= size/2; b++ {
			row[b] = float32(math.Log1p(100 * cmplx.Abs(buf[b])))
		}
		sp.frames[fi] = row
	}
	return sp
}

// bandFlux returns the half-wave-rectified spectral flux in a frequency band.
func (s *spectrogram) bandFlux(lo, hi float64) []float64 {
	a, b := s.binRange(lo, hi)
	out := make([]float64, len(s.frames))
	for i := 1; i < len(s.frames); i++ {
		cur, prev := s.frames[i], s.frames[i-1]
		sum := 0.0
		for k := a; k <= b; k++ {
			if d := float64(cur[k] - prev[k]); d > 0 {
				sum += d
			}
		}
		out[i] = sum
	}
	return out
}

// bandEnergy returns the mean log-magnitude in a band per frame.
func (s *spectrogram) bandEnergy(lo, hi float64) []float64 {
	a, b := s.binRange(lo, hi)
	out := make([]float64, len(s.frames))
	for i, row := range s.frames {
		sum := 0.0
		for k := a; k <= b; k++ {
			sum += float64(row[k])
		}
		out[i] = sum / float64(b-a+1)
	}
	return out
}

// normalizeOnset removes the slow-moving floor and scales to unit max.
func normalizeOnset(x []float64, frameSec float64) []float64 {
	w := int(0.25/frameSec) | 1
	out := make([]float64, len(x))
	// running mean via prefix sums
	pre := make([]float64, len(x)+1)
	for i, v := range x {
		pre[i+1] = pre[i] + v
	}
	mx := 0.0
	for i := range x {
		a := i - w
		b := i + w + 1
		if a < 0 {
			a = 0
		}
		if b > len(x) {
			b = len(x)
		}
		mean := (pre[b] - pre[a]) / float64(b-a)
		v := x[i] - mean
		if v < 0 {
			v = 0
		}
		out[i] = v
		if v > mx {
			mx = v
		}
	}
	if mx > 0 {
		for i := range out {
			out[i] /= mx
		}
	}
	return out
}

func percentile(x []float64, p float64) float64 {
	if len(x) == 0 {
		return 0
	}
	c := append([]float64(nil), x...)
	sort.Float64s(c)
	i := int(math.Round(p * float64(len(c)-1)))
	return c[i]
}

func median(x []float64) float64 { return percentile(x, 0.5) }

func meanStd(x []float64) (float64, float64) {
	if len(x) == 0 {
		return 0, 0
	}
	m := 0.0
	for _, v := range x {
		m += v
	}
	m /= float64(len(x))
	s := 0.0
	for _, v := range x {
		s += (v - m) * (v - m)
	}
	return m, math.Sqrt(s / float64(len(x)))
}

// percussive keeps the drum-like part of a spectrogram: short, broadband
// hits. Sustained sounds (bass, guitars, organ, vocals) are steady across
// time within a frequency, drums are steady across frequency within a moment,
// so a median over time estimates the sustained part and a median over
// frequency the hits; a soft mask keeps the share that belongs to the hits
// (harmonic/percussive separation, Fitzgerald 2010). In a dense mix this is
// what stops a bass line from reading as a kick drum.
func (s *spectrogram) percussive(timeLen, freqLen int) *spectrogram {
	n := len(s.frames)
	if n == 0 {
		return s
	}
	bins := len(s.frames[0])
	mag := make([][]float32, n)
	for i, row := range s.frames {
		m := make([]float32, bins)
		for b, v := range row {
			m[b] = float32((math.Exp(float64(v)) - 1) / 100)
		}
		mag[i] = m
	}
	med := func(buf []float32) float32 {
		sort.Slice(buf, func(i, j int) bool { return buf[i] < buf[j] })
		return buf[len(buf)/2]
	}
	harm := make([][]float32, n)
	for i := range harm {
		harm[i] = make([]float32, bins)
	}
	ht, hf := timeLen/2, freqLen/2
	buf := make([]float32, 0, max(timeLen, freqLen))
	for b := 0; b < bins; b++ {
		for i := 0; i < n; i++ {
			buf = buf[:0]
			for j := max(0, i-ht); j <= min(n-1, i+ht); j++ {
				buf = append(buf, mag[j][b])
			}
			harm[i][b] = med(buf)
		}
	}
	out := &spectrogram{frames: make([][]float32, n), rate: s.rate, hop: s.hop, size: s.size, frameSec: s.frameSec}
	for i := 0; i < n; i++ {
		row := make([]float32, bins)
		for b := 0; b < bins; b++ {
			buf = buf[:0]
			for k := max(0, b-hf); k <= min(bins-1, b+hf); k++ {
				buf = append(buf, mag[i][k])
			}
			p, h := float64(med(buf)), float64(harm[i][b])
			mask := 0.0
			if p+h > 0 {
				mask = p * p / (p*p + h*h)
			}
			row[b] = float32(math.Log1p(100 * float64(mag[i][b]) * mask))
		}
		out.frames[i] = row
	}
	return out
}
