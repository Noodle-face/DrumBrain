package session

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/Noodle-face/drumbrain/internal/fetch"
	"github.com/Noodle-face/drumbrain/internal/reference"
	"github.com/Noodle-face/drumbrain/internal/spec"
)

// Pulling in a song from a link or by name. This is the only place DrumBrain
// reaches the internet besides the language model, and only because the user
// asked: a pasted link, "pull in <song>", or the model's "reference" field.
// Only the averaged feel is kept (see internal/reference).

var pullRE = regexp.MustCompile(`(?i)^\s*(?:please\s+|can you\s+|could you\s+)?(?:pull in|pull up|fetch|search for|find the song|grab the song|use the song|listen to the song)\s+(.+)$`)

var clockRE = regexp.MustCompile(`\d{1,2}:\d{2}(?::\d{2})?(?:\.\d+)?`)

// songRequest handles messages that ask for a song: a link anywhere in the
// text, an explicit "pull in ..." command, or start/end times answering an
// earlier "which part?" question. It returns nil for anything else.
func (s *Session) songRequest(ctx context.Context, text, pending string) *Reply {
	from, to, hasTimes := fetch.FindTimes(text)
	src := fetch.FindURL(text)
	if src == "" {
		if m := pullRE.FindStringSubmatch(text); m != nil {
			src = cleanQuery(m[1])
		}
	}
	if src == "" && pending != "" && hasTimes {
		src = pending
	}
	if src == "" {
		return nil
	}
	return s.referenceRequest(ctx, src, from, to)
}

var trailingJoinRE = regexp.MustCompile(`(?i)(\s+(from|to|between|and|at|the part|part|section)|\s*[-–,])\s*$`)

// cleanQuery strips times and joining words from "Roswell 47 by Hypocrisy from 1:32 to 1:50".
func cleanQuery(q string) string {
	q = strings.Join(strings.Fields(clockRE.ReplaceAllString(q, " ")), " ")
	for {
		t := trailingJoinRE.ReplaceAllString(q, "")
		if t == q {
			break
		}
		q = t
	}
	return strings.Trim(q, ` "'.`)
}

// referenceRequest fetches source (link or song name) between from and to
// and borrows its feel; without times it asks which part and remembers the song.
func (s *Session) referenceRequest(ctx context.Context, source, from, to string) *Reply {
	source = strings.TrimSpace(source)
	start, err1 := reference.ParseClock(from)
	end, err2 := reference.ParseClock(to)
	if from == "" || to == "" || err1 != nil || err2 != nil || end-start < 3 {
		s.pendingRef = source
		what := "that song"
		if !fetch.IsURL(source) {
			what = fmt.Sprintf("%q", source)
		}
		q := fmt.Sprintf("Which part of %s should I listen to? Give me a start and end time, like 1:32 to 1:50 (10 to 30 seconds of the part you like works best).", what)
		s.say("assistant", q)
		return &Reply{Text: q, Questions: []string{q}}
	}
	r, err := s.referenceFromSourceLocked(ctx, source, start, end)
	if err != nil {
		msg := "I couldn't use that song: " + err.Error() + "."
		s.say("assistant", msg)
		return &Reply{Text: msg, Suggestions: s.NextSteps()}
	}
	return r
}

// ReferenceFromSource downloads part of a song (a link or a song name) and
// borrows its feel. Used by the GUI's reference dialog and the command line.
func (s *Session) ReferenceFromSource(ctx context.Context, source string, start, end float64) (*Reply, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.referenceFromSourceLocked(ctx, source, start, end)
}

func (s *Session) referenceFromSourceLocked(ctx context.Context, source string, start, end float64) (*Reply, error) {
	get := s.Fetch
	if get == nil {
		get = fetch.Section
	}
	clip, title, err := get(ctx, source, start, end)
	if err != nil {
		return nil, err
	}
	res, err := reference.AnalyzeSection(clip, start, 0)
	if err != nil {
		return nil, err
	}
	if title != "" {
		res.Description = fmt.Sprintf("I listened to %q. %s", title, res.Description)
	}
	s.pendingRef = ""
	return s.loadReferenceLocked(res), nil
}

// riffProblems catches settings that need a riff when none is loaded. On the
// last attempt it quietly falls back to the style's own kick and steady time.
func (s *Session) riffProblems(sp *spec.Spec, fix bool) []string {
	if s.Riff != nil {
		return nil
	}
	var p []string
	for i := range sp.Sections {
		if sp.Sections[i].Kick == "follow_riff" && s.PartRiffs[strings.ToLower(sp.Sections[i].Name)] == nil {
			if fix {
				sp.Sections[i].Kick = "style"
			} else {
				p = append(p, fmt.Sprintf("section %q: kick follow_riff needs a riff, and none is loaded (use another kick mode, e.g. 16ths for double bass)", sp.Sections[i].Name))
			}
		}
	}
	if sp.TempoMap == "follow_riff" {
		if fix {
			sp.TempoMap = "steady"
		} else {
			p = append(p, "tempo_map follow_riff needs a riff, and none is loaded")
		}
	}
	return p
}
