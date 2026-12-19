// A tiny drum synth for auditioning takes in the browser. Sounds are made
// once per AudioContext and then played as buffers, so scheduling is cheap.
"use strict";

const DrumSynth = (() => {
  function noise(n, seed) {
    let s = seed || 12345;
    const x = new Float32Array(n);
    for (let i = 0; i < n; i++) { s = (s * 1103515245 + 12345) & 0x7fffffff; x[i] = (s / 0x3fffffff) - 1; }
    return x;
  }
  function hp(x, a) {
    const y = new Float32Array(x.length); let px = 0, py = 0;
    for (let i = 0; i < x.length; i++) { py = a * (py + x[i] - px); px = x[i]; y[i] = py; }
    return y;
  }
  function make(ctx) {
    const sr = ctx.sampleRate;
    const buf = (arr, gain) => {
      const b = ctx.createBuffer(1, arr.length, sr);
      const d = b.getChannelData(0);
      for (let i = 0; i < arr.length; i++) d[i] = arr[i] * gain;
      return b;
    };
    const N = s => Math.floor(s * sr);
    const out = {};
    { // kick
      const n = N(0.35), x = new Float32Array(n), nz = noise(n, 7); let ph = 0;
      for (let i = 0; i < n; i++) { const t = i / sr; const f = 48 + 110 * Math.exp(-t * 35); ph += 2 * Math.PI * f / sr;
        x[i] = Math.sin(ph) * Math.exp(-t / 0.09) + 0.25 * nz[i] * Math.exp(-t * 600); }
      out.kick = buf(x, 0.95);
    }
    const snare = (tone, tau, ng, seed) => {
      const n = N(0.3), x = new Float32Array(n), nz = hp(noise(n, seed), 0.85);
      for (let i = 0; i < n; i++) { const t = i / sr;
        x[i] = 0.55 * Math.sin(2 * Math.PI * tone * t) * Math.exp(-t / 0.04) + ng * nz[i] * Math.exp(-t / tau); }
      return x;
    };
    out.snare = buf(snare(185, 0.09, 0.9, 3), 0.7);
    out.ghost = out.snare;
    out.clap = buf(snare(1100, 0.07, 1.0, 5), 0.55);
    { const n = N(0.08), x = new Float32Array(n);
      for (let i = 0; i < n; i++) { const t = i / sr; x[i] = Math.sin(2 * Math.PI * 1700 * t) * Math.exp(-t / 0.012); }
      out.sidestick = buf(x, 0.5); }
    const metal = (dur, tau, a, gain, seed) => {
      const n = N(dur); const x = hp(hp(noise(n, seed), a), a);
      for (let i = 0; i < n; i++) x[i] *= Math.exp(-i / (tau * sr));
      return buf(x, gain);
    };
    out.hihat = metal(0.08, 0.025, 0.97, 0.35, 11);
    out.pedal_hihat = metal(0.06, 0.015, 0.97, 0.25, 13);
    out.open_hihat = metal(0.45, 0.16, 0.96, 0.3, 17);
    out.ride = metal(0.7, 0.3, 0.93, 0.18, 19);
    { const n = N(0.8), x = new Float32Array(n);
      for (let i = 0; i < n; i++) { const t = i / sr;
        x[i] = (Math.sin(2 * Math.PI * 1250 * t) + 0.6 * Math.sin(2 * Math.PI * 1874 * t) + 0.4 * Math.sin(2 * Math.PI * 2911 * t)) * Math.exp(-t / 0.35); }
      out.ride_bell = buf(x, 0.12); }
    out.crash = metal(1.6, 0.6, 0.9, 0.3, 23);
    out.crash2 = metal(1.4, 0.5, 0.88, 0.28, 29);
    out.china = metal(1.0, 0.35, 0.8, 0.34, 31);
    out.splash = metal(0.5, 0.15, 0.9, 0.25, 37);
    out.tambourine = metal(0.15, 0.05, 0.98, 0.25, 41);
    const tom = f => { const n = N(0.5), x = new Float32Array(n); let ph = 0;
      for (let i = 0; i < n; i++) { const t = i / sr; ph += 2 * Math.PI * f * (1 + 0.35 * Math.exp(-t * 25)) / sr; x[i] = Math.sin(ph) * Math.exp(-t / 0.16); }
      return buf(x, 0.75); };
    out.tom_hi = tom(210); out.tom_mid = tom(160); out.tom_low = tom(120); out.tom_floor = tom(90);
    { const n = N(0.25), x = new Float32Array(n);
      for (let i = 0; i < n; i++) { const t = i / sr; x[i] = (Math.sin(2 * Math.PI * 540 * t) + Math.sin(2 * Math.PI * 800 * t)) * Math.exp(-t / 0.06); }
      out.cowbell = buf(x, 0.2); }
    return out;
  }
  return { make };
})();
