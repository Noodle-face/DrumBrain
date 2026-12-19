package session

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Noodle-face/drumbrain/internal/groove"
)

// glossary explains drum words for non-drummers.
var glossary = map[string]string{
	"kick":              "The kick (bass drum) is the big low drum played with a foot pedal: the 'boom'.",
	"bass drum":         "The bass drum (kick) is the big low drum played with a foot pedal: the 'boom'.",
	"snare":             "The snare is the sharp 'crack' drum in front of the drummer; it usually marks beats 2 and 4.",
	"hi-hat":            "The hi-hat is a pair of small cymbals that ticks out the time. Closed it's a tight 'tss'; open it rings.",
	"hihat":             "The hi-hat is a pair of small cymbals that ticks out the time. Closed it's a tight 'tss'; open it rings.",
	"ride":              "The ride is a big cymbal used to keep time with a 'ping' instead of the hi-hat's 'tss'. Its bell is a brighter 'ding'.",
	"crash":             "A crash cymbal is the loud splashy accent, usually hit at the start of a section or a big moment.",
	"china":             "A china is a trashy, aggressive cymbal used a lot in metal breakdowns.",
	"ghost note":        "Ghost notes are very quiet snare taps between the main hits. You feel them more than hear them; they make a groove funky.",
	"fill":              "A fill is a short drum run (often around the toms) at the end of a phrase that leads into the next part.",
	"backbeat":          "The backbeat is the snare on beats 2 and 4. It's what you clap along to in most rock and pop.",
	"half time":         "Half-time moves the snare from 2 and 4 to beat 3, so the song feels twice as slow and heavy without changing the tempo.",
	"double time":       "Double-time plays the groove twice as fast over the same tempo, for extra energy.",
	"double bass":       "Double bass (double kick) means two kick pedals, so the kick can play fast continuous notes: that metal rumble.",
	"blast beat":        "A blast beat is the fastest metal beat: kick, snare and cymbal hammering continuously.",
	"gallop":            "A gallop is a 'da-da-DUM' rhythm (an 8th then two 16ths) like a running horse.",
	"shuffle":           "A shuffle is a 'long-short, long-short' swinging feel, used in blues and boogie.",
	"swing":             "Swing makes pairs of notes uneven (long-short) instead of even, giving a bouncy feel.",
	"bpm":               "BPM (beats per minute) is the tempo: how fast you'd tap your foot.",
	"time signature":    "The time signature says how many beats are in a bar: 4/4 is four beats, 3/4 is three (a waltz), 7/8 is seven quick ones.",
	"tom":               "Toms are the tuned drums around the kit, used mostly for fills and tribal grooves.",
	"cross stick":       "Cross-stick is a soft woody 'click' made by laying the stick across the snare; used in ballads, bossa nova and reggae.",
	"triplet":           "A triplet splits a beat into three equal notes instead of two or four; it gives a rolling feel.",
	"syncopation":       "Syncopation puts notes between the beats instead of on them, which makes a rhythm feel pushed or funky.",
	"four on the floor": "Four on the floor means a kick on every beat: the steady thump of disco and dance music.",
	"breakdown":         "A breakdown is the heavy half-time section in metal and hardcore where the kick follows the chugs. The mosh part.",
	"intensity":         "Intensity is how hard and how busy the drummer plays.",
	"linear fill":       "A linear fill plays one drum at a time, never two together: snare, tom, kick, tom... It sounds fast and precise and is common in prog and modern metal.",
	"pickup":            "A pickup is a note or two played just before beat 1, leading into the riff. If your riff has one, move beat 1 later with the buttons above the grid.",
	"downbeat":          "The downbeat is beat 1 of a bar, where the music feels like it lands.",
	"two step":          "The two-step is the fast hardcore pit beat: kick on 1 and 3, snare on 2 and 4, with a crash on every beat.",
	"odd time":          "Odd time means bars that aren't counted in 4s, like 7/4 (seven beats) or 5/4. Prog and math metal use it a lot.",
}

// glossaryAnswer explains the longest drum word in text ("what's a ghost
// note?"), or returns "".
func glossaryAnswer(text string) string {
	t := strings.ToLower(text)
	best := ""
	for term := range glossary {
		if strings.Contains(t, term) && len(term) > len(best) {
			best = term
		}
	}
	return glossary[best]
}

var (
	reBPM        = regexp.MustCompile(`(?i)(\d{2,3}(?:\.\d+)?)\s*(?:bpm|beats per minute)|(?:tempo|at|to)\s+(\d{2,3})\b`)
	reMeter      = regexp.MustCompile(`\b(\d{1,2})\s*/\s*(2|4|8|16)\b`)
	reBars       = regexp.MustCompile(`(?i)\b(\d{1,3})\s*bars?\b`)
	reFillN      = regexp.MustCompile(`(?i)fills?\s+every\s+(\d{1,2})`)
	reCrashEvery = regexp.MustCompile(`(?i)crash(?:es)?\s+(?:on\s+1\s+)?every\s+(?:(\d+)\s+)?bars?`)
	reCrashOn    = regexp.MustCompile(`(?i)(?:crash|cymbal|accent)\w*\s+(?:accents?\s+)?on\s+(?:the\s+)?([0-9 ,and&]+)`)
	reNewPart    = regexp.MustCompile(`(?i)\b(?:add|new|then|plus|and)\s+(?:a|an|the)?\s*(intro|verse|pre-?chorus|chorus|bridge|breakdown|outro|solo|middle|part|section)\b`)
	reQuestion   = regexp.MustCompile(`(?i)^\s*(what(?:'s| is| are| does)|explain|define|meaning of)\b`)
)

// fallbackParse understands common requests without a language model. It
// returns a patch, a reply, and whether anything was understood.
func (s *Session) fallbackParse(text string) (patch map[string]any, reply string, questions []string, ok bool) {
	t := strings.ToLower(text)
	patch = map[string]any{}
	all := map[string]any{}
	sec := map[string]any{}
	var said []string

	// Questions about words.
	if reQuestion.MatchString(t) {
		if exp := glossaryAnswer(t); exp != "" {
			return nil, exp, nil, true
		}
		if st := groove.Match(t); st != nil {
			return nil, st.Name + ": " + st.Description, nil, true
		}
	}

	if st := groove.Match(t); st != nil {
		sec["style"] = st.ID
		said = append(said, "switched to "+st.Name)
		if s.Riff == nil && !reBPM.MatchString(t) {
			mid := float64(st.Tempo[0]+st.Tempo[1]) / 2
			if s.Spec.Tempo < float64(st.Tempo[0]) || s.Spec.Tempo > float64(st.Tempo[1]) {
				patch["tempo"] = mid
			}
		}
		if st.Meter != "" {
			patch["time_signature"] = st.Meter
		}
	}
	if m := reBPM.FindStringSubmatch(t); m != nil {
		v := m[1]
		if v == "" {
			v = m[2]
		}
		if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 30 && f <= 400 {
			patch["tempo"] = f
			said = append(said, fmt.Sprintf("tempo %.0f BPM", f))
		}
	} else if strings.Contains(t, "faster") || strings.Contains(t, "speed up") {
		patch["tempo"] = s.Spec.Tempo + 10
		said = append(said, fmt.Sprintf("tempo up to %.0f", s.Spec.Tempo+10))
	} else if strings.Contains(t, "slower") || strings.Contains(t, "slow down") {
		patch["tempo"] = s.Spec.Tempo - 10
		said = append(said, fmt.Sprintf("tempo down to %.0f", s.Spec.Tempo-10))
	}
	if m := reMeter.FindStringSubmatch(t); m != nil {
		patch["time_signature"] = m[1] + "/" + m[2]
		said = append(said, m[1]+"/"+m[2]+" time")
	}
	for _, m := range reBars.FindAllStringSubmatchIndex(t, -1) {
		before := strings.TrimSpace(t[:m[0]])
		if strings.HasSuffix(before, "every") || strings.HasSuffix(before, "each") || strings.HasSuffix(before, "per") || strings.HasSuffix(before, "last") {
			continue // "a fill every 4 bars" is not a length
		}
		if n, _ := strconv.Atoi(t[m[2]:m[3]]); n > 0 {
			sec["bars"] = n
			said = append(said, fmt.Sprintf("%d bars", n))
			break
		}
	}
	switch {
	case containsAny(t, "double bass", "double kick", "double-bass", "double-kick", "dbl bass"):
		if !containsAny(t, "no double", "without double", "remove double", "less double") {
			if st, _ := sec["style"].(string); strings.HasPrefix(st, "blast") || (st == "" && strings.HasPrefix(s.Spec.Sections[0].Style, "blast")) {
				sec["style"] = "blast_bomb" // a blast with double bass is a bomb blast
				for i := range said {
					if strings.HasPrefix(said[i], "switched to") {
						said[i] = "switched to a Bomb blast (a blast beat with double bass)"
					}
				}
				if len(said) == 0 || !strings.Contains(said[0], "Bomb") {
					said = append(said, "a Bomb blast (a blast beat with double bass)")
				}
			} else {
				sec["kick"] = "16ths"
				said = append(said, "double bass on the kick")
			}
		} else {
			sec["kick"] = "style"
			said = append(said, "dropped the double bass")
		}
	case containsAny(t, "follow my riff", "follows my riff", "follow the riff", "follows the riff", "follow riff", "with the chugs", "match my riff", "lock to"):
		sec["kick"] = "follow_riff"
		said = append(said, "kick follows your riff")
	case strings.Contains(t, "gallop") && sec["style"] == nil:
		sec["kick"] = "gallop"
		said = append(said, "galloping kick")
	}
	if containsAny(t, "half time", "halftime", "half-time") && sec["style"] == nil {
		sec["snare"] = "halftime"
		said = append(said, "half-time snare")
	}
	if containsAny(t, "double time", "double-time") {
		sec["snare"] = "offbeats"
		sec["kick"] = "quarters"
		said = append(said, "double-time feel")
	}
	switch {
	case containsAny(t, "no fill", "without fill", "remove fill", "remove the fill", "no more fill", "fills off", "fill off",
		"turn off fill", "turn off the fill", "turn the fills off", "turn the fill off", "stop the fill", "lose the fill",
		"get rid of the fill", "get rid of fill", "kill the fill", "drop the fill"):
		sec["fill"] = map[string]any{"every": 0, "end": false}
		said = append(said, "no fills")
	case reFillN.MatchString(t):
		n, _ := strconv.Atoi(reFillN.FindStringSubmatch(t)[1])
		sec["fill"] = map[string]any{"every": n}
		said = append(said, fmt.Sprintf("a fill every %d bars", n))
	case containsAny(t, "fill at the end", "add a fill", "with a fill", "end with a fill", "ending fill", "fill to end", "fill to finish"):
		sec["fill"] = map[string]any{"end": true}
		said = append(said, "a fill at the end")
	case containsAny(t, "add fill", "add some fill", "more fill", "with fill", "fills on", "fill on",
		"turn on fill", "turn on the fill", "turn the fills on", "bring back the fill", "fills"):
		sec["fill"] = map[string]any{"every": 4, "end": true}
		said = append(said, "fills every 4 bars")
	}
	// Kinds of fill: "linear fills", "a snare roll", "double bass fill"...
	for _, f := range []struct {
		words     []string
		typ, said string
	}{
		{[]string{"linear fill"}, "linear", "linear fills (one drum at a time)"},
		{[]string{"double bass fill", "double kick fill", "toms over double bass"}, "double_bass_toms", "tom fills over double bass"},
		{[]string{"triplet fill", "triplet tom"}, "triplet_toms", "triplet tom fills"},
		{[]string{"snare roll", "snare fill"}, "snare", "snare-roll fills"},
		{[]string{"tom fill", "toms fill", "fill on the toms", "fills on the toms"}, "toms", "tom fills"},
		{[]string{"blast fill"}, "blast", "blast fills"},
		{[]string{"stop fill", "hit and stop", "stop hit", "choke"}, "crash_stop", "a big hit and stop at the end"},
	} {
		if containsAny(t, f.words...) {
			fill, _ := sec["fill"].(map[string]any)
			if fill == nil {
				fill = map[string]any{"end": true}
			}
			fill["type"] = f.typ
			sec["fill"] = fill
			said = append(said, f.said)
			break
		}
	}
	// Two crash cymbals (left/right) or just one.
	switch {
	case containsAny(t, "two crashes", "2 crashes", "both crashes", "alternate crash", "alternating crash", "alternate between crash", "second crash", "crash 2", "left and right crash"):
		patch["two_crashes"] = true
		said = append(said, "crashes switch between two crash cymbals")
	case containsAny(t, "one crash cymbal", "single crash", "just one crash cymbal", "only one crash cymbal", "same crash"):
		patch["two_crashes"] = false
		said = append(said, "one crash cymbal")
	}
	// Crashes off altogether, or back on.
	crashesOff := containsAny(t, "no crash", "without crash", "remove crash", "remove the crash", "no more crash", "crashes off", "crash off",
		"turn off crash", "turn off the crash", "turn the crashes off", "turn the crash off", "lose the crash", "get rid of the crash",
		"get rid of crash", "kill the crash", "drop the crash", "stop the crash")
	if crashesOff {
		sec["no_crashes"] = true
		said = append(said, "no crashes")
	} else if containsAny(t, "crash") && !containsAny(t, "crash cymbal", "single crash", "one crash", "fewer crash", "less crash", "too many crash", "crash 2", "second crash") {
		// Any other crash request ("crash every 2 bars", "crashes on", "add crashes") turns them back on.
		sec["no_crashes"] = false
		if containsAny(t, "crashes on", "crash on", "turn on crash", "turn on the crash", "turn the crashes on", "crashes back", "crash back", "add crash", "bring back the crash", "with crash") && !containsAny(t, "crash only") && !reCrashEvery.MatchString(t) && !reCrashOn.MatchString(t) {
			said = append(said, "crashes back on")
		}
	}
	switch m := reCrashEvery.FindStringSubmatch(t); {
	case crashesOff:
	case m != nil:
		n, _ := strconv.Atoi(m[1])
		if m[1] == "" {
			n = 1 // "a crash every bar"
		}
		sec["crash_every"] = n
		if n == 1 {
			said = append(said, "a crash every bar")
		} else {
			said = append(said, fmt.Sprintf("a crash every %d bars", n))
		}
	case !containsAny(t, "crash cymbal", "single crash") && containsAny(t, "only one crash", "one crash", "crash only at the start", "fewer crash", "less crash", "too many crash"):
		if containsAny(t, "fewer", "less", "too many") {
			sec["crash_every"] = 8
			said = append(said, "fewer crashes (every 8 bars)")
		} else {
			sec["crash_every"] = 0
			said = append(said, "just one crash at the start")
		}
	case containsAny(t, "more crash", "crash more"):
		sec["crash_every"] = 2
		said = append(said, "more crashes (every 2 bars)")
	}
	if m := reCrashOn.FindStringSubmatch(t); m != nil && !crashesOff {
		var beats []float64
		for _, f := range regexp.MustCompile(`\d+`).FindAllString(m[1], -1) {
			if v, _ := strconv.Atoi(f); v >= 1 && v <= 16 {
				beats = append(beats, float64(v))
			}
		}
		if len(beats) > 0 {
			sec["crash_on"] = beats
			sec["crash_every"] = 1
			sec["no_crashes"] = false
			said = append(said, fmt.Sprintf("crashes on beats %v", beats))
		}
	}
	pats := beatPatterns(t, s.Spec.TimeSignature)
	if len(pats) > 0 {
		sec["patterns"] = pats
		var names []string
		for v := range pats {
			names = append(names, strings.ReplaceAll(v, "_", " "))
		}
		sort.Strings(names)
		said = append(said, "exact hits for the "+strings.Join(names, " and "))
	}
	for _, c := range []struct{ word, voice string }{{"china", "china"}, {"ride bell", "ride_bell"}, {"ride", "ride"}, {"open hat", "open_hihat"}, {"hi-hat", "hihat"}, {"hihat", "hihat"}, {"hi hat", "hihat"}, {"cowbell", "cowbell"}} {
		if _, exact := pats[c.voice]; strings.Contains(t, c.word) && !strings.Contains(t, "crash") && !exact {
			sec["cymbal"] = c.voice
			said = append(said, "time on the "+strings.ReplaceAll(c.voice, "_", " "))
			break
		}
	}
	switch {
	case containsAny(t, "heavier", "harder", "more intense", "more aggressive", "more energy", "louder", "brutal"):
		all["intensity"] = clamp01(s.maxIntensity() + 0.2)
		said = append(said, "more intensity")
	case containsAny(t, "simpler", "less busy", "calmer", "softer", "gentler", "quieter", "chill"):
		all["intensity"] = clamp01(s.maxIntensity() - 0.2)
		all["ghosts"] = 0
		said = append(said, "a simpler, softer part")
	case containsAny(t, "busier", "more notes", "funkier", "ghost"):
		all["ghosts"] = 0.6
		said = append(said, "more ghost notes")
	}
	switch {
	case containsAny(t, "follow my timing", "follow my tempo", "with my timing", "follow my playing"):
		patch["tempo_map"] = "follow_riff"
		said = append(said, "drums follow your timing")
	case containsAny(t, "steady tempo", "click", "on the grid"):
		patch["tempo_map"] = "steady"
		said = append(said, "steady tempo")
	}
	switch {
	case containsAny(t, "robotic", "quantized", "tight", "machine"):
		patch["humanize"] = map[string]any{"timing_ms": 0, "velocity": 2}
		said = append(said, "tight, machine-like timing")
	case containsAny(t, "loose", "human", "sloppy", "live feel"):
		patch["humanize"] = map[string]any{"timing_ms": 10, "velocity": 14}
		said = append(said, "a looser, live feel")
	}
	if containsAny(t, "swing", "swung", "shuffle feel") && sec["style"] == nil {
		patch["swing"] = 62
		said = append(said, "swing")
	}
	if containsAny(t, "another", "variation", "different take", "try again", "again", "regenerate") {
		patch["seed"] = s.Spec.Seed + 1
		said = append(said, "a new variation")
	}

	// "add a chorus with a bomb blast": a new part instead of changing the current one.
	if m := reNewPart.FindStringSubmatch(t); m != nil {
		name := strings.ToLower(m[1])
		if name == "part" || name == "section" {
			name = fmt.Sprintf("part %d", len(s.Spec.Sections)+1)
		}
		if _, ok := sec["bars"]; !ok {
			sec["bars"] = s.Spec.Sections[len(s.Spec.Sections)-1].Bars
		}
		sec["name"] = name
		if _, ok := sec["style"]; !ok {
			sec["style"] = s.Spec.Sections[len(s.Spec.Sections)-1].Style
		}
		patch["sections"] = []any{sec}
		said = append(said, "added a "+name+" part")
		if len(all) > 0 {
			patch["all_sections"] = all
		}
		return patch, "OK: " + strings.Join(said, ", ") + ".", nil, true
	}
	if len(sec) > 0 {
		sec["name"] = s.Spec.Sections[0].Name
		if len(s.Spec.Sections) > 1 {
			// Without a model we can't tell which part is meant; apply to all.
			name := sec["name"]
			delete(sec, "name")
			for k, v := range sec {
				all[k] = v
			}
			_ = name
		} else {
			patch["sections"] = []any{sec}
		}
	}
	if len(all) > 0 {
		patch["all_sections"] = all
	}
	if len(patch) == 0 {
		return nil, "", []string{"I didn't quite catch that. You can say things like \"blast beat at 180\", \"make it heavier\", \"half time\", \"add double bass\", \"fills every 4 bars\" or \"crash on 1 and 3\". (Install a local model with Ollama for free-form chat.)"}, false
	}
	return patch, "OK: " + strings.Join(said, ", ") + ".", nil, true
}

func (s *Session) maxIntensity() float64 {
	m := 0.0
	for _, sec := range s.Spec.Sections {
		if sec.Intensity > m {
			m = sec.Intensity
		}
	}
	return m
}

func clamp01(v float64) float64 {
	if v < 0.3 {
		return 0.3
	}
	if v > 1 {
		return 1
	}
	return v
}

func containsAny(s string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}
