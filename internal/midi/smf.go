// Package midi reads and writes Standard MIDI Files with no dependencies.
package midi

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
)

// Note is one drum hit. Tick is in pulses per quarter note (PPQ) units.
type Note struct {
	Tick int
	Key  uint8
	Vel  uint8
	Dur  int // ticks; 0 means a short default
}

// TempoEvent sets the tempo from Tick onwards.
type TempoEvent struct {
	Tick int
	BPM  float64
}

// Song is everything needed to write a single-track drum MIDI file.
type Song struct {
	Name    string
	PPQ     int
	Num     int // time signature numerator
	Den     int // time signature denominator (power of two)
	Channel uint8
	Tempos  []TempoEvent // must contain an event at tick 0
	Notes   []Note
}

// DrumChannel is MIDI channel 10 (zero-based 9), the General MIDI drum channel.
const DrumChannel = 9

func writeVLQ(buf *bytes.Buffer, n int) {
	if n < 0 {
		n = 0
	}
	var tmp [5]byte
	i := len(tmp) - 1
	tmp[i] = byte(n & 0x7F)
	n >>= 7
	for n > 0 {
		i--
		tmp[i] = byte(n&0x7F) | 0x80
		n >>= 7
	}
	buf.Write(tmp[i:])
}

type event struct {
	tick  int
	order int // note-offs before tempo/meta before note-ons at the same tick
	data  []byte
}

// Write encodes the song as a type-0 SMF (one track), the most widely
// accepted layout for drag-and-drop into drum plugins and DAWs.
func (s *Song) Write(w io.Writer) error {
	if s.PPQ <= 0 || s.PPQ > 0x7FFF {
		return fmt.Errorf("midi: invalid PPQ %d", s.PPQ)
	}
	if len(s.Tempos) == 0 || s.Tempos[0].Tick != 0 {
		return errors.New("midi: a tempo event at tick 0 is required")
	}
	den := s.Den
	if den == 0 {
		den = 4
	}
	denPow := int(math.Round(math.Log2(float64(den))))
	if 1<<denPow != den {
		return fmt.Errorf("midi: time signature denominator %d is not a power of two", den)
	}
	evs := make([]event, 0, len(s.Notes)*2+len(s.Tempos)+2)
	if s.Name != "" {
		name := []byte(s.Name)
		var b bytes.Buffer
		b.Write([]byte{0xFF, 0x03})
		writeVLQ(&b, len(name))
		b.Write(name)
		evs = append(evs, event{0, 1, b.Bytes()})
	}
	evs = append(evs, event{0, 1, []byte{0xFF, 0x58, 0x04, byte(s.Num), byte(denPow), 24, 8}})
	for _, t := range s.Tempos {
		if t.BPM <= 0 {
			return fmt.Errorf("midi: invalid tempo %.2f", t.BPM)
		}
		us := int(math.Round(60_000_000 / t.BPM))
		if us > 0xFFFFFF {
			us = 0xFFFFFF
		}
		if us < 1 {
			us = 1
		}
		evs = append(evs, event{t.Tick, 1, []byte{0xFF, 0x51, 0x03, byte(us >> 16), byte(us >> 8), byte(us)}})
	}
	ch := s.Channel & 0x0F
	for _, n := range s.Notes {
		if n.Tick < 0 {
			continue
		}
		dur := n.Dur
		if dur <= 0 {
			dur = s.PPQ / 8
		}
		vel := n.Vel
		if vel == 0 {
			vel = 1
		}
		if vel > 127 {
			vel = 127
		}
		evs = append(evs,
			event{n.Tick, 2, []byte{0x90 | ch, n.Key & 0x7F, vel}},
			event{n.Tick + dur, 0, []byte{0x80 | ch, n.Key & 0x7F, 0}},
		)
	}
	sort.SliceStable(evs, func(i, j int) bool {
		if evs[i].tick != evs[j].tick {
			return evs[i].tick < evs[j].tick
		}
		return evs[i].order < evs[j].order
	})
	var trk bytes.Buffer
	last := 0
	for _, e := range evs {
		writeVLQ(&trk, e.tick-last)
		trk.Write(e.data)
		last = e.tick
	}
	trk.Write([]byte{0x00, 0xFF, 0x2F, 0x00})

	bw := bufio.NewWriter(w)
	bw.WriteString("MThd")
	binary.Write(bw, binary.BigEndian, uint32(6))
	binary.Write(bw, binary.BigEndian, uint16(0))
	binary.Write(bw, binary.BigEndian, uint16(1))
	binary.Write(bw, binary.BigEndian, uint16(s.PPQ))
	bw.WriteString("MTrk")
	binary.Write(bw, binary.BigEndian, uint32(trk.Len()))
	bw.Write(trk.Bytes())
	return bw.Flush()
}

// Bytes is a convenience wrapper around Write.
func (s *Song) Bytes() ([]byte, error) {
	var b bytes.Buffer
	err := s.Write(&b)
	return b.Bytes(), err
}

// ParsedNote is a note-on read back from a file, with absolute time in seconds.
type ParsedNote struct {
	Tick    int
	Seconds float64
	Channel uint8
	Key     uint8
	Vel     uint8
}

// Parsed is the result of reading a MIDI file.
type Parsed struct {
	PPQ    int
	Num    int
	Den    int
	Tempos []TempoEvent
	Notes  []ParsedNote // sorted by tick
}

// Read parses a type 0 or type 1 SMF. Running status and SMPTE-free PPQ
// timing are supported; SMPTE time division returns an error.
func Read(r io.Reader) (*Parsed, error) {
	data, err := io.ReadAll(io.LimitReader(r, 64<<20))
	if err != nil {
		return nil, err
	}
	if len(data) < 14 || string(data[:4]) != "MThd" {
		return nil, errors.New("midi: not a MIDI file")
	}
	hlen := int(binary.BigEndian.Uint32(data[4:8]))
	if hlen < 6 || 8+hlen > len(data) {
		return nil, errors.New("midi: bad header")
	}
	ntrk := int(binary.BigEndian.Uint16(data[10:12]))
	div := int(binary.BigEndian.Uint16(data[12:14]))
	if div&0x8000 != 0 {
		return nil, errors.New("midi: SMPTE time division is not supported")
	}
	p := &Parsed{PPQ: div, Num: 4, Den: 4}
	pos := 8 + hlen
	for t := 0; t < ntrk && pos+8 <= len(data); t++ {
		if string(data[pos:pos+4]) != "MTrk" {
			return nil, errors.New("midi: bad track header")
		}
		tl := int(binary.BigEndian.Uint32(data[pos+4 : pos+8]))
		start, end := pos+8, pos+8+tl
		if end > len(data) {
			return nil, errors.New("midi: truncated track")
		}
		if err := parseTrack(data[start:end], p); err != nil {
			return nil, err
		}
		pos = end
	}
	if len(p.Tempos) == 0 || p.Tempos[0].Tick != 0 {
		p.Tempos = append([]TempoEvent{{0, 120}}, p.Tempos...)
	}
	sort.SliceStable(p.Tempos, func(i, j int) bool { return p.Tempos[i].Tick < p.Tempos[j].Tick })
	sort.SliceStable(p.Notes, func(i, j int) bool { return p.Notes[i].Tick < p.Notes[j].Tick })
	for i := range p.Notes {
		p.Notes[i].Seconds = TickToSeconds(p.Notes[i].Tick, p.PPQ, p.Tempos)
	}
	return p, nil
}

func parseTrack(b []byte, p *Parsed) error {
	i, tick := 0, 0
	var status byte
	readVLQ := func() (int, error) {
		v := 0
		for k := 0; k < 4; k++ {
			if i >= len(b) {
				return 0, errors.New("midi: truncated delta")
			}
			c := b[i]
			i++
			v = v<<7 | int(c&0x7F)
			if c < 0x80 {
				return v, nil
			}
		}
		return 0, errors.New("midi: bad variable-length value")
	}
	for i < len(b) {
		d, err := readVLQ()
		if err != nil {
			return err
		}
		tick += d
		if i >= len(b) {
			return errors.New("midi: truncated event")
		}
		c := b[i]
		if c >= 0x80 {
			status = c
			i++
		} else if status == 0 {
			return errors.New("midi: running status without status")
		}
		switch {
		case status == 0xFF:
			if i >= len(b) {
				return errors.New("midi: truncated meta")
			}
			typ := b[i]
			i++
			l, err := readVLQ()
			if err != nil || i+l > len(b) {
				return errors.New("midi: truncated meta data")
			}
			md := b[i : i+l]
			i += l
			switch typ {
			case 0x51:
				if l == 3 {
					us := int(md[0])<<16 | int(md[1])<<8 | int(md[2])
					if us > 0 {
						p.Tempos = append(p.Tempos, TempoEvent{tick, 60_000_000 / float64(us)})
					}
				}
			case 0x58:
				if l >= 2 {
					p.Num, p.Den = int(md[0]), 1<<md[1]
				}
			case 0x2F:
				return nil
			}
			status = 0
		case status == 0xF0 || status == 0xF7:
			l, err := readVLQ()
			if err != nil || i+l > len(b) {
				return errors.New("midi: truncated sysex")
			}
			i += l
			status = 0
		default:
			n := 2
			if hi := status & 0xF0; hi == 0xC0 || hi == 0xD0 {
				n = 1
			}
			if i+n > len(b) {
				return errors.New("midi: truncated channel message")
			}
			if status&0xF0 == 0x90 && b[i+1] > 0 {
				p.Notes = append(p.Notes, ParsedNote{Tick: tick, Channel: status & 0x0F, Key: b[i], Vel: b[i+1]})
			}
			i += n
		}
	}
	return nil
}

// TickToSeconds converts an absolute tick to seconds through a tempo map.
func TickToSeconds(tick, ppq int, tempos []TempoEvent) float64 {
	sec := 0.0
	prevTick := 0
	bpm := 120.0
	for _, t := range tempos {
		if t.Tick > tick {
			break
		}
		sec += float64(t.Tick-prevTick) / float64(ppq) * 60 / bpm
		prevTick, bpm = t.Tick, t.BPM
	}
	return sec + float64(tick-prevTick)/float64(ppq)*60/bpm
}
