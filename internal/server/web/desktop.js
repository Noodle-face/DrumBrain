// Desktop-only screens (the server says desktop: true): the AI setup panel
// and the "new version" pop-up. The web version never shows them.
"use strict";

const DesktopApp = (() => {
  const esc = s => String(s == null ? "" : s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
  let setupTimer = null, wasBusy = false;

  // ---------- AI setup ----------
  async function refreshSetup() {
    try { renderSetup(await api("/api/setup")); } catch (e) { setupError(e.message); }
  }
  async function setupAction(body) {
    try { renderSetup(await post("/api/setup", body)); } catch (e) { setupError(e.message); }
  }
  function setupError(msg) { $("setupError").hidden = false; $("setupError").textContent = msg; }
  function step(done, title, body) {
    return `<div class="step${done ? " done" : ""}"><h3>${title}</h3>${body}</div>`;
  }
  function renderSetup(s) {
    let html = "";
    if (!s.local) {
      html = `<p>DrumBrain is set to use an AI server on another computer, so set it up there. This panel only helps with Ollama on this computer.</p>`;
    } else {
      let b1 = "";
      if (s.installed) b1 = `<p class="hint">Ollama is installed.</p>`;
      else {
        b1 = `<p class="hint">A free program (about a 1 GB download) that runs AI models on your own computer.</p>`;
        if (s.can_install) b1 += `<button type="button" class="primary" data-act="install">Install Ollama</button>`;
        b1 += `<p class="hint">${esc(s.manual)}</p>`;
      }
      html += step(s.installed, "1. Install Ollama", b1);
      let b2 = `<p class="hint">After step 1.</p>`;
      if (s.running) b2 = `<p class="hint">Ollama is running.</p>`;
      else if (s.installed) b2 = `<p class="hint">Ollama is installed but not running.</p><button type="button" class="primary" data-act="start">Start Ollama</button>`;
      html += step(s.running, "2. Start Ollama", b2);
      let b3 = `<p class="hint">After step 2.</p>`;
      if (s.running) {
        b3 = s.has_want ? `<p class="hint">Ready: the AI helper is on, using <b>${esc(s.want)}</b>.</p>` : `<p class="hint">Pick one. It downloads once and then works offline.</p>`;
        s.choices.forEach((m, i) => {
          const have = (s.models || []).some(x => x === m.name || x === m.name + ":latest");
          const using = s.has_want && s.want === m.name;
          b3 += `<div class="choice"><span><b>${esc(m.name)}</b> · ${esc(m.size)}${i === 0 ? " · recommended" : ""}<br><span class="hint">${esc(m.about)}</span></span>`;
          if (using) b3 += `<span class="hint">in use</span>`;
          else if (have) b3 += `<button type="button" data-act="use" data-model="${esc(m.name)}">Use this one</button>`;
          else b3 += `<button type="button"${i === 0 ? ' class="primary"' : ""} data-act="pull" data-model="${esc(m.name)}">Download</button>`;
          b3 += `</div>`;
        });
      }
      html += step(s.has_want, "3. Download an AI model", b3);
    }
    $("setupBody").innerHTML = html;
    $("setupBody").querySelectorAll("button[data-act]").forEach(b => {
      b.disabled = !!s.busy;
      b.onclick = () => setupAction({ action: b.dataset.act, model: b.dataset.model || "" });
    });
    const P = $("setupProgress");
    P.hidden = !s.busy;
    P.classList.toggle("unknown", !!s.busy && s.progress < 0);
    P.firstElementChild.style.width = s.busy && s.progress >= 0 ? (s.progress * 100).toFixed(1) + "%" : "";
    $("setupBusy").textContent = s.busy || "";
    $("setupError").hidden = !s.error;
    $("setupError").textContent = s.error || "";
    clearTimeout(setupTimer);
    if (s.busy) setupTimer = setTimeout(refreshSetup, 1000);
    if (wasBusy && !s.busy) api("/api/state").then(setState).catch(() => {});
    wasBusy = !!s.busy;
  }
  function openSetup() {
    $("setupError").hidden = true;
    $("setupDialog").showModal();
    refreshSetup();
  }

  // ---------- updates ----------
  let updateTimer = null;
  async function checkUpdate(manual) {
    let v;
    try { v = await api("/api/update" + (manual ? "?force=1" : "")); } catch (e) { if (manual) addMessage("assistant", "I couldn't check for updates: " + e.message); return; }
    if (!v.release) { if (manual) addMessage("assistant", `You have the latest DrumBrain (${st.version}).`); return; }
    showUpdate(v);
  }
  function showUpdate(v) {
    const r = v.release;
    $("updateTitle").textContent = `DrumBrain ${r.version} is out`;
    $("updateNotes").textContent = r.notes || "";
    $("updatePage").href = r.page || "https://github.com/Noodle-face/DrumBrain/releases";
    $("updateText").textContent = r.can_apply
      ? `You have ${st.version}. Install it now? DrumBrain closes for a moment and comes back with what you're working on.`
      : `You have ${st.version}. ${r.why ? r.why.charAt(0).toUpperCase() + r.why.slice(1) + "." : ""}`;
    $("updateInstall").hidden = !r.can_apply;
    $("updatePage").hidden = r.can_apply;
    $("updateStatus").textContent = "";
    $("updateProgress").hidden = true;
    setUpdateButtons(true);
    if (!$("updateDialog").open) $("updateDialog").showModal();
  }
  function setUpdateButtons(on) {
    ["updateInstall", "updateSkip", "updateLater"].forEach(id => { $(id).disabled = !on; });
  }
  async function pollUpdate() {
    let v;
    try { v = await api("/api/update"); } catch (_) { updateTimer = setTimeout(pollUpdate, 1000); return; }
    $("updateProgress").firstElementChild.style.width = (v.progress * 100).toFixed(1) + "%";
    if (v.error) {
      $("updateStatus").textContent = "The update didn't work: " + v.error;
      $("updateProgress").hidden = true;
      setUpdateButtons(true);
      return;
    }
    if (v.done) {
      $("updateStatus").textContent = v.same_tab
        ? "Installed. DrumBrain is restarting…"
        : "Downloaded. The installer is finishing; DrumBrain opens again in a new tab in a few seconds, and you can close this one.";
      if (v.same_tab) waitForRestart(st.version);
      return;
    }
    $("updateStatus").textContent = `Downloading the update… ${Math.round(v.progress * 100)}%`;
    updateTimer = setTimeout(pollUpdate, 500);
  }
  // After a restart in place, reload the page once the new version answers.
  function waitForRestart(oldVersion) {
    setTimeout(async function again() {
      try {
        const s = await api("/api/state");
        if (s.version !== oldVersion) { location.reload(); return; }
      } catch (_) {}
      setTimeout(again, 1000);
    }, 1500);
  }
  function wire() {
    $("updateInstall").onclick = async () => {
      setUpdateButtons(false);
      $("updateProgress").hidden = false;
      $("updateStatus").textContent = "Downloading the update…";
      try { await post("/api/update", { action: "install" }); pollUpdate(); }
      catch (e) { $("updateStatus").textContent = "The update didn't work: " + e.message; setUpdateButtons(true); }
    };
    $("updateSkip").onclick = async () => {
      try { await post("/api/update", { action: "skip" }); } catch (_) {}
      $("updateDialog").close();
    };
    $("btnSetupAI").onclick = () => { closeMenu(); openSetup(); };
    $("btnCheckUpdate").onclick = () => { closeMenu(); checkUpdate(true); };
  }

  // start runs once the first state arrives.
  function start(s) {
    if (!s.desktop) return;
    wire();
    document.querySelectorAll(".desktop-app").forEach(el => { el.hidden = false; });
    const aiOn = !!s.model.name; // "" = started with -no-llm
    $("btnSetupAI").hidden = !aiOn;
    if (aiOn) {
      $("modelPill").onclick = openSetup;
      // Offer the setup once, the first time the AI isn't ready.
      let offered = false;
      try { offered = localStorage.getItem("aiSetupOffered") === "1"; localStorage.setItem("aiSetupOffered", "1"); } catch (_) {}
      if (!s.model.ok && !offered) { openSetup(); return; }
    }
    checkUpdate(false);
  }
  return { start, openSetup };
})();
