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
- **The default model is Ollama `qwen2.5:7b`** at `http://localhost:11434/v1`, through any OpenAI-compatible endpoint (llama.cpp, LM Studio and vLLM also work). The env vars are `DRUMBRAIN_LLM_URL`, `DRUMBRAIN_MODEL` and `DRUMBRAIN_API_KEY`. Invalid model output is retried once, then falls back. `DRUMBRAIN_DEBUG=1` logs every raw model answer.
- **Keeping a 7B model on track** (tested with real qwen2.5:7b on 2026-12-19; on its own it ignored "blast beat", invented style ids and changed the tempo unasked):
  - `ChatSchema` sends a JSON schema (`session/schema.go`) with enums for styles and modes, keys ordered so `reply` comes before `changes`; servers that refuse it fall back to `json_object`. `max_tokens` 1200 stops grammar runaways.
  - The phrase parser runs first; its patch goes to the model as a PARSER HINT and is merged over the model's changes (`mergeHint`), so explicit words win. If the model answers "no change" to a non-question the parser understood, the parser's reading is used.
  - `guardPatch` drops unasked tempo, feel, meter, swing and exact patterns, and lane changes (kick/snare/cymbal) when the parser picked the groove.
  - "What is X" questions with a glossary term are answered from the glossary, never by the model. Normalize problems left after the retry are auto-corrected and only logged.
- **The no-LLM fallback** is a phrase parser (`internal/session/fallback.go`) plus deterministic suggestion chips (`suggest.go`), so everything works without a model.
- **The GUI is a local web app** embedded in the binary (`internal/server/web`), served on `127.0.0.1` with Host and Origin checks, and opened in the default browser. The browser decodes any audio format (WAV, MP3, FLAC, OGG) and posts mono float32 PCM, so the GUI never needs ffmpeg. Playback uses a sampled kit (`kit.js` + `web/kit/`: Big Rusty Drums by Karoryfer, CC0, cut down to 2.7 MB of mono FLAC by `scripts/build_kit.py`; velocity picks a loudness layer, takes alternate, open hats are cut off by the next hat hit, `KIT_GAIN` makeup gain into a limiter). Splash, cowbell, clap and tambourine, and the "Simple synth" choice in the Sound menu, use the WebAudio synth (`synth.js`). The wasm build doesn't embed `web/kit` (`embed_wasm.go`); `make web` copies it to `docs/kit`. Drums can play in riff time (following the player's drift) through per-beat time maps. Looping is scheduled on the audio clock one cycle ahead (`scheduleCycle`/`nextCycle` in app.js), skipping the count-in bar, so it is gapless. New takes swap in without stopping (`swapTake`): chat changes land on the next bar line, quick controls and grid clicks right away, keeping the position in bars and beats. Crashes use one cymbal unless `two_crashes` is set (the owner's choice on 2026-12-19). **Fills are off by default** (`DefaultSection`: `fill.end` false) and phrase crashes (beat 1 every 4 bars) are on; the Fills and Crashes switches in the quick controls set `fill` and the section's `no_crashes` for all parts (owner's choice, 2026-12-19). `guardPatch` drops the model's `fill` changes unless the user mentions fills, and `no_crashes` unless they mention crashes. The grid draws hits snapped to the nearest step (humanized hits can be a few ticks early).
- **MIDI**: type 0, 480 PPQ, channel 10, **General MIDI drum map** (EZD3 compatible by default). Custom JSON drum maps override single notes (`examples/custom-drum-map.json`).
- **Off-tempo riffs**: spectral-flux onsets, an autocorrelation tempo estimate with a prior near 130 BPM, then Ellis-style dynamic-programming beat tracking that follows drift. The grid is shifted so the **first strong attack is beat 1**. Attacks are quantized to a 16th or triplet grid, whichever fits better. `tempo_map: follow_riff` writes a per-beat tempo map plus an empty count-in bar so the MIDI lines up with the recording.
- **Reference songs, no copying**: `internal/audio/drumprofile.go` keeps only *averaged* kick, snare and cymbal strength per 16th or triplet slot (trying normal, half, double and off-beat-shifted beat grids). `internal/reference` matches those averages to the library's templates and returns a library style plus tempo and a few settings. It never outputs the measured pattern. Keep it that way. Tuned on a real mix (Ghost, Square Hammer, 2026-12-19): snare and cymbals are measured from a harmonic/percussive-separated spectrogram (`percussive()` in dsp.go; the kick uses the full sound, since separation ate synthetic kicks); every beat grid is read twice, once taking the snare's share out of the kick and once the kick's share out of the snare (in that mix the kick read as "snare on every beat"), and the matcher keeps whichever fits; a kick-density penalty (`DensK`) stops busy kicks matching nonstop double bass. Scores under 0.75 add a "not very sure" note. A reference result is applied straight away as a new take; the other matches become chips.
- **Grid edits** are `edits` on a section ({bar, tick, voice, vel}; vel 0 removes), applied after humanize by `groove/edits.go`. Quick controls and grid clicks update the current take in place (`ApplyInPlace`, `rewriteCurrentLocked`); chat, chips, Variation and Clear edits make new takes, so Undo has steps.
- **Riffs**: one whole-song riff (`Session.Riff`, drives the tempo map) plus optional per-part riffs (`PartRiffs`, by lower-case part name) that a part's kick follows, looped from the part's start. Riffs keep every attack and the analysed grid (`Attacks`, `Base`), so beat 1 can be moved (`audio.ShiftDownbeat`) without the audio.
- **Non-drummer UX**: every style has a plain-English description, and replies explain terms. A glossary answers "what is X". After each take come 2 to 5 one-tap next steps. When a riff loads, it suggests grooves with a reason ("your riff gallops, so…").
- **Web version** (added 2026-12-19, so the owner can send a friend a link): `cmd/drumbrain-web` builds the engine for `GOOS=js GOARCH=wasm` and exposes `drumbrainRequest(method, path, contentType, bytes) → Promise<{status, contentType, body}>`, which runs the normal server handler in-process (`Server.InProcess()` skips the localhost Host/Origin checks; the desktop `ServeHTTP` keeps them). `app.js` sees `window.DrumBrainWeb` (set by the loader `cmd/drumbrain-web/web.js`) and routes `api()` and downloads (`saveFrom`, blob URLs) through it; there is one shared copy of app.js/app.css/synth.js/index.html. `make web` writes the static site to `docs/` (index.html gets the loader scripts added by awk; `wasm_exec.js` is copied from the Go install and must match the Go version that built the wasm). Web mode: no LLM (basic mode), `Server.NoSongLinks` answers links with a plain-English pointer to the desktop app, `Session.Fetch` returns the same message, and an empty session `Dir` means in-memory (`Session.writeFile`/`saveLocked` write nothing). The built `docs/` is committed so GitHub Pages can serve it from the branch: **re-run `make web` and commit `docs/` after GUI or engine changes**, or the site goes stale.
- **Releases and installs** (added 2026-12-19; the owner wants Linux and Windows releases where "everything is included"): `scripts/release.sh` (CI, on `v*` tags; `make release`) builds `DrumBrain-Setup-windows-amd64.exe` (NSIS, `packaging/windows/drumbrain.nsi`: per-user install to `%LOCALAPPDATA%\Programs\DrumBrain`, no admin, shortcuts, uninstaller) and `drumbrain-linux-{amd64,arm64}.tar.gz` (`drumbrain/` folder with `install.sh` → `~/.local/share/drumbrain`, menu entry), each with yt-dlp's standalone program bundled (checked against its SHA2-256SUMS), plus `yt-dlp-source-<ver>.tar.gz` because those programs are GPLv3+ as a whole (DrumBrain only execs it, so it stays MIT; `packaging/THIRD-PARTY.txt`, `GPL-3.0.txt` and yt-dlp's THIRD_PARTY_LICENSES go in every package). The `package` workflow builds the packages without publishing. The installer couldn't be test-run on the dev machine (no NSIS/Windows there): it's only built in CI.
- **No ffmpeg in the GUI**: with `Session.BrowserDecode` (desktop GUI) and no ffmpeg, a song request downloads the whole audio (`fetch.Whole`, `bestaudio`, no post-processing), the reply carries `Listen{id,start,end}`, the browser fetches `/api/fetched?id=`, decodes, cuts the part and posts it to `/api/reference?offset=..&fetched=id` (`Session.ListenTo`). yt-dlp is found in this order: `appdir.ToolsDir()` (self-updating copy), next to the program (copied to the tools folder on first use), PATH. YouTube works without a JS runtime for now (yt-dlp warns it's deprecated); if that breaks, bundling Deno is the fix.
- **AI setup panel** (`internal/aisetup`, `internal/desktop`, `desktop.js`): checks Ollama (`/api/tags`), installs it (Windows: downloads `OllamaSetup.exe`, runs `/SILENT`; Linux: `pkexec sh -c "curl -fsSL https://ollama.com/install.sh | sh"`, else shows the command), starts `ollama serve`, pulls `qwen2.5:7b` or `qwen2.5:3b` with progress (`/api/pull`), then `Session.SetModel` and saves the choice in `appdir` settings (flags and `DRUMBRAIN_MODEL` still win). It offers itself once (localStorage `aiSetupOffered`), then lives in the ☰ menu and the "set up the AI" pill. The Windows silent install and the pkexec path are untested on real machines.
- **Updates** (`internal/update`, `/api/update`): compares `main.version` (from the tag) with the latest GitHub release; dev builds (not `vX.Y.Z`) never update. The pop-up shows the release text, Install / Not now / Skip this version. Linux: downloads the tar.gz, replaces files next to the program (if writable), saves `Resume` (session folder) and `syscall.Exec`s itself on the same port with `-no-browser`; the page reloads when the version changes. Windows: runs the installer with `/S /RELAUNCH` and exits; the installer waits for the old exe to unlock, installs, reopens DrumBrain (new tab). Either way the next start reopens the session (`appdir.Settings.Resume`, 15-minute window). `DRUMBRAIN_UPDATE_API` points the check at a fake server for testing (the Linux flow was tested end to end that way).
- **License: MIT** (the owner can change it).

## Layout

```
cmd/drumbrain/        CLI: gui (default), chat, gen, analyze, reference, styles, version
cmd/drumbrain-web/    WebAssembly build of the GUI engine (js/wasm) + web.js loader; `make web` → docs/ (static site)
internal/appdir/      per-user settings folder (settings.json: chosen model, skipped version, resume, yt-dlp update time) and tools/
internal/aisetup/     AI setup: install/start Ollama, pull models with progress
internal/update/      release check, download, install, restart
internal/desktop/     desktop-only endpoints (/api/setup, /api/update), registered on the server by cmd/drumbrain
packaging/            installer (NSIS), Linux install.sh + .desktop, icons, README/THIRD-PARTY/GPL texts for packages
scripts/release.sh    builds the release packages (CI on v* tags; make release)
docs/                 built web version (generated by make web; committed for GitHub Pages)
internal/midi/        SMF writer/reader, tick→seconds through tempo maps
internal/kit/         drum voices, plain-English labels, GM map, JSON map loading
internal/spec/        Spec/Section/Fill model, Normalize(), ApplyPatch() (merge sections by name, all_sections, remove/reorder)
internal/groove/      styles.go (41-groove library), generate.go (lanes, kick/snare/cymbal modes, follow-riff, crashes, fills, swing, humanize, follow tempo map)
internal/riff/        Riff/Event/Features types, beat↔seconds mapping, grid strings for prompts
internal/audio/       WAV codec, ffmpeg fallback (CLI only), FFT/STFT, tempo + beat tracking, AnalyzeRiff, RiffFromMIDI, AnalyzeDrums (reference)
internal/reference/   reference-song feel matching
internal/fetch/       user-requested song sections from a link or "Artist - Title" search via yt-dlp
internal/preview/     offline drum synth → WAV (CLI previews, test fixtures)
internal/llm/         OpenAI-compatible client, status check, JSON extraction
internal/session/     the session: chat (LLM + fallback), takes, ratings, undo/revert, suggestions, prompt, persistence (session.json + take_NNN.mid)
internal/server/      HTTP API + embedded GUI (index.html, app.css, app.js, synth.js, kit.js, kit/ samples)
scripts/build_kit.py  rebuilds web/kit from Big Rusty Drums (developer tool; needs numpy + ffmpeg)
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
make release     # release packages in dist/ (installer + tar.gz with yt-dlp; needs makensis)
make web         # static web version in docs/ (serve with: cd docs && python3 -m http.server 8811)
```

Takes default to `~/DrumBrain/sessions/<date-time>/`. CI (`.github/workflows/ci.yml`) tests on Linux, Windows and macOS, and attaches release binaries when a `v*` tag is pushed.

## Status at hand-off (v0.1, commit dca512e; see "Done on 2026-12-19" below for later work)

Verified:
- All unit tests pass, including synthetic riffs at 100/120/150 BPM with ±3% drift (tempo within 4%, triplet detection), gallop grid reading, tempo hints, follow-riff kicks plus the tempo map lining up at 0.5 s, every style producing valid MIDI, deterministic seeds, spec patching, a MIDI round trip, the fallback parser, and the LLM protocol (including the retry) against a **mock** server.
- Reference matching on 7 synthetic mixes: the right style was in the top 3 for 7 of 7, and first for 6 of 7.
- End to end: the CLI `gen`/`analyze` and every GUI API endpoint. In the GUI (checked with headless Chrome), chips, chat, playback and the riff strip all worked.
- A synthetic gallop riff at 148 BPM came out with a kick exactly `x.xxx.xxx.xxx.xx` per bar.

**Not yet verified:**
- **A real local LLM.** No model was available in the build environment, so prompt quality with `qwen2.5:7b` is untested. Expect to tune `prompt.go`.
- **Real recordings.** Analysis was only tested on synthetic riffs and mixes. Real DI and amped guitar, bass, and dense commercial mixes (for reference) still need testing.
- **Real Windows and macOS runs** (they cross-compile cleanly).
- Audible quality of the sampled kit and its balance: levels were set by measurement, not by ear.

## Known limitations / next steps (suggested order)

Done on 2026-12-19: sampled drum kit for playback, song links via yt-dlp, drum_map validation, model guards (see Key decisions), grid editing, beat-1 shifting, per-part riffs, 6 new grooves (47 total) and 2 fills (`linear`, `double_bass_toms`), wrapping grid, resizable chat with Clear chat, New session, quiet in-place quick controls, Fills/Crashes switches (fills off by default).

1. Run with the owner's **real riffs**. Tune `AnalyzeRiff` (thresholds, the downbeat heuristic, low-note classification) based on what goes wrong.
2. Keep tuning with **qwen2.5:7b** using `DRUMBRAIN_DEBUG=1`. Known weak spots: multi-part requests ("a verse and a chorus, chorus is a d-beat") where the model gives up and the parser only adds one part; the model's replies sometimes describe changes the guards dropped.
3. Reference matching on real songs and real yt-dlp downloads (not yet tried): there is no reliable "no drums detected" check yet (a cymbal-band ratio heuristic was tried and dropped because it didn't separate cases). Crashes hurt it: the synthetic skank at 180 with a crash every 4 bars reads as a 120 BPM triplet groove (the test fixtures use crash_every 0). Real songs crash a lot, so consider ignoring crash-heavy beats in `drumprofile.go`.
4. Drum maps for specific plugins (needs the real note charts; GM works for EZD3). A native window wrapper would need a third-party webview, against the no-dependency rule.
5. Part riffs: playback plays them at their recorded speed, so a part riff far from the song tempo drifts (the app warns). 7/8 grooves can't be written in the style format (PatBeats must be whole quarter beats).
6. 8th-note meters (6/8, 7/8) aren't handled by the "kick on 1 and 3" counting parser.
7. Playback: the sampled kit (added 2026-12-19) lacks splash, cowbell, clap and tambourine (synth fallback). Any added samples must be CC0 or CC-BY: GPL samples would make the distributed binary GPL, which clashes with MIT. Live playback through EZdrummer 3 over Web MIDI is possible later (the owner has a license but it isn't installed on their Linux machine).

## Working agreements

- Keep the non-drummer, plain-English tone in every user-facing string.
- Never add anything that reproduces a copyrighted song's drum part. Reference analysis must stay "feel only".
- Keep `go vet` and `go test ./...` green. Add tests with new features.
- Network calls only for: (1) the configured LLM endpoint; (2) **user-requested** song fetches: when the user pastes a link, says "pull in <song>" or "like <title> by <artist>" (with "the intro" = 0:00–0:30, otherwise it asks which part), fills the link box in the reference dialog, or the model sets its `reference` field, `internal/fetch` runs yt-dlp (bundled in releases; DrumBrain's own copy in the settings folder runs `yt-dlp -U` at most weekly, right before such a download) to download the song's audio to a temp folder, deleted right after (the GUI holds the bytes in memory until the browser has decoded them; the CLI with ffmpeg downloads only the section); (3) one update check to the GitHub API when the desktop GUI starts (off with `-no-update-check` / `DRUMBRAIN_NO_UPDATE_CHECK=1`), and the release download only after the user clicks Install; (4) the AI setup panel's buttons: Ollama's official installer and model downloads through Ollama's local API. Never fetch anything else, or without a user request; the start-up update check is the one exception. (The owner approved song fetches, and updates plus AI setup, on 2026-12-19.)
