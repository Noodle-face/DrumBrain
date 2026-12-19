"use strict";
// DrumBrain GUI: chat on the left, player + drum grid on the right.

const $ = id => document.getElementById(id);
let st = null;            // last state from the server
let take = null;          // current take view
let ctx = null;           // AudioContext (created on first user gesture)
let sounds = null;        // drum buffers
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
  if (ctx.state === "suspended") ctx.resume();
  return ctx;
}
function busy(text) { $("busyText").textContent = text || "Working…"; $("busy").hidden = false; }
function done() { $("busy").hidden = true; }
function fmtTime(s) { s = Math.max(0, s); const m = Math.floor(s / 60); return m + ":" + (s - m * 60).toFixed(1).padStart(4, "0"); }
function parseClock(s) {
  const parts = String(s).trim().split(":").map(Number);
  if (parts.some(isNaN)) return NaN;
  return parts.reduce((a, v) => a * 60 + v, 0);
}
async function api(path, opts = {}) {
  const res = await fetch(path, opts);
  const ct = res.headers.get("content-type") || "";
  const data = ct.includes("json") ? await res.json() : await res.text();
  if (!res.ok) throw new Error(data.error || data || res.statusText);
  return data;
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
  const wasPlaying = !!playing;
  setState(r.state);
  showChips(rep.suggestions && rep.suggestions.length ? rep.suggestions : r.state.suggestions);
  if (rep.take && (wasPlaying || keepPlaying)) { stop(); play(); }
}

async function sendChat(text) {
  text = (text || "").trim();
  if (!text) return;
  addMessage("user", text);
  $("chatText").value = "";
  busy(st && st.model && st.model.ok ? "Thinking…" : "Working…");
  try { await handleReply(await post("/api/chat", { text })); }
  catch (e) { addMessage("assistant", "Something went wrong: " + e.message); }
  finally { done(); }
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
  else { pill.className = "pill warn"; pill.textContent = "Basic mode (no AI model)"; pill.title = s.model.note; }
  $("helpDir").textContent = s.dir;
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
  $("qFollow").disabled = !s.riff;
  $("lblWithRiff").style.display = s.riff ? "" : "none";
  $("lblRiffVol").style.display = s.riff ? "" : "none";
  $("riffWrap").hidden = !s.riff;
  renderExplain();
  renderTakes();
  drawGrid();
  drawRiff();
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
  if (st.riff && st.riff.notes) st.riff.notes.forEach(n => { const p = document.createElement("p"); p.textContent = "🎸 " + n; box.appendChild(p); });
}

function renderTakes() {
  const ol = $("takes");
  ol.innerHTML = "";
  (st.takes || []).slice().reverse().forEach(t => {
    const li = document.createElement("li");
    if (take && t.id === take.id) li.className = "current";
    li.innerHTML = `<span>#${t.id}</span><span class="sum" title="${t.summary.replace(/"/g, "&quot;")}">${t.summary}</span>`;
    const up = document.createElement("button"); up.textContent = "👍"; up.title = "I like this one";
    const dn = document.createElement("button"); dn.textContent = "👎"; dn.title = "Not this";
    if (t.rating > 0) up.className = "on up"; if (t.rating < 0) dn.className = "on down";
    up.onclick = () => rate(t.id, t.rating > 0 ? 0 : 1);
    dn.onclick = () => rate(t.id, t.rating < 0 ? 0 : -1);
    const dl = document.createElement("button"); dl.textContent = "⤓"; dl.title = "Download MIDI"; dl.onclick = () => download(t.id);
    const back = document.createElement("button"); back.textContent = "↺"; back.title = "Go back to this take";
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
  const a = document.createElement("a");
  a.href = "/api/take/" + id + ".mid";
  a.download = "drumbrain_take_" + String(id).padStart(3, "0") + ".mid";
  document.body.appendChild(a); a.click(); a.remove();
}

// ---------- grid ----------
const LABEL_W = 132, HEAD_H = 22, ROW_H = 20;
const COLORS = {
  kick: "#e8743b", snare: "#f2b24c", ghost: "#8a7440", sidestick: "#d9c27a", clap: "#f2b24c",
  hihat: "#6aa7e8", open_hihat: "#8cc0f5", pedal_hihat: "#4f7fb3", ride: "#79c0c9", ride_bell: "#a6e1e8",
  crash: "#c99cf0", crash2: "#b689e0", china: "#e07ab0", splash: "#d6a3e8",
  tom_hi: "#7fcf8f", tom_mid: "#5fbf77", tom_low: "#4aa863", tom_floor: "#3a8f52", cowbell: "#d0d0d0", tambourine: "#c0c0a0",
};
let gridGeom = null;

function stepTicks() {
  if (!take) return 120;
  return take.sections.every(s => s.triplet) ? take.ppq / 3 : take.ppq / 4;
}

function drawGrid() {
  const cv = $("grid"), wrap = $("gridWrap");
  if (!take) return;
  const step = stepTicks();
  const stepsPerBar = Math.round(take.bar_ticks / step);
  const cols = take.bars * stepsPerBar;
  const avail = wrap.clientWidth - LABEL_W - 4;
  const cellW = Math.max(7, Math.min(22, avail / cols));
  const voices = take.voices;
  const W = Math.ceil(LABEL_W + cols * cellW + 2), H = HEAD_H + voices.length * ROW_H + 2;
  const dpr = window.devicePixelRatio || 1;
  cv.width = W * dpr; cv.height = H * dpr; cv.style.width = W + "px"; cv.style.height = H + "px";
  const g = cv.getContext("2d");
  g.setTransform(dpr, 0, 0, dpr, 0, 0);
  g.fillStyle = "#0c0e0f"; g.fillRect(0, 0, W, H);
  gridGeom = { step, cellW, cols, W, H, stepsPerBar };
  // rows
  voices.forEach((v, i) => {
    const y = HEAD_H + i * ROW_H;
    g.fillStyle = i % 2 ? "#121517" : "#0f1113"; g.fillRect(0, y, W, ROW_H);
    g.fillStyle = "#9aa0a6"; g.font = "12px system-ui"; g.textBaseline = "middle";
    g.fillText(take.voice_labels[v] || v, 8, y + ROW_H / 2);
  });
  // beat & bar lines
  const beatSteps = Math.round(take.ppq * 4 / take.den / step);
  for (let c = 0; c <= cols; c++) {
    const x = LABEL_W + c * cellW;
    const isBar = c % stepsPerBar === 0, isBeat = c % beatSteps === 0;
    if (!isBeat && cellW < 9) continue;
    g.strokeStyle = isBar ? "#4a5056" : isBeat ? "#2a2f34" : "#181b1e";
    g.beginPath(); g.moveTo(x + .5, isBar ? 0 : HEAD_H); g.lineTo(x + .5, H); g.stroke();
    if (isBar) {
      const bar = c / stepsPerBar;
      g.fillStyle = "#6b7177"; g.font = "11px system-ui"; g.textBaseline = "alphabetic";
      if (bar < take.bars) g.fillText(String(bar + 1), x + 3, 14);
    }
  }
  // section names
  take.sections.forEach(s => {
    const x = LABEL_W + s.start_bar * stepsPerBar * cellW;
    g.fillStyle = "#e8743b"; g.font = "bold 11px system-ui";
    g.fillText(s.name + " · " + s.style, x + 22, 14);
  });
  if (take.lead_in_bars) { g.fillStyle = "#6b7177"; g.fillText("count-in", LABEL_W + 22, 14); }
  // hits
  const rowOf = {}; voices.forEach((v, i) => rowOf[v] = i);
  take.hits.forEach(h => {
    const c = h.tick / step;
    const x = LABEL_W + c * cellW, y = HEAD_H + rowOf[h.v] * ROW_H;
    const a = 0.3 + 0.7 * (h.vel / 127);
    g.globalAlpha = a; g.fillStyle = COLORS[h.v] || "#ccc";
    const w = Math.max(3, cellW - 2), hgt = ROW_H - 6;
    g.fillRect(x + 1, y + 3, w, hgt);
    if (h.fill) { g.globalAlpha = 1; g.strokeStyle = "#fff"; g.strokeRect(x + 1.5, y + 3.5, w - 1, hgt - 1); }
  });
  g.globalAlpha = 1;
  drawPlayhead();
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

let headCanvas = null;
function drawPlayhead() {
  if (!gridGeom || !take) return;
  if (!headCanvas) {
    headCanvas = document.createElement("canvas");
    headCanvas.style.position = "absolute"; headCanvas.style.left = "0"; headCanvas.style.top = "0"; headCanvas.style.pointerEvents = "none";
    $("gridWrap").appendChild(headCanvas);
  }
  const dpr = window.devicePixelRatio || 1;
  headCanvas.width = gridGeom.W * dpr; headCanvas.height = gridGeom.H * dpr;
  headCanvas.style.width = gridGeom.W + "px"; headCanvas.style.height = gridGeom.H + "px";
  const g = headCanvas.getContext("2d");
  g.setTransform(dpr, 0, 0, dpr, 0, 0);
  const pos = currentPos();
  const x = LABEL_W + tickAt(pos, withRiff()) / gridGeom.step * gridGeom.cellW;
  g.strokeStyle = "#ffffff"; g.lineWidth = 1.5;
  g.beginPath(); g.moveTo(x, 0); g.lineTo(x, gridGeom.H); g.stroke();
  $("position").textContent = fmtTime(pos);
}

$("grid").addEventListener("click", ev => {
  if (!gridGeom || !take) return;
  const r = ev.target.getBoundingClientRect();
  const x = ev.clientX - r.left - LABEL_W;
  if (x < 0) { startOffset = 0; } else {
    const bar = Math.floor(x / gridGeom.cellW / gridGeom.stepsPerBar);
    startOffset = secAt(bar * take.bar_ticks, withRiff());
  }
  if (playing) { stop(); play(); } else drawPlayhead();
});

// ---------- riff strip ----------
function drawRiff() {
  const cv = $("riffCanvas");
  if (!st || !st.riff || !take || !gridGeom) return;
  const W = gridGeom.W, H = 56, dpr = window.devicePixelRatio || 1;
  cv.width = W * dpr; cv.height = H * dpr; cv.style.width = W + "px"; cv.style.height = H + "px";
  const g = cv.getContext("2d"); g.setTransform(dpr, 0, 0, dpr, 0, 0);
  g.fillStyle = "#0c0e0f"; g.fillRect(0, 0, W, H);
  g.fillStyle = "#9aa0a6"; g.font = "12px system-ui"; g.textBaseline = "middle";
  g.fillText("🎸 " + (st.riff.source || "riff"), 8, 14);
  g.fillText(Math.round(st.riff.tempo) + " BPM" + (riffBuffer ? "" : " (reload to hear)"), 8, 34);
  if (riffBuffer && take.beat_rt) {
    const d = riffBuffer.getChannelData(0), sr = riffBuffer.sampleRate;
    g.fillStyle = "#3c4a58";
    for (let x = LABEL_W; x < W; x++) {
      const t0 = secAt((x - LABEL_W) / gridGeom.cellW * gridGeom.step, true);
      const t1 = secAt((x + 1 - LABEL_W) / gridGeom.cellW * gridGeom.step, true);
      let m = 0;
      for (let i = Math.max(0, Math.floor(t0 * sr)); i < Math.min(d.length, Math.floor(t1 * sr)); i += 4) m = Math.max(m, Math.abs(d[i]));
      const h = m * (H - 8);
      g.fillRect(x, H / 2 - h / 2, 1, Math.max(1, h));
    }
  }
  // detected attacks
  g.fillStyle = "#e8743b";
  const lead = take.lead_in_bars * take.bar_ticks;
  st.riff.events.forEach(e => {
    const x = LABEL_W + (lead + e.beat * take.ppq) / gridGeom.step * gridGeom.cellW;
    if (x < W) g.fillRect(x, e.low ? H - 10 : H - 6, 2, e.low ? 8 : 4);
  });
}

// ---------- playback ----------
function withRiff() { return !!(st && st.riff && riffBuffer && $("chkRiff").checked && take && take.beat_rt); }
function currentPos() {
  if (!playing) return startOffset;
  let p = playing.offset + (ctx.currentTime - playing.t0);
  return Math.min(p, playing.len);
}

function play() {
  if (!take) return;
  const ac = audio();
  const useRiff = withRiff();
  const len = useRiff ? Math.max(riffBuffer.duration, take.beat_rt[take.beat_rt.length - 1]) : take.length;
  let offset = startOffset >= len ? 0 : startOffset;
  const t0 = ac.currentTime + 0.08;
  const drumGain = ac.createGain(); drumGain.gain.value = +$("volDrums").value; drumGain.connect(ac.destination);
  const riffGain = ac.createGain(); riffGain.gain.value = +$("volRiff").value; riffGain.connect(ac.destination);
  const sources = [];
  take.hits.forEach(h => {
    const time = useRiff ? h.rt : h.t;
    if (time === undefined || time < offset - 0.001 || time > len) return;
    const b = sounds[h.v]; if (!b) return;
    const src = ac.createBufferSource(); src.buffer = b;
    const gn = ac.createGain(); gn.gain.value = Math.pow(h.vel / 127, 1.6);
    src.connect(gn); gn.connect(drumGain);
    src.start(t0 + time - offset);
    sources.push(src);
  });
  if (useRiff) {
    const src = ac.createBufferSource(); src.buffer = riffBuffer; src.connect(riffGain);
    src.start(t0, offset); sources.push(src);
  }
  playing = { sources, t0, offset, len, drumGain, riffGain };
  playing.timer = setTimeout(() => { const loop = $("chkLoop").checked; stop(); startOffset = 0; if (loop) play(); else drawPlayhead(); }, (len - offset) * 1000 + 120);
  $("btnPlay").textContent = "■"; $("btnPlay").classList.add("playing");
  requestAnimationFrame(tick);
}
function stop() {
  if (!playing) return;
  clearTimeout(playing.timer);
  playing.sources.forEach(s => { try { s.stop(); } catch (_) {} });
  startOffset = currentPos();
  playing = null;
  $("btnPlay").textContent = "▶"; $("btnPlay").classList.remove("playing");
}
function tick() { drawPlayhead(); if (playing) requestAnimationFrame(tick); }

$("btnPlay").onclick = () => { if (playing) stop(); else play(); };
$("volDrums").oninput = e => { if (playing) playing.drumGain.gain.value = +e.target.value; };
$("volRiff").oninput = e => { if (playing) playing.riffGain.gain.value = +e.target.value; };
$("chkRiff").onchange = () => { startOffset = 0; if (playing) { stop(); play(); } drawPlayhead(); };
document.addEventListener("keydown", e => {
  if (e.code === "Space" && !["TEXTAREA", "INPUT", "SELECT"].includes(document.activeElement.tagName)) { e.preventDefault(); $("btnPlay").click(); }
});
window.addEventListener("resize", () => { drawGrid(); drawRiff(); });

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

// ---------- riff loading ----------
$("btnRiff").onclick = () => $("fileRiff").click();
$("fileRiff").onchange = async ev => {
  const f = ev.target.files[0]; ev.target.value = "";
  if (!f) return;
  stop();
  busy("Listening to your riff…");
  try {
    let r;
    if (/\.midi?$/i.test(f.name)) {
      r = await api("/api/riff/midi?name=" + encodeURIComponent(f.name), { method: "POST", body: await f.arrayBuffer() });
      riffBuffer = null;
    } else {
      riffBuffer = await decodeFile(f);
      const mono = await toMono(riffBuffer, 22050);
      r = await api(`/api/riff/audio?rate=22050&name=${encodeURIComponent(f.name)}`, { method: "POST", body: mono.buffer });
    }
    addMessage("user", "Loaded riff: " + f.name);
    startOffset = 0;
    await handleReply(r);
  } catch (e) { addMessage("assistant", "I couldn't read that file: " + e.message); }
  finally { done(); }
};
$("btnClearRiff").onclick = async () => { riffBuffer = null; closeMenu(); try { await handleReply(await post("/api/riff/clear", {})); } catch (e) { addMessage("assistant", e.message); } };

// ---------- quick controls ----------
$("qTempo").onchange = e => applyChanges({ tempo: +e.target.value }, "Tempo " + e.target.value + " BPM");
$("qMeter").onchange = e => applyChanges({ time_signature: e.target.value }, "Time signature " + e.target.value);
$("qStyle").onchange = e => {
  const s = st.styles.find(x => x.id === e.target.value); if (!s) return;
  const ch = { all_sections: { style: s.id, kick: "style", snare: "style", cymbal: "style", cymbal_rate: "style" } };
  if (s.meter) ch.time_signature = s.meter; else if (st.spec.time_signature !== "4/4" && !st.riff) ch.time_signature = "4/4";
  if (!st.riff && (st.spec.tempo < s.tempo[0] || st.spec.tempo > s.tempo[1])) ch.tempo = Math.round((s.tempo[0] + s.tempo[1]) / 2);
  applyChanges(ch, "Switch to " + s.name);
};
$("qBars").onchange = e => applyChanges({ sections: [{ name: st.spec.sections[0].name, bars: +e.target.value }] }, e.target.value + " bars");
$("qHuman").onchange = e => { const v = +e.target.value; applyChanges({ humanize: { timing_ms: v, velocity: Math.round(v * 1.6) } }, v === 0 ? "Tight, machine timing" : "Feel: " + v + " ms looseness"); };
$("qFollow").onchange = e => applyChanges({ tempo_map: e.target.checked ? "follow_riff" : "steady" }, e.target.checked ? "Follow my timing" : "Steady tempo");
$("btnVariation").onclick = () => applyChanges({ seed: (st.spec.seed || 1) + 1 }, "Another variation");
$("btnUndo").onclick = async () => { busy(); try { await handleReply(await post("/api/undo", {})); } catch (e) { addMessage("assistant", e.message); } finally { done(); } };
$("btnExport").onclick = () => take && download(take.id);

$("chatForm").onsubmit = e => { e.preventDefault(); sendChat($("chatText").value); };
$("chatText").addEventListener("keydown", e => { if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); sendChat($("chatText").value); } });

// ---------- menu & session ----------
function closeMenu() { $("menuList").classList.remove("open"); }
$("btnMenu").onclick = e => { e.stopPropagation(); $("menuList").classList.toggle("open"); };
document.addEventListener("click", closeMenu);
$("btnHelp").onclick = () => { closeMenu(); $("helpDialog").showModal(); };
$("modelPill").onclick = () => $("helpDialog").showModal();
$("btnSaveSession").onclick = () => { closeMenu(); const a = document.createElement("a"); a.href = "/api/session"; a.download = "drumbrain_session.json"; a.click(); };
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
  g.fillStyle = "#0c0e0f"; g.fillRect(0, 0, W, H);
  const d = refBuffer.getChannelData(0), per = Math.floor(d.length / W);
  const s = parseClock($("refStart").value), e = parseClock($("refEnd").value), dur = refBuffer.duration;
  if (!isNaN(s) && !isNaN(e)) { g.fillStyle = "rgba(232,116,59,.25)"; g.fillRect(s / dur * W, 0, (e - s) / dur * W, H); }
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
(async function init() {
  try {
    const s = await api("/api/state");
    (s.history || []).forEach(t => addMessage(t.role, t.text));
    if (!s.history || !s.history.length) {
      addMessage("assistant", "Hi! I write drum parts for people who don't play drums.\n\n• Load a riff (🎸) and I'll find its tempo and suggest grooves that fit, or\n• just tell me what you want, like \"blast beat at 160 with double bass\" or \"a slow heavy half-time groove\".\n\nYou can also borrow the feel of a song you like (🎧). Press ▶ to hear the current take.");
    }
    setState(s);
    showChips(s.suggestions);
  } catch (e) { addMessage("assistant", "Couldn't reach DrumBrain: " + e.message); }
})();
