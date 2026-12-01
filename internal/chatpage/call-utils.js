// Pure helpers for calls on the chat page. They hold no state and touch no
// DOM or media, so they can be tested outside a browser. The server decides
// every step of a call; these helpers only describe what it said.
(function (root) {
  "use strict";

  function durationText(seconds) {
    const s = Number.isFinite(seconds) && seconds > 0 ? Math.floor(seconds) : 0;
    return Math.floor(s / 60) + ":" + String(s % 60).padStart(2, "0");
  }

  function backoff(base, failures) {
    const b = Number.isFinite(base) && base > 0 ? base : 2000;
    const n = Number.isSafeInteger(failures) && failures > 0 ? failures : 0;
    return Math.min(b * Math.pow(2, n), 30000);
  }

  // What the call bar shows for a server view and the state of the sound
  // connection on this device ("connected", "failed" or anything else): a
  // sentence, the buttons in order, whether a call is going on, and whether
  // the call button is shown. Talking is shown only once sound can flow.
  function callScreen(view, peer, media) {
    const v = view && typeof view === "object" ? view : {};
    const name = typeof peer === "string" && peer !== "" ? peer : "";
    const out = {text: "", buttons: [], live: false, callable: v.can_call === true};
    const c = v.call && typeof v.call === "object" ? v.call : null;
    if (!c) return out;
    const mine = c.mine === true;
    const quiet = c.quiet_soon === true ? " In 5 Minuten beginnt die Ruhezeit. Dann endet der Anruf." : "";
    if (c.state !== "ended" && c.elsewhere === true) {
      return {text: "Der Anruf läuft auf einem anderen Gerät.", buttons: ["hangup"], live: true, callable: false};
    }
    switch (c.state) {
      case "ringing":
        out.live = true;
        if (mine) {
          out.text = "Du rufst " + (name || "jemanden") + " an …";
          out.buttons = ["hangup"];
        } else {
          out.text = (name || "Jemand") + " ruft an.";
          out.buttons = ["accept", "decline"];
        }
        break;
      case "accepted":
        out.live = true;
        out.text = "Verbindung wird aufgebaut …";
        out.buttons = ["hangup"];
        break;
      case "active":
        if (media === "failed") {
          out.text = "Die Verbindung hat nicht geklappt. Versuch es nochmals.";
          return out;
        }
        out.live = true;
        if (media !== "connected") {
          out.text = "Verbindung wird aufgebaut …";
          out.buttons = ["hangup"];
          break;
        }
        out.text = "Im Gespräch mit " + (name || "deinem Kontakt") + " · " + durationText(c.seconds);
        out.buttons = ["mute", "hangup"];
        break;
      case "ended":
        switch (c.reason) {
          case "unavailable":
            out.text = mine ? (name || "Dein Kontakt") + " ist gerade nicht erreichbar." : "Der Anruf ist beendet.";
            break;
          case "ended":
            out.text = "Der Anruf wurde beendet.";
            break;
          case "limit":
            out.text = "Der Anruf hat 60 Minuten gedauert und wurde beendet.";
            break;
          default:
            out.text = "Der Anruf ist beendet.";
        }
        return out;
      default:
        return out;
    }
    out.callable = false;
    out.text += quiet;
    return out;
  }

  const api = {callScreen, durationText, backoff};
  root.YapunoCallUtils = api;
  if (typeof module === "object" && module.exports) module.exports = api;
})(typeof globalThis !== "undefined" ? globalThis : this);
