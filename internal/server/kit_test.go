package server

import (
	"encoding/json"
	"io/fs"
	"testing"

	"github.com/Noodle-face/drumbrain/internal/kit"
)

// The sampled kit (web/kit, built by scripts/build_kit.py) must list only
// files that exist, with layers in rising velocity order, and cover every
// drum except the few that the synth plays.
func TestSampledKitManifest(t *testing.T) {
	raw, err := fs.ReadFile(webFS, "web/kit/kit.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Voices map[string][]struct {
			MinVel int      `json:"min_vel"`
			Vel    int      `json:"vel"`
			Files  []string `json:"files"`
		} `json:"voices"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	synthOnly := map[kit.Voice]bool{kit.Ghost: true, kit.Clap: true, kit.Splash: true, kit.Cowbell: true, kit.Tambourine: true}
	for _, v := range kit.All {
		if _, ok := m.Voices[string(v)]; !ok && !synthOnly[v] {
			t.Errorf("no samples for %s", v)
		}
	}
	for v, layers := range m.Voices {
		if len(layers) == 0 || layers[0].MinVel != 0 {
			t.Errorf("%s: first layer must start at velocity 0", v)
		}
		for i, l := range layers {
			if i > 0 && l.MinVel <= layers[i-1].MinVel {
				t.Errorf("%s: layers out of order", v)
			}
			if len(l.Files) == 0 {
				t.Errorf("%s layer %d has no files", v, i)
			}
			for _, f := range l.Files {
				if _, err := fs.Stat(webFS, "web/kit/"+f); err != nil {
					t.Errorf("%s: missing %s", v, f)
				}
			}
		}
	}
}
