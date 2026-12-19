#!/usr/bin/env python3
"""Build the small sampled drum kit DrumBrain plays in the browser.

Source: Big Rusty Drums by Karoryfer Samples, CC0 (public domain):
https://github.com/sfzinstruments/karoryfer.big-rusty-drums

For each drum we take a few loudness layers and two takes of each, mix the
microphones down to mono with the kit's own default balance, trim the tail,
level the drum, and write FLAC files plus kit.json to internal/server/web/kit/.
Only the developer runs this (it downloads about 25 MB once into a cache
folder); the app itself never downloads samples.

Needs: python3 with numpy, ffmpeg.
Usage: python3 scripts/build_kit.py [cache_dir]
"""
import json, os, subprocess, sys, urllib.request
import numpy as np

REPO = "https://raw.githubusercontent.com/sfzinstruments/karoryfer.big-rusty-drums/HEAD/Samples/"
SR = 44100
HERE = os.path.dirname(os.path.abspath(__file__))
OUT = os.path.join(HERE, "..", "internal", "server", "web", "kit")
CACHE = sys.argv[1] if len(sys.argv) > 1 else os.path.join(HERE, "..", ".kit-cache")

# voice: folder, file prefix, recorded layers (vl1..N), layers we keep
# (ghost/soft/normal/accent), takes per layer, mic balance, length in
# seconds, and the peak level of the loudest layer in dBFS (the drum balance).
VOICES = {
    "kick":        ("kick_24/kick", "k", 14, [6, 10, 14], 2, {"kick": 1.0, "oh": 0.2}, 0.6, -1.0),
    "snare":       ("snare_14/center", "sn_center", 10, [1, 4, 7, 10], 2, {"top": 1.0, "btm": 0.4, "oh": 0.6}, 0.8, -1.5),
    "sidestick":   ("snare_14/sidestick", "sn_ss", 4, [2, 4], 2, {"top": 1.0, "btm": 0.3, "oh": 0.5}, 0.4, -8.0),
    "hihat":       ("hihat_14/cl", "ht_cl", 6, [2, 4, 6], 2, {"cl": 1.0, "oh": 0.7}, 0.45, -9.0),
    "pedal_hihat": ("hihat_14/chik", "ht_chik", 5, [3, 5], 1, {"cl": 1.0, "oh": 0.7}, 0.4, -12.0),
    "open_hihat":  ("hihat_14/open", "ht_open", 6, [3, 6], 1, {"cl": 1.0, "oh": 0.7}, 1.3, -8.0),
    "ride":        ("ride_22/rd", "rd", 10, [5, 8, 10], 2, {"cl": 0.4, "oh": 1.0}, 2.0, -10.0),
    "ride_bell":   ("ride_22/bl", "rd_bl", 4, [2, 4], 1, {"cl": 0.4, "oh": 1.0}, 2.0, -9.0),
    "crash":       ("crash_17/cr", "cr", 5, [3, 5], 1, {"cl": 0.4, "oh": 1.0}, 3.0, -4.0),
    "crash2":      ("crash_sizzle_17/cr", "crs", 6, [3, 6], 1, {"cl": 0.4, "oh": 1.0}, 3.0, -4.5),
    "china":       ("china_18/cn", "cn", 5, [3, 5], 1, {"cl": 0.4, "oh": 1.0}, 2.5, -5.0),
    "tom_hi":      ("tom_14/center", "t14", 6, [3, 6], 2, {"cl": 1.0, "oh": 0.7}, 1.2, -3.0),
    "tom_mid":     ("tom_15/center", "t15", 7, [4, 7], 2, {"cl": 1.0, "oh": 0.7}, 1.2, -3.0),
    "tom_low":     ("tom_18/center", "t18", 8, [4, 8], 2, {"cl": 1.0, "oh": 0.7}, 1.3, -3.0),
    "tom_floor":   ("tom_22/center", "t22", 7, [4, 7], 2, {"cl": 1.0, "oh": 0.7}, 1.4, -3.0),
}
# Lowest MIDI velocity each kept layer is used for (DrumBrain writes ghost 40,
# soft 78, normal 102, accent 122, give or take humanizing).
VEL_FLOORS = {4: [0, 60, 90, 112], 3: [0, 90, 112], 2: [0, 100]}
# The velocity each layer stands for: playback scales by vel / nominal.
VEL_NOMINAL = {4: [40, 78, 102, 122], 3: [78, 102, 122], 2: [85, 120]}


def fetch(rel):
    path = os.path.join(CACHE, rel)
    if not os.path.exists(path):
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with urllib.request.urlopen(REPO + rel) as r, open(path + ".part", "wb") as f:
            f.write(r.read())
        os.replace(path + ".part", path)
    return path


def decode(path):
    raw = subprocess.run(["ffmpeg", "-v", "error", "-i", path, "-ac", "1", "-ar", str(SR), "-f", "f32le", "-"],
                         check=True, capture_output=True).stdout
    return np.frombuffer(raw, dtype=np.float32)


def render(folder, prefix, vl, rr, mics, secs):
    n = int(secs * SR)
    mix = np.zeros(n, dtype=np.float32)
    for mic, gain in mics.items():
        x = decode(fetch(f"{folder}/{mic}/{prefix}_vl{vl}_rr{rr}.flac"))[:n]
        mix[:len(x)] += gain * x
    fade = int(min(0.25, secs / 4) * SR)  # gentle fade so the trimmed tail doesn't click
    mix[-fade:] *= np.linspace(1, 0, fade, dtype=np.float32) ** 2
    return mix


def write_flac(path, x):
    pcm = np.clip(x, -1, 1).astype(np.float32).tobytes()
    subprocess.run(["ffmpeg", "-v", "error", "-y", "-f", "f32le", "-ar", str(SR), "-ac", "1", "-i", "-",
                    "-sample_fmt", "s16", "-compression_level", "12", path], input=pcm, check=True)


def main():
    os.makedirs(OUT, exist_ok=True)
    for f in os.listdir(OUT):
        if f.endswith(".flac"):
            os.remove(os.path.join(OUT, f))
    kit = {"source": "Big Rusty Drums by Karoryfer Samples (CC0)", "rate": SR, "voices": {}}
    for voice, (folder, prefix, _n, keep, takes, mics, secs, peak_db) in VOICES.items():
        layers = [[render(folder, prefix, vl, rr, mics, secs) for rr in range(1, takes + 1)] for vl in keep]
        loudest = max(float(np.abs(x).max()) for x in layers[-1])
        gain = 10 ** (peak_db / 20) / loudest  # one gain per drum keeps the layers' natural dynamics
        entry = []
        for i, takes_audio in enumerate(layers):
            files = []
            for j, x in enumerate(takes_audio):
                name = f"{voice}_{i + 1}_{j + 1}.flac"
                write_flac(os.path.join(OUT, name), x * gain)
                files.append(name)
            entry.append({"min_vel": VEL_FLOORS[len(keep)][i], "vel": VEL_NOMINAL[len(keep)][i], "files": files})
        kit["voices"][voice] = entry
        print(f"{voice:12s} {len(keep)} layers x {takes}")
    with open(os.path.join(OUT, "kit.json"), "w") as f:
        json.dump(kit, f, indent=1)
    size = sum(os.path.getsize(os.path.join(OUT, f)) for f in os.listdir(OUT))
    print(f"wrote {OUT} ({size / 1e6:.1f} MB)")


if __name__ == "__main__":
    main()
