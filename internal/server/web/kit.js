// The sampled drum kit (Big Rusty Drums by Karoryfer Samples, CC0) for
// playback. kit/kit.json lists, per drum, loudness layers (lowest velocity
// each is used for, the velocity it stands for) and a couple of takes per
// layer, which alternate so repeated hits don't sound machine-made. Drums the
// kit doesn't have (splash, cowbell, clap, tambourine) fall back to the synth.
"use strict";

const DrumKit = (() => {
  let files = null; // Promise of {manifest, bytes: {name: ArrayBuffer}}, started at page load
  function prefetch(base) {
    if (files) return files;
    base = base || "kit/";
    files = fetch(base + "kit.json").then(r => { if (!r.ok) throw new Error("no kit"); return r.json(); }).then(async m => {
      const names = new Set();
      Object.values(m.voices).forEach(ls => ls.forEach(l => l.files.forEach(f => names.add(f))));
      const bytes = {};
      await Promise.all([...names].map(n => fetch(base + n).then(r => r.ok ? r.arrayBuffer() : null).then(b => { if (b) bytes[n] = b; }).catch(() => {})));
      return { manifest: m, bytes };
    });
    return files;
  }
  // load decodes everything for this AudioContext. Resolves to a kit, or null
  // if the samples can't be loaded (then the synth is used).
  async function load(ctx, base) {
    try {
      const { manifest, bytes } = await prefetch(base);
      const bufs = {};
      await Promise.all(Object.keys(bytes).map(n =>
        // decodeAudioData detaches its input, so decode a copy (a second context may need it).
        ctx.decodeAudioData(bytes[n].slice(0)).then(b => { bufs[n] = b; }).catch(() => {})));
      const voices = {};
      for (const [v, layers] of Object.entries(manifest.voices)) {
        const ls = layers.map(l => ({ min: l.min_vel, vel: l.vel, bufs: l.files.map(f => bufs[f]).filter(Boolean) }))
          .filter(l => l.bufs.length);
        if (ls.length) voices[v] = ls;
      }
      if (!Object.keys(voices).length) return null;
      voices.ghost = voices.snare; // ghost notes are quiet snare hits
      return makeKit(voices);
    } catch (_) {
      return null;
    }
  }
  function makeKit(voices) {
    const turn = {};
    return {
      has: v => !!voices[v],
      // pick returns {buf, gain} for a hit, or null if the kit lacks the drum.
      pick(v, vel) {
        const ls = voices[v]; if (!ls) return null;
        let l = ls[0];
        for (const x of ls) if (vel >= x.min) l = x;
        const k = v + ":" + l.vel, i = (turn[k] = ((turn[k] || 0) + 1) % l.bufs.length);
        return { buf: l.bufs[i], gain: Math.min(1.25, Math.max(0.35, vel / l.vel)) };
      },
    };
  }
  return { prefetch, load };
})();
