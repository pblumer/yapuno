# ADR-DRAFT: Talking to each other during a live game

- **Status:** Proposed
- **Implementation:** Not started
- **Date:** 2026-12-01
- **Deciders:** maintainers; child-safety, privacy, security and accessibility review required before any implementation reaches a child

## Context and problem statement
Children play chess and four in a row live, with a clock, against an approved contact ([chess](draft-yapuno-play-chess.md), [four in a row](draft-yapuno-play-fours.md)). The product owner asked that two children can **talk to each other while they play**, as in a phone call, not by voice messages. Product owner decisions of 2026-12-01:

- Talking exists **only during a running live game**, not as general calling between contacts.
- Guardians control it per child with a switch that is **on by default (opt-out)**, like the games.
- This draft comes first; nothing is implemented before review.

What exists today and matters here:

- Games use authenticated HTTP with polling, no WebSocket; the realtime transport of the product is undecided.
- The game pages submit moves as forms and reload when the state changes (`internal/chesspage/chesspage.go`, `internal/chesspage/chess.js`, the shared script of four in a row). **A call lives in the script of an open page; every navigation or reload ends it.**
- Children have no free text in games. Reports cover exactly one stored chat message ([report and block](draft-report-and-block.md)); nothing in the product produces content that is not stored.
- Push notices are content-free and name a kind only ([Web Push](draft-web-push.md)).

Voice is different from everything before it: it is free, spoken content between two children, in real time, that the server does not store and cannot show to anybody afterwards.

## Decision drivers
- Deny by default at every step (invariants 1 and 2): starting, accepting, signalling, relay credentials and continuing a call are authorized from current contact, block, profile, device, game and guardian state.
- A call never opens a channel the contact, a block or a guardian decision would not allow (invariant 3), and ends when any of them changes.
- Privacy by default (invariant 5): no recording, no transcript, no guardian listening, minimal metadata; a child's network address must not reach the other child.
- No unsupported claims (invariant 7): no claim of end-to-end encryption, no claim that a call can be judged afterwards.
- Do not invent crypto (invariant 9): use the browser's WebRTC stack (DTLS-SRTP) and a standard TURN relay as they are.
- Mobile First Experience (invariant 6): one-handed controls, visible microphone state, screen readers, poor networks, iPhone and Android browsers.
- Standard library first in Go; a new infrastructure component needs this ADR.

## Considered options

### Scope
1. **Only during a running live game between two children** (product owner decision). The call is bounded by the game, starts only where both children already are, and needs no ringing.
2. General calling between approved contacts. More useful; needs ringing outside the app (a native app with CallKit or ConnectionService), quotas, quiet hours and much more review. Not chosen.
3. Also live family games between a child and its own guardian. Low risk, but a second authorization path (`CanPlayFamilyGame`) and guardian sessions without device binding. Left for later (see *Not decided here*).

### Guardian control
1. **Opt-out per child (product owner decision).** Talking is allowed for every child until one of its guardians switches it off; both children of a call must be allowed.
2. Opt-in per child. **Strongest argument for it:** voice is the first feature whose content cannot be shown afterwards. A guardian who allowed chess with a friend did not decide on a live voice channel with that friend; with opt-out, a child of a family that never opened the settings can be spoken to. A bullying call leaves nothing to report but the child's memory. **Why opt-out was chosen anyway:** the contact is already approved by both families, the call needs both children to agree each time, it exists only during a game both started, it can be ended and blocked by the child at once, and opt-in left the game features unused unless both families found a setting. The accepted cost is recorded under *Consequences*.
3. No switch. Rejected: guardians must be able to stop voice per child.

### Media path
1. **Browser WebRTC, audio only, relayed through a TURN server only (`iceTransportPolicy: "relay"`)** (proposed). Each browser sees only the relay's address, never the other child's. Some networks (carrier-grade NAT, strict firewalls) need a relay anyway.
2. WebRTC with direct connections where possible. Lower latency and no relay traffic; **each child's browser learns the other child's public IP address**, which reveals an approximate location and the provider. Rejected for children.
3. A media server (SFU) in the Go process. Could enforce audio-only and end a call instantly; a large dependency (for example Pion) and media handling inside the monolith. Not needed for two participants.

### Relay
1. **An external TURN server (RFC 8656) with time-limited credentials derived by HMAC from a shared secret** (proposed; coturn's `use-auth-secret` mode is the reference). The Go server issues a credential only after authorization; the relay checks it without calling back. Credentials need only `crypto/hmac` from the standard library.
2. A TURN server embedded in the Go process (Pion TURN). One binary and allocations the server can end at once; a dependency and public UDP ports handled by the application process.
3. A hosted TURN service. Little operations work; a third party sees both children's addresses and call timing. Rejected without a separate privacy review.

### Signalling
1. **Authenticated HTTP endpoints per game, polled like the game state, with complete (non-trickle) ICE gathering** (proposed). With relay-only gathering, the offer and the answer each fit into one request, so two round trips set up a call. No realtime transport is decided here.
2. WebSocket or Server-Sent Events. Faster setup; would decide the realtime transport of the product in a feature slice. Rejected for the same reason as in the chess draft.

### Keeping the call alive across moves
1. **Live game pages apply moves and state changes in place, without navigation, while a call is open** (proposed). The form fallback without a script stays; voice needs a script anyway.
2. The call in a frame or a separate page beside the game. Needs `frame-ancestors` changes or two pages kept open; fragile on phones.

## Proposed decision outcome
Chosen options (if approved): **talking only in running live games between two children, opt-out per child, audio only through a TURN relay with short-lived credentials, signalling over authenticated polling, live game pages without reloads during a call.**

### Who may talk
- A new predicate `authz.CanTalkInGame` requires everything `authz.CanPlayGame` requires (both children, approved devices, active and mutually approved contact, no block, the game allowed for both) **and** that voice is not switched off for either child **and** that the game is a live game of that contact and currently running.
- The switch is stored like the game switches (`play.GameVoice` or an equivalent, only "off" decisions are stored). It is changed by a guardian whose current grant includes contact approval. It is independent of the game switches: switching a game off ends voice in that game too, switching voice off leaves games unchanged.
- Every signalling request, every credential request and every state poll checks the predicate again. Correspondence games, the code-breaking duel, games against the computer and family games have no voice.

### A call
- **Both children agree every time.** One child taps "Sprechen"; the other sees "Mia möchte mit dir sprechen" on the game page with "Annehmen" and "Nein danke". There is no ringing, no push and no notice outside the open game page.
- The browser asks for the microphone only after the tap. The page shows at all times whether the own microphone is on, whether the other child is connected, and offers "Stumm" and "Auflegen" as 44 px targets.
- A call ends when either child hangs up or leaves the page, when the game ends (including on time), when any part of the predicate stops holding, and at the latest after a fixed maximum (placeholder: 60 minutes). The maximum is needed because the first move of each side is untimed, so a live game can stay open without a running clock.
- At most one call per game at a time, and at most three requests per game (placeholder), so that repeated requests cannot be used to pester. A declined request is not explained to the requester beyond "Gerade nicht".
- The server keeps only the current call state in memory. In the game log it records, without content, that a call started and ended (server times), so that a report can refer to it. These markers are deleted with the game.

### Signalling
- `POST` endpoints under the game page for request, accept, decline, offer, answer and hang-up; the state response of the game gains a call field. All take the CSRF token and the authenticated child session like the game actions.
- Session descriptions are accepted only up to a fixed size (placeholder: 16 KiB), are kept in memory only until the other side fetched them, and are never logged.
- **The server refuses any session description other than exactly one audio section**: no video, no data channel. Without a data channel there is no free-text path beside the chat. The honest client also ignores any non-audio track. This cannot stop two deliberately modified clients that cooperate, which could exchange anything through any channel they set up themselves; that residual risk is accepted, as is the fact that speech is free content anyway.
- No identifiers of children or devices appear in session descriptions or the call field; the page knows "you" and the other child's display name, as in the game.

### Relay
- The server hands out a TURN credential only to a child for whom `CanTalkInGame` holds, for one call. The username carries the expiry and a random call id, never a child, family or device id. Lifetime is short (placeholder: 10 minutes), renewed by an authorized request while the call continues.
- Only relay candidates are used. The relay is configured to refuse private, loopback and link-local peer addresses, so it cannot be used to reach internal networks; whether it can further be limited to peers that are its own allocations must be checked for the chosen relay.
- The relay must not keep a log of client addresses beyond what operation requires; the retention of relay logs is decided with issue #7.
- **Ending a call is enforced by the clients and by credential expiry, not instantly by the relay.** When a block or a guardian switch takes effect, both honest clients learn it at the next poll (about a second) and close the connection. A modified client could keep an allocation until its credential expires and its allocation lifetime runs out; whether coturn refuses allocation refreshes with an expired time-limited credential must be verified before implementation. If immediate termination is required, option 2 of *Relay* or the relay's admin interface is the fallback.

### Encryption and claims
- Media is encrypted by WebRTC (DTLS-SRTP) between the two browsers; the relay forwards encrypted packets. **This is not called end-to-end encryption:** the server relays the session descriptions that carry the DTLS fingerprints and could substitute them. The UI says nothing about encryption.
- Nothing is recorded, transcribed or analysed. Guardians cannot listen. No feature may add this without a new ADR.

### Report and block
- During and after a call the game page offers "Blockieren" (the existing block, which ends the call at once) and "Gespräch melden".
- A call report is a new, **content-free** report kind for the reporting child's own guardians: the other child's display name as known then, the game kind, the start time and duration of the call. It follows the existing rules for reports (own guardians only, e-mail notice without content at most once per hour, reminders, "Erledigt", 30-day deletion). It can be filed while the game exists.
- The child is told before sending that the guardians will see who, when and how long, and that **nobody can hear what was said**. The guardians' view says the same.

### Pages (Mobile First Experience)
- Prerequisite: the live pages of chess and four in a row apply moves and state changes in place without reloading while a call is open. Without a script the pages keep working as today, without voice.
- Call controls sit in a fixed bar that does not cover the board at 320 px width, with visible text states, not only icons; state changes are announced to screen readers.
- `getUserMedia` is called with echo cancellation and noise suppression. Audio output on iPhone (receiver or loudspeaker) and behaviour with headsets are unverified.
- A `Permissions-Policy` header allows the microphone (`microphone=(self)`) only on live game pages and denies it (`microphone=()`) on every other page.
- The content security policy does not reliably restrict WebRTC in current browsers; the boundary is the server's refusal of signalling and credentials, not the policy.

### Guardian page
- The switch "Sprechen während Live-Partien" sits beside the game switches with one sentence: who the child can talk to, that it is only during a live game both started, that nothing is recorded, and that guardians cannot listen.

### Configuration
- `YAPUNO_TURN_URLS` (the relay's `turns:`/`turn:` URLs), `YAPUNO_TURN_SECRET_FILE` (private file with the shared secret, refused at start if readable by others, a symbolic link or empty). Without both, voice is off for everyone and the controls are not shown.

## Not decided here
- **Operation of the relay:** where it runs, which public UDP and TCP ports it needs, TLS for `turns:` and its monitoring. The product owner has not decided this yet.
- Voice in live family games between a child and its own guardian.
- Voice between more than two people, video, and general calling outside games.
- A notice to guardians who never opened the settings that the feature exists.
- A daily or weekly limit on talking time, which belongs with the playtime quota of issue #19.

### Consequences
- Positive: children can talk while they play without a native app; the call is bounded by a game both started and needs both to agree each time; no child learns the other's network address; nothing is recorded; every step uses the existing authorization; no new Go dependency.
- Negative / accepted trade-offs:
  - **A call leaves no evidence.** A report can say that a call happened, not what was said. Bullying or pressure in a call can be reported only as the child's account. This is the main cost of the feature and it is accepted with opt-out by the product owner.
  - **Opt-out:** children of families who never looked at the settings can talk with approved contacts. Guardians learn of it from the family page or from their child.
  - A new public infrastructure component (the relay) with its own attack surface, updates and logs; all media passes through it, roughly 100 to 200 kbit/s per call (estimate, not measured).
  - Termination against modified clients depends on credential expiry unless the relay can end allocations.
  - On iPhone, a call is expected to end when the screen locks or the child switches apps (unverified).
  - The live game pages need a larger change (moves without reload) before voice can be built.
- Open questions and review gates:
  - Threat model and child-safety review of voice, including grooming within approved contacts and bullying, before any child uses it.
  - Privacy review of relay logs and the call markers (#7).
  - Real-device evidence on a recent iPhone (Safari and Home Screen app) and Android phones (Chrome): microphone permission, echo, audio route, locked screen, app switch, poor networks, headsets, VoiceOver and TalkBack.
  - Verification of credential expiry behaviour in the chosen relay.
  - Whether the placeholders (60 minutes, three requests, 10-minute credentials, 16 KiB) fit.

## Links
- Issues [#19](https://github.com/pblumer/yapuno/issues/19), [#3](https://github.com/pblumer/yapuno/issues/3), [#5](https://github.com/pblumer/yapuno/issues/5), [#7](https://github.com/pblumer/yapuno/issues/7)
- [Chess ADR draft](draft-yapuno-play-chess.md), [four in a row ADR draft](draft-yapuno-play-fours.md), [report and block ADR draft](draft-report-and-block.md), [Web Push ADR draft](draft-web-push.md), [content safety ADR draft](draft-content-safety-privacy.md), [Mobile First Experience ADR draft](draft-mobile-first-experience.md)
- RFC 8656 (TURN), RFC 8827 (WebRTC security architecture)
