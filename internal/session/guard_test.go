package session

import (
	"encoding/json"
	"testing"

	"github.com/Noodle-face/drumbrain/internal/spec"
)

func TestGuardPatchDropsUnaskedChanges(t *testing.T) {
	patch := json.RawMessage(`{"tempo":100,"humanize":{"timing_ms":4},"sections":[{"name":"main","style":"breakdown","kick":"16ths","snare":"16ths","cymbal":"china"}]}`)
	var got map[string]any
	styleHint := json.RawMessage(`{"sections":[{"name":"main","style":"breakdown"}]}`)
	_ = json.Unmarshal(guardPatch("make it heavier, half time with a china", patch, styleHint), &got)
	if _, ok := got["tempo"]; ok {
		t.Error("tempo was not asked for")
	}
	if _, ok := got["humanize"]; ok {
		t.Error("feel was not asked for")
	}
	sec := got["sections"].([]any)[0].(map[string]any)
	if sec["style"] != "breakdown" || sec["kick"] != nil || sec["snare"] != nil || sec["cymbal"] != nil {
		t.Errorf("explicit request: the model's lane changes must go, style must stay: %v", sec)
	}
	_ = json.Unmarshal(guardPatch("blast beat with crashes", json.RawMessage(`{"tempo":180,"sections":[{"name":"main","kick":"16ths"}]}`), styleHint), &got)
	if _, ok := got["tempo"]; ok {
		t.Error("tempo dropped expected")
	}
	if s := got["sections"].([]any)[0].(map[string]any); s["kick"] != nil {
		t.Error("the parser picked a groove, so the model's kick change must go")
	}
	// The parser only set ghost notes: the model may still make the hats busier.
	ghostHint := json.RawMessage(`{"all_sections":{"ghosts":0.6}}`)
	_ = json.Unmarshal(guardPatch("add ghost notes and make the hats busier", json.RawMessage(`{"all_sections":{"cymbal_rate":"16th"}}`), ghostHint), &got)
	if got["all_sections"].(map[string]any)["cymbal_rate"] != "16th" {
		t.Error("busier hats lost")
	}
	_ = json.Unmarshal(guardPatch("faster, 8 bars", json.RawMessage(`{"tempo":180}`), nil), &got)
	if got["tempo"] == nil {
		t.Error("'faster' asks for a tempo change")
	}
	for text, want := range map[string]bool{"blast beat at 220": true, "add a chorus, 8 bars": false, "slower please": true, "make it 4 bars": false} {
		if asksTempo(text) != want {
			t.Errorf("asksTempo(%q) != %v", text, want)
		}
	}
}

func TestMergeHint(t *testing.T) {
	cur := spec.Default()
	// The parser added a verse; the model asked for verse + chorus: one verse, one chorus, no extra main.
	hint := json.RawMessage(`{"sections":[{"name":"verse","style":"dbeat","bars":8}]}`)
	model := json.RawMessage(`{"sections":[{"name":"verse","bars":8},{"name":"chorus","bars":8}]}`)
	next, err := spec.ApplyPatch(cur, mergeHint(hint, model, cur))
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Sections) != 2 || next.Sections[0].Name != "verse" || next.Sections[0].Style != "dbeat" {
		t.Fatalf("%+v", next.Sections)
	}
	// The parser changed "main"; the model split it into intro + verse: the change follows the intro.
	hint = json.RawMessage(`{"tempo":180,"sections":[{"name":"main","kick":"16ths"}]}`)
	model = json.RawMessage(`{"tempo":120,"sections":[{"name":"intro","bars":4},{"name":"verse","bars":8}]}`)
	next, _ = spec.ApplyPatch(cur, mergeHint(hint, model, cur))
	if len(next.Sections) != 2 || next.Sections[0].Name != "intro" || next.Sections[0].Kick != "16ths" || next.Tempo != 180 {
		t.Fatalf("tempo %v %+v", next.Tempo, next.Sections)
	}
}

// Fills and crash switches only change when the user talks about them.
func TestGuardKeepsFillsAndCrashesUnlessAsked(t *testing.T) {
	var got map[string]any
	_ = json.Unmarshal(guardPatch("make it heavier", json.RawMessage(`{"all_sections":{"fill":{"end":true},"no_crashes":true,"intensity":0.9}}`), nil), &got)
	all := got["all_sections"].(map[string]any)
	if all["fill"] != nil || all["no_crashes"] != nil || all["intensity"] == nil {
		t.Errorf("unasked fill/crash changes should go, intensity stay: %v", all)
	}
	_ = json.Unmarshal(guardPatch("add a tom fill and lose the crashes", json.RawMessage(`{"all_sections":{"fill":{"end":true},"no_crashes":true}}`), nil), &got)
	all = got["all_sections"].(map[string]any)
	if all["fill"] == nil || all["no_crashes"] != true {
		t.Errorf("asked-for fill/crash changes lost: %v", all)
	}
}
