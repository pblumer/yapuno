# ADR-DRAFT: A code-breaking game ("Codeknacker") as a third game

- **Status:** Proposed
- **Implementation:** First slice on a branch (pending review): rules at two levels, duels between children and between a guardian and their own child, a game against the computer's code, a separate guardian switch, links on the home pages and in the chats, content-free push for invitations and the start of a duel; see [code-breaking preview](../planning/code-preview.md). No quota, no real-device evidence.
- **Date:** 2026-11-30
- **Deciders:** maintainers; child-safety, privacy and accessibility review required before real use

## Context and problem statement
After chess and four in a row ([chess](draft-yapuno-play-chess.md), [four in a row](draft-yapuno-play-fours.md)) the product owner asked for a code-breaking game in the style of a well-known board game, whose name is a trademark and is not used. Product owner decisions of 2026-11-30: against the computer **and** between two people; two sizes, 3 places of 4 colours and 4 places of 6 colours.

The game trains deductive reasoning: each guess is answered with two numbers, and the child narrows the possible codes down. No learning outcome is claimed.

Unlike chess and four in a row, a duel is not turn-based and holds **hidden information**: each player sets a secret code that the other must not see before the end.

## Decision drivers
- One authorization path for every game (invariants 1 and 2).
- A secret must never reach the other player before the duel has ended; the server decides every piece of feedback.
- Durable before acknowledged and idempotent retries (invariant 8).
- No free text between children (invariant 3, report and block assume text goes through the chat).
- Mobile First Experience: playable by touch alone, without a script, with screen readers and without relying on colour alone.

## Considered options
### Form of the duel
1. **Both set a code, both crack independently; fewer guesses wins** (proposed). Symmetric, asynchronous, no waiting on each other's turns; the result is clear to children.
2. **One sets, the other cracks, then roles swap.** Two phases, twice the waiting, and the second player knows the number to beat.
3. **Only against the computer.** Simplest; the product owner wants both.

### Code structure
1. **A separate duel store that uses the shared access decision** (proposed). The access decision of the turn-based store is extracted as `games.Access` (behaviour unchanged, covered by the existing tests) and used by the new store. Storage is a small snapshot file written atomically and synced on every action.
2. **Fit the duel into the turn-based store.** Its rules interface has one side to move and public positions; hidden secrets and simultaneous guessing would bend it.
3. **A copy of the authorization in the new store.** Rejected: two copies of the security-critical decision drift.

## Decision outcome
Chosen options (if approved): option 1 for both.

### Rules
- **Leicht:** 3 places, colours 1 to 4, no colour twice, 8 guesses. **Normal:** 4 places, colours 1 to 6, colours may repeat, 10 guesses.
- Feedback per guess: places with the right colour ("richtiger Platz"), and further right colours in the wrong place. Scoring is tested against a peg-by-peg implementation on 40 000 random pairs and fixed examples with repeated colours.

### Duel
- The inviter sets a secret at the invitation; the invitee sets one when accepting. Then both guess independently. A duel ends when both are done (cracked or out of guesses), or as soon as the result can no longer change: one cracked the code in fewer guesses than the other has already used without cracking it. Fewer guesses wins; equal numbers, or nobody cracking, are a draw; resigning loses.
- The page shows the viewer's own guesses and feedback, the other's guesses at the viewer's code, and the viewer's own secret. **The other's secret is shown only after the end.** The state endpoint returns a signature without content.
- Same partners and checks as chess and four in a row (`authz.CanPlayGame`, `authz.CanPlayFamilyGame`) with the switch of the code-breaking game (`play.GameCode`). Invitation expiry 7 days, abandonment 30 days, retention 30 days, one unfinished duel per pair, at most 5 invitations per day and pair, ending a contact or deleting a profile removes the duels.
- Push: the invitee is told about an invitation; the inviter is told when the duel begins ("Du bist am Zug"). Guesses send nothing.
- **A secret code is a tiny channel between two children:** at most 1296 values (about 10 bits) per duel, without letters. It cannot carry a sentence; a child could agree on a meaning with a friend in advance. This is accepted as for chess moves; there is no free text.

### Against the computer
- One game per child (`YAPUNO_CODE_PRACTICE_FILE`), allowed while the guardians allow the game. The computer draws a code uniformly from all codes of the level (`math/rand/v2`; the code is not a secret worth protecting against the child). The child may give up and see the code. No rating.

### Pages
- One group of radio buttons per place, each colour a 44 × 44 px circle with its digit and an accessible name ("Stelle 2: Gelb"); the last guess is preselected. The page works without a script; the shared script of four in a row updates the page in place on change, keeps an unsent choice and prevents a double tap.
- The level of a new invitation is chosen by a link (`?level=easy|normal`); anything else falls back to easy.

### One entry per person
With three games, the overview, the child's home page and the chat header list **one** entry per person, "Mit … spielen" (product owner decision of 2026-11-30). It leads to a page listing the games the two may play right now, each with what waits there; the entry shows what waits first ("Du bist dran" before "Einladung"). The page lists only what the stores allow at that moment and redirects home when nothing is allowed; every game page and action authorizes again.

### Configuration
- `YAPUNO_CODE_FILE` (duels) and `YAPUNO_CODE_PRACTICE_FILE` (against the computer); both need the chess files, whose guardian settings and pages they share.

### Consequences
- Positive: no second authorization path; the hidden secrets are enforced on the server; asynchronous duels suit children who are rarely online together.
- Negative / accepted trade-offs:
  - Duels are kept in one snapshot file that is rewritten on every action. That is simple and durable, but its cost grows with the number of duels; it suits a small installation, not thousands of open duels.
  - The game needs the chess files to be configured.
  - The secret as a small channel (above).
  - Feedback is shown as dots and as text; whether children understand "richtige Farbe am falschen Platz" without help is not known.

### Not decided here
- A playtime quota (issue #19).
- Hints ("Diese Farbe kommt sicher nicht vor").

## Links
- [Chess ADR draft](draft-yapuno-play-chess.md), [four in a row ADR draft](draft-yapuno-play-fours.md), [Web Push ADR draft](draft-web-push.md)
- Issue [#19](https://github.com/pblumer/yapuno/issues/19)
