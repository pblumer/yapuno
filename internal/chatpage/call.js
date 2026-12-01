"use strict";

// Voice calls on the chat page. The server decides every step: who may call,
// who answers, which session descriptions are accepted (one audio section,
// relay candidates only). This script asks for the microphone only after a
// tap, sends audio only through the relay the server names
// (iceTransportPolicy "relay"), and shows what the server says. Nothing is
// recorded. Needs YapunoCallUtils (call-utils.js).
(() => {
  const util = globalThis.YapunoCallUtils;
  const root = document.getElementById("yp-chat");
  const bar = document.getElementById("yp-callbar");
  const startButton = document.getElementById("yp-call");
  if (!util || !root || !bar || !startButton || !root.dataset.call) return;
  if (!navigator.mediaDevices || typeof RTCPeerConnection !== "function") return;
  const statusLine = document.getElementById("yp-call-status");
  const audio = document.getElementById("yp-call-audio");
  const buttons = {
    accept: document.getElementById("yp-call-accept"),
    decline: document.getElementById("yp-call-decline"),
    mute: document.getElementById("yp-call-mute"),
    hangup: document.getElementById("yp-call-hangup"),
  };
  const path = root.dataset.call;
  const peer = root.dataset.peer || "";
  const csrf = root.dataset.csrf || "";

  let view = null;
  let mic = null;
  let pc = null;
  let offered = false;
  let answered = false;
  let remoteSet = false;
  let busy = false;
  let failures = 0;
  let timer = null;
  let shownEnd = "";
  let media = "";
  // failedCall is the id of a call whose sound connection failed here; its
  // end is explained as such.
  let failedCall = "";
  // notice explains why a tap did nothing (microphone, refused request). It
  // stays for a while: the next poll must not wipe it out.
  let notice = null;
  const NOTICE_MS = 8000;
  function say(text) {
    notice = text ? {text, until: Date.now() + NOTICE_MS} : null;
    render();
    if (text) setTimeout(render, NOTICE_MS + 50);
  }

  function stopMedia() {
    if (pc) { try { pc.close(); } catch (_) { /* already closed */ } }
    pc = null;
    if (mic) for (const t of mic.getTracks()) t.stop();
    mic = null;
    offered = answered = remoteSet = false;
    media = "";
    if (audio) audio.srcObject = null;
    buttons.mute.setAttribute("aria-pressed", "false");
  }

  function render() {
    const screen = util.callScreen(view, peer, media);
    if (view && view.call && view.call.id === failedCall && !screen.live) {
      screen.text = "Die Verbindung hat nicht geklappt. Versuch es nochmals.";
    }
    startButton.hidden = !screen.callable;
    for (const [name, b] of Object.entries(buttons)) b.hidden = !screen.buttons.includes(name);
    const text = screen.text || util.shownNotice(notice, Date.now(), screen.live);
    if (statusLine.textContent !== text) statusLine.textContent = text;
    bar.hidden = text === "";
    if (!screen.live && (pc || mic)) stopMedia();
  }

  async function microphone() {
    if (mic) return true;
    try {
      mic = await navigator.mediaDevices.getUserMedia({audio: {echoCancellation: true, noiseSuppression: true}, video: false});
      return true;
    } catch (err) {
      say(util.micNotice(err && err.name));
      return false;
    }
  }

  function connection(relay) {
    if (pc) return pc;
    if (!relay || !Array.isArray(relay.urls)) return null;
    pc = new RTCPeerConnection({
      iceServers: [{urls: relay.urls, username: relay.username, credential: relay.credential}],
      iceTransportPolicy: "relay",
    });
    for (const track of mic.getTracks()) pc.addTrack(track, mic);
    const conn = pc;
    conn.onconnectionstatechange = () => {
      if (conn !== pc) return;
      const s = conn.connectionState;
      if (s === "connected") media = "connected";
      else if (s === "failed") {
        // No sound can flow: say so, and end the call for both.
        media = "failed";
        giveUp();
        return;
      }
      render();
    };
    pc.ontrack = (event) => {
      if (event.track.kind !== "audio") return;
      audio.srcObject = event.streams[0] || new MediaStream([event.track]);
      const played = audio.play();
      if (played && typeof played.catch === "function") played.catch(() => {});
    };
    return pc;
  }

  // Complete (non-trickle) gathering: the description carries all relay
  // candidates, so one request per side sets the call up.
  function gathered(conn) {
    if (conn.iceGatheringState === "complete") return Promise.resolve();
    return new Promise((resolve) => {
      const done = () => { conn.removeEventListener("icegatheringstatechange", check); resolve(); };
      const check = () => { if (conn.iceGatheringState === "complete") done(); };
      conn.addEventListener("icegatheringstatechange", check);
      setTimeout(done, 6000);
    });
  }

  async function send(kind, extra) {
    const body = Object.assign({action: kind, call: view && view.call ? view.call.id : ""}, extra || {});
    let r;
    try {
      r = await fetch(path, {method: "POST", credentials: "same-origin", cache: "no-store",
        headers: {"Content-Type": "application/json", "Accept": "application/json", "X-CSRF-Token": csrf},
        body: JSON.stringify(body)});
    } catch (_) {
      if (kind === "request" || kind === "accept") say(util.requestNotice(0, peer));
      return 0;
    }
    if (r.status === 200) {
      const data = await r.json().catch(() => null);
      if (data) take(data);
      return 200;
    }
    if (r.status === 403 || r.status === 401) { view = null; stopMedia(); }
    if (kind === "request" || kind === "accept") say(util.requestNotice(r.status, peer));
    else render();
    return r.status;
  }

  // giveUp ends a call this device cannot connect (no relay reachable, or a
  // description the server refused) and says so.
  async function giveUp() {
    failedCall = view && view.call ? view.call.id : "";
    await send("hangup");
    stopMedia();
    render();
  }

  async function step(relay) {
    const c = view && view.call;
    if (!c || c.elsewhere || busy) return;
    busy = true;
    try {
      if (c.state === "accepted" && c.mine && !offered && mic) {
        const conn = connection(relay);
        if (conn) {
          offered = true;
          await conn.setLocalDescription(await conn.createOffer());
          await gathered(conn);
          const status = await send("offer", {sdp: conn.localDescription.sdp});
          if (status === 400) await giveUp();
          else if (status !== 200) offered = false;
        }
      } else if (c.state === "accepted" && !c.mine && c.offer && !answered && mic) {
        const conn = connection(relay);
        if (conn) {
          answered = true;
          await conn.setRemoteDescription({type: "offer", sdp: c.offer});
          await conn.setLocalDescription(await conn.createAnswer());
          await gathered(conn);
          const status = await send("answer", {sdp: conn.localDescription.sdp});
          if (status === 400) await giveUp();
          else if (status !== 200) answered = false;
        }
      } else if (c.state === "active" && c.mine && c.answer && pc && !remoteSet) {
        remoteSet = true;
        await pc.setRemoteDescription({type: "answer", sdp: c.answer});
      }
    } catch (_) {
      // A browser that cannot set the call up hangs up, so the other side
      // is not left waiting.
      await giveUp();
    } finally {
      busy = false;
    }
  }

  function take(data) {
    view = data;
    render();
    const c = view.call;
    if (c && c.state === "ended" && shownEnd !== c.id) {
      shownEnd = c.id;
      stopMedia();
    }
    if (c && c.state === "ringing" && !c.mine && navigator.vibrate) navigator.vibrate([200, 100, 200]);
    step(data.relay);
  }

  async function poll() {
    if (timer) { clearTimeout(timer); timer = null; }
    if (document.visibilityState === "visible" || (view && view.call && view.call.state !== "ended")) {
      let r = null;
      try {
        r = await fetch(path, {credentials: "same-origin", cache: "no-store", headers: {"Accept": "application/json"}});
      } catch (_) { r = null; }
      if (r && r.status === 200) {
        failures = 0;
        const data = await r.json().catch(() => null);
        if (data) take(data);
      } else if (r && (r.status === 403 || r.status === 401)) {
        view = null;
        stopMedia();
        render();
        failures++;
      } else {
        failures++;
      }
    }
    const live = view && view.call && view.call.state !== "ended";
    timer = setTimeout(poll, util.backoff(live ? 1000 : 3000, failures));
  }

  startButton.addEventListener("click", async () => {
    startButton.disabled = true;
    say("");
    if (await microphone()) {
      if ((await send("request")) !== 200) stopMedia();
    }
    startButton.disabled = false;
    poll();
  });
  buttons.accept.addEventListener("click", async () => {
    buttons.accept.disabled = true;
    if (await microphone()) {
      if ((await send("accept")) !== 200) stopMedia();
    } else {
      await send("decline");
    }
    buttons.accept.disabled = false;
    poll();
  });
  buttons.decline.addEventListener("click", () => { send("decline"); });
  buttons.hangup.addEventListener("click", () => { send("hangup"); stopMedia(); });
  buttons.mute.addEventListener("click", () => {
    if (!mic) return;
    const muted = buttons.mute.getAttribute("aria-pressed") !== "true";
    for (const t of mic.getAudioTracks()) t.enabled = !muted;
    buttons.mute.setAttribute("aria-pressed", muted ? "true" : "false");
  });
  window.addEventListener("beforeunload", (event) => {
    if (view && view.call && view.call.state !== "ended" && !view.call.elsewhere) {
      event.preventDefault();
      event.returnValue = "";
    }
  });
  window.addEventListener("pagehide", () => {
    if (view && view.call && view.call.state !== "ended" && !view.call.elsewhere) {
      const body = JSON.stringify({action: "hangup", call: view.call.id});
      fetch(path, {method: "POST", credentials: "same-origin", keepalive: true,
        headers: {"Content-Type": "application/json", "X-CSRF-Token": csrf}, body}).catch(() => {});
    }
  });
  document.addEventListener("visibilitychange", () => { if (document.visibilityState === "visible") poll(); });
  poll();
})();
