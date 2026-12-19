package midi

import (
	"bytes"
	"math"
	"testing"
)

func TestRoundTripWithTempoMap(t *testing.T) {
	s := Song{Name: "t", PPQ: 480, Num: 7, Den: 8, Channel: DrumChannel,
		Tempos: []TempoEvent{{0, 120}, {960, 60}},
		Notes:  []Note{{Tick: 0, Key: 36, Vel: 100}, {Tick: 960, Key: 38, Vel: 90}, {Tick: 1440, Key: 42, Vel: 70}}}
	b, err := s.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	p, err := Read(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if p.Num != 7 || p.Den != 8 || len(p.Notes) != 3 || p.Notes[1].Key != 38 || p.Notes[0].Channel != DrumChannel {
		t.Fatalf("parsed %+v", p)
	}
	// 2 beats at 120 = 1 s, then 1 beat at 60 = 1 s
	if math.Abs(p.Notes[1].Seconds-1) > 1e-6 || math.Abs(p.Notes[2].Seconds-2) > 1e-6 {
		t.Fatalf("times %v %v", p.Notes[1].Seconds, p.Notes[2].Seconds)
	}
}
