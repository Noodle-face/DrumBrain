package audio

import (
	"math"
	"testing"

	"github.com/Noodle-face/drumbrain/internal/riff"
)

func TestShiftDownbeat(t *testing.T) {
	// 120 BPM; the player starts with an 8th-note pickup at 0.25 s, then chugs on every beat.
	r := &riff.Riff{Tempo: 120}
	for i := 0; i <= 16; i++ {
		r.BeatTimes = append(r.BeatTimes, float64(i)*0.5)
	}
	r.Attacks = []riff.Event{{Time: 0.25, Strength: 1}}
	for i := 1; i < 16; i++ {
		r.Attacks = append(r.Attacks, riff.Event{Time: float64(i) * 0.5, Strength: 1, Low: true})
	}
	PlaceAttacks(r, r.Attacks, 4)
	if r.Events[0].Beat != 0.5 {
		t.Fatalf("before: first note at beat %v", r.Events[0].Beat)
	}
	// Beat 1 is really the first chug (0.5 s): one beat later.
	ShiftDownbeat(r, 1, 4)
	if r.Events[0].Beat != 0 || math.Abs(r.Events[0].Time-0.5) > 1e-9 || r.SecondsAtBeat(0) != 0.5 {
		t.Fatalf("after +1: first event %+v, beat 1 at %v s", r.Events[0], r.SecondsAtBeat(0))
	}
	// Half a beat later: the pickup becomes beat 1 and the chugs land on the "and"s.
	ShiftDownbeat(r, 0.5, 4)
	if math.Abs(r.SecondsAtBeat(0)-0.25) > 1e-9 || r.Events[0].Beat != 0 || r.Events[1].Beat != 0.5 {
		t.Fatalf("after +0.5: beat 1 at %v s, events %+v", r.SecondsAtBeat(0), r.Events[:2])
	}
	// Half a beat earlier than the analysis: beat 1 before the recording starts.
	ShiftDownbeat(r, -0.5, 4)
	if math.Abs(r.SecondsAtBeat(0)-(-0.25)) > 1e-9 || r.Events[0].Beat != 1 {
		t.Fatalf("after -0.5: beat 1 at %v s, first event %+v", r.SecondsAtBeat(0), r.Events[0])
	}
	// Back to the analysis.
	ShiftDownbeat(r, 0, 4)
	if r.Events[0].Beat != 0.5 || r.Shift != 0 {
		t.Fatalf("reset: %+v", r.Events[0])
	}
}
