package spec

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ApplyPatch merges a JSON patch into a copy of s and returns it.
//
// The patch uses JSON Merge Patch rules (RFC 7386) for top-level fields, with
// friendlier handling of sections so a model can change one part without
// repeating everything:
//
//	"sections":        [{"name": "verse", "style": "blast_bomb"}]  merge by name; unknown names are added
//	"all_sections":    {"intensity": 0.9}                          merged into every section
//	"remove_sections": ["intro"]
//	"section_order":   ["intro", "verse", "chorus"]
//	"replace_sections": true                                        replace the list instead of merging
func ApplyPatch(s Spec, patch json.RawMessage) (Spec, error) {
	if len(patch) == 0 || string(patch) == "null" {
		return s, nil
	}
	var p map[string]any
	if err := json.Unmarshal(patch, &p); err != nil {
		return s, fmt.Errorf("changes are not a JSON object: %w", err)
	}
	base := toMap(s)

	secPatches, _ := p["sections"].([]any)
	allSec, _ := p["all_sections"].(map[string]any)
	removeList, _ := p["remove_sections"].([]any)
	orderList, _ := p["section_order"].([]any)
	replace, _ := p["replace_sections"].(bool)
	for _, k := range []string{"sections", "all_sections", "remove_sections", "section_order", "replace_sections"} {
		delete(p, k)
	}
	merged := mergePatch(base, p).(map[string]any)

	sections, _ := base["sections"].([]any)
	if replace && secPatches != nil {
		sections = nil
	}
	// "Give me a verse and a chorus" while the song is still the single
	// default part: that part becomes the first new one instead of staying
	// around as an extra "main".
	if len(sections) == 1 && !replace && len(removeList) == 0 {
		if cur, ok := sections[0].(map[string]any); ok && strings.EqualFold(fmt.Sprint(cur["name"]), "main") {
			var fresh []string
			mentionsMain := false
			for _, sp := range secPatches {
				spm, _ := sp.(map[string]any)
				name, _ := spm["name"].(string)
				if strings.EqualFold(name, "main") {
					mentionsMain = true
				} else if name != "" {
					fresh = append(fresh, name)
				}
			}
			if !mentionsMain && len(fresh) >= 2 {
				cur["name"] = fresh[0]
			}
		}
	}
	for _, sp := range secPatches {
		spm, ok := sp.(map[string]any)
		if !ok {
			return s, fmt.Errorf("each entry in sections must be an object")
		}
		name, _ := spm["name"].(string)
		idx := -1
		if idxF, ok := spm["index"].(float64); ok && int(idxF) >= 0 && int(idxF) < len(sections) && name == "" {
			idx = int(idxF)
		}
		for i, cur := range sections {
			if cm, ok := cur.(map[string]any); ok && name != "" && strings.EqualFold(fmt.Sprint(cm["name"]), name) {
				idx = i
				break
			}
		}
		delete(spm, "index")
		if idx >= 0 {
			sections[idx] = mergePatch(sections[idx], spm)
		} else {
			style, _ := spm["style"].(string)
			bars := 4
			if b, ok := spm["bars"].(float64); ok {
				bars = int(b)
			}
			if name == "" {
				name = fmt.Sprintf("part %d", len(sections)+1)
			}
			var fresh any
			if style == "" && len(sections) > 0 {
				// A new part with no groove named starts as a copy of the part
				// before it ("add a chorus, 8 bars" keeps the current feel).
				fresh = cloneAny(sections[len(sections)-1])
				fm := fresh.(map[string]any)
				fm["name"] = name
				if _, ok := spm["bars"]; !ok {
					spm["bars"] = fm["bars"]
				}
			} else {
				fresh = toMap(Spec{Sections: []Section{DefaultSection(name, style, bars)}})["sections"].([]any)[0]
			}
			sections = append(sections, mergePatch(fresh, spm))
		}
	}
	if allSec != nil {
		for i := range sections {
			sections[i] = mergePatch(sections[i], allSec)
		}
	}
	if len(removeList) > 0 {
		kept := sections[:0]
		for _, cur := range sections {
			cm, _ := cur.(map[string]any)
			drop := false
			for _, r := range removeList {
				if rs, ok := r.(string); ok && strings.EqualFold(fmt.Sprint(cm["name"]), rs) {
					drop = true
				}
			}
			if !drop {
				kept = append(kept, cur)
			}
		}
		sections = kept
	}
	if len(orderList) > 0 {
		var ordered []any
		used := map[int]bool{}
		for _, o := range orderList {
			os, _ := o.(string)
			for i, cur := range sections {
				cm, _ := cur.(map[string]any)
				if !used[i] && strings.EqualFold(fmt.Sprint(cm["name"]), os) {
					ordered = append(ordered, cur)
					used[i] = true
					break
				}
			}
		}
		for i, cur := range sections {
			if !used[i] {
				ordered = append(ordered, cur)
			}
		}
		sections = ordered
	}
	merged["sections"] = sections

	b, err := json.Marshal(merged)
	if err != nil {
		return s, err
	}
	var out Spec
	if err := json.Unmarshal(b, &out); err != nil {
		return s, fmt.Errorf("changes have the wrong shape: %w", err)
	}
	return out, nil
}

func toMap(s Spec) map[string]any {
	b, _ := json.Marshal(s)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

// mergePatch implements RFC 7386.
func mergePatch(target, patch any) any {
	pm, ok := patch.(map[string]any)
	if !ok {
		return patch
	}
	tm, ok := target.(map[string]any)
	if !ok {
		tm = map[string]any{}
	} else {
		cp := make(map[string]any, len(tm))
		for k, v := range tm {
			cp[k] = v
		}
		tm = cp
	}
	for k, v := range pm {
		if v == nil {
			delete(tm, k)
			continue
		}
		tm[k] = mergePatch(tm[k], v)
	}
	return tm
}

func cloneAny(v any) any {
	b, _ := json.Marshal(v)
	var out any
	_ = json.Unmarshal(b, &out)
	return out
}
