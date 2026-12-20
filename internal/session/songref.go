package session

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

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

// likeSongRE catches "something like the intro drumming to Square Hammer by
// Ghost": a song named by title and artist as the model for the drums.
var likeSongRE = regexp.MustCompile(`(?i)(?:like|similar to|sounds? like|in the style of|the feel of|inspired by)\s+(?:the\s+(?:\w+\s+){0,2}(?:drumming|drums|beat|groove|part|section|intro|verse|chorus|bridge|outro|breakdown)\s+(?:to|of|in|from|on)\s+)?["']?(.+?)["']?\s+by\s+(.+?)\s*(?:[.!?]|$)`)

// Words that make "X by Y" a drum description, not a song title.
var notATitleRE = regexp.MustCompile(`(?i)\b(beat|groove|blast|fill|kick|snare|drums?|cymbal|hi-?hat|tempo|bpm|feel|pattern)\b`)

// Song parts DrumBrain can find by itself (the start of the song).
var introRE = regexp.MustCompile(`(?i)\b(intro|beginning|start of (?:the|that|it)|first (?:\d+|thirty|30) seconds|opening)\b`)

// Song parts it can't find by itself.
var otherPartRE = regexp.MustCompile(`(?i)\b(verse|chorus|bridge|outro|breakdown|solo|pre-?chorus|riff|middle|ending|end)\b`)

// "from that link", "of the same song", "it", or nothing but times.
var refersBackRE = regexp.MustCompile(`(?i)\b(?:that|this|the|same)\s+(?:link|song|video|track|url|youtube|one)\b|\b(?:it|youtube)\b`)

// songRequest handles messages that ask for a song: a link anywhere in the
// text, an explicit "pull in ...", "like <title> by <artist>", or start/end
// times (or "the intro") answering an earlier "which part?" or pointing
// back at the last song. It returns nil for anything else.
func (s *Session) songRequest(ctx context.Context, text, pending string) *Reply {
	from, to, hasTimes := fetch.FindTimes(text)
	intro := introRE.MatchString(text)
	src := fetch.FindURL(text)
	if src == "" {
		if m := pullRE.FindStringSubmatch(text); m != nil {
			src = cleanQuery(m[1])
		}
	}
	if src == "" {
		if m := likeSongRE.FindStringSubmatch(text); m != nil && !notATitleRE.MatchString(m[1]) {
			src = cleanQuery(m[2]) + " - " + cleanQuery(m[1])
		}
	}
	if src == "" && pending != "" {
		switch {
		case hasTimes || intro:
			src = pending
		case otherPartRE.MatchString(text) && len(strings.Fields(text)) <= 6:
			// "the chorus": DrumBrain can't find song parts by itself yet.
			s.pendingRef = pending
			q := "I can't find that part of the song by myself yet. Give me its start and end time, like 1:02 to 1:30 (on YouTube, the time shows under the video), or say \"the intro\" for the first 30 seconds."
			s.say("assistant", q)
			return &Reply{Text: q, Questions: []string{q}}
		}
	}
	if src == "" && s.lastSong != "" && hasTimes {
		rest := strings.TrimSpace(clockRE.ReplaceAllString(text, ""))
		rest = strings.Trim(trailingJoinRE.ReplaceAllString(rest, ""), " -–,.")
		if refersBackRE.MatchString(text) || len(strings.Fields(rest)) <= 2 {
			src = s.lastSong
		}
	}
	if src == "" {
		return nil
	}
	if !hasTimes && intro {
		from, to = "0:00", "0:30"
	}
	s.lastSong = src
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
		q := fmt.Sprintf("Which part of %s should I listen to? Give me a start and end time, like 1:32 to 1:50 (10 to 30 seconds of the part you like works best), or say \"the intro\".", what)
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
	if s.Fetch == nil && s.BrowserDecode && (s.Download != nil || !fetch.HaveFFmpeg()) {
		return s.downloadForBrowserLocked(ctx, source, start, end)
	}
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

// fetchedSong is a downloaded song waiting for the browser to decode it.
type fetchedSong struct {
	id    string
	data  []byte
	title string
	at    time.Time
}

// downloadForBrowserLocked downloads the whole song (no ffmpeg needed) and
// hands it to the GUI to decode; the GUI sends the chosen part back to
// ListenTo, which borrows its feel. Only the latest song is kept.
func (s *Session) downloadForBrowserLocked(ctx context.Context, source string, start, end float64) (*Reply, error) {
	get := s.Download
	if get == nil {
		get = fetch.Whole
	}
	data, title, err := get(ctx, source)
	if err != nil {
		return nil, err
	}
	s.fetched = &fetchedSong{id: strconv.FormatInt(time.Now().UnixNano(), 36), data: data, title: title, at: time.Now()}
	s.pendingRef = ""
	what := "the song"
	if title != "" {
		what = fmt.Sprintf("%q", title)
	}
	return &Reply{
		Text:   fmt.Sprintf("Got %s. Listening to %s–%s…", what, clock(start), clock(end)),
		Listen: &Listen{ID: s.fetched.id, Title: title, Start: start, End: end},
	}, nil
}

// Fetched returns a downloaded song's audio for the GUI to decode.
func (s *Session) Fetched(id string) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fetched == nil || s.fetched.id != id || time.Since(s.fetched.at) > 30*time.Minute {
		return nil, false
	}
	return s.fetched.data, true
}

// ListenTo finishes a download the browser decoded: it borrows the feel of
// the analysed part (res) and forgets the audio.
func (s *Session) ListenTo(id string, res *reference.Result) *Reply {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fetched != nil && s.fetched.id == id {
		if s.fetched.title != "" {
			res.Description = fmt.Sprintf("I listened to %q. %s", s.fetched.title, res.Description)
		}
		s.fetched = nil
	}
	return s.loadReferenceLocked(res)
}

func clock(sec float64) string {
	m := int(sec) / 60
	return fmt.Sprintf("%d:%02d", m, int(sec)-m*60)
}
