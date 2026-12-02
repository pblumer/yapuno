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

  // Why the microphone could not be used, by the name of the browser's
  // error. The name is kept in brackets for the trial; anything that is not
  // a plain identifier is dropped.
  function micNotice(name) {
    const n = typeof name === "string" && /^[A-Za-z]{1,40}$/.test(name) ? name : "";
    let text;
    switch (n) {
      case "NotAllowedError":
      case "SecurityError":
        text = "Das Mikrofon ist für diese Seite nicht erlaubt. Erlaube es in den Einstellungen des Browsers oder des Telefons und versuch es nochmals.";
        break;
      case "NotFoundError":
      case "OverconstrainedError":
        text = "Kein Mikrofon gefunden.";
        break;
      case "NotSupportedError":
        text = "Dieser Browser kann das Mikrofon hier nicht verwenden. Öffne Yapuno in Safari oder Chrome und versuch es nochmals.";
        break;
      case "NotReadableError":
        text = "Das Mikrofon wird gerade von einer anderen App benutzt. Beende sie und versuch es nochmals.";
        break;
      default:
        text = "Das Mikrofon konnte nicht gestartet werden.";
    }
    return n ? text + " (" + n + ")" : text;
  }

  // Why a call request did not go through, by HTTP status (0 = no answer).
  function requestNotice(status, peer) {
    const name = typeof peer === "string" && peer !== "" ? peer : "Dein Kontakt";
    switch (status) {
      case 200:
        return "";
      case 409:
        return name + " ist gerade nicht erreichbar. Versuch es später nochmals.";
      case 429:
        return "Ihr habt euch in der letzten Stunde schon oft angerufen. Versuch es später nochmals.";
      case 401:
      case 403:
        return "Anrufen ist gerade nicht möglich.";
      case 0:
        return "Keine Verbindung. Prüfe das Internet und versuch es nochmals.";
    }
    return "Das hat nicht geklappt. Versuch es nochmals.";
  }

  // The notice to show now: until it expires, and never over a call.
  function shownNotice(notice, now, live) {
    if (!notice || live || typeof notice.text !== "string" || !(now <= notice.until)) return "";
    return notice.text;
  }

  const api = {callScreen, durationText, backoff, micNotice, requestNotice, shownNotice};
  root.YapunoCallUtils = api;
  if (typeof module === "object" && module.exports) module.exports = api;
})(typeof globalThis !== "undefined" ? globalThis : this);
