# ADR-DRAFT: Voice calls from every chat and during live games

- **Status:** Accepted by the maintainer and product owner on 2026-12-01 (see [approval record](APPROVALS.md)); not independently reviewed
- **Implementation:** On a branch (pending review): guardian switch and quiet times, and calls from every chat (two children, a child and its own guardian, guardians of connected families) through a TURN relay, on one switchboard; see [calls preview](../planning/calls-preview.md). Calls during live games, the push notice, the call log and call reports are not implemented. The game pages already update in place ([updates without reloading](../planning/chess-preview.md#updates-without-reloading)).
- **Date:** 2026-12-01
- **Deciders:** maintainers; child-safety, privacy, security and accessibility review required before any implementation reaches a child

## Context and problem statement
The product owner asked that people who may write to each other in Yapuno can also **talk to each other, as in a phone call**, not by voice messages. Product owner decisions of 2026-12-01:

- A call can be started **from every chat**: between two children with an approved contact, between a child and its own guardian, and between guardians of connected families ([guardian chat](draft-guardian-chat.md)).
- A call can also be started **during a running live game** (chess, four in a row) on the game page, between two children and in family games between a child and its own guardian.
- Calls between children are controlled by their guardians with a switch per child that is **on by default (opt-out)**, like the games.
- Guardians set **quiet times** per child in which the child cannot be called by other children; the default is **20:00 to 07:00**.
- This draft comes first; nothing is implemented before review.

What exists today and matters here:

- Three kinds of chat, each with its own predicate: `authz.CanSendMessage` (two children), `authz.CanUseFamilyChat` (child and own guardian), `authz.CanUseParentsChat` (guardians of connected families). The chat pages send and receive without reloading.
- Games use authenticated HTTP with polling, no WebSocket; the realtime transport of the product is undecided. Game pages now update in place, so a call on them survives moves.
- A child can block another child and report a single stored chat message to its own guardians ([report and block](draft-report-and-block.md)). There is **no block or report in the family chat**, and **a block between children does not silence the adults**; consent and block between adults are still open.
- Push notices are content-free, for children's devices only; guardians receive no pushes yet ([Web Push](draft-web-push.md)).

Voice is different from everything before it: it is free, spoken content in real time that the server does not store and cannot show to anybody afterwards.

## Decision drivers
- Deny by default at every step (invariants 1 and 2): requesting, accepting, signalling, relay credentials and continuing a call are authorized from current state, with the same predicate as the chat or game the call belongs to.
- A call never opens a channel the chat, a block or a guardian decision would not allow (invariant 3), and ends when any of them changes.
- Privacy by default (invariant 5): no recording, no transcript, no guardian listening, minimal metadata; nobody's network address reaches the other side.
- No unsupported claims (invariant 7): no claim of end-to-end encryption, no claim that a call can be judged afterwards.
- Do not invent crypto (invariant 9): the browser's WebRTC stack (DTLS-SRTP) and a standard TURN relay as they are.
- Mobile First Experience (invariant 6): one-handed controls, visible microphone state, screen readers, poor networks, iPhone and Android browsers.
- Standard library first in Go; a new infrastructure component needs this ADR.

## Considered options

### Scope
1. **From every chat and during live games** (product owner decision). Calls follow exactly the existing chat relationships; nothing new becomes reachable.
2. Only during a running live game between two children (the first version of this draft). Bounded by a game both started and needs no ringing; the product owner found it too narrow.
3. Calls between any two people of the product. Rejected: it would create reachability that the guardians never approved.

### Guardian control
1. **Calls between two children: opt-out per child (product owner decision).** Allowed until one of the child's guardians switches it off; both children must be allowed. One switch covers calls from the chat and from games.
2. Opt-in per child. **Strongest argument for it:** voice is the first feature whose content cannot be shown afterwards, and with calls from every chat it is no longer bounded by a game. A guardian who approved a chat contact decided on written messages that a child can report; with opt-out, a child of a family that never opened the settings can be called by an approved contact at any time the rules allow. Bullying in a call leaves nothing to report but the child's memory. **Why opt-out was chosen anyway:** the contact is approved by both families, every call needs the called child to accept it, a child can end and block at once, and opt-in left game features unused unless both families found a setting. The accepted cost is recorded under *Consequences*.
3. **Calls between a child and its own guardian** (proposed): always possible while the family chat is; the children's switch does not apply. A guardian is responsible for the child anyway, and a call home is the case that most needs to work. The alternative, applying the switch here too, would let a guardian switch off calls from the other guardian, which is a family-law question this product cannot decide.
4. **Calls between guardians of connected families** (proposed): possible while their chat is, without a switch. They are adults; the gap that adults cannot block each other in chat applies to calls as well and is listed as open.

### Quiet times
1. **One daily quiet time per child, set by its guardians, default 20:00 to 07:00, for calls with other children** (product owner decision on the window and the default; the rest is proposed). Simple to understand and to show; applies without any guardian action.
2. Different times per weekday (school days, weekends, holidays). More precise; more settings and more to explain. Left for later; the data shape below allows it.
3. No quiet time unless a guardian sets one. Rejected: with opt-out, a child of a family that never opened the settings could be called at night.

1. **The call request is shown on the open chat or game page; a child whose device has push on also gets a content-free notice** (proposed). The request waits a short time (placeholder: 45 seconds) and then ends as missed. Guardians have no push yet and are reached only with the page open.
2. Ringing on the lock screen like a phone. Needs a native app with CallKit (iOS) or ConnectionService (Android) and its own ADR. Not possible in a browser.
3. No notice at all outside the page. Simplest, but a call from a chat would then reach almost nobody.

### Media path
1. **Browser WebRTC, audio only, relayed through a TURN server only (`iceTransportPolicy: "relay"`)** (proposed). Each browser sees only the relay's address, never the other side's. Some networks (carrier-grade NAT, strict firewalls) need a relay anyway.
2. WebRTC with direct connections where possible. Lower latency and no relay traffic; **each browser learns the other side's public IP address**, which reveals an approximate location and the provider. Rejected for calls with children.
3. A media server (SFU) in the Go process. Could enforce audio-only and end a call instantly; a large dependency (for example Pion) and media handling inside the monolith. Not needed for two participants.

### Relay
1. **An external TURN server (RFC 8656) with time-limited credentials derived by HMAC from a shared secret** (proposed; coturn's `use-auth-secret` mode is the reference). The Go server issues a credential only after authorization; the relay checks it without calling back. Credentials need only `crypto/hmac` from the standard library.
2. A TURN server embedded in the Go process (Pion TURN). One binary and allocations the server can end at once; a dependency and public UDP ports handled by the application process.
3. A hosted TURN service. Little operations work; a third party sees addresses and call timing. Rejected without a separate privacy review.

### Signalling
1. **Authenticated HTTP endpoints, polled like the chat and game state, with complete (non-trickle) ICE gathering** (proposed). With relay-only gathering, the offer and the answer each fit into one request, so two round trips set up a call. No realtime transport is decided here.
2. WebSocket or Server-Sent Events. Faster setup; would decide the realtime transport of the product in a feature slice.

### Keeping the call alive on the page
1. **A call lives on the page where it was started, which must not reload** (proposed). The chat pages already work without reloads; the game pages now do too. Leaving the page (for example from the chat to a game) ends the call, and the page says so before the child leaves.
2. A persistent shell that keeps the call while the child moves between chat and game. Better experience; a larger change of the page structure. Left for later.

## Proposed decision outcome
Chosen options (if approved): **calls from every chat and in live games; opt-out per child for calls between children with a daily quiet time, default 20:00 to 07:00; no switch and no quiet time for calls with the own guardian or between guardians; in-page ringing plus a content-free push for children; audio only through a TURN relay with short-lived credentials; signalling over authenticated polling; the call ends when its page is left.**

### Who may call whom
- A call belongs to exactly one existing relationship and is authorized with that relationship's predicate, extended by a call predicate:
  - two children: `authz.CanCall` requires everything `authz.CanSendMessage` requires (both profiles, approved devices, active and mutually approved contact, no block) **and** calls not switched off for either child;
  - a child and its own guardian: `authz.CanUseFamilyChat`;
  - guardians of connected families: `authz.CanUseParentsChat`.
- A call started on a game page additionally requires the game predicate (`authz.CanPlayGame` or `authz.CanPlayFamilyGame`) and a running live game; it ends with the game.
- `authz.CanCall` also requires that **neither child is in its quiet time** at the server's current time (see *Quiet times* below).
- The children's switch is stored like the game switches (only "off" decisions) and changed by a guardian whose current grant includes contact approval. Switching it off ends running calls of that child with other children at the next poll.
- Every signalling request, credential request and state poll checks the predicate again. Unknown or foreign conversations get the same "not allowed" answer.

### A call
- **The called side always decides.** The caller taps "Anrufen"; the other side sees "Mia ruft an" with "Annehmen" and "Ablehnen" on the open chat or game page. A child with push on also gets the fixed notice "Du wirst angerufen." without a name; a tap opens the app, where the request is shown if it is still open.
- The browser asks for the microphone only after the tap. The page always shows whether the own microphone is on and whether the other side is connected, and offers "Stumm" and "Auflegen" as 44 px targets.
- A call ends when either side hangs up or leaves the page, when the relationship's predicate stops holding, when its game ends, and at the latest after a fixed maximum (placeholder: 60 minutes).
- At most one call per person at a time. At most 5 call requests per pair and hour (placeholder), so that repeated calling cannot be used to pester. A declined or missed request tells the caller only "Gerade nicht erreichbar".
- The server keeps only the current call state in memory. A separate, content-free call log records pair, start and end (server times) so that a report can refer to a call; it is deleted after 30 days and with the relationship or profile. Whether the chat shows a line such as "Anruf, 12 Min." is left open.

### Quiet times
- Each child has one daily window without calls from other children. **Default 20:00 to 07:00**; it applies to every child until a guardian changes it. A window may cross midnight. Only windows that differ from the default are stored, per child (tenant and child id, start and end as minutes of the day), and are deleted with the profile.
- A guardian whose current grant includes contact approval may change the window or switch the quiet time off for that child ("Keine Ruhezeit"); any such guardian may change it, the most recent decision applies, as with the game switches. The child sees its quiet time but cannot change it.
- A call between two children needs **both** children outside their quiet times. During a quiet time the call button is not offered on either side; a request sent anyway is refused like any other request that is not allowed, and no push notice is sent.
- A running call ends when the quiet time of either child begins. Both sides see "In 5 Minuten beginnt die Ruhezeit. Dann endet der Anruf." five minutes before (placeholder).
- Calls between a child and its own guardians are not affected (proposed): the guardians set the quiet time and decide themselves whether to call. Calls between guardians are not affected.
- **Time zone:** there is no per-family time zone yet. Until one exists, quiet times are evaluated in one server-wide IANA time zone (`YAPUNO_TIME_ZONE`, default `Europe/Zurich`), with daylight saving time from the standard library's time zone database, embedded with `time/tzdata` so that the server does not depend on the host's files. A family abroad therefore sees quiet times in Swiss time; the guardian page says which time zone applies.
- Quiet times follow the local wall clock. On the day daylight saving time begins, a window boundary in the skipped hour takes effect at the first valid minute after it; on the day it ends, the clock passes the repeated hour twice, so a boundary in that hour is crossed twice (a window starting at 02:30 is on, off for up to an hour, then on again). Tests cover both days. The default window has no boundary in those hours.
- The server's clock decides; a device's clock is never used.

### Signalling
- `POST` endpoints for request, accept, decline, offer, answer and hang-up next to the chat and the game; the state responses of chat and game gain a call field. All take the CSRF token and the authenticated session like the existing actions.
- Session descriptions are accepted only up to a fixed size (placeholder: 16 KiB), are kept in memory only until the other side fetched them, and are never logged.
- **The server refuses any session description other than exactly one audio section**: no video, no data channel, so no free-text path beside the chat. The honest client also ignores any non-audio track. This cannot stop two deliberately modified clients that cooperate; that residual risk is accepted, as is the fact that speech is free content anyway.
- No identifiers of people or devices appear in session descriptions or the call field; the page knows "you" and the other side's display name, as in the chat.

### Relay
- The server hands out a TURN credential only to a participant for whom the call's predicate holds, for one call. The username carries the expiry and a random call id, never a person, family or device id. Lifetime is short (placeholder: 10 minutes), renewed by an authorized request while the call continues.
- Only relay candidates are used. The relay refuses private, loopback and link-local peer addresses, so it cannot be used to reach internal networks; whether it can further be limited to peers that are its own allocations must be checked for the chosen relay.
- The relay must not keep a log of client addresses beyond what operation requires; the retention of relay logs is decided with issue #7.
- **Ending a call is enforced by the clients and by credential expiry, not instantly by the relay.** When a block or a guardian switch takes effect, both honest clients learn it at the next poll (about a second) and close the connection. A modified client could keep an allocation until its credential expires and its allocation lifetime runs out; whether coturn refuses allocation refreshes with an expired time-limited credential must be verified before implementation. If immediate termination is required, option 2 of *Relay* or the relay's admin interface is the fallback.

### Encryption and claims
- Media is encrypted by WebRTC (DTLS-SRTP) between the two browsers; the relay forwards encrypted packets. **This is not called end-to-end encryption:** the server relays the session descriptions that carry the DTLS fingerprints and could substitute them. The UI says nothing about encryption.
- Nothing is recorded, transcribed or analysed. Guardians cannot listen to their child's calls with others. No feature may add this without a new ADR.

### Report and block
- During and after a call between two children, the page offers "Blockieren" (the existing block, which ends the call at once) and "Anruf melden".
- A call report is a new, **content-free** report kind for the reporting child's own guardians: the other child's display name as known then, where the call was started (chat or game), its start time and duration. It follows the existing report rules (own guardians only, e-mail notice without content at most once per hour, reminders, "Erledigt", 30-day deletion).
- The child is told before sending that the guardians will see who, when and how long, and that **nobody can hear what was said**. The guardians' view says the same.
- Calls with the own guardian and between guardians have no report or block, like their chats; see *Not decided here*.

### Pages (Mobile First Experience)
- Chat header: a call button beside "Spielen" where the predicate allows a call; a call bar that does not cover the compose field or the board at 320 px width, with text states, not only icons; state changes are announced to screen readers.
- Leaving a page with a running call asks first ("Wenn du die Seite verlässt, endet der Anruf.").
- `getUserMedia` is called with echo cancellation and noise suppression. Audio output on iPhone (receiver or loudspeaker) and behaviour with headsets are unverified.
- A `Permissions-Policy` header allows the microphone (`microphone=(self)`) only on chat and game pages and denies it (`microphone=()`) on every other page.
- The content security policy does not reliably restrict WebRTC in current browsers; the boundary is the server's refusal of signalling and credentials, not the policy.

### Guardian page
- The switch "Telefonieren mit anderen Kindern" sits beside the game switches with one sentence: whom the child can call, that the child decides about every call, that nothing is recorded and guardians cannot listen, and that calls with the own parents are not affected.
- Below it, "Ruhezeit: keine Anrufe von anderen Kindern" with two time fields (start, end; 24-hour format, steps of 15 minutes), preset to 20:00 and 07:00, and a choice "Keine Ruhezeit". The page states the time zone. The fields are native time inputs with labels, usable by touch, keyboard and screen readers, and accept typed times where a browser shows no picker.

### Configuration
- `YAPUNO_TIME_ZONE` (IANA name, default `Europe/Zurich`; an unknown name prevents start).
- `YAPUNO_TURN_URLS` (the relay's `turns:`/`turn:` URLs), `YAPUNO_TURN_SECRET_FILE` (private file with the shared secret, refused at start if readable by others, a symbolic link or empty). Without both, calls are off for everyone and no call controls are shown.

## Not decided here
- Quiet times per weekday, school times and holidays; a per-family time zone.
- **Operation of the relay:** it runs at turn.yapuno.app, a CNAME of the application server (product owner decisions of 2026-12-01; the apex yapuno.app cannot hold a CNAME and stays free). Ports, TLS for `turns:`, log retention and monitoring are set in the infrastructure repository and still need a privacy review.
- **Block and report between adults** and in the family chat; today an adult cannot stop calls from another adult of a connected family other than by asking a guardian to end the children's contact.
- Push for guardians, so that guardians can be reached when the page is closed.
- A shell that keeps a call while moving between chat and game, and a content-free call line in the chat.
- Video, group calls, and calls with adults of other families.
- A daily limit on calling time, together with the playtime quota of issue #19.

### Consequences
- Positive: everyone who may write to each other can talk without a native app or phone numbers; no new reachability; every call needs the called side to accept; nobody learns the other's network address; nothing is recorded; every step uses the existing predicates; no new Go dependency.
- Negative / accepted trade-offs:
  - **A call leaves no evidence.** A report can say that a call happened, not what was said. Bullying or pressure in a call can be reported only as the child's account. This is the main cost of the feature and it is accepted with opt-out by the product owner.
  - **Opt-out with calls from every chat:** children of families who never looked at the settings can be called by approved contacts outside the default quiet time (07:00 to 20:00). Guardians learn of it from the family page or from their child.
  - The default quiet time is the same every day and is evaluated in Swiss time until a per-family time zone exists; school hours are not covered.
  - **Adults cannot block each other.** A guardian who no longer wants calls from the other family has no direct means.
  - Reachability in the browser is limited: no lock-screen ringing, guardians only with the page open, children only with push on (best effort).
  - A new public infrastructure component (the relay) with its own attack surface, updates and logs; all media passes through it, roughly 100 to 200 kbit/s per call (estimate, not measured).
  - Termination against modified clients depends on credential expiry unless the relay can end allocations.
  - On iPhone, a call is expected to end when the screen locks or the app is switched (unverified).
- Open questions and review gates:
  - Threat model and child-safety review of voice, including grooming within approved contacts, bullying and calls at night, before any child uses it.
  - Privacy review of relay logs and the call log (#7).
  - Real-device evidence on a recent iPhone (Safari and Home Screen app) and Android phones (Chrome): microphone permission, echo, audio route, locked screen, app switch, poor networks, headsets, VoiceOver and TalkBack.
  - Verification of credential expiry behaviour in the chosen relay.
  - Whether 20:00 to 07:00 fits as default for all ages from about 5 to 16, or should depend on age.
  - Whether the placeholders (45-second ringing, 60 minutes, 5 requests per hour, 10-minute credentials, 16 KiB, 30-day call log) fit.

## Links
- Issues [#19](https://github.com/pblumer/yapuno/issues/19), [#12](https://github.com/pblumer/yapuno/issues/12), [#3](https://github.com/pblumer/yapuno/issues/3), [#4](https://github.com/pblumer/yapuno/issues/4), [#5](https://github.com/pblumer/yapuno/issues/5), [#7](https://github.com/pblumer/yapuno/issues/7)
- [Guardian chat ADR draft](draft-guardian-chat.md), [message storage ADR draft](draft-message-storage.md), [chess ADR draft](draft-yapuno-play-chess.md), [four in a row ADR draft](draft-yapuno-play-fours.md), [report and block ADR draft](draft-report-and-block.md), [Web Push ADR draft](draft-web-push.md), [content safety ADR draft](draft-content-safety-privacy.md), [Mobile First Experience ADR draft](draft-mobile-first-experience.md)
- RFC 8656 (TURN), RFC 8827 (WebRTC security architecture)
