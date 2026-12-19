package groove

import (
	"sort"

	"github.com/Noodle-face/drumbrain/internal/kit"
	"github.com/Noodle-face/drumbrain/internal/spec"
)

// editWindow is how close (in ticks) a generated hit must be to a clicked
// grid cell to count as "that hit": half a 16th note, which also covers
// humanize and swing offsets.
const editWindow = PPQ / 8

// applyEdits lays the user's grid clicks over the generated hits. Each edit
// first removes that drum's hits in its cell, then (if it has a loudness)
// puts one hit exactly on the cell.
func applyEdits(hits []Hit, secs []spec.Section, barTicks int) []Hit {
	firstBar := 0
	for si, sec := range secs {
		for _, e := range sec.Edits {
			if e.Bar >= sec.Bars {
				continue // the part got shorter; the edit waits in case it grows back
			}
			v := kit.Voice(e.Voice)
			bar := firstBar + e.Bar
			at := bar*barTicks + e.Tick
			kept := hits[:0]
			for _, h := range hits {
				if h.Voice == v && h.Tick > at-editWindow && h.Tick < at+editWindow {
					continue
				}
				kept = append(kept, h)
			}
			hits = kept
			if e.Vel > 0 {
				hits = append(hits, Hit{Tick: at, Voice: v, Vel: e.Vel, Bar: bar, Section: si, Edit: true})
			}
		}
		firstBar += sec.Bars
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Tick < hits[j].Tick })
	return hits
}
