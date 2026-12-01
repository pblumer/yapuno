# Voice calls between children — browser preview

**Status:** engineering preview for synthetic child profiles. **It is not safe for real children:** no threat model, no child-safety or privacy review, no real-device or screen-reader evidence, no operated relay. Decision record: [ADR draft: voice calls](../adr/draft-voice-calls.md).

This preview covers **calls from every chat**: between two children of a contact, between a child and its own guardian, and between guardians of connected families, plus the guardians' switch and the quiet time for calls between children. Calls during live games, the push notice, the call log and call reports follow in later parts (see the ADR draft).

## Enable

Calls need the children's chat, a writable settings file and a TURN relay with a shared secret (coturn `use-auth-secret`):

```sh
export YAPUNO_PAIRING_FILE=private/pairing.json
export YAPUNO_CONTACTS_FILE=private/contacts.json
export YAPUNO_MESSAGES_FILE=private/messages.log
export YAPUNO_CALLS_FILE=private/calls.json
export YAPUNO_TURN_URLS="turn:turn.yapuno.app:3478?transport=udp,turn:turn.yapuno.app:3478?transport=tcp"
export YAPUNO_TURN_SECRET_FILE=private/turn-secret   # 0600, at least 32 bytes, the relay's static-auth-secret
export YAPUNO_TIME_ZONE=Europe/Zurich               # default
go run ./cmd/yapuno-web
```

The three call variables go together; the server refuses to start with only some of them, with a secret file readable by others, a symbolic link, a secret shorter than 32 bytes, URLs other than `turn:`/`turns:`, or an unknown time zone. The time zone database is embedded.

## Flow

**Between a child and its own guardian, and between guardians:** the same call button and call bar appear in the guardians' chat (`/family/chat/…`) and in the child's chat with its guardian. They are possible while the chat is (current grant, guardian active and not locked, child profile and, for the child, its approved device), at any time of day: the children's call switch and quiet time do not apply (ADR). A guardian's call is bound to the browser session in which it was requested or accepted. Nobody is in two calls at once, across all kinds of call.

**Between two children:**

1. **Guardians:** "Telefonieren von …" on the family overview (`/family/calls`): calls with other children allowed or not, and the daily quiet time (default 20:00 to 07:00, quarter hours, or "Keine Ruhezeit"), with the time zone named. Only guardians who may approve the child's contacts see and change it.
2. **Children:** in a chat with another child, a phone button appears in the header while a call is possible: contact approved and not blocked, both devices approved, calls allowed for both, neither in a quiet time, nobody in another call, fewer than 5 requests of the pair in the last hour.
3. The caller taps it; the browser asks for the microphone only now. The other child sees "Alex ruft an." with **Annehmen** and **Ablehnen** on the open chat page (no ringing outside the page yet).
4. Accepting asks for the microphone. The page shows "Verbindung wird aufgebaut …" until sound can actually flow, then "Im Gespräch mit … · m:ss" with **Stumm** (a toggle) and **Auflegen**, and "Es wird nichts aufgezeichnet."
5. A call ends by hanging up, by leaving the page (the browser asks first), after 45 seconds without answer or connection, after 60 minutes, or as soon as access ends (block, guardian switch, quiet time, device lock, removed profile or contact). Five minutes before a quiet time both see a warning. A caller is told only "… ist gerade nicht erreichbar", never whether the call was declined.
6. If the microphone cannot be used or a request is refused, the call bar says why and keeps the sentence for eight seconds: microphone not allowed, not found, used by another app, not usable in this browser (the browser's error name in brackets, for the trial), the other side busy, too many calls, or no connection.
7. If no connection through the relay is possible, the page says "Die Verbindung hat nicht geklappt" and ends the call for both; it never shows a call as running without sound.

## Security and privacy properties (tested)

- **Every state request and step is authorized from current state**: between children with `authz.CanCall` (everything a message between the two needs, plus calls allowed and no quiet time for both); in the guardians' conversations exactly as the chat itself (`authz.CanUseFamilyChat`, `authz.CanUseParentsChat`), through one switchboard so that nobody is in two calls. Denied alike: outsiders, other devices without a call, guardian sessions in the child area (`401`), children and other guardians in a guardian's conversation, unknown conversations.
- **The called child always decides**; only the caller's device sends the offer and only the answering device the answer. Another device of the same child sees that the call runs elsewhere and may only hang up.
- **Audio only, relay only:** the server accepts a session description only with exactly one audio section and at least one candidate, all of them relay candidates. No video, no data channel, so no channel beside speech; no child's own network address is passed on. The browser is told `iceTransportPolicy: "relay"`.
- **Relay credentials** are given only to a participant whose call runs on that device, valid 10 minutes, with a username of the form `<expiry>:<random>` that names no person, family or device.
- **Requests:** same origin, JSON only, the session's CSRF token in a header, unknown fields refused, bounded body.
- **Nothing is stored about a call:** calls live in memory only and end with a restart. Session descriptions are not logged.
- **Microphone:** `Permissions-Policy` allows it only on chat pages with calls and denies it on every other page of the child area.
- **Settings file** fails closed on insecure permissions, symbolic links, unknown fields, invalid windows, empty rows and duplicates; it keeps only deviations from the defaults and is deleted with the child profile.
- **Not end-to-end encrypted in the sense of a claim:** media is encrypted by WebRTC (DTLS-SRTP) between the browsers and the relay forwards encrypted packets, but the server relays the session descriptions with the DTLS fingerprints and could substitute them. The UI says nothing about encryption.

## Evidence

- Unit tests: quiet times (default window, crossing midnight, zone, both daylight saving days of 2026 in Zurich, warning), settings store (authorization, persistence, fail-closed loading, purge), `authz.CanCall`, the access decision with real types, the switchboard (whole flow, outsiders and other devices, end on loss of access, ringing and call limits, one call per person, decline indistinguishable from missed, rate limit, session description checks, quiet warning), the audio-only check, relay credentials (coturn REST HMAC, anonymity, configuration), the call bar's texts.
- Server tests through the real handler: guardian page, overview link and restart; a whole call between two children with CSRF, origin, form, unknown field and guardian-session refusals, a video offer refused, the guardian switching calls off ending the running call for both, and requests refused in the quiet time.
- **Headless Chromium through the real server over TLS with a local coturn 4.6.1** (`use-auth-secret`), two signed-in children, fake microphones, at 320 and 375 CSS px: call button and call bar buttons are 44 px targets; ringing, accepting, talking; **the sound that arrives was measured on both sides** (the fake microphone's tone, peak about 1.0); the relay log shows one successful allocation per browser; mute is a toggle; no overflow; hanging up reaches the other side and stops the microphone; no script errors. With the relay stopped, the page never shows a call as running and tells both that it did not work.
- **Child and own guardian** in the same setup (child at 320 px, guardian at 1024 px with the conversation list beside the chat): the guardian calls, the child accepts, sound measured on both sides, the relay allocated twice, hang-up reaches the guardian, no overflow, no script errors. Server tests cover a call child → guardian at 21:30 (in the children's quiet time), busy state across kinds, a call between guardians, and that other guardians, other children and children in a guardians' conversation get `403`.
- An earlier run of this check reported sound although the relay had refused the credentials (the test clock was shifted): a playing audio element alone does not prove sound. The check now measures the received signal, and the page shows "Im Gespräch" only once the connection is up.

**Not verified:** physical iPhone/Android (microphone permission, Home Screen app, locked screen, app switch, audio route, headsets, echo), VoiceOver/TalkBack, poor networks, a relay on the internet, whether coturn refuses allocation refreshes with expired credentials.

## Limitations

- A call rings only on an open chat page; there is no push notice yet.
- Calls during live games are not part of this preview yet. Guardians get no notice of an incoming call unless the chat page is open.
- Adults cannot block each other's calls; a guardian can only end the children's contact (ADR, open question).
- No call log and no call report yet; a child can block, which ends the call at once.
- The quiet time is the same every day and is read in one zone for the whole installation.
- A deliberately modified client could keep its relay allocation until its credential expires (at most 10 minutes); honest clients end the call within about a second of losing access.
