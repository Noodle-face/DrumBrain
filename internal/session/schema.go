package session

import (
	"bytes"
	"encoding/json"

	"github.com/Noodle-face/drumbrain/internal/groove"
	"github.com/Noodle-face/drumbrain/internal/kit"
	"github.com/Noodle-face/drumbrain/internal/spec"
)

// kv and ordered keep JSON object keys in the order written. Servers that
// turn a schema into a grammar fill properties in that order, so "reply"
// (the plan in words) comes before "changes" (the settings that carry it out).
type kv struct {
	k string
	v any
}
type ordered []kv

func (o ordered) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, p := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(p.k)
		v, err := json.Marshal(p.v)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// answerSchema describes the model's JSON answer. Sent as a JSON schema, it
// lets the server constrain a small model to real style ids and setting
// values, so it can't invent "blast_blast" or a "double_bass" kick mode.
func answerSchema() any {
	var styles []string
	for _, st := range groove.Styles() {
		styles = append(styles, st.ID)
	}
	str := map[string]any{"type": "string"}
	num := map[string]any{"type": "number"}
	integer := map[string]any{"type": "integer"}
	boolean := map[string]any{"type": "boolean"}
	strs := map[string]any{"type": "array", "items": str}
	enum := func(v []string) map[string]any { return map[string]any{"type": "string", "enum": v} }
	obj := func(props ordered, required ...string) ordered {
		o := ordered{{"type", "object"}, {"properties", props}, {"additionalProperties", false}}
		if len(required) > 0 {
			o = append(o, kv{"required", required})
		}
		return o
	}
	var patterns ordered
	for _, v := range kit.All {
		patterns = append(patterns, kv{string(v), str})
	}
	section := func(withName bool) ordered {
		var p ordered
		if withName {
			p = append(p, kv{"name", str})
		}
		p = append(p,
			kv{"style", enum(styles)},
			kv{"bars", integer},
			kv{"kick", enum(spec.KickModes)},
			kv{"snare", enum(spec.SnareModes)},
			kv{"cymbal", enum(spec.CymbalVoices)},
			kv{"cymbal_rate", enum(spec.CymbalRates)},
			kv{"intensity", num},
			kv{"crash_on", map[string]any{"type": "array", "items": num}},
			kv{"crash_every", integer},
			kv{"no_crashes", boolean},
			kv{"ghosts", num},
			kv{"fill", obj(ordered{{"every", integer}, {"end", boolean}, {"type", enum(spec.FillTypes)}, {"beats", integer}})},
			kv{"patterns", obj(patterns)},
		)
		if withName {
			return obj(p, "name")
		}
		return obj(p)
	}
	changes := obj(ordered{
		{"sections", map[string]any{"type": "array", "items": section(true)}},
		{"all_sections", section(false)},
		{"tempo", num},
		{"time_signature", str},
		{"swing", num},
		{"swing_unit", enum([]string{"16th", "8th"})},
		{"humanize", obj(ordered{{"timing_ms", num}, {"velocity", integer}})},
		{"tempo_map", enum([]string{"steady", "follow_riff"})},
		{"remove_sections", strs},
		{"section_order", strs},
		{"drum_map", str},
		{"two_crashes", boolean},
	})
	return obj(ordered{
		{"reply", str},
		{"questions", strs},
		{"changes", changes},
		{"generate", boolean},
		{"suggestions", strs},
		{"likes", strs},
		{"dislikes", strs},
		{"reference", obj(ordered{{"search", str}, {"from", str}, {"to", str}}, "search")},
	}, "reply", "changes", "generate")
}
