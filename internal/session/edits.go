package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/Noodle-face/drumbrain/internal/audio"
	"github.com/Noodle-face/drumbrain/internal/groove"
	"github.com/Noodle-face/drumbrain/internal/kit"
	"github.com/Noodle-face/drumbrain/internal/riff"
	"github.com/Noodle-face/drumbrain/internal/spec"
)

// EditHit handles a click on the drum grid. bar counts from the first bar of
// the song (not counting a count-in bar), tick from the start of that bar.
// present says whether the grid showed a hit there. mode is:
//
//	"toggle": add a hit where there is none, remove the one that is there
//	          (clicking a cell you edited before undoes that edit)
//	"accent": a loud hit; "soft": a quiet (ghost) hit
func (s *Session) EditHit(bar, tick int, voice string, present bool, mode string) (*Reply, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !kit.Valid(kit.Voice(voice)) {
		return nil, fmt.Errorf("unknown drum %q", voice)
	}
	first := 0
	si := -1
	for i, sec := range s.Spec.Sections {
		if bar >= first && bar < first+sec.Bars {
			si = i
			break
		}
		first += sec.Bars
	}
	if si < 0 || tick < 0 {
		return nil, errors.New("that spot is outside the song")
	}
	sec := &s.Spec.Sections[si]
	local := bar - first
	found := -1
	for i, e := range sec.Edits {
		if e.Bar == local && e.Voice == voice && abs(e.Tick-tick) < groove.PPQ/8 {
			found = i
			break
		}
	}
	vel := map[string]int{"accent": 124, "soft": 48}[mode]
	switch {
	case mode == "toggle" && found >= 0:
		sec.Edits = append(sec.Edits[:found], sec.Edits[found+1:]...)
	case mode == "toggle" && present:
		sec.Edits = append(sec.Edits, specEdit(local, tick, voice, 0))
	case mode == "toggle":
		sec.Edits = append(sec.Edits, specEdit(local, tick, voice, 100))
	case found >= 0:
		sec.Edits[found].Vel = vel
	default:
		sec.Edits = append(sec.Edits, specEdit(local, tick, voice, vel))
	}
	t, err := s.rewriteCurrentLocked()
	if err != nil {
		return nil, err
	}
	return &Reply{Take: t, Explain: t.Result.Explain, Warnings: t.Result.Warnings}, nil
}

// ClearEdits removes every hit the user clicked in, in every part.
func (s *Session) ClearEdits() (*Reply, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for i := range s.Spec.Sections {
		n += len(s.Spec.Sections[i].Edits)
		s.Spec.Sections[i].Edits = nil
	}
	if n == 0 {
		return &Reply{Text: "There are no clicked-in changes to clear."}, nil
	}
	t, err := s.generateLocked("cleared edits")
	if err != nil {
		return nil, err
	}
	msg := fmt.Sprintf("Cleared your %d grid edits; back to the groove as generated.", n)
	s.say("assistant", msg)
	return &Reply{Text: msg, Take: t, Explain: t.Result.Explain, Suggestions: s.NextSteps()}, nil
}

// ApplyInPlace applies a settings change from the quick controls (tempo,
// groove, bars, feel...) to the take you're on instead of making a new take,
// and says nothing in the chat: the take list and the chat stay for real
// steps. Chat requests, ideas and Variation still make new takes.
func (s *Session) ApplyInPlace(patch json.RawMessage) (*Reply, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := spec.ApplyPatch(s.Spec, patch)
	if err != nil {
		return nil, err
	}
	next.Normalize()
	s.Spec = next
	t, err := s.rewriteCurrentLocked()
	if err != nil {
		return nil, err
	}
	return &Reply{Take: t, Explain: t.Result.Explain, Warnings: t.Result.Warnings}, nil
}

// rewriteCurrentLocked regenerates the current take from s.Spec in place:
// same number, same MIDI file. With no take yet it makes the first one.
func (s *Session) rewriteCurrentLocked() (*Take, error) {
	cur := s.current()
	if cur == nil {
		return s.generateLocked("")
	}
	res, err := s.gen(s.Spec)
	if err != nil {
		return nil, err
	}
	s.Spec = res.Spec
	data, err := res.Song.Bytes()
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(cur.File, data, 0o644); err != nil {
		return nil, err
	}
	cur.Spec, cur.Result, cur.Summary = res.Spec.Clone(), res, summarize(res.Spec)
	_ = s.saveLocked()
	return cur, nil
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func specEdit(bar, tick int, voice string, vel int) spec.Edit {
	return spec.Edit{Bar: bar, Tick: tick, Voice: voice, Vel: vel}
}

// ShiftRiff moves beat 1 of the loaded riff by delta beats (0.5 = an 8th
// note later). Use it when the riff starts with a pickup, or when the drums
// sound shifted against the riff.
func (s *Session) ShiftRiff(delta float64) (*Reply, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Riff == nil {
		return nil, errors.New("load a riff first")
	}
	num, _, _ := spec.ParseMeter(s.Spec.TimeSignature)
	shift := s.Riff.Shift + delta
	if shift < -4 || shift > 8 {
		return nil, errors.New("that's as far as beat 1 can move")
	}
	audio.ShiftDownbeat(s.Riff, shift, num)
	t, err := s.generateLocked("moved beat 1")
	if err != nil {
		return nil, err
	}
	var msg string
	switch {
	case shift == 0:
		msg = "Beat 1 is back where I first heard it."
	default:
		dir := "later"
		if delta < 0 {
			dir = "earlier"
		}
		msg = fmt.Sprintf("Moved beat 1 of your riff %s %s (now %s from where I first heard it). Press ▶ to check it lines up.", beatWords(math.Abs(delta)), dir, beatWords(shift))
	}
	s.say("assistant", msg)
	return &Reply{Text: msg, Take: t, Explain: t.Result.Explain, Warnings: t.Result.Warnings, Suggestions: s.NextSteps()}, nil
}

// beatWords says a beat count the way a non-drummer would.
func beatWords(b float64) string {
	sign := ""
	if b < 0 {
		sign, b = "-", -b
	}
	switch b {
	case 0.25:
		return sign + "a 16th note"
	case 0.5:
		return sign + "half a beat"
	case 1:
		return sign + "1 beat"
	}
	return fmt.Sprintf("%s%g beats", sign, b)
}

// LoadPartRiff loads a riff for one part of the song ("this is my chorus
// riff"). The part's kick can then follow it, and playback plays it under
// that part. A part that doesn't exist yet is added, sized to the riff.
func (s *Session) LoadPartRiff(part string, r *riff.Riff) (*Reply, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := strings.ToLower(strings.TrimSpace(part))
	num, _, _ := spec.ParseMeter(s.Spec.TimeSignature)
	bars := int(math.Max(1, math.Ceil(r.Beats/float64(num)-1e-6)))
	idx := -1
	for i, sec := range s.Spec.Sections {
		if strings.EqualFold(sec.Name, part) {
			idx = i
		}
	}
	if s.PartRiffs == nil {
		s.PartRiffs = map[string]*riff.Riff{}
	}
	s.PartRiffs[key] = r
	if idx < 0 {
		patch, _ := json.Marshal(map[string]any{"sections": []any{map[string]any{"name": part, "bars": bars}}})
		next, err := spec.ApplyPatch(s.Spec, patch)
		if err != nil {
			return nil, err
		}
		next.Normalize()
		s.Spec = next
	}
	t, err := s.generateLocked("part riff")
	if err != nil {
		return nil, err
	}
	feel := map[string]string{"16th": "straight", "triplet": "triplet/shuffle"}[r.Subdivision]
	msg := fmt.Sprintf("Got your %s riff: about %.0f BPM, %d bar%s, %s feel. ", part, r.Tempo, bars, plural(bars), feel)
	if math.Abs(r.Tempo-s.Spec.Tempo) > s.Spec.Tempo*0.04 {
		msg += fmt.Sprintf("The song is at %.0f BPM, so in playback the riff may drift against the drums. ", s.Spec.Tempo)
	}
	msg += "Want the kick to lock to it?"
	s.say("assistant", msg)
	name := part
	if idx >= 0 {
		name = s.Spec.Sections[idx].Name
	}
	lock, _ := json.Marshal(map[string]any{"sections": []any{map[string]any{"name": name, "kick": "follow_riff"}}})
	chips := append([]Chip{{Label: "Kick follows the " + part + " riff", Why: "the kick plays with your chugs in that part", Changes: lock}}, s.NextSteps()...)
	return &Reply{Text: msg, Take: t, Explain: t.Result.Explain, Warnings: t.Result.Warnings, Suggestions: chips}, nil
}

// SongTempo is the current tempo in BPM.
func (s *Session) SongTempo() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Spec.Tempo
}
