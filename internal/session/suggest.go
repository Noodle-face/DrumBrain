package session

import (
	"encoding/json"
	"math"

	"github.com/Noodle-face/drumbrain/internal/groove"
	"github.com/Noodle-face/drumbrain/internal/riff"
)

// Chip is a one-tap suggestion. When Changes is set it is applied directly
// (no language model needed); otherwise Say is sent as a chat message.
type Chip struct {
	Label   string          `json:"label"`
	Say     string          `json:"say,omitempty"`
	Changes json.RawMessage `json:"changes,omitempty"`
	Why     string          `json:"why,omitempty"`
}

func chip(label, why string, changes map[string]any) Chip {
	b, _ := json.Marshal(changes)
	return Chip{Label: label, Why: why, Changes: b}
}

func styleChip(id string, tempo float64, why string) Chip {
	st, _ := groove.Lookup(id)
	return chip(st.Name, why, map[string]any{
		"tempo":          tempo,
		"time_signature": meterOr(st.Meter),
		"all_sections":   map[string]any{"style": id, "kick": "style", "snare": "style", "cymbal": "style", "cymbal_rate": "style"},
	})
}

func meterOr(m string) string {
	if m == "" {
		return "4/4"
	}
	return m
}

// RiffIdeas suggests grooves that suit a riff, with a reason in plain English.
func RiffIdeas(r *riff.Riff) []Chip {
	f := r.Feature
	t := r.Tempo
	var out []Chip
	add := func(id, why string) {
		for _, c := range out {
			st, _ := groove.Lookup(id)
			if c.Label == st.Name {
				return
			}
		}
		out = append(out, styleChip(id, math.Round(t), why))
	}
	switch {
	case r.Subdivision == "triplet" && t < 100:
		add("halftime_shuffle", "your riff swings in triplets at a relaxed tempo")
		add("shuffle", "a classic shuffle locks with triplet riffs")
		add("double_bass_triplet", "rolling triplet double bass for a heavier take")
	case r.Subdivision == "triplet":
		add("shuffle", "your riff swings in triplets")
		add("double_bass_shuffle", "a galloping triplet kick under a swung riff")
		add("double_bass_triplet", "rolling triplet double bass")
	}
	if f.GallopScore > 0.35 {
		add("gallop", "your riff gallops (da-da-DUM), so a galloping kick doubles it")
	}
	if f.TremoloScore > 0.45 && t >= 140 {
		add("blast_traditional", "fast tremolo picking is what blast beats are made for")
		add("skank", "a thrash skank beat drives fast picking without full blasting")
		add("blast_bomb", "bomb blast: blasting with a rumbling double kick")
	} else if f.TremoloScore > 0.45 {
		add("double_bass", "steady 16th picking pairs naturally with 16th double bass")
	}
	if f.LowRatio > 0.5 && f.GapRatio > 0.4 && t < 150 {
		add("breakdown", "lots of chugs with gaps between them is breakdown territory; the kick will hit every chug")
	}
	if f.Syncopation > 0.45 && t < 150 {
		add("groove_metal", "your riff is syncopated, so a kick that locks to it will groove")
		add("djent", "stop-start syncopation suits a djent-style half-time groove")
	}
	if t < 85 {
		add("doom", "at this slow tempo a big sparse doom beat lets the riff ring")
		add("halftime", "a half-time backbeat keeps a slow riff heavy")
	}
	if t >= 150 {
		add("dbeat", "a D-beat is a classic engine for fast punky riffs")
		add("skank", "the thrash skank beat suits fast riffs")
	}
	if t >= 90 && t < 160 {
		add("metal_groove", "a solid headbang backbeat works under most mid-tempo riffs")
	}
	add("rock", "the plain rock backbeat is always a safe starting point")
	if len(out) > 4 {
		out = out[:4]
	}
	return out
}

// NextSteps offers easy follow-ups after a take.
func (s *Session) NextSteps() []Chip {
	sp := s.Spec
	if len(sp.Sections) == 0 {
		return nil
	}
	sec := sp.Sections[0]
	st, _ := groove.Lookup(sec.Style)
	var out []Chip
	if s.maxIntensity() < 0.9 {
		heavier := map[string]any{"intensity": clamp01(s.maxIntensity() + 0.2)}
		if st != nil && st.Family == "metal" && !st.DoubleBass && sec.Kick == "style" {
			heavier["kick"] = "16ths"
		}
		out = append(out, chip("Heavier", "more force (and double bass for metal)", map[string]any{"all_sections": heavier}))
	}
	out = append(out, chip("Simpler", "fewer, softer notes", map[string]any{"all_sections": map[string]any{
		"intensity": clamp01(s.maxIntensity() - 0.2), "ghosts": 0, "kick": "style", "fill": map[string]any{"every": 0, "end": true}}}))
	if s.Riff != nil && sec.Kick != "follow_riff" && !(sec.Kick == "style" && st != nil && st.FollowRiff) {
		out = append(out, chip("Kick follows my riff", "the kick hits with your chugs", map[string]any{"all_sections": map[string]any{"kick": "follow_riff"}}))
	}
	if sec.Snare != "halftime" && st != nil && st.ID != "halftime" && st.ID != "breakdown" && st.ID != "doom" {
		out = append(out, chip("Half-time", "snare on beat 3: twice as heavy-feeling", map[string]any{"all_sections": map[string]any{"snare": "halftime"}}))
	}
	if sec.Fill.Every == 0 {
		out = append(out, chip("Fills every 4 bars", "a short drum run to mark each phrase", map[string]any{"all_sections": map[string]any{"fill": map[string]any{"every": 4, "end": true}}}))
	}
	if len(sp.Sections) == 1 && sp.Sections[0].Bars >= 4 {
		alt := "double_bass"
		if st != nil {
			switch st.Family {
			case "metal":
				alt = "breakdown"
				if st.ID == "breakdown" {
					alt = "double_bass"
				}
			case "punk":
				alt = "halftime"
			default:
				alt = "halftime"
				if st.ID == "halftime" {
					alt = "rock"
				}
			}
		}
		ast, _ := groove.Lookup(alt)
		out = append(out, chip("Add a "+ast.Name+" part", "a second section for contrast", map[string]any{
			"sections": []any{map[string]any{"name": "part 2", "bars": sec.Bars, "style": alt}}}))
	}
	out = append(out, chip("Another variation", "same idea, different details", map[string]any{"seed": sp.Seed + 1}))
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}
