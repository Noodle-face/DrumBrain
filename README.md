# DrumBrain

**Drum parts for people who don't play drums.**

Play DrumBrain a guitar or bass riff, describe what you want in plain words, and it writes a drum part as MIDI. You can then keep refining it in conversation: "heavier", "half time in the second half", "crash on 1 and 3", "fills every 4 bars". The MIDI drops straight into EZdrummer 3, Superior Drummer, Addictive Drums, Steven Slate Drums or any DAW drum track.

It's meant for getting **ideas and a solid starting point** quickly, not for album-ready programming.

- 🎸 **Fits your riff.** Finds the tempo even if you drift off the click, hears where your notes land, and can lock the kick to your chugs.
- 💬 **Talk to it.** A free local AI model (via [Ollama](https://ollama.com)) turns plain-English requests into drum settings. With no model installed, it still understands common phrases, and every button works.
- 🧠 **Knows real grooves.** 47 built-in grooves across metal, punk, rock, pop, funk, hip-hop, electronic, reggae, Latin, jazz, blues and country, each explained in plain English.
- 💡 **Suggests things.** Grooves that suit your riff ("your riff gallops, so try a galloping kick") and one-tap next steps after every take.
- 🎧 **Borrows a feel from a song.** Point it at part of a song (say 1:32–1:50) and it picks the closest groove from its own library at that tempo. It never copies the song's drum part.
- ▶️ **GUI with a player.** Chat, drum-grid view, playback along with your riff, takes you can rate 👍/👎 and go back to, MIDI export, saved sessions.
- 🪶 **One small program.** Written in Go with no dependencies. Runs on Linux and Windows (macOS builds too).

## Quick start

### 1. Get DrumBrain

Download it from the [releases page](https://github.com/Noodle-face/DrumBrain/releases):

- **Windows**: `DrumBrain-Setup-windows-amd64.exe`. It installs for you only (no admin rights) and adds Start menu and desktop shortcuts. Windows may warn that the installer is from an unknown publisher (it isn't code-signed yet): choose *More info → Run anyway*.
- **Linux**: `drumbrain-linux-amd64.tar.gz` (or `arm64`). Unpack it and run `./install.sh` to add DrumBrain to your app menu, or just run `./drumbrain`.

Everything it needs is included: the app and [yt-dlp](https://github.com/yt-dlp/yt-dlp) for pulling in songs by link or name (DrumBrain keeps yt-dlp up to date itself). No ffmpeg needed. When a new version is out, DrumBrain asks whether to install it (one small check with GitHub when it starts; `-no-update-check` turns it off).

Or build from source (needs [Go](https://go.dev/dl/) 1.22 or newer):

```sh
git clone https://github.com/Noodle-face/DrumBrain
cd DrumBrain
go build -o drumbrain ./cmd/drumbrain      # Windows: go build -o drumbrain.exe ./cmd/drumbrain
```

`make dist` builds plain binaries for Linux, Windows and macOS into `dist/`; `make release` builds the release packages (see Development).

### 2. (Optional, recommended) Set up the free AI model

In the app, open the menu (☰) and choose **Set up the AI…** (it also offers itself the first time). It installs [Ollama](https://ollama.com) with Ollama's official installer (on Linux it asks for your password), then downloads a model with a progress bar: `qwen2.5:7b` (4.7 GB, best) or `qwen2.5:3b` (1.9 GB, for slower computers). By hand:

```sh
# Install Ollama from https://ollama.com (Linux, Windows, macOS), then:
ollama pull qwen2.5:7b
```

`qwen2.5:7b` needs about 5 GB of RAM and runs fine on a CPU. On a weaker machine use `ollama pull qwen2.5:3b` and start DrumBrain with `-model qwen2.5:3b`. Any OpenAI-compatible server works too (llama.cpp `llama-server`, LM Studio, vLLM): pass `-llm-url http://host:port/v1 -model NAME`. For a hosted API, set `DRUMBRAIN_API_KEY`.

DrumBrain itself never charges anything, and with a local model nothing leaves your computer.

### 3. Run it

```sh
./drumbrain
```

Your browser opens the app (it only listens on `127.0.0.1`). Takes are saved as MIDI files in `~/DrumBrain/sessions/<date-time>/`.

## Web version (try it without installing)

`make web` builds a static web page in `docs/` that any plain web host (for example GitHub Pages, serving the `docs/` folder) can serve. The same Go engine runs inside the browser tab as WebAssembly (`drumbrain.wasm`, about 14 MB, about 4 MB compressed, plus the 2.7 MB drum kit), so there is no server and nothing you do leaves the browser.

What's different from the desktop app:

- **Basic mode only**: no AI model, so chat understands common phrases ("blast beat at 200", "half time", "fills every 4 bars") and every button works.
- **No song links**: links and "pull in <song>" need yt-dlp, which only the desktop app can run. Loading an audio file of the song (🎧 Reference song) works.
- **Nothing is saved automatically**: takes live in the tab until you close it. Use Export MIDI, or ☰ → Save session… to download your work (Open session… loads it back).
- Loading a long recording can freeze the page for a moment while it is analysed.

To try it locally: `make web`, then `cd docs && python3 -m http.server 8811` and open http://127.0.0.1:8811/ (opening `index.html` as a file doesn't work, because browsers won't load WebAssembly from `file://`).

## Using it

1. **Load a riff** (🎸). WAV, MP3, FLAC and OGG all work in the app, and MIDI riffs (from Guitar Pro or a DAW) work too. A dry/DI signal works best. Start playing on beat 1.
2. DrumBrain reports the tempo and feel, suggests grooves that suit the riff, and makes a first take. If it's unsure (for example whether you're at 90 or 180 BPM), it asks.
3. **Press ▶** and turn on *Play with my riff* to hear both together. Click a bar number in the grid to start playback there. If the drums sound shifted against your riff (for example it starts with a pickup note), use **Beat 1 of my riff: ◀ earlier / later ▶** above the grid.
4. **Refine it.** Type what you want, or tap a suggestion. Some examples:
   - `blast beat at 160 with double bass and crash on 1 and 3`
   - `make the kick follow my riff`
   - `half time, with a china`
   - `add a chorus with a breakdown, 8 bars`
   - `fills every 4 bars` / `no fills`
   - `looser, more human` / `tight and robotic`
   - `what's a ghost note?`
5. **Click the grid** to change single hits: click a square to add or remove a hit, Shift-click for a loud hit, right-click for a soft one. *＋ Add a drum* gives you a row for a drum the groove doesn't use yet (a china, a cowbell…). Your clicks stay through tempo and groove changes and go into the MIDI; *Clear my edits* removes them.
6. **Tweak** tempo, time signature, groove, bars and feel with the controls above the grid. These update the take you're on; chat requests, ideas and 🎲 Variation make a new take.
7. **Rate takes** 👍/👎. It remembers what you like. ↺ returns to any earlier take.
8. **Export MIDI** and drag it into EZdrummer 3 (or any drum plugin or DAW drum track).

**A riff per part.** Once your song has several parts (verse, chorus…), 🎸 asks what the riff is for: the whole song, or one part. A part's kick can then follow its own riff, and playback plays each part's riff under it.

**Exact hits by counting.** `kick on 1 and the and of 2, snare on 3` or `hats on every 8th` set exact one-bar patterns. Drummers count a bar as "1 e and a 2 e and a…".

The chat panel can be made wider or hidden with ◂ ▸, and *Clear chat* starts the conversation over without touching your takes. ☰ → *New session* starts completely fresh (the old one stays in its folder).

**Follow my timing.** If you recorded without a click, turn this on. The MIDI then gets a tempo map that speeds up and slows down with your playing, and starts with one empty count-in bar so it lines up with your recording when both start at zero in your DAW.

**Reference song** (🎧). Load a song you own, pick a section, and press *Analyze*. DrumBrain measures the tempo, whether the snare is on 2 and 4 or half-time, how busy the kick is, straight vs. triplet feel and the cymbal rate. It then starts from its closest *library* groove. It keeps only averages, never the notes, so the result is your own part with a similar feel. Instead of a file you can paste a link (YouTube and most other sites) or type `Artist - Song title`, or just say it in the chat: `pull in Hypocrisy - Roswell 47 from 1:32 to 1:50`. DrumBrain then downloads the song's audio with [yt-dlp](https://github.com/yt-dlp/yt-dlp) (included with the downloads; if you built DrumBrain yourself, install it with `pip install yt-dlp` or your package manager), your browser decodes it, and DrumBrain measures the part you picked. It deletes the audio once it has measured the feel. DrumBrain only goes online when you ask it to. Dense real mixes are harder than clean demos, so treat the match as a starting guess and use the alternatives it offers.

## Command line

```sh
drumbrain chat                                   # the same conversation in the terminal
drumbrain gen "d-beat at 180" -o dbeat.mid       # one-shot
drumbrain gen -riff riff.wav "heavier, kick follows my riff" -o drums.mid -preview mix.wav
drumbrain analyze riff.wav                       # tempo, feel, bar-by-bar attacks, groove ideas
drumbrain reference song.wav 1:32 1:50           # borrow a feel
drumbrain reference "Artist - Title" 1:32 1:50   # ...or from a link / song name (in the terminal: needs yt-dlp and ffmpeg)
drumbrain styles                                 # list the grooves
```

In the terminal, MP3 and FLAC need `ffmpeg` on your PATH; WAV and MIDI never do. The `-no-llm` option skips the AI model.

## MIDI details

- Type-0 MIDI file at 480 PPQ, with drums on channel 10 using the **General MIDI** drum map: kick 36, snare 38, cross-stick 37, closed hat 42, pedal hat 44, open hat 46, toms 48/45/43/41, crash 49/57, ride 51, ride bell 53, china 52, splash 55. EZdrummer, Superior Drummer and most drum instruments respond to these notes by default.
- For a different instrument, use a JSON drum map that changes only the notes you need (see `examples/custom-drum-map.json`), and say "use drum map /path/to/map.json" or set `"drum_map"` in the settings.
- Velocities carry accents and ghost notes. A little timing and velocity "humanize" is on by default; the *Feel* slider controls it.

## Grooves

- **Metal**: `blast_traditional`, `blast_hammer`, `blast_bomb`, `blast_gravity`, `skank`, `gallop`, `double_bass`, `double_bass_triplet`, `double_bass_shuffle`, `metal_groove`, `groove_metal`, `nu_metal`, `industrial`, `hardcore_two_step`, `halftime_double_bass`, `prog_seven` (7/4), `breakdown`, `djent`, `doom`, `tribal`
- **Punk**: `punk`, `polka`, `dbeat`
- **Rock**: `rock`, `hard_rock`, `halftime`, `post_punk`, `six_eight`
- **Pop**: `ballad`, `motown`, `waltz`
- **Funk**: `funk`, `halftime_shuffle`
- **Hip-hop**: `boom_bap`, `trap`
- **Electronic**: `four_on_floor`, `house`, `dnb`
- **Reggae**: `one_drop`, `rockers`, `steppers`, `ska`
- **Latin**: `bossa_nova`, `dembow`
- **Jazz / blues / country**: `jazz_swing`, `shuffle`, `train_beat`

Every groove can be adjusted: kick mode (follow the riff, 16th or triplet double bass, gallop, quarters…), snare (backbeat, half-time, blast…), which cymbal keeps time and how often, crashes, ghost notes, fills (toms, snare roll, triplet toms, kick/snare, blast, stop), intensity, swing, any time signature, and exact per-drum patterns such as `"kick": "x..x..x."`. A song can have several parts (intro/verse/chorus…), each with its own groove.

## How it works

```
riff audio ──► onset detection (spectral flux) ─► tempo (autocorrelation + prior)
              ─► beat tracking (dynamic programming, follows drift) ─► notes on a 16th/triplet grid
                                                                       │
your words ──► local LLM ─► JSON settings patch ─► validate ──────────►│
          (or the built-in phrase parser)                              ▼
                                         style library + kick/snare/cymbal/fill rules + humanize
                                                                       ▼
                                                     MIDI file  ·  grid + browser playback
```

- `internal/audio`: WAV decoding, FFT/STFT, tempo and beat tracking, riff analysis, drum profiles for reference songs
- `internal/groove`: the style library and the generator
- `internal/spec`: the settings model, validation and the merge-patch the AI edits
- `internal/llm`: an OpenAI-compatible client (Ollama by default)
- `internal/session`: the conversation, suggestions, phrase parser, takes and ratings
- `internal/reference`: matching a song section's feel to the library
- `internal/server`: the local web GUI (embedded HTML/JS; playback uses a sampled drum kit, with a WebAudio synth as a fallback)
- `internal/fetch`: pulling in a song you asked for, through yt-dlp
- `internal/desktop`, `internal/aisetup`, `internal/update`: the installed app's AI setup panel and updates
- `cmd/drumbrain`: the command line

## Limitations

- Riff analysis treats the first strong note as **beat 1** and assumes a steady meter. For a pickup, move beat 1 with the buttons above the grid; heavy rubato may need a tempo hint (`drumbrain analyze -tempo 140 riff.wav`) or a click track.
- Reference-song matching was tested on synthetic mixes. Real, dense productions will sometimes pick a neighbouring groove, which is why it always offers alternatives.
- The AI's replies depend on the local model. With small models DrumBrain keeps them on track: the phrase parser's reading of clear requests ("blast beat at 160") is passed to the model and wins over it, the model can only pick real grooves and settings (a JSON schema), and changes nobody asked for (a new tempo, say) are dropped. Run with `DRUMBRAIN_DEBUG=1` to log what the model answers.
- Only the General MIDI map is built in.

## Roadmap ideas

Drum maps for specific plugins · smarter downbeat detection · a native window wrapper.

## Development

```sh
make test    # go vet + all tests (synthetic riffs with tempo drift, reference mixes, MIDI round trips, AI protocol with a mock server)
make build
make web     # static web version in docs/ (commit docs/ after GUI changes so the site stays current)
make release # release packages in dist/ (needs makensis: apt install nsis)
```

**Making a release**: push a tag like `v0.2.0` (`git tag v0.2.0 && git push --tags`). CI tests it, runs `scripts/release.sh` (Windows installer, Linux packages with yt-dlp bundled, macOS binaries, the bundled yt-dlp's source) and publishes a GitHub release. Installed copies see it the next time they start and offer to update; the release text on GitHub is what the update pop-up shows under "what's new", so edit it there. To try the packages without releasing, run the *package* workflow on the Actions page and download its artifact.

The bundled yt-dlp program is GPLv3+ as a whole (its own code is public domain, but the ready-made program includes GPL parts). DrumBrain only runs it as a separate program, so DrumBrain stays MIT; the packages include the licenses (`THIRD-PARTY.txt`) and each release carries the matching yt-dlp source.

MIT licensed.

## Drum sounds

Playback in the app uses a small sampled kit made from **Big Rusty Drums** by Karoryfer Samples (CC0, public domain: https://github.com/sfzinstruments/karoryfer.big-rusty-drums). `scripts/build_kit.py` picks a few loudness layers and two takes of each drum, mixes the microphones to mono and writes `internal/server/web/kit/` (about 2.7 MB). Splash, cowbell, clap and tambourine aren't in that kit and play on the built-in synth. The **Sound** menu next to the play button switches to the simple synth. This only changes what you hear in DrumBrain: exported MIDI is the same, and EZdrummer or any other drum plugin uses its own kit.
