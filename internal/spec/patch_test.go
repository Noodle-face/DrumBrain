package spec

import (
	"encoding/json"
	"testing"
)

func TestApplyPatchMergesSectionsByName(t *testing.T) {
	s := Default()
	s.Sections = []Section{DefaultSection("verse", "rock", 8)}
	p := json.RawMessage(`{"tempo":150,"sections":[{"name":"Verse","kick":"16ths"},{"name":"chorus","style":"blast_bomb","bars":4}],"all_sections":{"intensity":0.9}}`)
	out, err := ApplyPatch(s, p)
	if err != nil {
		t.Fatal(err)
	}
	if out.Tempo != 150 || len(out.Sections) != 2 {
		t.Fatalf("got %+v", out)
	}
	if out.Sections[0].Kick != "16ths" || out.Sections[0].Style != "rock" || out.Sections[0].Bars != 8 {
		t.Fatalf("verse not merged: %+v", out.Sections[0])
	}
	if out.Sections[1].Style != "blast_bomb" || out.Sections[1].Bars != 4 || out.Sections[1].Snare != "style" {
		t.Fatalf("chorus not created with defaults: %+v", out.Sections[1])
	}
	for _, sec := range out.Sections {
		if sec.Intensity != 0.9 {
			t.Fatalf("all_sections not applied: %+v", sec)
		}
	}
	out2, _ := ApplyPatch(out, json.RawMessage(`{"remove_sections":["verse"]}`))
	if len(out2.Sections) != 1 || out2.Sections[0].Name != "chorus" {
		t.Fatalf("remove failed: %+v", out2.Sections)
	}
	out3, _ := ApplyPatch(out, json.RawMessage(`{"section_order":["chorus","verse"]}`))
	if out3.Sections[0].Name != "chorus" {
		t.Fatalf("reorder failed")
	}
}

func TestNormalizeFixesBadValues(t *testing.T) {
	s := Default()
	s.Tempo = 1000
	s.TimeSignature = "4/5"
	s.Sections[0].Kick = "banana"
	problems := s.Normalize()
	if len(problems) != 3 || s.Tempo != 400 || s.TimeSignature != "4/4" || s.Sections[0].Kick != "style" {
		t.Fatalf("problems %v, spec %+v", problems, s)
	}
}
