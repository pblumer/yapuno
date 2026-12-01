# Architecture Decision Records

Yapuno follows an Atlas-inspired ADR process. An ADR states **why** a choice is made, alternatives, benefits and risks. A proposal is not an approved decision.

- New records use `docs/adr/draft-<slug>.md` with heading `# ADR-DRAFT: ...` and **Status: Proposed**, **Implementation: Not started**.
- Do **not** assign numbers in branches. An automated merge-time numbering procedure and reference/index validation are tracked in [issue #9](https://github.com/pblumer/yapuno/issues/9); they are **not yet implemented**.
- Once accepted and numbered, a record is immutable: supersede it with a new ADR rather than silently rewriting history.
- Status and implementation are independent; `Landed` never means `Proposed`.
- A PR touching a security or MFE invariant must link its ADR and include negative tests.

## Drafts
- [Go-first modular monolith](draft-go-first-modular-monolith.md)
- [Guardian-managed authorization and contact trust](draft-guardian-contact-trust.md)
- [Mobile First Experience](draft-mobile-first-experience.md)
- [Transparent content safety and retention](draft-content-safety-privacy.md)
- [Communities & Classrooms (proposed, future)](draft-communities-classrooms.md)
- [Semantic skin token contract (schema v2)](draft-skin-token-contract.md)
- [Cross-family contacts through one-time guardian invitations](draft-contact-invitations.md)
- [Child device sessions through proof of possession of the paired key](draft-child-device-sessions.md)
- [Durable, idempotent one-to-one messages with per-request authorization](draft-message-storage.md)
- [Emergency lock of a guardian's own access](draft-guardian-access-lock.md)
- [Child-initiated block and single-message report to the child's own guardians](draft-report-and-block.md)
- [Invited self-registration of families with self-declared guardianship](draft-invited-self-registration.md)
- [Guardians as chat participants with their own child and with guardians of connected families](draft-guardian-chat.md)
- [Pairing a child device with a short code the guardian reads off the device](draft-device-pairing-by-code.md)
- [An invitation to register may also connect the two families' children](draft-invitation-connects-children.md)
- [A guardian may stay signed in on a device for thirty days](draft-guardian-remembered-sessions.md)
- [Guardians delete a child profile or their whole family themselves](draft-self-service-deletion.md)
- [Guardians choose a name for their children and a name for other parents](draft-guardian-names.md)
- [Chess between approved contacts, played live or by correspondence](draft-yapuno-play-chess.md)
- [Four in a row as a second game, on the chess trust model](draft-yapuno-play-fours.md)
- [A code-breaking game ("Codeknacker") as a third game](draft-yapuno-play-code.md)
- [Content-free Web Push notifications for children's devices](draft-web-push.md)
- [Guardians sign in with e-mail address and password](draft-guardian-password-sign-in.md)
- [Voice calls from every chat and during live games](draft-voice-calls.md)
