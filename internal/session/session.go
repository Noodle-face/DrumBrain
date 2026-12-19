// Package session holds one songwriting session: the current settings, the
// loaded riff and reference, the conversation, and every take generated.
package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Noodle-face/drumbrain/internal/groove"
	"github.com/Noodle-face/drumbrain/internal/llm"
	"github.com/Noodle-face/drumbrain/internal/reference"
	"github.com/Noodle-face/drumbrain/internal/riff"
	"github.com/Noodle-face/drumbrain/internal/spec"
)

// Take is one generated drum part.
type Take struct {
	ID      int            `json:"id"`
	Created time.Time      `json:"created"`
	Spec    spec.Spec      `json:"spec"`
	Summary string         `json:"summary"`
	Rating  int            `json:"rating"` // -1, 0, 1
	Note    string         `json:"note,omitempty"`
	File    string         `json:"file"`
	Result  *groove.Result `json:"-"`
}

// Turn is one visible chat message.
type Turn struct {
	Role string    `json:"role"` // user or assistant
	Text string    `json:"text"`
	Time time.Time `json:"time"`
}

// Reply is what the user sees after a message or action.
type Reply struct {
	Text        string   `json:"text"`
	Questions   []string `json:"questions,omitempty"`
	Suggestions []Chip   `json:"suggestions,omitempty"`
	Explain     []string `json:"explain,omitempty"`
	Warnings    []string `json:"warnings,omitempty"`
	Take        *Take    `json:"take,omitempty"`
	UsedModel   bool     `json:"used_model"`
}

// Session is safe for concurrent use.
type Session struct {
	mu        sync.Mutex
	Spec      spec.Spec         `json:"spec"`
	Riff      *riff.Riff        `json:"riff,omitempty"`
	Ref       *reference.Result `json:"reference,omitempty"`
	Likes     []string          `json:"likes"`
	Dislikes  []string          `json:"dislikes"`
	History   []Turn            `json:"history"`
	Takes     []*Take           `json:"takes"`
	Dir       string            `json:"dir"`
	model     *llm.Client
	modelOK   bool
	modelNote string
	lastCheck time.Time
}

// New creates a session that saves takes in dir. model may be nil to run
// without a language model.
func New(dir string, model *llm.Client) (*Session, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Session{Spec: spec.Default(), Dir: dir, model: model}, nil
}

// ModelStatus reports whether the language model can be used (cached briefly).
func (s *Session) ModelStatus(ctx context.Context) (bool, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.modelStatusLocked(ctx)
}

func (s *Session) modelStatusLocked(ctx context.Context) (bool, string) {
	if s.model == nil {
		return false, "language model turned off; using the built-in phrase parser"
	}
	if time.Since(s.lastCheck) > 20*time.Second {
		s.modelOK, s.modelNote = s.model.Status(ctx)
		s.lastCheck = time.Now()
	}
	return s.modelOK, s.modelNote
}

func (s *Session) current() *Take {
	if len(s.Takes) == 0 {
		return nil
	}
	return s.Takes[len(s.Takes)-1]
}

// Current returns the latest take (generating one if none exists yet).
func (s *Session) Current() (*Take, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t := s.current(); t != nil {
		if t.Result == nil {
			res, err := groove.Generate(t.Spec, s.Riff)
			if err != nil {
				return nil, err
			}
			t.Result = res
		}
		return t, nil
	}
	return s.generateLocked("first idea")
}

// TakeByID finds a take.
func (s *Session) TakeByID(id int) (*Take, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.Takes {
		if t.ID == id {
			if t.Result == nil {
				res, err := groove.Generate(t.Spec, s.Riff)
				if err != nil {
					return nil, err
				}
				t.Result = res
			}
			return t, nil
		}
	}
	return nil, fmt.Errorf("no take %d", id)
}

func (s *Session) say(role, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	s.History = append(s.History, Turn{Role: role, Text: text, Time: time.Now()})
}

func summarize(sp spec.Spec) string {
	var parts []string
	for _, sec := range sp.Sections {
		st, _ := groove.Lookup(sec.Style)
		name := sec.Style
		if st != nil {
			name = st.Name
		}
		p := fmt.Sprintf("%s %d bars", name, sec.Bars)
		if sec.Kick != "style" {
			p += ", kick " + strings.ReplaceAll(sec.Kick, "_", " ")
		}
		if sec.Snare != "style" {
			p += ", snare " + strings.ReplaceAll(sec.Snare, "_", " ")
		}
		parts = append(parts, p)
	}
	return fmt.Sprintf("%.0f BPM %s: %s", sp.Tempo, sp.TimeSignature, strings.Join(parts, " | "))
}

// generateLocked renders the current spec into a new take and writes its MIDI file.
func (s *Session) generateLocked(label string) (*Take, error) {
	res, err := groove.Generate(s.Spec, s.Riff)
	if err != nil {
		return nil, err
	}
	s.Spec = res.Spec
	id := 1
	if t := s.current(); t != nil {
		id = t.ID + 1
	}
	t := &Take{ID: id, Created: time.Now(), Spec: res.Spec.Clone(), Summary: summarize(res.Spec), Result: res}
	t.File = filepath.Join(s.Dir, fmt.Sprintf("take_%03d.mid", id))
	data, err := res.Song.Bytes()
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(t.File, data, 0o644); err != nil {
		return nil, err
	}
	s.Takes = append(s.Takes, t)
	_ = label
	_ = s.saveLocked()
	return t, nil
}

// ApplyChanges merges a settings patch and generates a new take.
func (s *Session) ApplyChanges(patch json.RawMessage, note string) (*Reply, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.applyLocked(patch, note)
}

func (s *Session) applyLocked(patch json.RawMessage, note string) (*Reply, error) {
	next, err := spec.ApplyPatch(s.Spec, patch)
	if err != nil {
		return nil, err
	}
	problems := next.Normalize()
	s.Spec = next
	t, err := s.generateLocked(note)
	if err != nil {
		return nil, err
	}
	if note == "" {
		note = fmt.Sprintf("Here's take %d: %s.", t.ID, t.Summary)
	}
	r := &Reply{Text: note, Take: t, Explain: t.Result.Explain, Warnings: append(problems, t.Result.Warnings...), Suggestions: s.NextSteps()}
	s.say("assistant", note)
	return r, nil
}

type modelAnswer struct {
	Reply       string          `json:"reply"`
	Questions   []string        `json:"questions"`
	Changes     json.RawMessage `json:"changes"`
	Generate    *bool           `json:"generate"`
	Suggestions []string        `json:"suggestions"`
	Likes       []string        `json:"likes"`
	Dislikes    []string        `json:"dislikes"`
}

// Say handles a chat message from the user.
func (s *Session) Say(ctx context.Context, text string) (*Reply, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("empty message")
	}
	s.say("user", text)
	if ok, _ := s.modelStatusLocked(ctx); ok {
		r, err := s.sayWithModel(ctx, text)
		if err == nil {
			return r, nil
		}
		// Fall back rather than fail the user.
		fr, ferr := s.sayFallback(text)
		if ferr != nil {
			return nil, ferr
		}
		fr.Warnings = append(fr.Warnings, "The language model had a problem ("+err.Error()+"), so I used the simple phrase parser.")
		return fr, nil
	}
	return s.sayFallback(text)
}

func (s *Session) sayFallback(text string) (*Reply, error) {
	patch, reply, questions, ok := s.fallbackParse(text)
	if !ok || patch == nil {
		s.say("assistant", strings.Join(append([]string{reply}, questions...), " "))
		return &Reply{Text: reply, Questions: questions, Suggestions: s.NextSteps()}, nil
	}
	b, _ := json.Marshal(patch)
	return s.applyLocked(b, reply)
}

func (s *Session) sayWithModel(ctx context.Context, text string) (*Reply, error) {
	msgs := []llm.Message{{Role: "system", Content: systemPrompt()}}
	// Recent conversation, then the current state right before the new message.
	hist := s.History[:len(s.History)-1]
	if len(hist) > 10 {
		hist = hist[len(hist)-10:]
	}
	for _, h := range hist {
		msgs = append(msgs, llm.Message{Role: h.Role, Content: h.Text})
	}
	msgs = append(msgs, llm.Message{Role: "user", Content: s.contextMessage() + "\nUSER SAYS: " + text})

	var ans modelAnswer
	var next spec.Spec
	var problems []string
	for attempt := 0; attempt < 2; attempt++ {
		out, err := s.model.Chat(ctx, msgs, true)
		if err != nil {
			return nil, err
		}
		js := llm.ExtractJSON(out)
		ans = modelAnswer{}
		if js == "" || json.Unmarshal([]byte(js), &ans) != nil {
			if attempt == 0 {
				msgs = append(msgs, llm.Message{Role: "assistant", Content: out},
					llm.Message{Role: "user", Content: "That was not valid JSON. Reply again with only the JSON object."})
				continue
			}
			return nil, errors.New("the model did not return valid JSON")
		}
		next, err = spec.ApplyPatch(s.Spec, ans.Changes)
		if err != nil {
			problems = []string{err.Error()}
		} else {
			problems = next.Normalize()
		}
		if len(problems) == 0 || attempt == 1 {
			break
		}
		msgs = append(msgs, llm.Message{Role: "assistant", Content: js},
			llm.Message{Role: "user", Content: "Those changes had problems: " + strings.Join(problems, "; ") + ". Fix them and reply with the full JSON again."})
	}
	s.Likes = append(s.Likes, ans.Likes...)
	s.Dislikes = append(s.Dislikes, ans.Dislikes...)
	reply := &Reply{Text: ans.Reply, Questions: ans.Questions, UsedModel: true}
	gen := len(ans.Changes) > 0 && string(ans.Changes) != "{}" && string(ans.Changes) != "null"
	if ans.Generate != nil {
		gen = *ans.Generate && (gen || s.current() == nil)
	}
	if gen && next.Tempo > 0 {
		s.Spec = next
		t, err := s.generateLocked(ans.Reply)
		if err != nil {
			return nil, err
		}
		reply.Take = t
		reply.Explain = t.Result.Explain
		reply.Warnings = append(problems, t.Result.Warnings...)
	}
	for _, sg := range ans.Suggestions {
		if strings.TrimSpace(sg) != "" {
			reply.Suggestions = append(reply.Suggestions, Chip{Label: sg, Say: sg})
		}
	}
	if len(reply.Suggestions) == 0 {
		reply.Suggestions = s.NextSteps()
	}
	s.say("assistant", strings.Join(append([]string{ans.Reply}, ans.Questions...), " "))
	return reply, nil
}

// LoadRiff analyses-in a riff, adapts the settings to it and makes a first take.
func (s *Session) LoadRiff(r *riff.Riff) (*Reply, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Riff = r
	num, _, _ := spec.ParseMeter(s.Spec.TimeSignature)
	bars := int(math.Max(1, math.Ceil(r.Beats/float64(num)-1e-6)))
	ideas := RiffIdeas(r)
	patch := map[string]any{"tempo": math.Round(r.Tempo)}
	// Start from the best idea, sized to the riff.
	if len(ideas) > 0 {
		var c map[string]any
		_ = json.Unmarshal(ideas[0].Changes, &c)
		for k, v := range c {
			patch[k] = v
		}
	}
	patch["replace_sections"] = true
	style := "rock"
	if all, ok := patch["all_sections"].(map[string]any); ok {
		if st, ok := all["style"].(string); ok {
			style = st
		}
		delete(patch, "all_sections")
	}
	patch["sections"] = []any{map[string]any{"name": "riff", "bars": bars, "style": style}}
	b, _ := json.Marshal(patch)
	next, err := spec.ApplyPatch(s.Spec, b)
	if err != nil {
		return nil, err
	}
	next.Normalize()
	s.Spec = next
	t, err := s.generateLocked("riff loaded")
	if err != nil {
		return nil, err
	}
	var text strings.Builder
	fmt.Fprintf(&text, "Got your riff: about %.0f BPM, %d bar%s, %s feel. ", r.Tempo, bars, plural(bars), map[string]string{"16th": "straight", "triplet": "triplet/shuffle"}[r.Subdivision])
	if len(ideas) > 0 {
		fmt.Fprintf(&text, "Here's a first idea, %s, because %s. Tap another idea below or tell me what you want.", ideas[0].Label, ideas[0].Why)
	}
	reply := &Reply{Text: text.String(), Questions: r.Questions, Take: t, Explain: append(r.Notes, t.Result.Explain...), Warnings: t.Result.Warnings}
	reply.Suggestions = append(ideas[min(1, len(ideas)):], s.NextSteps()...)
	if len(reply.Suggestions) > 6 {
		reply.Suggestions = reply.Suggestions[:6]
	}
	s.say("assistant", reply.Text)
	return reply, nil
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// ClearRiff forgets the loaded riff.
func (s *Session) ClearRiff() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Riff = nil
	for i := range s.Spec.Sections {
		if s.Spec.Sections[i].Kick == "follow_riff" {
			s.Spec.Sections[i].Kick = "style"
		}
	}
	s.Spec.TempoMap = "steady"
}

// LoadReference stores a reference analysis and offers to use its feel.
func (s *Session) LoadReference(ref *reference.Result) *Reply {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Ref = ref
	use := Chip{Label: "Use this feel", Why: "start from the closest groove in my library", Changes: ref.Changes}
	if s.Riff != nil {
		// Keep the riff's tempo and length; borrow only the groove.
		var c map[string]any
		_ = json.Unmarshal(ref.Changes, &c)
		delete(c, "tempo")
		if secs, ok := c["sections"].([]any); ok && len(secs) > 0 {
			if m, ok := secs[0].(map[string]any); ok {
				delete(m, "name")
				c["all_sections"] = m
			}
		}
		delete(c, "sections")
		use.Changes, _ = json.Marshal(c)
		use.Why += " (keeping your riff's tempo)"
	}
	chips := []Chip{use}
	for _, m := range ref.Matches[1:] {
		chips = append(chips, styleChip(m.StyleID, m.Tempo, "another close match"))
	}
	text := ref.Description
	s.say("assistant", text)
	return &Reply{Text: text, Suggestions: chips}
}

// Rate records how the user felt about a take.
func (s *Session) Rate(id, rating int, note string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.Takes {
		if t.ID == id {
			t.Rating, t.Note = rating, note
			desc := fmt.Sprintf("take %d (%s)", id, t.Summary)
			if note != "" {
				desc += ": " + note
			}
			if rating > 0 {
				s.Likes = append(s.Likes, desc)
			} else if rating < 0 {
				s.Dislikes = append(s.Dislikes, desc)
			}
			return s.saveLocked()
		}
	}
	return fmt.Errorf("no take %d", id)
}

// Revert goes back to an earlier take's settings (as a new take).
func (s *Session) Revert(id int) (*Reply, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.Takes {
		if t.ID == id {
			s.Spec = t.Spec.Clone()
			nt, err := s.generateLocked("back to take")
			if err != nil {
				return nil, err
			}
			msg := fmt.Sprintf("Back to take %d's settings.", id)
			s.say("assistant", msg)
			return &Reply{Text: msg, Take: nt, Explain: nt.Result.Explain, Suggestions: s.NextSteps()}, nil
		}
	}
	return nil, fmt.Errorf("no take %d", id)
}

// Undo returns to the take before the latest one.
func (s *Session) Undo() (*Reply, error) {
	s.mu.Lock()
	n := len(s.Takes)
	id := 0
	if n >= 2 {
		id = s.Takes[n-2].ID
	}
	s.mu.Unlock()
	if n < 2 {
		return nil, errors.New("nothing to undo yet")
	}
	return s.Revert(id)
}

func (s *Session) saveLocked() error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.Dir, "session.json"), b, 0o644)
}

// Snapshot returns a JSON copy of the session for export.
func (s *Session) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return json.MarshalIndent(s, "", "  ")
}

// Restore replaces the session's content from an exported snapshot.
func (s *Session) Restore(data []byte) error {
	var in Session
	if err := json.Unmarshal(data, &in); err != nil {
		return fmt.Errorf("not a DrumBrain session file: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Spec, s.Riff, s.Ref = in.Spec, in.Riff, in.Ref
	s.Likes, s.Dislikes, s.History, s.Takes = in.Likes, in.Dislikes, in.History, in.Takes
	s.Spec.Normalize()
	for _, t := range s.Takes {
		t.Result = nil
		t.File = filepath.Join(s.Dir, fmt.Sprintf("take_%03d.mid", t.ID))
		if res, err := groove.Generate(t.Spec, s.Riff); err == nil {
			t.Result = res
			if b, err := res.Song.Bytes(); err == nil {
				_ = os.WriteFile(t.File, b, 0o644)
			}
		}
	}
	return s.saveLocked()
}

// Lock-free read helpers for the server (callers must not mutate).
func (s *Session) View(fn func(s *Session)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(s)
}
