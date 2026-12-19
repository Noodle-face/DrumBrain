"use strict";
// Loader for the web version of DrumBrain: starts the Go engine
// (drumbrain.wasm) inside this page. app.js sends its requests to
// window.drumbrainRequest instead of a server once DrumBrainWeb.ready resolves.
(function () {
  const busy = document.getElementById("busy");
  const text = document.getElementById("busyText");
  if (busy && text) { text.textContent = "Loading DrumBrain (about 6 MB the first time)…"; busy.hidden = false; }
  let ok, fail;
  const ready = new Promise((res, rej) => { ok = res; fail = rej; });
  window.drumbrainReady = () => { if (busy) busy.hidden = true; ok(); };
  window.DrumBrainWeb = { ready };
  const go = new Go();
  const load = WebAssembly.instantiateStreaming
    ? WebAssembly.instantiateStreaming(fetch("drumbrain.wasm"), go.importObject)
        .catch(() => fetch("drumbrain.wasm").then(r => r.arrayBuffer()).then(b => WebAssembly.instantiate(b, go.importObject)))
    : fetch("drumbrain.wasm").then(r => r.arrayBuffer()).then(b => WebAssembly.instantiate(b, go.importObject));
  load.then(r => go.run(r.instance)).catch(e => {
    if (text) text.textContent = "DrumBrain couldn't start in this browser (" + e.message + "). Try a recent Chrome, Firefox, Edge or Safari, or use the desktop app.";
    fail(e);
  });
})();
