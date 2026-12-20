"use strict";
// DrumBrain GUI: chat on the left, player + drum grid on the right.

const $ = id => document.getElementById(id);
let st = null;            // last state from the server
let take = null;          // current take view
let ctx = null;           // AudioContext (created on first user gesture)
let sounds = null;        // synth drum buffers (always made; the fallback)
let kit = null;           // sampled kit for this AudioContext (kit.js), once loaded
let kitLoading = null;
let riffBuffer = null;    // decoded riff audio for playback
let riffPeaks = null;     // cached waveform peaks
let refBuffer = null;     // decoded reference song
let playing = null;       // {sources, t0, offset, len, timer}
let startOffset = 0;      // seconds where playback starts
let stylesFilled = false;

// ---------- helpers ----------
function audio() {
  if (!ctx) {
    ctx = new (window.AudioContext || window.webkitAudioContext)();
    sounds = DrumSynth.make(ctx);
  }
  if (useKit() && !kit && !kitLoading) {
    kitLoading = DrumKit.load(ctx).then(k => { kit = k; kitLoading = null; });
  }
  if (ctx.state === "suspended") ctx.resume();
  return ctx;
}
// Playback sound: the sampled kit (default) or the simple synth. Saved per browser.
function kitPref() { try { return localStorage.getItem("drumSound") || "kit"; } catch (_) { return "kit"; } }
function useKit() { return $("selSound") ? $("selSound").value === "kit" : kitPref() === "kit"; }
if (kitPref() === "kit") DrumKit.prefetch();
function busy(text) { $("busyText").textContent = text || "Working…"; $("busy").hidden = false; }
function done() { $("busy").hidden = true; }
function fmtTime(s) { s = Math.max(0, s); const m = Math.floor(s / 60); return m + ":" + (s - m * 60).toFixed(1).padStart(4, "0"); }
function parseClock(s) {
  const parts = String(s).trim().split(":").map(Number);
  if (parts.some(isNaN)) return NaN;
  return parts.reduce((a, v) => a * 60 + v, 0);
}
// The web version (docs/, built by make web) runs the Go engine inside the
// page: requests go to window.drumbrainRequest instead of a server.
const WEB = !!window.DrumBrainWeb;
async function webRequest(path, opts = {}) {
  await window.DrumBrainWeb.ready;
  let body = opts.body;
  if (typeof body === "string") body = new TextEncoder().encode(body);
  else if (body instanceof ArrayBuffer) body = new Uint8Array(body);
  else if (ArrayBuffer.isView(body)) body = new Uint8Array(body.buffer, body.byteOffset, body.byteLength);
  const ct = (opts.headers && opts.headers["Content-Type"]) || "";
  return window.drumbrainRequest(opts.method || "GET", path, ct, body || null);
}
async function api(path, opts = {}) {
  if (WEB) {
    const r = await webRequest(path, opts);
    const txt = new TextDecoder().decode(r.body);
    const data = (r.contentType || "").includes("json") ? JSON.parse(txt) : txt;
    if (r.status >= 400) throw new Error(data.error || data || "error " + r.status);
    return data;
  }
  const res = await fetch(path, opts);
  const ct = res.headers.get("content-type") || "";
  const data = ct.includes("json") ? await res.json() : await res.text();
  if (!res.ok) throw new Error(data.error || data || res.statusText);
  return data;
}
// saveFrom downloads what path returns as a file called name.
async function saveFrom(path, name) {
  const a = document.createElement("a");
  a.download = name;
  let url = path;
  if (WEB) {
    const r = await webRequest(path);
    if (r.status >= 400) { addMessage("assistant", "Couldn't download that: " + new TextDecoder().decode(r.body)); return; }
    url = URL.createObjectURL(new Blob([r.body], { type: r.contentType || "application/octet-stream" }));
  }
  a.href = url;
  document.body.appendChild(a); a.click(); a.remove();
  if (url !== path) setTimeout(() => URL.revokeObjectURL(url), 10000);
}
const post = (path, body) => api(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

// ---------- chat ----------
function addMessage(role, text, extra = {}) {
  const div = document.createElement("div");
  div.className = "msg " + role;
  div.textContent = text || "";
  (extra.questions || []).forEach(q => { const p = document.createElement("div"); p.className = "q"; p.textContent = q; div.appendChild(p); });
  (extra.warnings || []).forEach(w => { const p = document.createElement("div"); p.className = "warn"; p.textContent = "⚠ " + w; div.appendChild(p); });
  if (extra.explain && extra.explain.length) {
    const d = document.createElement("details");
    d.innerHTML = "<summary>Why this groove?</summary>";
    extra.explain.forEach(e => { const p = document.createElement("p"); p.textContent = e; d.appendChild(p); });
    div.appendChild(d);
  }
  if (extra.take) { const p = document.createElement("div"); p.className = "take-link"; p.textContent = "→ take " + extra.take.id + ": " + extra.take.summary; div.appendChild(p); }
  $("messages").appendChild(div);
  $("messages").scrollTop = $("messages").scrollHeight;
}

function showChips(chips) {
  const box = $("chips");
  box.innerHTML = "";
  (chips || []).forEach(c => {
    const b = document.createElement("button");
    b.className = "chip";
    b.textContent = c.label;
    if (c.why) b.title = c.why;
    b.onclick = () => c.changes ? applyChanges(c.changes, c.label + (c.why ? " (" + c.why + ")" : "") + ".") : sendChat(c.say || c.label);
    box.appendChild(b);
  });
}

async function handleReply(r, keepPlaying) {
  const rep = r.reply || {};
  addMessage("assistant", rep.text, rep);
  const old = take;
  setState(r.state);
  showChips(rep.suggestions && rep.suggestions.length ? rep.suggestions : r.state.suggestions);
  if (rep.listen) { await listenTo(rep.listen, keepPlaying); return; }
  if (!rep.take) return;
  if (playing) swapTake(old, "bar");
  else if (keepPlaying) play();
}

async function sendChat(text) {
  text = (text || "").trim();
  if (!text) return;
  addMessage("user", text);
  $("chatText").value = ""; growChat();
  busy(st && st.model && st.model.ok ? "Thinking…" : "Working…");
  try { await handleReply(await post("/api/chat", { text })); }
  catch (e) { addMessage("assistant", "Something went wrong: " + e.message); }
  finally { done(); }
}

// Quick controls (tempo, groove, bars, feel...) update the take you're on
// quietly: no chat message, no new take. Playback carries on from where it was.
let tweakChain = Promise.resolve();
function tweak(changes) { tweakChain = tweakChain.then(() => tweakNow(changes)); return tweakChain; }
const tweakTimers = {};
function tweakSoon(key, changes) { clearTimeout(tweakTimers[key]); tweakTimers[key] = setTimeout(() => tweak(changes), 250); }
async function tweakNow(changes) {
  try {
    const old = take;
    const r = await post("/api/apply", { changes, in_place: true });
    setState(r.state);
    if (playing) swapTake(old, "now");
  } catch (e) { addMessage("assistant", "Couldn't change that: " + e.message); }
}

async function applyChanges(changes, note) {
  if (note) addMessage("user", note.replace(/\.$/, ""));
  busy("Writing drums…");
  try { await handleReply(await post("/api/apply", { changes: typeof changes === "string" ? JSON.parse(changes) : changes, note: "" })); }
  catch (e) { addMessage("assistant", "Couldn't apply that: " + e.message); }
  finally { done(); }
}

// ---------- state & rendering ----------
function setState(s) {
  st = s;
  take = s.current;
  const pill = $("modelPill");
  if (s.model.ok) { pill.className = "pill ok"; pill.textContent = "AI: " + s.model.name; pill.title = s.model.note; }
  else { pill.className = "pill warn"; pill.textContent = s.desktop && s.model.name ? "Basic mode · set up the AI" : "Basic mode (no AI model)"; pill.title = s.model.note; }
  $("helpDir").textContent = s.dir || "this browser tab only (use Export MIDI or Save session… to keep your work)";
  if (!stylesFilled) fillStyles(s.styles);
  const sec = s.spec.sections[0];
  $("qTempo").value = Math.round(s.spec.tempo);
  $("qMeter").value = s.spec.time_signature;
  if (![...$("qMeter").options].some(o => o.value === s.spec.time_signature)) {
    const o = document.createElement("option"); o.textContent = s.spec.time_signature; $("qMeter").appendChild(o); $("qMeter").value = s.spec.time_signature;
  }
  $("qStyle").value = s.spec.sections.length > 1 ? "" : sec.style;
  $("qBars").value = s.spec.sections.reduce((a, x) => a + x.bars, 0);
  $("qBars").disabled = s.spec.sections.length > 1;
  $("qBars").title = s.spec.sections.length > 1 ? "Several parts: ask in the chat to change their lengths" : "";
  $("qHuman").value = s.spec.humanize.timing_ms;
  $("qFollow").checked = s.spec.tempo_map === "follow_riff";
  const secs = s.spec.sections || [];
  $("qFills").checked = secs.some(x => x.fill && (x.fill.every > 0 || x.fill.end));
  $("qCrashes").checked = secs.some(x => !x.no_crashes);
  $("qFollow").disabled = !s.riff;
  const anyRiff = !!(s.riff || Object.keys(s.part_riffs || {}).length);
  $("lblWithRiff").style.display = anyRiff ? "" : "none";
  $("lblRiffVol").style.display = anyRiff ? "" : "none";
  renderExplain();
  renderTakes();
  drawGrid();
}

function fillStyles(styles) {
  const sel = $("qStyle");
  sel.innerHTML = '<option value="">(several parts)</option>';
  const fams = {};
  styles.forEach(s => (fams[s.family] = fams[s.family] || []).push(s));
  Object.keys(fams).sort().forEach(f => {
    const g = document.createElement("optgroup"); g.label = f[0].toUpperCase() + f.slice(1);
    fams[f].forEach(s => { const o = document.createElement("option"); o.value = s.id; o.textContent = s.name; o.title = s.description; g.appendChild(o); });
    sel.appendChild(g);
  });
  stylesFilled = true;
}

function renderExplain() {
  const box = $("explain");
  box.innerHTML = "";
  if (!take) return;
  take.explain.forEach(e => { const p = document.createElement("p"); p.textContent = e; box.appendChild(p); });
  (take.warnings || []).forEach(w => { const p = document.createElement("p"); p.className = "warn"; p.textContent = "⚠ " + w; box.appendChild(p); });
  if (st.riff && st.riff.notes) st.riff.notes.forEach(n => { const p = document.createElement("p"); p.className = "riffnote"; p.textContent = n; box.appendChild(p); });
}

// iconButton makes a small button showing one of the icons in index.html's sprite.
function iconButton(name, title) {
  const b = document.createElement("button");
  b.title = title; b.setAttribute("aria-label", title);
  b.innerHTML = `<svg class="i"><use href="#i-${name}"/></svg>`;
  return b;
}

function renderTakes() {
  const ol = $("takes");
  ol.innerHTML = "";
  (st.takes || []).slice().reverse().forEach(t => {
    const li = document.createElement("li");
    if (take && t.id === take.id) li.className = "current";
    li.innerHTML = `<span>#${t.id}</span><span class="sum" title="${t.summary.replace(/"/g, "&quot;")}">${t.summary}</span>`;
    const up = iconButton("up", "I like this one");
    const dn = iconButton("down", "Not this");
    if (t.rating > 0) up.classList.add("on", "up"); if (t.rating < 0) dn.classList.add("on", "down");
    up.onclick = () => rate(t.id, t.rating > 0 ? 0 : 1);
    dn.onclick = () => rate(t.id, t.rating < 0 ? 0 : -1);
    const dl = iconButton("download", "Download MIDI"); dl.onclick = () => download(t.id);
    const back = iconButton("revert", "Go back to this take");
    back.onclick = async () => { busy(); try { await handleReply(await post("/api/revert", { id: t.id })); } catch (e) { addMessage("assistant", e.message); } finally { done(); } };
    li.append(up, dn, dl, back);
    ol.appendChild(li);
  });
}

async function rate(id, rating) {
  let note = "";
  if (rating < 0) note = prompt("What's wrong with it? (optional, helps me fix it)") || "";
  try { await handleReply(await post("/api/rate", { id, rating, note })); if (note) sendChat(note); }
  catch (e) { addMessage("assistant", e.message); }
}

function download(id) {
  saveFrom("/api/take/" + id + ".mid", "drumbrain_take_" + String(id).padStart(3, "0") + ".mid");
}

// ---------- grid ----------
const LABEL_W = 132, HEAD_H = 22, ROW_H = 20;
const COLORS = {
  kick: "#ff3046", snare: "#f2f4f7", ghost: "#8a909b", sidestick: "#c9ccd2", clap: "#ffc2cb",
  hihat: "#36c5f0", open_hihat: "#86dcff", pedal_hihat: "#2a8fb8", ride: "#2fd5b5", ride_bell: "#8af0dc",
  crash: "#ffb020", crash2: "#ff9020", china: "#ff6a3d", splash: "#ffd36b",
  tom_hi: "#c792ff", tom_mid: "#a970ff", tom_low: "#8a55f0", tom_floor: "#6c3fd6", cowbell: "#d0d0d0", tambourine: "#c0c0a0",
};
// Canvas text uses the same faces as the page (the display font loads on first use).
const FONT_LABEL = '600 13px "Barlow Condensed", system-ui, sans-serif';
const FONT_SMALL = '600 12px "Barlow Condensed", system-ui, sans-serif';
const FONT_SMALL_B = '700 12px "Barlow Condensed", system-ui, sans-serif';
if (document.fonts) document.fonts.load(FONT_LABEL).then(() => { if (take) drawGrid(); }).catch(() => {});
let gridGeom = null;

function stepTicks() {
  if (!take) return 120;
  return take.sections.every(s => s.triplet) ? take.ppq / 3 : take.ppq / 4;
}

// The grid wraps like lines of sheet music: each row ("line") holds as many
// bars as fit the width (1, 2, 4, 8 or 16), and the song continues on the
// next line. With a riff loaded, each line gets a riff lane underneath.
const RIFF_H = 40, LINE_GAP = 12, MIN_CELL = 9, MAX_CELL = 22;

function hasRiffLane() { return !!(st && (st.riff || Object.keys(st.part_riffs || {}).length)); }

function drawGrid() {
  const cv = $("grid"), wrap = $("gridWrap");
  if (!take) return;
  const step = stepTicks();
  const stepsPerBar = Math.round(take.bar_ticks / step);
  const avail = Math.max(200, wrap.clientWidth - LABEL_W - 4);
  const fit = Math.max(1, Math.floor(avail / (stepsPerBar * MIN_CELL)));
  let barsPerLine = 1;
  for (const n of [16, 8, 4, 2, 1]) { if (n <= fit) { barsPerLine = n; break; } }
  barsPerLine = Math.min(barsPerLine, take.bars);
  const colsPerLine = barsPerLine * stepsPerBar;
  const cellW = Math.min(MAX_CELL, avail / colsPerLine);
  const lines = Math.ceil(take.bars / barsPerLine);
  const voices = gridVoices();
  const riffH = hasRiffLane() ? RIFF_H : 0;
  const lineH = HEAD_H + voices.length * ROW_H + riffH;
  const W = Math.ceil(LABEL_W + colsPerLine * cellW + 2), H = lines * (lineH + LINE_GAP);
  const dpr = window.devicePixelRatio || 1;
  cv.width = W * dpr; cv.height = H * dpr; cv.style.width = W + "px"; cv.style.height = H + "px";
  const g = cv.getContext("2d");
  g.setTransform(dpr, 0, 0, dpr, 0, 0);
  g.fillStyle = "#121417"; g.fillRect(0, 0, W, H);
  gridGeom = { step, cellW, W, H, stepsPerBar, barsPerLine, colsPerLine, lines, lineH, riffH, voices };
  renderGridTools();
  const beatSteps = Math.round(take.ppq * 4 / take.den / step);
  const rowOf = {}; voices.forEach((v, i) => rowOf[v] = i);

  for (let L = 0; L < lines; L++) {
    const y0 = L * (lineH + LINE_GAP);
    const firstBar = L * barsPerLine, nBars = Math.min(barsPerLine, take.bars - firstBar);
    const lineW = LABEL_W + nBars * stepsPerBar * cellW;
    g.fillStyle = "#08090b"; g.fillRect(0, y0, lineW + 1, lineH);
    voices.forEach((v, i) => {
      const y = y0 + HEAD_H + i * ROW_H;
      g.fillStyle = i % 2 ? "#111317" : "#0c0e10"; g.fillRect(0, y, lineW, ROW_H);
      g.fillStyle = COLORS[v] || "#888"; g.fillRect(0, y + 4, 2, ROW_H - 8);
      g.fillStyle = "#a3a8b1"; g.font = FONT_LABEL; g.textBaseline = "middle";
      g.fillText((take.voice_labels[v] || v).toUpperCase(), 10, y + ROW_H / 2 + 1);
    });
    // beat & bar lines, bar numbers
    for (let c = 0; c <= nBars * stepsPerBar; c++) {
      const x = LABEL_W + c * cellW;
      const isBar = c % stepsPerBar === 0, isBeat = c % beatSteps === 0;
      if (!isBeat && cellW < 9) continue;
      g.strokeStyle = isBar ? "#4b505a" : isBeat ? "#262a31" : "#16181c";
      g.beginPath(); g.moveTo(x + .5, y0 + (isBar ? 0 : HEAD_H)); g.lineTo(x + .5, y0 + lineH); g.stroke();
      const bar = firstBar + c / stepsPerBar;
      if (isBar && bar < firstBar + nBars) {
        g.fillStyle = "#7d838d"; g.font = FONT_SMALL_B; g.textBaseline = "alphabetic";
        g.fillText(String(bar + 1), x + 4, y0 + 15);
      }
    }
    // section names: where a part starts, and (dimmed) at the start of each line it continues on
    take.sections.forEach(s => {
      const endBar = s.start_bar + s.bars;
      if (s.start_bar >= firstBar && s.start_bar < firstBar + nBars) {
        const x = LABEL_W + (s.start_bar - firstBar) * stepsPerBar * cellW;
        g.fillStyle = "#ff3d52"; g.font = FONT_SMALL_B; g.textBaseline = "alphabetic";
        g.fillText((s.name + " · " + s.style).toUpperCase(), x + 22, y0 + 15);
      } else if (s.start_bar < firstBar && endBar > firstBar) {
        g.fillStyle = "#7a2a35"; g.font = FONT_SMALL; g.textBaseline = "alphabetic";
        g.fillText((s.name + " (cont.)").toUpperCase(), LABEL_W + 22, y0 + 15);
      }
    });
    if (L === 0 && take.lead_in_bars) { g.fillStyle = "#7d838d"; g.font = FONT_SMALL; g.fillText("COUNT-IN", LABEL_W + 22, y0 + 15); }
    if (riffH) drawRiffLane(g, L, y0 + HEAD_H + voices.length * ROW_H, lineW);
  }
  // hits
  take.hits.forEach(h => {
    // Snap to the nearest step: humanizing can play a hit a hair early, which
    // would otherwise draw a bar-1 crash as a sliver at the end of the bar before.
    const p = gridPos(Math.round(h.tick / gridGeom.step) * gridGeom.step);
    const x = p.x, y = p.y0 + HEAD_H + rowOf[h.v] * ROW_H;
    g.globalAlpha = 0.3 + 0.7 * (h.vel / 127); g.fillStyle = COLORS[h.v] || "#ccc";
    const w = Math.max(3, cellW - 2), hgt = ROW_H - 6;
    if (g.roundRect) { g.beginPath(); g.roundRect(x + 1, y + 3, w, hgt, 2); g.fill(); } else g.fillRect(x + 1, y + 3, w, hgt);
    g.fillStyle = "rgba(255,255,255,.22)"; g.fillRect(x + 2, y + 3, Math.max(1, w - 2), 1);
    if (h.fill) { g.globalAlpha = 1; g.strokeStyle = "#fff"; g.strokeRect(x + 1.5, y + 3.5, w - 1, hgt - 1); }
    if (h.edit) { g.globalAlpha = 1; g.fillStyle = "#fff"; g.beginPath(); g.arc(x + 1 + w - 2.5, y + 5.5, 2, 0, 7); g.fill(); }
  });
  g.globalAlpha = 1;
  drawPlayhead();
}

// gridPos maps a tick to its line and x position.
function gridPos(tick) {
  const G = gridGeom;
  const col = tick / G.step;
  const line = Math.max(0, Math.min(G.lines - 1, Math.floor(col / G.colsPerLine)));
  return { line, x: LABEL_W + (col - line * G.colsPerLine) * G.cellW, y0: line * (G.lineH + LINE_GAP) };
}

function drawRiffLane(g, L, y, lineW) {
  const G = gridGeom, H = G.riffH;
  g.fillStyle = "#07080a"; g.fillRect(0, y, lineW, H);
  g.strokeStyle = "#2a2f34"; g.beginPath(); g.moveTo(0, y + .5); g.lineTo(lineW, y + .5); g.stroke();
  g.fillStyle = "#36c5f0"; g.font = FONT_LABEL; g.textBaseline = "middle";
  drawPartRiffs(g, L, y, lineW);
  if (!st.riff) { g.fillStyle = "#36c5f0"; g.fillText("PART RIFFS", 10, y + H / 2); return; }
  if (L === 0) {
    const name = st.riff.source || "riff";
    g.fillText("RIFF  " + (name.length > 14 ? name.slice(0, 13) + "…" : name), 10, y + 13);
    g.fillStyle = "#7d838d"; g.font = FONT_SMALL;
    g.fillText(Math.round(st.riff.tempo) + " BPM" + (riffBuffer ? "" : " (reload to hear)"), 10, y + 29);
  } else {
    g.fillText("RIFF", 10, y + H / 2);
  }
  const tick0 = L * G.colsPerLine * G.step, total = take.bars * take.bar_ticks;
  if (riffBuffer && take.beat_rt) {
    const d = riffBuffer.getChannelData(0), sr = riffBuffer.sampleRate;
    g.fillStyle = "#3d4656";
    for (let x = LABEL_W; x < lineW; x++) {
      const k0 = tick0 + (x - LABEL_W) / G.cellW * G.step, k1 = k0 + G.step / G.cellW;
      if (k0 >= total) break;
      const t0 = secAt(k0, true), t1 = secAt(k1, true);
      let m = 0;
      for (let i = Math.max(0, Math.floor(t0 * sr)); i < Math.min(d.length, Math.floor(t1 * sr)); i += 4) m = Math.max(m, Math.abs(d[i]));
      const h = m * (H - 8);
      g.fillRect(x, y + H / 2 - h / 2, 1, Math.max(1, h));
    }
  }
  // detected attacks
  g.fillStyle = "#ff3d52";
  const lead = take.lead_in_bars * take.bar_ticks, tick1 = tick0 + G.colsPerLine * G.step;
  st.riff.events.forEach(e => {
    const k = lead + e.beat * take.ppq;
    if (k < tick0 || k >= tick1) return;
    const x = LABEL_W + (k - tick0) / G.step * G.cellW;
    g.fillRect(x, y + (e.low ? H - 10 : H - 6), 2, e.low ? 8 : 4);
  });
}

// Attack markers of part riffs, looped over their parts (in blue, to tell them from the song riff).
function drawPartRiffs(g, L, y, lineW) {
  const G = gridGeom, H = G.riffH;
  if (!st.part_riffs) return;
  const tick0 = L * G.colsPerLine * G.step, tick1 = tick0 + G.colsPerLine * G.step;
  take.sections.forEach(sec => {
    const pr = st.part_riffs[sec.name.toLowerCase()];
    if (!pr) return;
    const s0 = sec.start_bar * take.bar_ticks, s1 = (sec.start_bar + sec.bars) * take.bar_ticks;
    const loop = Math.max(1, Math.ceil(pr.beats / take.num - 1e-6)) * take.bar_ticks;
    g.fillStyle = "#6aa7e8";
    for (let base = s0; base < s1; base += loop) {
      pr.events.forEach(e => {
        const k = base + e.beat * take.ppq;
        if (k >= s1 || k < tick0 || k >= tick1) return;
        const x = LABEL_W + (k - tick0) / G.step * G.cellW;
        g.fillRect(x, y + (e.low ? H - 10 : H - 6), 2, e.low ? 8 : 4);
      });
    }
  });
}

// time <-> tick using the beat maps
function tickAt(sec, withRiff) {
  if (!take) return 0;
  const arr = withRiff && take.beat_rt ? take.beat_rt : take.beat_t;
  if (!arr || arr.length < 2) return 0;
  let i = 0;
  while (i + 1 < arr.length && arr[i + 1] <= sec) i++;
  const a = arr[i], b = arr[Math.min(i + 1, arr.length - 1)];
  const f = b > a ? (sec - a) / (b - a) : 0;
  return (i + Math.max(0, Math.min(1, f))) * take.ppq;
}
function secAt(tick, withRiff) {
  const arr = withRiff && take.beat_rt ? take.beat_rt : take.beat_t;
  const b = tick / take.ppq, i = Math.floor(b), f = b - i;
  if (i + 1 >= arr.length) return arr[arr.length - 1];
  return arr[i] + f * (arr[i + 1] - arr[i]);
}

let headCanvas = null, headLine = -1;
function drawPlayhead() {
  if (!gridGeom || !take) return;
  if (!headCanvas) {
    headCanvas = document.createElement("canvas");
    headCanvas.style.position = "absolute"; headCanvas.style.left = "0"; headCanvas.style.top = "0"; headCanvas.style.pointerEvents = "none";
    $("gridWrap").appendChild(headCanvas);
  }
  const G = gridGeom, dpr = window.devicePixelRatio || 1;
  if (headCanvas.width !== G.W * dpr || headCanvas.height !== G.H * dpr) {
    headCanvas.width = G.W * dpr; headCanvas.height = G.H * dpr;
    headCanvas.style.width = G.W + "px"; headCanvas.style.height = G.H + "px";
  }
  const g = headCanvas.getContext("2d");
  g.setTransform(dpr, 0, 0, dpr, 0, 0);
  g.clearRect(0, 0, G.W, G.H);
  const pos = currentPos();
  const p = gridPos(tickAt(pos, withRiff()));
  if (gridHover) {
    const c = gridHover;
    g.strokeStyle = "rgba(255,255,255,.7)"; g.lineWidth = 1;
    g.strokeRect(c.x + .5, c.y + .5, G.cellW - 1, ROW_H - 1);
  }
  g.strokeStyle = "#ff3d52"; g.lineWidth = 2; g.shadowColor = "#ff3d52"; g.shadowBlur = 8;
  g.beginPath(); g.moveTo(p.x, p.y0); g.lineTo(p.x, p.y0 + G.lineH); g.stroke(); g.shadowBlur = 0;
  // While playing, keep the current line in view.
  if (playing && p.line !== headLine) {
    const work = document.querySelector(".work"), wr = work.getBoundingClientRect();
    const top = headCanvas.getBoundingClientRect().top + p.y0, bottom = top + G.lineH;
    if (top < wr.top || bottom > wr.bottom) work.scrollBy({ top: top - wr.top - 40, behavior: "smooth" });
  }
  headLine = p.line;
  $("position").textContent = fmtTime(pos);
}

// Which grid cell is under the mouse? null over labels, headers and riff lanes.
function gridCell(ev) {
  const G = gridGeom; if (!G || !take) return null;
  const r = $("grid").getBoundingClientRect();
  const x = ev.clientX - r.left, y = ev.clientY - r.top;
  const line = Math.floor(y / (G.lineH + LINE_GAP));
  const yIn = y - line * (G.lineH + LINE_GAP);
  if (line < 0 || line >= G.lines) return null;
  const out = { line, x, yIn };
  if (x < LABEL_W || yIn < HEAD_H || yIn >= HEAD_H + G.voices.length * ROW_H) return out;
  const col = Math.floor((x - LABEL_W) / G.cellW);
  if (col < 0 || col >= G.colsPerLine) return out;
  const abs = line * G.colsPerLine + col;
  const bar = Math.floor(abs / G.stepsPerBar);
  if (bar >= take.bars) return out;
  const row = Math.floor((yIn - HEAD_H) / ROW_H);
  out.cell = {
    bar, tick: Math.round((abs % G.stepsPerBar) * G.step), voice: G.voices[row],
    x: LABEL_W + col * G.cellW, y: line * (G.lineH + LINE_GAP) + HEAD_H + row * ROW_H,
  };
  return out;
}

let gridHover = null, editBusy = false;
$("grid").addEventListener("mousemove", ev => {
  const c = gridCell(ev), cell = c && c.cell;
  const same = cell && gridHover && cell.x === gridHover.x && cell.y === gridHover.y;
  if (same || (!cell && !gridHover)) return;
  gridHover = cell || null;
  $("grid").style.cursor = cell ? "pointer" : "default";
  drawPlayhead();
});
$("grid").addEventListener("mouseleave", () => { gridHover = null; drawPlayhead(); });

$("grid").addEventListener("click", async ev => {
  const c = gridCell(ev); if (!c) return;
  const G = gridGeom;
  if (!c.cell) {
    // Bar numbers and drum names: start playback from that bar.
    let bar = c.line * G.barsPerLine;
    if (c.x >= LABEL_W) bar += Math.floor((c.x - LABEL_W) / G.cellW / G.stepsPerBar);
    bar = Math.min(take.bars - 1, bar);
    startOffset = secAt(bar * take.bar_ticks, withRiff());
    if (playing) { stop(); play(); } else drawPlayhead();
    return;
  }
  const { bar, tick, voice } = c.cell;
  if (bar < take.lead_in_bars) return; // the empty count-in bar
  if (editBusy) return;
  const at = bar * take.bar_ticks + tick, win = take.ppq / 8;
  const present = take.hits.some(h => h.v === voice && h.tick > at - win && h.tick < at + win);
  const mode = ev.shiftKey ? "accent" : ev.altKey ? "soft" : "toggle";
  editBusy = true;
  try {
    const old = take;
    const r = await post("/api/edit", { bar: bar - take.lead_in_bars, tick, voice, present, mode });
    setState(r.state);
    if (playing) swapTake(old, "now");
  } catch (e) { addMessage("assistant", "Couldn't change that: " + e.message); }
  finally { editBusy = false; }
});

// Right-click makes a soft hit too (Alt-click is often taken by the desktop).
$("grid").addEventListener("contextmenu", ev => {
  const c = gridCell(ev); if (!c || !c.cell) return;
  ev.preventDefault();
  $("grid").dispatchEvent(new MouseEvent("click", { clientX: ev.clientX, clientY: ev.clientY, altKey: true, bubbles: true }));
});

// Rows: the drums this take uses, plus any the user added with "+ Add a drum".
let extraVoices = [];
function gridVoices() {
  const want = new Set([...(take.voices || []), ...extraVoices]);
  return (take.all_voices || take.voices).filter(v => want.has(v));
}
function renderGridTools() {
  const sel = $("addVoice"), shown = new Set(gridVoices());
  const opts = ['<option value="">＋ Add a drum…</option>'];
  (take.all_voices || []).forEach(v => { if (!shown.has(v)) opts.push(`<option value="${v}">${take.voice_labels[v] || v}</option>`); });
  if (sel.dataset.sig !== opts.join("")) { sel.innerHTML = opts.join(""); sel.dataset.sig = opts.join(""); }
  $("btnClearEdits").hidden = !take.edits;
  $("riffShift").hidden = !(st && st.riff);
  $("btnClearEdits").textContent = `✕ Clear my edits (${take.edits})`;
}
async function shiftRiff(beats) {
  try { await handleReply(await post("/api/riff/shift", { beats })); } catch (e) { addMessage("assistant", e.message); }
}
$("btnShiftEarlier").onclick = () => shiftRiff(-0.5);
$("btnShiftLater").onclick = () => shiftRiff(0.5);

$("addVoice").onchange = () => {
  const v = $("addVoice").value; if (!v) return;
  extraVoices.push(v); $("addVoice").value = ""; drawGrid();
};
$("btnClearEdits").onclick = async () => {
  if (!confirm("Remove every hit you added or removed by clicking?")) return;
  try { await handleReply(await post("/api/edit/clear", {})); } catch (e) { addMessage("assistant", e.message); }
};

// The riff now lives inside the grid (one lane per line).
function drawRiff() { drawGrid(); }

// ---------- playback ----------
function withRiff() { return !!(st && st.riff && riffBuffer && $("chkRiff").checked && take && take.beat_rt); }
// Playback is scheduled on the audio clock in "cycles". With Loop on, the next
// cycle is queued about a second before the current one ends, so the loop
// is seamless (no timer gap, no empty count-in bar, cymbals ring across it).
function currentPos() {
  if (!playing) return startOffset;
  const now = ctx.currentTime;
  let c = playing.cycles[0];
  for (const x of playing.cycles) if (x.at <= now) c = x;
  return Math.max(c.from, Math.min(c.from + (now - c.at), c.to));
}

// Seconds where the looped part starts and ends (skips a count-in bar).
function loopSpan(useRiff) {
  const first = take.sections && take.sections.length ? take.sections[0].start_bar : 0;
  return [secAt(first * take.bar_ticks, useRiff), secAt((take.beat_t.length - 1) * take.ppq, useRiff)];
}

const KIT_GAIN = 1.6;
const HATS = new Set(["hihat", "pedal_hihat", "open_hihat"]);
function soundFor(v, vel) {
  // Real drums have sharp peaks and a quieter body, so the kit gets some makeup
  // gain (the limiter catches the peaks) to sit level with the synth and riff.
  if (kit && useKit()) { const k = kit.pick(v, vel); if (k) return { buf: k.buf, gain: k.gain * KIT_GAIN }; }
  const b = sounds[v];
  return b ? { buf: b, gain: Math.pow(vel / 127, 1.6) } : null;
}

function scheduleCycle(from, to, at, useRiff) {
  const ac = ctx, out = playing.sources;
  take.hits.forEach(h => {
    const time = useRiff ? h.rt : h.t;
    if (time === undefined || time < from - 0.001 || time >= to - 0.001) return;
    const s = soundFor(h.v, h.vel); if (!s) return;
    const src = ac.createBufferSource(); src.buffer = s.buf;
    const gn = ac.createGain(); gn.gain.value = s.gain;
    src.connect(gn); gn.connect(playing.drumGain);
    src._at = Math.max(ac.currentTime, at + time - from);
    src.start(src._at);
    out.push(src);
    // A real hi-hat stops ringing when it closes: a closed or pedal hit (or
    // another open hit) cuts off the open hat before it.
    if (HATS.has(h.v)) {
      const o = playing.openHat;
      if (o && o.at < src._at) o.gain.gain.setTargetAtTime(0, src._at, 0.012);
      playing.openHat = h.v === "open_hihat" ? { gain: gn, at: src._at } : null;
    }
  });
  if (useRiff && from < riffBuffer.duration) {
    const src = ac.createBufferSource(); src.buffer = riffBuffer; src.connect(playing.riffGain);
    src.start(at, from, Math.max(0.001, to - from)); src._long = true; out.push(src);
  }
  // Part riffs play under their parts, looped, starting on each part's first beat.
  if ($("chkRiff").checked && st && st.part_riffs) {
    take.sections.forEach(sec => {
      const key = sec.name.toLowerCase(), pr = st.part_riffs[key], buf = partBuffers[key];
      if (!pr || !buf) return;
      const start = secAt(sec.start_bar * take.bar_ticks, useRiff), end = secAt((sec.start_bar + sec.bars) * take.bar_ticks, useRiff);
      const bt = pr.beat_times || [], d = pr.downbeat_index || 0;
      const beat1 = bt.length ? bt[Math.min(d, bt.length - 1)] : 0;
      const riffBars = Math.max(1, Math.ceil(pr.beats / take.num - 1e-6));
      const loopBeats = riffBars * take.num;
      const loopLen = bt.length > d + loopBeats ? bt[d + loopBeats] - beat1 : loopBeats * 60 / pr.tempo;
      for (let t = start; t < end - 0.01; t += loopLen) {
        const segEnd = Math.min(end, t + loopLen, to);
        if (segEnd <= from) continue;
        const skip = Math.max(0, from - t);
        const src = ac.createBufferSource(); src.buffer = buf; src.connect(playing.riffGain);
        src._at = at + Math.max(0, t - from); src._long = true;
        src.start(src._at, Math.max(0, beat1 + skip), segEnd - t - skip);
        out.push(src);
      }
    });
  }
  playing.cycles.push({ at, from, to });
  if (playing.cycles.length > 3) playing.cycles.shift();
  // Forget sources that have finished, so long loops don't pile up.
  if (out.length > 4000) playing.sources = out.slice(-2000);
}

// Tick at a time (seconds) in a take: the inverse of secAt.
function tickIn(tk, sec, useRiff) {
  const arr = useRiff && tk.beat_rt ? tk.beat_rt : tk.beat_t;
  if (sec <= arr[0]) return 0;
  for (let i = 0; i + 1 < arr.length; i++)
    if (sec < arr[i + 1]) return (i + (sec - arr[i]) / (arr[i + 1] - arr[i])) * tk.ppq;
  return (arr.length - 1) * tk.ppq;
}

// Swap a new take in while playing, without stopping: "bar" waits for the
// next bar line (chat changes land in time, like a band changing parts),
// "now" swaps right away (quick controls and grid clicks). The position is
// kept in bars and beats, so a tempo change carries on from the same beat.
function swapTake(old, when) {
  if (!playing || !old || !take) return;
  const useRiff = withRiff();
  const now = ctx.currentTime + 0.06;
  let c = playing.cycles[0];
  for (const x of playing.cycles) if (x.at <= now) c = x;
  const oldPos = Math.min(c.from + (now - c.at), c.to);
  const oldEnd = (old.beat_t.length - 1) * old.ppq;
  let tick = tickIn(old, oldPos, useRiff);
  if (when === "bar") tick = Math.ceil(tick / old.bar_ticks - 1e-6) * old.bar_ticks;
  tick = Math.min(tick, oldEnd);
  const swapAt = when === "bar" ? c.at + (secAt0(old, tick, useRiff) - c.from) : now;
  // Silence what the old take still had coming; let ringing cymbals finish.
  clearTimeout(playing.timer);
  playing.sources.forEach(src => {
    try { if (src._long) src.stop(swapAt); else if (src._at >= swapAt - 0.001) src.stop(); } catch (_) {}
  });
  playing.sources = playing.sources.filter(src => !src._long && src._at < swapAt - 0.001);
  if (tick >= oldEnd - 1 && !$("chkLoop").checked) {
    // The old take was finishing anyway: end there.
    playing.timer = setTimeout(() => { stop(); startOffset = 0; drawPlayhead(); }, Math.max(0, (swapAt - ctx.currentTime) * 1000) + 150);
    return;
  }
  const [ls, le] = loopSpan(useRiff);
  const newEndTick = (take.beat_t.length - 1) * take.ppq;
  let from = tick >= newEndTick - 1 ? ls : secAt(Math.min(tick, newEndTick), useRiff);
  if (from >= le - 0.001) from = ls;
  playing.cycles = [{ at: c.at, from: c.from, to: c.to }];
  scheduleCycle(from, $("chkLoop").checked || !useRiff ? le : Math.max(riffBuffer.duration, le), swapAt, useRiff);
  playing.cycles = playing.cycles.filter(x => x.at <= swapAt);
  nextCycle(useRiff);
}
// secAt for any take (secAt uses the current one).
function secAt0(tk, tick, useRiff) {
  const arr = useRiff && tk.beat_rt ? tk.beat_rt : tk.beat_t;
  const b = tick / tk.ppq, i = Math.floor(b), f = b - i;
  if (i + 1 >= arr.length) return arr[arr.length - 1];
  return arr[i] + f * (arr[i + 1] - arr[i]);
}

function nextCycle(useRiff) {
  if (!playing) return;
  const c = playing.cycles[playing.cycles.length - 1], end = c.at + (c.to - c.from);
  const wait = (end - ctx.currentTime - 1.0) * 1000;
  playing.timer = setTimeout(() => {
    if (!playing) return;
    if ($("chkLoop").checked) {
      const [ls, le] = loopSpan(useRiff);
      scheduleCycle(ls, le, end, useRiff);
      nextCycle(useRiff);
    } else {
      // Let the last notes ring, then stop.
      playing.timer = setTimeout(() => { stop(); startOffset = 0; drawPlayhead(); }, Math.max(0, (end - ctx.currentTime) * 1000) + 150);
    }
  }, Math.max(0, wait));
}

async function play() {
  if (!take || playing) return;
  const ac = audio();
  // The first play waits (briefly) for the kit so it doesn't start on the synth.
  if (kitLoading) { busy("Loading the drum kit…"); await kitLoading; done(); if (playing) return; }
  const useRiff = withRiff();
  const [ls, le] = loopSpan(useRiff);
  // Without Loop, a longer riff plays to its end; with Loop, the drum part sets the length.
  const len = useRiff && !$("chkLoop").checked ? Math.max(riffBuffer.duration, le) : le;
  let offset = startOffset >= len - 0.01 ? (ls > 0 && $("chkLoop").checked ? ls : 0) : startOffset;
  const t0 = ac.currentTime + 0.08;
  // A gentle limiter after the drums, so big crash-and-kick moments don't clip.
  const limiter = ac.createDynamicsCompressor();
  limiter.threshold.value = -6; limiter.knee.value = 6; limiter.ratio.value = 8;
  limiter.attack.value = 0.002; limiter.release.value = 0.15; limiter.connect(ac.destination);
  const drumGain = ac.createGain(); drumGain.gain.value = +$("volDrums").value; drumGain.connect(limiter);
  const riffGain = ac.createGain(); riffGain.gain.value = +$("volRiff").value; riffGain.connect(ac.destination);
  playing = { sources: [], cycles: [], t0, offset, len, drumGain, riffGain };
  scheduleCycle(offset, len, t0, useRiff);
  nextCycle(useRiff);
  $("btnPlay").classList.add("playing");
  requestAnimationFrame(tick);
}
function stop() {
  if (!playing) return;
  clearTimeout(playing.timer);
  startOffset = currentPos();
  playing.sources.forEach(s => { try { s.stop(); } catch (_) {} });
  playing = null;
  $("btnPlay").classList.remove("playing");
}
function tick() { drawPlayhead(); if (playing) requestAnimationFrame(tick); }

$("btnPlay").onclick = () => { if (playing) stop(); else play(); };
$("volDrums").oninput = e => { if (playing) playing.drumGain.gain.value = +e.target.value; };
$("selSound").value = kitPref() === "synth" ? "synth" : "kit";
$("selSound").onchange = e => {
  try { localStorage.setItem("drumSound", e.target.value); } catch (_) {}
  if (e.target.value === "kit") { DrumKit.prefetch(); if (ctx) audio(); }
  if (playing) { stop(); play(); }
};
$("volRiff").oninput = e => { if (playing) playing.riffGain.gain.value = +e.target.value; };
$("chkRiff").onchange = () => { startOffset = 0; if (playing) { stop(); play(); } drawPlayhead(); };
document.addEventListener("keydown", e => {
  if (e.code === "Space" && !["TEXTAREA", "INPUT", "SELECT"].includes(document.activeElement.tagName)) { e.preventDefault(); $("btnPlay").click(); }
});
// Redraw whenever the grid's width changes (window resize, chat panel opened or closed).
let gridW = 0;
new ResizeObserver(() => {
  const w = $("gridWrap").clientWidth;
  if (w !== gridW) { gridW = w; drawGrid(); }
}).observe($("gridWrap"));

// ---------- audio decoding ----------
async function decodeFile(file) {
  const ac = audio();
  const buf = await file.arrayBuffer();
  return await ac.decodeAudioData(buf);
}
async function toMono(buffer, rate) {
  const len = Math.ceil(buffer.duration * rate);
  const off = new OfflineAudioContext(1, len, rate);
  const src = off.createBufferSource(); src.buffer = buffer; src.connect(off.destination); src.start();
  const out = await off.startRendering();
  return out.getChannelData(0);
}

// A song pulled from a link or by name: DrumBrain downloaded the audio (no
// ffmpeg needed), the browser decodes it and sends back just the chosen part.
async function listenTo(L, keepPlaying) {
  busy("Listening to the drums in that part…");
  try {
    const resp = await fetch("/api/fetched?id=" + encodeURIComponent(L.id));
    if (!resp.ok) throw new Error((await resp.json().catch(() => ({}))).error || resp.statusText);
    const buf = await audio().decodeAudioData(await resp.arrayBuffer());
    if (L.start > buf.duration - 3) throw new Error(`that song is only ${fmtTime(buf.duration)} long`);
    const end = Math.min(L.end, buf.duration);
    const mono = await sectionMono(buf, L.start, end, 22050);
    const r = await api(`/api/reference?rate=22050&offset=${L.start}&fetched=${encodeURIComponent(L.id)}`, { method: "POST", body: mono.buffer });
    await handleReply(r, keepPlaying);
  } catch (err) {
    addMessage("assistant", "I couldn't listen to that song: " + err.message + ". You can also open a song file with 🎧 Reference song.");
  } finally { done(); }
}
async function sectionMono(buffer, start, end, rate) {
  const off = new OfflineAudioContext(1, Math.ceil((end - start) * rate), rate);
  const src = off.createBufferSource(); src.buffer = buffer; src.connect(off.destination); src.start(0, start, end - start);
  return (await off.startRendering()).getChannelData(0);
}

// ---------- riff loading ----------
// Which part is the next riff for? "" = the whole song.
let riffPart = "";
const partBuffers = {}; // decoded audio of part riffs, by lower-case part name
$("btnRiff").onclick = () => {
  const secs = (st && st.spec.sections) || [];
  const hasRiff = st && (st.riff || Object.keys(st.part_riffs || {}).length);
  if (!hasRiff && secs.length < 2) { riffPart = ""; $("fileRiff").click(); return; }
  const box = $("riffPartButtons"); box.innerHTML = "";
  const pick = part => { riffPart = part; $("riffPartDialog").close(); $("fileRiff").click(); };
  const whole = document.createElement("button"); whole.type = "button"; whole.className = "primary";
  whole.textContent = "The whole song"; whole.onclick = () => pick(""); box.appendChild(whole);
  secs.forEach(sec => {
    const b = document.createElement("button"); b.type = "button";
    b.textContent = "The " + sec.name; b.onclick = () => pick(sec.name); box.appendChild(b);
  });
  $("riffNewPartGo").onclick = () => { const n = $("riffNewPart").value.trim(); if (n) pick(n); };
  $("riffPartDialog").showModal();
};
$("fileRiff").onchange = async ev => {
  const f = ev.target.files[0]; ev.target.value = "";
  if (!f) return;
  stop();
  busy("Listening to your riff…");
  const part = riffPart; riffPart = "";
  const partQ = part ? "&part=" + encodeURIComponent(part) : "";
  try {
    let r;
    if (/\.midi?$/i.test(f.name)) {
      r = await api("/api/riff/midi?name=" + encodeURIComponent(f.name) + partQ, { method: "POST", body: await f.arrayBuffer() });
      if (part) delete partBuffers[part.toLowerCase()]; else riffBuffer = null;
    } else {
      const buf = await decodeFile(f);
      const mono = await toMono(buf, 22050);
      r = await api(`/api/riff/audio?rate=22050&name=${encodeURIComponent(f.name)}` + partQ, { method: "POST", body: mono.buffer });
      if (part) partBuffers[part.toLowerCase()] = buf; else riffBuffer = buf;
    }
    addMessage("user", (part ? `Loaded the ${part} riff: ` : "Loaded riff: ") + f.name);
    startOffset = 0;
    await handleReply(r);
  } catch (e) { addMessage("assistant", "I couldn't read that file: " + e.message); }
  finally { done(); }
};
$("btnClearRiff").onclick = async () => { riffBuffer = null; closeMenu(); try { await handleReply(await post("/api/riff/clear", {})); } catch (e) { addMessage("assistant", e.message); } };

// ---------- quick controls ----------
$("qTempo").onchange = e => tweakSoon("tempo", { tempo: +e.target.value });
$("qMeter").onchange = e => tweak({ time_signature: e.target.value });
$("qStyle").onchange = e => {
  const s = st.styles.find(x => x.id === e.target.value); if (!s) return;
  const ch = { all_sections: { style: s.id, kick: "style", snare: "style", cymbal: "style", cymbal_rate: "style" } };
  if (s.meter) ch.time_signature = s.meter; else if (st.spec.time_signature !== "4/4" && !st.riff) ch.time_signature = "4/4";
  if (!st.riff && (st.spec.tempo < s.tempo[0] || st.spec.tempo > s.tempo[1])) ch.tempo = Math.round((s.tempo[0] + s.tempo[1]) / 2);
  tweak(ch);
};
$("qBars").onchange = e => tweakSoon("bars", { sections: [{ name: st.spec.sections[0].name, bars: +e.target.value }] });
$("qHuman").onchange = e => { const v = +e.target.value; tweak({ humanize: { timing_ms: v, velocity: Math.round(v * 1.6) } }); };
$("qFills").onchange = e => tweak({ all_sections: { fill: e.target.checked ? { end: true } : { every: 0, end: false } } });
$("qCrashes").onchange = e => tweak({ all_sections: { no_crashes: !e.target.checked } });
$("qFollow").onchange = e => tweak({ tempo_map: e.target.checked ? "follow_riff" : "steady" });
$("btnVariation").onclick = () => applyChanges({ seed: (st.spec.seed || 1) + 1 }, "Another variation");
$("btnUndo").onclick = async () => { busy(); try { await handleReply(await post("/api/undo", {})); } catch (e) { addMessage("assistant", e.message); } finally { done(); } };
$("btnExport").onclick = () => take && download(take.id);

$("chatForm").onsubmit = e => { e.preventDefault(); sendChat($("chatText").value); };
// The text box grows as you type (up to about 10 lines).
function growChat() {
  const t = $("chatText");
  t.style.height = "auto";
  t.style.height = Math.min(240, Math.max(70, t.scrollHeight + 2)) + "px";
}
$("chatText").addEventListener("input", growChat);

// Chat panel: hidden, normal or wide. Remembered between visits.
const CHAT_MODES = ["hidden", "normal", "wide"];
function setChatMode(m) {
  if (!CHAT_MODES.includes(m)) m = "normal";
  const main = document.querySelector("main");
  main.classList.toggle("chat-hidden", m === "hidden");
  main.classList.toggle("chat-wide", m === "wide");
  $("btnChatLess").disabled = m === "hidden";
  $("btnChatMore").disabled = m === "wide";
  $("btnChatMore").title = m === "hidden" ? "Show the chat" : "Make the chat wider";
  $("btnChatLess").title = m === "wide" ? "Make the chat narrower" : "Hide the chat";
  try { localStorage.setItem("chatMode", m); } catch (_) {}
  return m;
}
let chatMode = setChatMode((() => { try { return localStorage.getItem("chatMode"); } catch (_) { return null; } })() || "normal");
$("btnChatLess").onclick = () => { chatMode = setChatMode(CHAT_MODES[Math.max(0, CHAT_MODES.indexOf(chatMode) - 1)]); };
$("btnChatMore").onclick = () => { chatMode = setChatMode(CHAT_MODES[Math.min(2, CHAT_MODES.indexOf(chatMode) + 1)]); };

$("btnNewSession").onclick = async () => {
  closeMenu();
  if (!confirm("Start a new session? The current one stays saved in its folder (and you can use Save session… first).")) return;
  try {
    if (playing) stop();
    const r = await post("/api/session/new", {});
    riffBuffer = null; startOffset = 0; extraVoices = [];
    $("messages").innerHTML = "";
    greet();
    setState(r.state); showChips(r.reply.suggestions);
  } catch (e) { addMessage("assistant", "Couldn't start a new session: " + e.message); }
};

$("btnClearChat").onclick = async () => {
  if (!confirm("Clear the chat? Your takes, riff and settings stay.")) return;
  try {
    const r = await post("/api/chat/clear", {});
    $("messages").innerHTML = "";
    greet();
    setState(r.state); showChips(r.reply.suggestions);
  } catch (e) { addMessage("assistant", "Couldn't clear the chat: " + e.message); }
};

$("chatText").addEventListener("keydown", e => { if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); sendChat($("chatText").value); } });

// ---------- menu & session ----------
function closeMenu() { $("menuList").classList.remove("open"); }
$("btnMenu").onclick = e => { e.stopPropagation(); $("menuList").classList.toggle("open"); };
document.addEventListener("click", closeMenu);
$("btnHelp").onclick = () => { closeMenu(); $("helpDialog").showModal(); };
$("modelPill").onclick = () => $("helpDialog").showModal();
$("btnSaveSession").onclick = () => { closeMenu(); saveFrom("/api/session", "drumbrain_session.json"); };
$("btnOpenSession").onclick = () => { closeMenu(); $("fileSession").click(); };
$("fileSession").onchange = async ev => {
  const f = ev.target.files[0]; ev.target.value = ""; if (!f) return;
  busy("Opening session…");
  try { riffBuffer = null; await handleReply(await api("/api/session", { method: "POST", body: await f.text() })); }
  catch (e) { addMessage("assistant", "Couldn't open that session: " + e.message); }
  finally { done(); }
};

// ---------- reference dialog ----------
let refPlaying = null;
$("btnRef").onclick = () => { $("refDialog").showModal(); };
$("refFile").onchange = async ev => {
  const f = ev.target.files[0]; if (!f) return;
  $("refStatus").textContent = "Loading…";
  try {
    refBuffer = await decodeFile(f);
    refBuffer._name = f.name;
    $("refStatus").textContent = f.name + " · " + fmtTime(refBuffer.duration);
    $("refGo").disabled = false;
    drawRefWave();
  } catch (e) { $("refStatus").textContent = "Couldn't decode that file: " + e.message; }
};
function drawRefWave() {
  const cv = $("refWave"); if (!refBuffer) return;
  const W = cv.clientWidth || 560, H = 70, dpr = window.devicePixelRatio || 1;
  cv.width = W * dpr; cv.height = H * dpr;
  const g = cv.getContext("2d"); g.setTransform(dpr, 0, 0, dpr, 0, 0);
  g.fillStyle = "#070809"; g.fillRect(0, 0, W, H);
  const d = refBuffer.getChannelData(0), per = Math.floor(d.length / W);
  const s = parseClock($("refStart").value), e = parseClock($("refEnd").value), dur = refBuffer.duration;
  if (!isNaN(s) && !isNaN(e)) { g.fillStyle = "rgba(229,36,59,.25)"; g.fillRect(s / dur * W, 0, (e - s) / dur * W, H); }
  g.fillStyle = "#6a7a8a";
  for (let x = 0; x < W; x++) { let m = 0; for (let i = x * per; i < (x + 1) * per; i += 8) m = Math.max(m, Math.abs(d[i] || 0)); g.fillRect(x, H / 2 - m * H / 2, 1, Math.max(1, m * H)); }
}
$("refWave").onclick = ev => {
  if (!refBuffer) return;
  const r = ev.target.getBoundingClientRect(), t = (ev.clientX - r.left) / r.width * refBuffer.duration;
  const len = parseClock($("refEnd").value) - parseClock($("refStart").value) || 15;
  $("refStart").value = fmtTime(t).replace(/\.\d$/, ""); $("refEnd").value = fmtTime(Math.min(refBuffer.duration, t + len)).replace(/\.\d$/, "");
  drawRefWave();
};
$("refLink").oninput = () => { $("refGo").disabled = !refBuffer && !$("refLink").value.trim(); };
$("refStart").onchange = drawRefWave; $("refEnd").onchange = drawRefWave;
$("refPlay").onclick = () => {
  if (refPlaying) { try { refPlaying.stop(); } catch (_) {} refPlaying = null; $("refPlay").textContent = "▶ Hear it"; return; }
  if (!refBuffer) return;
  const s = parseClock($("refStart").value), e = parseClock($("refEnd").value);
  const ac = audio(); const src = ac.createBufferSource(); src.buffer = refBuffer; src.connect(ac.destination);
  src.start(0, s, Math.max(0.5, e - s)); refPlaying = src; $("refPlay").textContent = "■ Stop";
  src.onended = () => { refPlaying = null; $("refPlay").textContent = "▶ Hear it"; };
};
$("refGo").onclick = async () => {
  const s = parseClock($("refStart").value), e = parseClock($("refEnd").value);
  if (isNaN(s) || isNaN(e) || e - s < 3) { $("refStatus").textContent = "Pick at least 3 seconds (times like 1:32)."; return; }
  if (refPlaying) $("refPlay").click();
  $("refDialog").close();
  const link = $("refLink").value.trim();
  if (link) {
    busy("Fetching that part of the song and listening to the drums…");
    try {
      const r = await post("/api/reference/link", { source: link, start: s, end: e });
      addMessage("user", `Reference: ${link} ${fmtTime(s)}–${fmtTime(e)}`);
      await handleReply(r);
    } catch (err) { addMessage("assistant", "I couldn't use that song: " + err.message); }
    finally { done(); }
    return;
  }
  busy("Listening to the drums in that part…");
  try {
    const mono = await toMono(refBuffer, 22050);
    const r = await api(`/api/reference?rate=22050&start=${s}&end=${e}`, { method: "POST", body: mono.buffer });
    addMessage("user", `Reference: ${refBuffer._name} ${fmtTime(s)}–${fmtTime(e)}`);
    await handleReply(r);
  } catch (err) { addMessage("assistant", "I couldn't analyze that part: " + err.message); }
  finally { done(); }
};

// ---------- start ----------
if (WEB) {
  document.body.classList.add("web");
  $("webNote").hidden = false;
}
(async function init() {
  try {
    const s = await api("/api/state");
    (s.history || []).forEach(t => addMessage(t.role, t.text));
    if (!s.history || !s.history.length) greet();
    setState(s);
    showChips(s.suggestions);
    if (typeof DesktopApp !== "undefined") DesktopApp.start(s);
  } catch (e) { addMessage("assistant", "Couldn't reach DrumBrain: " + e.message); }
})();

function greet() {
  addMessage("assistant", "Hi! I write drum parts for people who don't play drums.\n\n• Load a riff and I'll find its tempo and suggest grooves that fit, or\n• just tell me what you want, like \"blast beat at 160 with double bass\" or \"a slow heavy half-time groove\".\n\nYou can also borrow the feel of a song you like (Reference song). Press ▶ to hear the current take.");
}
