# CLAUDE.md: project context for DrumBrain

This file hands the project over from the chat where v0.1 was designed and built, so a new Claude session can continue without that conversation. Read it fully, then `README.md`, before changing anything.

## Who it's for and what they asked for

The owner writes a lot of metal guitar, owns **EZdrummer 3**, and is **not a drummer**. He wants drum parts as *idea starters* ("boilerplate"), not album-ready programming. His requirements, in his words where possible:

1. Give it a **guitar or bass riff** plus a short description and it produces drums that match. It should also work with **no file at all** ("blast beat at 220 bpm 4/4 with cymbal accents on the 1 and 3").
2. **Iterative**: it asks what the user likes or dislikes and what to change, and keeps refining.
3. Any **parameters** the user wants: tempo, genre or style, groove or feel, specific drum patterns, optional fills, and so on.
4. **MIDI output** that works as a standalone track or imports into EZdrummer 3 and other drum tools.
5. Guitar takes may be **off tempo**: find the average tempo and work from that.
6. It may **ask the user questions** when the sound or the instructions are unclear.
7. **Someone who can't drum** must be able to use it and get a good starting point. No jargon, or explain the jargon.
8. It **offers suggestions** based on the user's answers and on the riff.
9. Bake in **real drumming knowledge across all genres** (research was done; see the style library).
10. A **GUI** with a chat box, a **MIDI player**, file controls, and import/export.
11. **Reference songs**: point it at part of a song ("something along these lines") and it pulls the *idea*. **It must NOT copy** the song's drum part.
12. **A free LLM** handles the text, and the whole thing is **free and open source**.
13. **Runs cleanly and efficiently**, on **Linux and Windows** (macOS later). The language was left to us.

## Key decisions (and why)

- **Go, standard library only, no third-party modules.** It builds to one static binary (about 7 MB) for Linux, Windows and macOS, with nothing to install. It is fast enough for DSP. Keep it dependency-free unless there's a strong reason not to.
- **The LLM never writes MIDI.** It edits a JSON *settings spec* (`internal/spec`) through a merge-patch protocol. A deterministic generator turns the spec into notes. This keeps output reliable with small local models and lets precise requests ("snare on 1 and 3") be followed exactly. The protocol, the style catalog and the rules are in `internal/session/prompt.go`.
- **The default model is Ollama `qwen2.5:7b`** at `http://localhost:11434/v1`, through any OpenAI-compatible endpoint (llama.cpp, LM Studio and vLLM also work). The env vars are `DRUMBRAIN_LLM_URL`, `DRUMBRAIN_MODEL` and `DRUMBRAIN_API_KEY`. Invalid model output is retried once, then falls back.
- **The no-LLM fallback** is a phrase parser (`internal/session/fallback.go`) plus deterministic suggestion chips (`suggest.go`), so everything works without a model.
- **The GUI is a local web app** embedded in the binary (`internal/server/web`), served on `127.0.0.1` with Host and Origin checks, and opened in the default browser. The browser decodes any audio format (WAV, MP3, FLAC, OGG) and posts mono float32 PCM, so the GUI never needs ffmpeg. Playback uses a small WebAudio drum synth (`synth.js`). Drums can play in riff time (following the player's drift) through per-beat time maps.
- **MIDI**: type 0, 480 PPQ, channel 10, **General MIDI drum map** (EZD3 compatible by default). Custom JSON drum maps override single notes (`examples/custom-drum-map.json`).
- **Off-tempo riffs**: spectral-flux onsets, an autocorrelation tempo estimate with a prior near 130 BPM, then Ellis-style dynamic-programming beat tracking that follows drift. The grid is shifted so the **first strong attack is beat 1**. Attacks are quantized to a 16th or triplet grid, whichever fits better. `tempo_map: follow_riff` writes a per-beat tempo map plus an empty count-in bar so the MIDI lines up with the recording.
- **Reference songs, no copying**: `internal/audio/drumprofile.go` keeps only *averaged* kick, snare and cymbal strength per 16th or triplet slot (trying normal, half, double and off-beat-shifted beat grids). `internal/reference` matches those averages to the library's templates and returns a library style plus tempo and a few settings. It never outputs the measured pattern. Keep it that way.
- **Non-drummer UX**: every style has a plain-English description, and replies explain terms. A glossary answers "what is X". After each take come 2 to 5 one-tap next steps. When a riff loads, it suggests grooves with a reason ("your riff gallops, so…").
- **License: MIT** (the owner can change it).

## Layout

```
cmd/drumbrain/        CLI: gui (default), chat, gen, analyze, reference, styles, version
internal/midi/        SMF writer/reader, tick→seconds through tempo maps
internal/kit/         drum voices, plain-English labels, GM map, JSON map loading
internal/spec/        Spec/Section/Fill model, Normalize(), ApplyPatch() (merge sections by name, all_sections, remove/reorder)
internal/groove/      styles.go (41-groove library), generate.go (lanes, kick/snare/cymbal modes, follow-riff, crashes, fills, swing, humanize, follow tempo map)
internal/riff/        Riff/Event/Features types, beat↔seconds mapping, grid strings for prompts
internal/audio/       WAV codec, ffmpeg fallback (CLI only), FFT/STFT, tempo + beat tracking, AnalyzeRiff, RiffFromMIDI, AnalyzeDrums (reference)
internal/reference/   reference-song feel matching
internal/preview/     offline drum synth → WAV (CLI previews, test fixtures)
internal/llm/         OpenAI-compatible client, status check, JSON extraction
internal/session/     the session: chat (LLM + fallback), takes, ratings, undo/revert, suggestions, prompt, persistence (session.json + take_NNN.mid)
internal/server/      HTTP API + embedded GUI (index.html, app.css, app.js, synth.js)
```

### Style library format (`internal/groove/styles.go`)
Each `Style` has layers per voice as pattern strings covering `PatBeats * Bars` beats: `X` accent, `x` hit, `o` soft, `g` ghost, `.` rest. Steps per beat = length / beats (16ths = 4, triplets = 3, 32nds = 8). It also has `TimeVoice` (the lane that cymbal overrides replace), `Accent`, `FollowRiff`, `DoubleBass`, `FillType`, `Tags` (fallback matching and suggestions), `Tempo` range, and an optional `Meter`. `TestStylePatternsAreWellFormed` and `TestEveryStyleGeneratesValidMIDI` validate every style, so add new grooves there and run the tests.

## Commands

```sh
make test        # go vet + go test ./... (all should pass)
make build       # ./drumbrain
./drumbrain      # GUI; -no-llm, -model, -llm-url, -port, -no-browser, -dir
./drumbrain chat | gen "..." [-riff f -o out.mid -preview mix.wav] | analyze riff.wav | reference song.wav 1:32 1:50 | styles
make dist        # cross-compiled binaries in dist/
```

Takes default to `~/DrumBrain/sessions/<date-time>/`. CI (`.github/workflows/ci.yml`) tests on Linux, Windows and macOS, and attaches release binaries when a `v*` tag is pushed.

## Status at hand-off (v0.1, commit dca512e)

Verified:
- All unit tests pass, including synthetic riffs at 100/120/150 BPM with ±3% drift (tempo within 4%, triplet detection), gallop grid reading, tempo hints, follow-riff kicks plus the tempo map lining up at 0.5 s, every style producing valid MIDI, deterministic seeds, spec patching, a MIDI round trip, the fallback parser, and the LLM protocol (including the retry) against a **mock** server.
- Reference matching on 7 synthetic mixes: the right style was in the top 3 for 7 of 7, and first for 6 of 7.
- End to end: the CLI `gen`/`analyze` and every GUI API endpoint. In the GUI (checked with headless Chrome), chips, chat, playback and the riff strip all worked.
- A synthetic gallop riff at 148 BPM came out with a kick exactly `x.xxx.xxx.xxx.xx` per bar.

**Not yet verified:**
- **A real local LLM.** No model was available in the build environment, so prompt quality with `qwen2.5:7b` is untested. Expect to tune `prompt.go`.
- **Real recordings.** Analysis was only tested on synthetic riffs and mixes. Real DI and amped guitar, bass, and dense commercial mixes (for reference) still need testing.
- **Real Windows and macOS runs** (they cross-compile cleanly).
- Audible quality of the in-browser synth versus EZD3: it is only a preview.

## Known limitations / next steps (suggested order)

1. Run with the owner's **real riffs**. Tune `AnalyzeRiff` (thresholds, the downbeat heuristic, low-note classification) based on what goes wrong. Riffs with pickups break the "first strong attack = beat 1" assumption, so consider a way to set the downbeat or offset in the GUI.
2. Test with **Ollama + qwen2.5:7b**. Check that the JSON follows the protocol and that the replies are short and jargon-free, then tune the system prompt. Consider Ollama's JSON-schema `format` for stricter output.
3. Reference matching on real songs: there is no reliable "no drums detected" check yet (a cymbal-band ratio heuristic was tried and dropped because it didn't separate cases). Consider light source separation or better band features.
4. Editing notes in the grid (click to toggle hits), saved as `patterns` on the section.
5. More grooves and genre-specific fills; drum maps for specific plugins; a native window wrapper (e.g. a webview).
6. Per-section riffs (verse riff vs chorus riff).

## Working agreements

- Keep the non-drummer, plain-English tone in every user-facing string.
- Never add anything that reproduces a copyrighted song's drum part. Reference analysis must stay "feel only".
- Keep `go vet` and `go test ./...` green. Add tests with new features.
- No network calls except to the configured LLM endpoint.
