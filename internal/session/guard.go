package session

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/Noodle-face/drumbrain/internal/spec"
)

// Small local models like to "help" by changing things nobody asked for
// (a new tempo, a snare roll under a blast beat). guardPatch removes such
// changes from the model's patch before it is applied:
//   - tempo, feel (humanize), time signature and swing only change when the
//     user's words are about them;
//   - when the phrase parser understood the request (hint != nil), the
//     model may not change the lanes it set, or any lane if it picked a groove.
//
// It never touches what the phrase parser itself found; that is laid
// underneath and re-applied on top (see sayWithModel).
func guardPatch(text string, patch, hint json.RawMessage) json.RawMessage {
	var m map[string]any
	if len(patch) == 0 || json.Unmarshal(patch, &m) != nil || m == nil {
		return patch
	}
	if !asksTempo(text) {
		delete(m, "tempo")
	}
	if !reHumanize.MatchString(text) {
		delete(m, "humanize")
	}
	if !reMeterWords.MatchString(text) {
		delete(m, "time_signature")
	}
	if !reSwing.MatchString(text) {
		delete(m, "swing")
		delete(m, "swing_unit")
	}
	if !strings.Contains(strings.ToLower(text), "crash") {
		delete(m, "two_crashes")
		dropKey(m, "no_crashes")
	}
	// Fills are off by default and stay off until the user asks for them.
	if !reFillWords.MatchString(text) {
		dropKey(m, "fill")
	}
	// Exact grids only when the user typed one or asked for an exact pattern.
	if !reGridWords.MatchString(text) {
		dropKey(m, "patterns")
	}
	if hint != nil {
		// The parser already turned the user's drum words ("double bass",
		// "china", "half time") into settings. If it picked a groove, the
		// model's lane choices on top are almost always worse, so they go;
		// otherwise only the lanes the parser set are protected.
		blocked := hintLanes(hint)
		lanes := func(sec map[string]any) {
			for _, k := range []string{"kick", "snare", "cymbal", "cymbal_rate"} {
				if blocked["*"] || blocked[k] {
					delete(sec, k)
				}
			}
		}
		if secs, ok := m["sections"].([]any); ok {
			for _, x := range secs {
				if sec, ok := x.(map[string]any); ok {
					lanes(sec)
				}
			}
		}
		if all, ok := m["all_sections"].(map[string]any); ok {
			lanes(all)
		}
	}
	out, err := json.Marshal(m)
	if err != nil {
		return patch
	}
	return out
}

var (
	reFillWords  = regexp.MustCompile(`(?i)\b(fills?|roll|rolls|drum runs?|tom runs?|breakdown|transition)\b`)
	reTempoWords = regexp.MustCompile(`(?i)\b(bpm|tempo|faster|slower|speed|quicker|double[- ]time|half[- ]speed|pace)\b`)
	reNumber     = regexp.MustCompile(`\b(\d{2,3})\b(\s*bars?)?`)
	reHumanize   = regexp.MustCompile(`(?i)(human|loose|tight|robot|sloppy|quantiz|natural|mechanical|stiff|feel slider|timing)`)
	reMeterWords = regexp.MustCompile(`(?i)(\b\d{1,2}/\d{1,2}\b|time signature|meter|waltz|odd time)`)
	reSwing      = regexp.MustCompile(`(?i)(swing|shuffle|straight|bounce|triplet feel)`)
)

// asksTempo: tempo words, or a number that looks like a BPM (not "8 bars").
func asksTempo(text string) bool {
	if reTempoWords.MatchString(text) {
		return true
	}
	for _, m := range reNumber.FindAllStringSubmatch(text, -1) {
		if m[2] != "" {
			continue
		}
		if n, _ := strconv.Atoi(m[1]); n >= 40 && n <= 320 {
			return true
		}
	}
	return false
}

// hintLanes lists the lanes the parser's patch sets ("*" = it picked a groove).
func hintLanes(hint json.RawMessage) map[string]bool {
	var h map[string]any
	_ = json.Unmarshal(hint, &h)
	out := map[string]bool{}
	look := func(sec map[string]any) {
		if _, ok := sec["style"]; ok {
			out["*"] = true
		}
		for _, k := range []string{"kick", "snare", "cymbal", "cymbal_rate"} {
			if _, ok := sec[k]; ok {
				out[k] = true
			}
		}
	}
	if secs, ok := h["sections"].([]any); ok {
		for _, x := range secs {
			if sec, ok := x.(map[string]any); ok {
				look(sec)
			}
		}
	}
	if all, ok := h["all_sections"].(map[string]any); ok {
		look(all)
	}
	return out
}

// dropKey removes key from every section in a patch.
func dropKey(m map[string]any, key string) {
	if secs, ok := m["sections"].([]any); ok {
		for _, x := range secs {
			if sec, ok := x.(map[string]any); ok {
				delete(sec, key)
			}
		}
	}
	if all, ok := m["all_sections"].(map[string]any); ok {
		delete(all, key)
	}
}

var reGridWords = regexp.MustCompile(`(?i)([xo.]{4,}|pattern|exact|grid|\bon (the )?(1|2|3|4|one|two|three|four)\b|\band of\b|every (other )?(beat|8th|16th))`)

// mergeHint lays the parser's hint over the model's patch, so what the user
// explicitly asked for wins while the model's extras (fills, new parts...)
// stay. Applied as one patch, the "main becomes the first new part" rule in
// spec.ApplyPatch sees the whole request. If the model renames the lone
// default part into new parts, the hint's changes for "main" follow the
// first new part.
func mergeHint(hint, patch json.RawMessage, cur spec.Spec) json.RawMessage {
	if hint == nil {
		return patch
	}
	var h, m map[string]any
	if json.Unmarshal(hint, &h) != nil {
		return patch
	}
	if json.Unmarshal(patch, &m) != nil || m == nil {
		m = map[string]any{}
	}
	msecs, _ := m["sections"].([]any)
	nameOf := func(x any) string {
		sec, _ := x.(map[string]any)
		n, _ := sec["name"].(string)
		return n
	}
	// The model is splitting the lone default part into new parts?
	firstNew := ""
	if len(cur.Sections) == 1 && strings.EqualFold(cur.Sections[0].Name, "main") {
		var fresh []string
		mentionsMain := false
		for _, x := range msecs {
			if n := nameOf(x); strings.EqualFold(n, "main") {
				mentionsMain = true
			} else if n != "" {
				fresh = append(fresh, n)
			}
		}
		if !mentionsMain && len(fresh) >= 2 {
			firstNew = fresh[0]
		}
	}
	for k, v := range h {
		switch k {
		case "sections":
			hsecs, _ := v.([]any)
			for _, hx := range hsecs {
				hsec, _ := hx.(map[string]any)
				name := nameOf(hx)
				if firstNew != "" && strings.EqualFold(name, "main") {
					name = firstNew
					hsec["name"] = name
				}
				found := false
				for _, mx := range msecs {
					if msec, ok := mx.(map[string]any); ok && strings.EqualFold(nameOf(mx), name) {
						for hk, hv := range hsec {
							msec[hk] = hv
						}
						found = true
						break
					}
				}
				if !found {
					msecs = append(msecs, hsec)
				}
			}
			m["sections"] = msecs
		case "all_sections":
			mall, _ := m["all_sections"].(map[string]any)
			if mall == nil {
				mall = map[string]any{}
			}
			if hall, ok := v.(map[string]any); ok {
				for hk, hv := range hall {
					mall[hk] = hv
				}
			}
			m["all_sections"] = mall
		default:
			m[k] = v
		}
	}
	out, err := json.Marshal(m)
	if err != nil {
		return patch
	}
	return out
}
