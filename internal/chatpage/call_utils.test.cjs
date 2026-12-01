"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const {callScreen, durationText, backoff} = require("./call-utils.js");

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
