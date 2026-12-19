// Package kit names the pieces of a drum kit and maps them to MIDI notes.
package kit

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

// Voice is one sound on the kit.
type Voice string

const (
	Kick       Voice = "kick"
	Snare      Voice = "snare"
	Ghost      Voice = "ghost" // soft snare stroke; plays the snare note at low velocity
	SideStick  Voice = "sidestick"
	Clap       Voice = "clap"
	HiHat      Voice = "hihat"
	OpenHiHat  Voice = "open_hihat"
	PedalHiHat Voice = "pedal_hihat"
	Ride       Voice = "ride"
	RideBell   Voice = "ride_bell"
	Crash      Voice = "crash"
	Crash2     Voice = "crash2"
	China      Voice = "china"
	Splash     Voice = "splash"
	TomHi      Voice = "tom_hi"
	TomMid     Voice = "tom_mid"
	TomLow     Voice = "tom_low"
	TomFloor   Voice = "tom_floor"
	Cowbell    Voice = "cowbell"
	Tambourine Voice = "tambourine"
)

// All lists every voice in a stable display order (top of a drum grid to bottom).
var All = []Voice{Crash, Crash2, China, Splash, Ride, RideBell, OpenHiHat, HiHat, PedalHiHat,
	Cowbell, Tambourine, TomHi, TomMid, TomLow, TomFloor, Clap, SideStick, Snare, Ghost, Kick}

// Labels are plain-English names for people who don't play drums.
var Labels = map[Voice]string{
	Kick: "Kick (bass drum)", Snare: "Snare", Ghost: "Snare (soft ghost notes)", SideStick: "Cross-stick",
	Clap: "Clap", HiHat: "Hi-hat (closed)", OpenHiHat: "Hi-hat (open)", PedalHiHat: "Hi-hat (foot)",
	Ride: "Ride cymbal", RideBell: "Ride bell", Crash: "Crash cymbal", Crash2: "Crash cymbal 2",
	China: "China cymbal", Splash: "Splash cymbal", TomHi: "High tom", TomMid: "Mid tom",
	TomLow: "Low tom", TomFloor: "Floor tom", Cowbell: "Cowbell", Tambourine: "Tambourine",
}

// Valid reports whether v is a known voice.
func Valid(v Voice) bool { _, ok := GM.Notes[v]; return ok }

// Map turns voices into MIDI note numbers for a particular drum instrument.
type Map struct {
	Name  string          `json:"name"`
	Notes map[Voice]uint8 `json:"notes"`
}

// GM is the General MIDI percussion layout. EZdrummer, Superior Drummer,
// Addictive Drums, Steven Slate Drums, MT Power Drum Kit and most DAW drum
// instruments respond to these core notes by default.
var GM = Map{Name: "gm", Notes: map[Voice]uint8{
	Kick: 36, SideStick: 37, Snare: 38, Ghost: 38, Clap: 39, TomFloor: 41, HiHat: 42, TomLow: 43,
	PedalHiHat: 44, TomMid: 45, OpenHiHat: 46, TomHi: 48, Crash: 49, Ride: 51, China: 52,
	RideBell: 53, Tambourine: 54, Splash: 55, Cowbell: 56, Crash2: 57,
}}

var builtin = map[string]Map{"gm": GM, "general_midi": GM}

// Names lists the built-in maps.
func Names() []string {
	out := []string{"gm"}
	sort.Strings(out)
	return out
}

// Lookup returns a built-in map by name, or loads a JSON map from a file path.
// A JSON map only needs the voices it changes; anything missing falls back to GM.
func Lookup(nameOrPath string) (Map, error) {
	key := strings.ToLower(strings.TrimSpace(nameOrPath))
	if key == "" {
		return GM, nil
	}
	if m, ok := builtin[key]; ok {
		return m, nil
	}
	data, err := os.ReadFile(nameOrPath)
	if err != nil {
		return Map{}, fmt.Errorf("unknown drum map %q (built-in: %s) and could not read it as a file: %w",
			nameOrPath, strings.Join(Names(), ", "), err)
	}
	var m Map
	if err := json.Unmarshal(data, &m); err != nil {
		return Map{}, fmt.Errorf("drum map %s: %w", nameOrPath, err)
	}
	merged := Map{Name: m.Name, Notes: map[Voice]uint8{}}
	for v, n := range GM.Notes {
		merged.Notes[v] = n
	}
	for v, n := range m.Notes {
		if !Valid(v) {
			return Map{}, fmt.Errorf("drum map %s: unknown voice %q", nameOrPath, v)
		}
		if n > 127 {
			return Map{}, fmt.Errorf("drum map %s: note %d out of range", nameOrPath, n)
		}
		merged.Notes[v] = n
	}
	if merged.Name == "" {
		merged.Name = nameOrPath
	}
	return merged, nil
}
