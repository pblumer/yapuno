"use strict";

// Yapuno four-in-a-row page enhancement. The page works without this
// script: each column is a submit button. With it: one tap sends one move,
// a ticking clock, and a reload as soon as the game changes. The server
// checks every move.
(() => {
  const util = globalThis.YapunoChess;
  const root = document.getElementById("yp-play");
  if (!util || !root) return;
  const form = document.getElementById("yp-drop");
  let sending = false;
  if (form) {
    form.addEventListener("submit", (event) => {
      if (sending) { event.preventDefault(); return; }
      sending = true;
      // Disable after the browser has taken the pressed button's value.
      setTimeout(() => { for (const b of form.querySelectorAll("button")) b.disabled = true; }, 0);
    });
  }

  // Clock: only the running side's clock ticks, from the server's value.
  const started = performance.now();
  let flagged = false;
  function tick() {
    for (const id of ["yp-clock-you", "yp-clock-them"]) {
      const c = document.getElementById(id);
      if (!c || c.dataset.running !== "true") continue;
      const left = Number(c.dataset.ms) - (performance.now() - started);
      const time = c.querySelector("time");
      if (time) time.textContent = util.clockText(left);
      c.classList.toggle("yp-low", left < 20000);
      if (left <= 0 && !flagged) { flagged = true; poll(); }
    }
  }
  if (document.querySelector('[data-running="true"]')) setInterval(tick, 250);

  // Polling: reload when anything the page shows has changed. A page that
  // cannot change by itself (practice) does not poll.
  const base = Number(root.dataset.poll);
  if (!(base > 0)) return;
  let failures = 0;
  let timer = null;
  async function poll() {
    if (timer) { clearTimeout(timer); timer = null; }
    if (document.visibilityState !== "visible" || sending) { schedule(); return; }
    let status = 0;
    let body = null;
    try {
      const r = await fetch(root.dataset.state, {credentials: "same-origin", cache: "no-store", headers: {"Accept": "application/json"}});
      status = r.status;
      if (status === 200) body = await r.json();
    } catch (_) { status = 0; }
    switch (util.outcome(status)) {
      case "ok":
        failures = 0;
        if (body && typeof body.sig === "string" && body.sig !== root.dataset.sig) { location.reload(); return; }
        break;
      case "signed_out":
      case "ended":
        location.href = root.dataset.home || "/child";
        return;
      default:
        failures++;
    }
    schedule();
  }
  function schedule() { timer = setTimeout(poll, util.pollDelay(base, failures)); }
  document.addEventListener("visibilitychange", () => { if (document.visibilityState === "visible") poll(); });
  schedule();
})();
