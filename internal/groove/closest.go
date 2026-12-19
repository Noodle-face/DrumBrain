package groove

import "strings"

// Closest returns the library style that best matches an unknown or made-up
// style id, by the words it shares with each style's id, name and tags
// ("blast_blast" -> a blast beat, "deathcore_breakdown" -> breakdown).
// It falls back to the rock beat.
func Closest(id string) string {
	if _, ok := Lookup(id); ok {
		return id
	}
	words := strings.FieldsFunc(strings.ToLower(id), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
	best, bestScore := "rock", 0.0
	for _, st := range Styles() {
		hay := strings.ToLower(st.ID + " " + st.Name + " " + strings.Join(st.Tags, " "))
		score := 0.0
		for _, w := range words {
			switch {
			case len(w) < 3:
			case strings.Contains(st.ID, w):
				score += 2
			case strings.Contains(hay, w):
				score++
			}
		}
		if score > bestScore {
			best, bestScore = st.ID, score
		}
	}
	return best
}
