package session

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/Noodle-face/drumbrain/internal/spec"
)

// Exact hits from plain counting: "kick on 1 and the and of 2, snare on 3",
// "hats on every 8th", "snare on 2 and 4". Drummers count a bar of 4/4 as
// "1 e and a 2 e and a ...": "the and of 2" is the 8th note after beat 2,
// "the e of 3" and "the a of 3" are the 16ths around it.

var (
	reBeatVoice = regexp.MustCompile(`(?i)\b(kick|bass drum|snare|hi-?hats?|hats?|ride bell|ride|china|clap|cowbell|floor tom|tom)s?\b`)
	reBeatPos   = regexp.MustCompile(`(?i)(?:the\s+)?\b(and|&|e|a)\s+of\s+(\d{1,2})\b|\b(\d{1,2})\b`)
	reBeatEvery = regexp.MustCompile(`(?i)every\s+(beat|8th|eighth|16th|sixteenth|other beat)`)
	reBeatOn    = regexp.MustCompile(`(?i)^\s*(?:hits?\s+|plays?\s+|only\s+)?on\s+`)
)

var beatVoices = map[string]string{
	"kick": "kick", "bass drum": "kick", "snare": "snare", "hihat": "hihat", "hi-hat": "hihat", "hat": "hihat",
	"hats": "hihat", "hihats": "hihat", "hi-hats": "hihat", "ride": "ride", "ride bell": "ride_bell",
	"china": "china", "clap": "clap", "cowbell": "cowbell", "floor tom": "tom_floor", "tom": "tom_mid",
}

// beatPatterns returns one-bar 16th-note grids for every "<drum> on <counts>"
// in text. Crashes are left to crash_on. Only meters counted in quarter
// notes (4/4, 3/4, 5/4...) are handled.
func beatPatterns(text, meter string) map[string]any {
	num, den, err := spec.ParseMeter(meter)
	if err != nil || den != 4 {
		return nil
	}
	steps := num * 4
	locs := reBeatVoice.FindAllStringSubmatchIndex(text, -1)
	out := map[string]any{}
	for i, l := range locs {
		end := len(text)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		rest := text[l[1]:end]
		on := reBeatOn.FindStringIndex(rest)
		if on == nil {
			continue
		}
		rest = rest[on[1]:]
		grid := []byte(strings.Repeat(".", steps))
		hits := 0
		set := func(step int) {
			if step >= 0 && step < steps {
				grid[step] = 'x'
				hits++
			}
		}
		if m := reBeatEvery.FindStringSubmatch(rest); m != nil {
			every := map[string]int{"beat": 4, "8th": 2, "eighth": 2, "16th": 1, "sixteenth": 1, "other beat": 8}[strings.ToLower(m[1])]
			for s := 0; s < steps; s += every {
				set(s)
			}
		} else {
			for _, m := range reBeatPos.FindAllStringSubmatch(rest, -1) {
				if m[3] != "" {
					if b, _ := strconv.Atoi(m[3]); b >= 1 && b <= num {
						set((b - 1) * 4)
					}
					continue
				}
				b, _ := strconv.Atoi(m[2])
				if b < 1 || b > num {
					continue
				}
				off := map[string]int{"e": 1, "and": 2, "&": 2, "a": 3}[strings.ToLower(m[1])]
				set((b-1)*4 + off)
			}
		}
		if hits > 0 {
			name := strings.ToLower(text[l[2]:l[3]])
			out[beatVoices[name]] = string(grid)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
