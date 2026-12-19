// Package audio decodes audio and analyses riffs and reference songs.
package audio

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

// Clip is mono audio as float32 samples in [-1, 1].
type Clip struct {
	Samples    []float32
	SampleRate int
	Clipped    bool // the source had samples at full scale
}

// Duration in seconds.
func (c *Clip) Duration() float64 {
	if c.SampleRate == 0 {
		return 0
	}
	return float64(len(c.Samples)) / float64(c.SampleRate)
}

// Slice returns the part of the clip between two times (seconds). end <= 0 means to the end.
func (c *Clip) Slice(start, end float64) *Clip {
	a := int(math.Max(0, start) * float64(c.SampleRate))
	b := len(c.Samples)
	if end > 0 {
		b = int(end * float64(c.SampleRate))
	}
	if a > len(c.Samples) {
		a = len(c.Samples)
	}
	if b > len(c.Samples) {
		b = len(c.Samples)
	}
	if b < a {
		b = a
	}
	return &Clip{Samples: c.Samples[a:b], SampleRate: c.SampleRate, Clipped: c.Clipped}
}

// DecodeWAV reads PCM (8/16/24/32-bit) or IEEE float (32/64-bit) WAV data,
// including WAVE_FORMAT_EXTENSIBLE, and mixes all channels to mono.
func DecodeWAV(r io.Reader) (*Clip, error) {
	data, err := io.ReadAll(io.LimitReader(r, 2<<30))
	if err != nil {
		return nil, err
	}
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return nil, errors.New("not a WAV file")
	}
	var (
		format   uint16
		channels int
		rate     int
		bits     int
		pcm      []byte
		haveFmt  bool
	)
	pos := 12
	for pos+8 <= len(data) {
		id := string(data[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		body := pos + 8
		end := body + size
		if end > len(data) || size < 0 {
			end = len(data) // tolerate a truncated last chunk
		}
		switch id {
		case "fmt ":
			if end-body < 16 {
				return nil, errors.New("WAV fmt chunk too short")
			}
			f := data[body:end]
			format = binary.LittleEndian.Uint16(f[0:2])
			channels = int(binary.LittleEndian.Uint16(f[2:4]))
			rate = int(binary.LittleEndian.Uint32(f[4:8]))
			bits = int(binary.LittleEndian.Uint16(f[14:16]))
			if format == 0xFFFE && len(f) >= 26 {
				format = binary.LittleEndian.Uint16(f[24:26])
			}
			haveFmt = true
		case "data":
			pcm = data[body:end]
		}
		pos = body + size + size%2
	}
	if !haveFmt || pcm == nil {
		return nil, errors.New("WAV file is missing its fmt or data chunk")
	}
	if channels < 1 || rate < 1000 || rate > 768000 {
		return nil, fmt.Errorf("unsupported WAV layout: %d channels at %d Hz", channels, rate)
	}
	bps := bits / 8
	if bps == 0 {
		return nil, fmt.Errorf("unsupported WAV bit depth %d", bits)
	}
	frame := bps * channels
	n := len(pcm) / frame
	out := make([]float32, n)
	clipped := false
	var read func(b []byte) float64
	switch {
	case format == 1 && bits == 8:
		read = func(b []byte) float64 { return (float64(b[0]) - 128) / 128 }
	case format == 1 && bits == 16:
		read = func(b []byte) float64 { return float64(int16(binary.LittleEndian.Uint16(b))) / 32768 }
	case format == 1 && bits == 24:
		read = func(b []byte) float64 {
			v := int32(b[0]) | int32(b[1])<<8 | int32(int8(b[2]))<<16
			return float64(v) / 8388608
		}
	case format == 1 && bits == 32:
		read = func(b []byte) float64 { return float64(int32(binary.LittleEndian.Uint32(b))) / 2147483648 }
	case format == 3 && bits == 32:
		read = func(b []byte) float64 { return float64(math.Float32frombits(binary.LittleEndian.Uint32(b))) }
	case format == 3 && bits == 64:
		read = func(b []byte) float64 { return math.Float64frombits(binary.LittleEndian.Uint64(b)) }
	default:
		return nil, fmt.Errorf("unsupported WAV encoding (format %d, %d-bit); export as 16- or 24-bit PCM", format, bits)
	}
	inv := 1 / float64(channels)
	for i := 0; i < n; i++ {
		s := 0.0
		base := i * frame
		for c := 0; c < channels; c++ {
			v := read(pcm[base+c*bps:])
			if v >= 0.999 || v <= -0.999 {
				clipped = true
			}
			s += v
		}
		out[i] = float32(s * inv)
	}
	return &Clip{Samples: out, SampleRate: rate, Clipped: clipped}, nil
}

// EncodeWAV writes 16-bit mono PCM.
func EncodeWAV(w io.Writer, samples []float32, rate int) error {
	n := len(samples)
	hdr := make([]byte, 44)
	copy(hdr[0:], "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:], uint32(36+n*2))
	copy(hdr[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(hdr[16:], 16)
	binary.LittleEndian.PutUint16(hdr[20:], 1)
	binary.LittleEndian.PutUint16(hdr[22:], 1)
	binary.LittleEndian.PutUint32(hdr[24:], uint32(rate))
	binary.LittleEndian.PutUint32(hdr[28:], uint32(rate*2))
	binary.LittleEndian.PutUint16(hdr[32:], 2)
	binary.LittleEndian.PutUint16(hdr[34:], 16)
	copy(hdr[36:], "data")
	binary.LittleEndian.PutUint32(hdr[40:], uint32(n*2))
	if _, err := w.Write(hdr); err != nil {
		return err
	}
	buf := make([]byte, n*2)
	for i, s := range samples {
		v := math.Max(-1, math.Min(1, float64(s)))
		binary.LittleEndian.PutUint16(buf[i*2:], uint16(int16(v*32767)))
	}
	_, err := w.Write(buf)
	return err
}

// FromFloat32LE builds a clip from raw little-endian float32 mono samples
// (what the GUI sends after decoding any format in the browser).
func FromFloat32LE(b []byte, rate int) (*Clip, error) {
	if len(b)%4 != 0 {
		return nil, errors.New("raw audio length is not a multiple of 4 bytes")
	}
	if rate < 1000 || rate > 768000 {
		return nil, fmt.Errorf("bad sample rate %d", rate)
	}
	n := len(b) / 4
	out := make([]float32, n)
	clipped := false
	for i := 0; i < n; i++ {
		v := math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
		if v != v { // NaN
			v = 0
		}
		if v >= 0.999 || v <= -0.999 {
			clipped = true
		}
		out[i] = v
	}
	return &Clip{Samples: out, SampleRate: rate, Clipped: clipped}, nil
}
