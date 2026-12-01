"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const {callScreen, durationText, backoff, micNotice, requestNotice, shownNotice} = require("./call-utils.js");

const peer = "Bea";

test("no call: only the call button, and only when the server allows a call", () => {
  assert.deepEqual(callScreen({can_call: true}, peer), {text: "", buttons: [], live: false, callable: true});
  assert.deepEqual(callScreen({can_call: false}, peer), {text: "", buttons: [], live: false, callable: false});
  assert.deepEqual(callScreen(null, peer), {text: "", buttons: [], live: false, callable: false});
});

test("ringing differs for caller and callee", () => {
  const out = callScreen({can_call: false, call: {id: "x", state: "ringing", mine: true}}, peer);
  assert.equal(out.text, "Du rufst Bea an …");
  assert.deepEqual(out.buttons, ["hangup"]);
  assert.equal(out.live, true);
  const inc = callScreen({call: {id: "x", state: "ringing", mine: false}}, peer);
  assert.equal(inc.text, "Bea ruft an.");
  assert.deepEqual(inc.buttons, ["accept", "decline"]);
});

test("talking is shown only once sound can flow", () => {
  const waiting = callScreen({call: {state: "active", seconds: 3}}, peer, "connecting");
  assert.equal(waiting.text, "Verbindung wird aufgebaut …");
  assert.deepEqual(waiting.buttons, ["hangup"]);
  assert.equal(callScreen({call: {state: "active"}}, peer, "").text, "Verbindung wird aufgebaut …");
  const failed = callScreen({call: {state: "active"}}, peer, "failed");
  assert.equal(failed.text, "Die Verbindung hat nicht geklappt. Versuch es nochmals.");
  assert.equal(failed.live, false);
});

test("connecting, talking with a clock, and the quiet-time warning", () => {
  assert.equal(callScreen({call: {state: "accepted", mine: true}}, peer).text, "Verbindung wird aufgebaut …");
  const talk = callScreen({call: {state: "active", mine: false, seconds: 75}}, peer, "connected");
  assert.equal(talk.text, "Im Gespräch mit Bea · 1:15");
  assert.deepEqual(talk.buttons, ["mute", "hangup"]);
  const quiet = callScreen({call: {state: "active", seconds: 5, quiet_soon: true}}, peer, "connected");
  assert.match(quiet.text, /In 5 Minuten beginnt die Ruhezeit\. Dann endet der Anruf\./);
});

test("a call on another device can only be ended here", () => {
  const out = callScreen({call: {state: "active", elsewhere: true}}, peer, "");
  assert.equal(out.text, "Der Anruf läuft auf einem anderen Gerät.");
  assert.deepEqual(out.buttons, ["hangup"]);
});

test("ended calls say why without telling a caller whether it was declined", () => {
  const ended = (reason, mine) => callScreen({call: {state: "ended", reason, mine}}, peer);
  assert.equal(ended("unavailable", true).text, "Bea ist gerade nicht erreichbar.");
  assert.equal(ended("unavailable", false).text, "Der Anruf ist beendet.");
  assert.equal(ended("hangup", true).text, "Der Anruf ist beendet.");
  assert.equal(ended("ended", true).text, "Der Anruf wurde beendet.");
  assert.equal(ended("limit", false).text, "Der Anruf hat 60 Minuten gedauert und wurde beendet.");
  assert.equal(ended("hangup", true).live, false);
  assert.deepEqual(ended("hangup", true).buttons, []);
});

test("unknown states and names are shown safely", () => {
  assert.equal(callScreen({call: {state: "weird"}}, peer).text, "");
  assert.equal(callScreen({call: {state: "ringing", mine: false}}, "").text, "Jemand ruft an.");
});

test("durations and polling back-off", () => {
  assert.equal(durationText(0), "0:00");
  assert.equal(durationText(3599), "59:59");
  assert.equal(durationText(-3), "0:00");
  assert.equal(durationText(NaN), "0:00");
  assert.equal(backoff(1000, 0), 1000);
  assert.equal(backoff(1000, 3), 8000);
  assert.equal(backoff(1000, 20), 30000);
});

test("a refused microphone says why, in words a child understands", () => {
  assert.match(micNotice("NotAllowedError"), /Mikrofon ist für diese Seite nicht erlaubt/);
  assert.match(micNotice("SecurityError"), /Mikrofon ist für diese Seite nicht erlaubt/);
  assert.match(micNotice("NotFoundError"), /Kein Mikrofon gefunden/);
  assert.match(micNotice("NotReadableError"), /anderen App/);
  assert.match(micNotice("NotSupportedError"), /Browser kann das Mikrofon hier nicht verwenden/);
  assert.match(micNotice("AbortError"), /Mikrofon konnte nicht gestartet werden/);
  assert.match(micNotice(undefined), /Mikrofon konnte nicht gestartet werden/);
  // The technical name is kept in brackets for the trial, never markup.
  assert.match(micNotice("NotAllowedError"), /\(NotAllowedError\)$/);
  assert.doesNotMatch(micNotice("<b>x</b>"), /</);
});

test("a refused call request explains itself; success needs no notice", () => {
  assert.equal(requestNotice(200, "Noel"), "");
  assert.equal(requestNotice(409, "Noel"), "Noel ist gerade nicht erreichbar. Versuch es später nochmals.");
  assert.match(requestNotice(429, "Noel"), /in der letzten Stunde schon oft/);
  assert.match(requestNotice(403, "Noel"), /Anrufen ist gerade nicht möglich/);
  assert.match(requestNotice(0, "Noel"), /Keine Verbindung/);
  assert.match(requestNotice(503, ""), /hat nicht geklappt/);
});

test("a notice stays until it expires or a call goes on", () => {
  const notice = {text: "Kein Mikrofon gefunden.", until: 10000};
  assert.equal(shownNotice(notice, 9000, false), "Kein Mikrofon gefunden.");
  assert.equal(shownNotice(notice, 10001, false), "");
  assert.equal(shownNotice(notice, 9000, true), "");
  assert.equal(shownNotice(null, 9000, false), "");
});
