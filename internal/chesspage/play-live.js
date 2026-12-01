"use strict";

// In-place updates for the game pages (chess, four in a row, code-breaking).
// The pages work without this script: every action is a form post and the
// server answers with the page. With it, a form is posted in the background
// and the page's main element is replaced by the one in the server's
// answer; a change seen by polling fetches the page the same way. The page
// itself is never reloaded or left, so whatever else runs on it keeps
// running. The script decides nothing: it shows the server's HTML, parsed
// as an inert document, and follows only redirects on its own origin.
//
// Needs YapunoChess (chess-utils.js) for the pure helpers.
(function (root) {
  function start(setup) {
    const util = root.YapunoChess;
    let main = document.getElementById("yp-play");
    if (!util || !main || typeof setup !== "function") return;

    let cleanup = null;
    let sending = false;
    let failures = 0;
    let pollTimer = null;
    let clockTimer = null;
    let started = 0;
    let flagged = false;
    let lastSubmitter = null;
    let touched = new Set();

    // One polite region outside the swapped element, so that news after a
    // swap is announced once.
    let region = document.getElementById("yp-live-news");
    if (!region) {
      region = document.createElement("p");
      region.id = "yp-live-news";
      region.style.cssText = "position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap;margin:-1px";
      region.setAttribute("role", "status");
      region.setAttribute("aria-live", "polite");
      document.body.appendChild(region);
    }
    function news(text) {
      region.textContent = "";
      if (text) setTimeout(() => { region.textContent = text; }, 60);
    }

    function home() { location.assign(main.dataset.home || "/child"); }

    // --- Clock: only the running side's clock ticks, from the server's value.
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

    // --- Polling: fetch the page when anything it shows has changed.
    // A page that cannot change by itself (practice) does not poll.
    function schedule() {
      if (pollTimer) clearTimeout(pollTimer);
      pollTimer = null;
      const base = Number(main.dataset.poll);
      if (base > 0) pollTimer = setTimeout(poll, util.pollDelay(base, failures));
    }
    async function poll() {
      if (pollTimer) { clearTimeout(pollTimer); pollTimer = null; }
      if (!(Number(main.dataset.poll) > 0)) return;
      if (document.visibilityState !== "visible" || sending) { schedule(); return; }
      let status = 0;
      let body = null;
      try {
        const r = await fetch(main.dataset.state, {credentials: "same-origin", cache: "no-store", headers: {"Accept": "application/json"}});
        status = r.status;
        if (status === 200) body = await r.json();
      } catch (_) { status = 0; }
      if (sending) { schedule(); return; }
      switch (util.outcome(status)) {
        case "ok":
          failures = 0;
          if (body && typeof body.sig === "string" && body.sig !== main.dataset.sig) {
            await refresh();
            return;
          }
          break;
        case "signed_out":
        case "ended":
          home();
          return;
        default:
          failures++;
      }
      schedule();
    }

    async function refresh() {
      const here = location.pathname + location.search;
      let r = null;
      try {
        r = await fetch(here, {credentials: "same-origin", cache: "no-store", headers: {"Accept": "text/html"}});
      } catch (_) { r = null; }
      if (!(await show(r))) failures++;
      schedule();
    }

    // --- Forms: post in the background and show the answer.
    function fields(form, submitter) {
      const body = new URLSearchParams();
      for (const [name, value] of new FormData(form)) {
        if (typeof value === "string") body.append(name, value);
      }
      if (submitter && submitter.name && form.contains(submitter)) body.append(submitter.name, submitter.value);
      return body;
    }

    async function submit(form, submitter) {
      if (sending || !form || !main.contains(form)) return;
      const action = new URL(form.getAttribute("action") || location.href, location.href);
      if (action.origin !== location.origin) return;
      const body = fields(form, submitter);
      sending = true;
      main.setAttribute("aria-busy", "true");
      const buttons = Array.from(form.querySelectorAll("button"));
      const before = buttons.map((b) => b.disabled);
      for (const b of buttons) b.disabled = true;
      let r = null;
      try {
        r = await fetch(action.href, {method: "POST", body, credentials: "same-origin", cache: "no-store", headers: {"Accept": "text/html"}});
      } catch (_) { r = null; }
      const shown = await show(r);
      sending = false;
      if (!shown) {
        main.removeAttribute("aria-busy");
        buttons.forEach((b, i) => { b.disabled = before[i]; });
        news("Das hat nicht geklappt. Prüfe die Verbindung und versuch es nochmals.");
      }
      schedule();
    }

    // show applies a server answer. It returns false when nothing changed
    // and the child should try again.
    async function show(r) {
      if (!r) return false;
      const type = r.headers.get("Content-Type") || "";
      const decision = util.afterFetch({status: r.status, redirected: r.redirected, url: r.url, page: location.href,
        html: type.startsWith("text/html")});
      switch (decision.action) {
        case "home":
          home();
          return true;
        case "navigate":
          location.assign(decision.to);
          return true;
        case "swap":
          break;
        default:
          return false;
      }
      let text = "";
      try { text = await r.text(); } catch (_) { return false; }
      const doc = new DOMParser().parseFromString(text, "text/html");
      const next = doc.getElementById("yp-play");
      // Only the same page is shown in place.
      if (!next || next.dataset.state !== main.dataset.state) return false;
      swap(doc, next);
      return true;
    }

    // --- Swap: keep what the child was doing where the new page allows it.
    // A control is the same one on the new page only in the same form: same
    // action and same kind of action (accepting and guessing post to the
    // same path), same name and, for a choice, same value.
    function formKey(form) {
      if (!form) return "";
      const kind = form.querySelector('input[type=hidden][name="kind"]');
      return (form.getAttribute("action") || "") + "|" + (kind ? kind.value : "");
    }
    function controlKey(el) {
      return formKey(el.form) + "|" + el.name + "|" + (el.type === "radio" || el.type === "checkbox" ? el.value : "");
    }
    function focusKey(el) {
      if (!el || el === document.body || !main.contains(el)) return null;
      if (el.id) return {id: el.id};
      if (el.dataset && el.dataset.square) return {square: el.dataset.square};
      if (el.name && el.form) return {control: controlKey(el)};
      if (el.tagName === "SUMMARY") return {summary: el.textContent};
      return {inside: true};
    }
    function findFocus(key) {
      if (!key) return null;
      if (key.id) return document.getElementById(key.id);
      if (key.square) return main.querySelector('[data-square="' + key.square.replace(/[^a-h1-8]/g, "") + '"]');
      if (key.control) return Array.from(main.querySelectorAll("input,button,select,textarea")).find((c) => c.name && c.form && controlKey(c) === key.control) || null;
      if (key.summary) return Array.from(main.querySelectorAll("summary")).find((s) => s.textContent === key.summary) || null;
      return null;
    }

    function swap(doc, next) {
      const focus = focusKey(document.activeElement);
      const open = new Set(Array.from(main.querySelectorAll("details[open] > summary")).map((s) => s.textContent));
      const kept = [];
      for (const c of main.querySelectorAll("input,select,textarea")) {
        if (c.type === "hidden" || !touched.has(c)) continue;
        kept.push({key: controlKey(c), checked: c.checked, value: c.value, type: c.type});
      }
      if (cleanup) { try { cleanup(); } catch (_) { /* a page script must not stop the swap */ } }
      cleanup = null;
      const fresh = document.importNode(next, true);
      main.replaceWith(fresh);
      main = fresh;
      if (doc.title) document.title = doc.title;
      for (const s of main.querySelectorAll("details > summary")) {
        if (open.has(s.textContent)) s.parentElement.open = true;
      }
      touched = new Set();
      for (const k of kept) {
        for (const c of main.querySelectorAll("input,select,textarea")) {
          if (c.type === "hidden" || !c.name || controlKey(c) !== k.key) continue;
          if (k.type === "radio" || k.type === "checkbox") c.checked = k.checked;
          else c.value = k.value;
          touched.add(c);
        }
      }
      init();
      if (focus) {
        let target = findFocus(focus);
        if (!target || target.disabled) target = document.getElementById("yp-status");
        if (target) {
          if (target.id === "yp-status") target.setAttribute("tabindex", "-1");
          target.focus({preventScroll: true});
        }
      }
      const alert = main.querySelector(".yp-alert");
      const last = main.querySelector(".yp-last-move");
      const status = document.getElementById("yp-status");
      news(alert ? alert.textContent : [last && last.textContent, status && status.textContent].filter(Boolean).join(". "));
    }

    function init() {
      main.removeAttribute("aria-busy");
      if (clockTimer) clearInterval(clockTimer);
      clockTimer = null;
      started = performance.now();
      flagged = false;
      if (main.querySelector('[data-running="true"]')) clockTimer = setInterval(tick, 250);
      try {
        const done = setup(main, api);
        if (typeof done === "function") cleanup = done;
      } catch (_) { /* the page still works through its forms */ }
      schedule();
    }

    const api = {submit: (form, submitter) => submit(form, submitter), busy: () => sending};

    document.addEventListener("click", (event) => {
      const b = event.target.closest && event.target.closest("button[type=submit],button:not([type])");
      lastSubmitter = b && b.form ? b : null;
    }, true);
    document.addEventListener("change", (event) => {
      if (main.contains(event.target)) touched.add(event.target);
    }, true);
    document.addEventListener("input", (event) => {
      if (main.contains(event.target)) touched.add(event.target);
    }, true);
    document.addEventListener("submit", (event) => {
      const form = event.target;
      if (!(form instanceof HTMLFormElement) || !main.contains(form) || (form.method || "").toLowerCase() !== "post") return;
      event.preventDefault();
      const submitter = event.submitter || (lastSubmitter && lastSubmitter.form === form ? lastSubmitter : null);
      submit(form, submitter);
    });
    document.addEventListener("visibilitychange", () => { if (document.visibilityState === "visible") poll(); });
    init();
  }

  root.YapunoLive = {start};
})(typeof globalThis !== "undefined" ? globalThis : this);
