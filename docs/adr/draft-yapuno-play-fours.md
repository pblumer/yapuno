# ADR-DRAFT: Four in a row as a second game, on the chess trust model

- **Status:** Proposed
- **Implementation:** First slice on a branch (pending review): rules and computer opponent, one game store per kind of game, child and guardian pages, a separate guardian switch, practice against the computer, links on the home pages and in the chats, content-free push for invitations and turns; see [four in a row preview](../planning/fours-preview.md). No quota, no tips, no rating, no real-device evidence.
- **Date:** 2026-11-30
- **Deciders:** maintainers; child-safety, privacy and accessibility review required before real use

## Context and problem statement
Chess between approved contacts exists ([chess ADR draft](draft-yapuno-play-chess.md)). The product owner asked for four in a row ("Vier gewinnt") as the next game, with the same partners (children of approved contacts, the own guardians), practice against the computer at three levels, and a separate guardian switch.

Four in a row suits younger children (from about five years): seven columns, one kind of move, short games. Its educational value beyond the game is not established; plausible effects are planning ahead and recognising threats, as for chess. This draft claims no learning outcome.

The chess store already holds everything a turn-based game between two authorised people needs: per-request authorization, invitations, clocks derived from server times, idempotent durable actions, compaction, push notices. The open question is how a second game reuses it without weakening it.

## Decision drivers
- One authorization path for every game (invariants 1 and 2): a second copy of the contact, device, guardian-grant and switch checks would drift.
- A guardian's decision about one game must not silently decide another.
- The chess log on existing installations must keep loading unchanged.
- Standard library only; rules verifiable without a reference implementation.
- Mobile First Experience: a child of five must be able to play by touch alone.

## Considered options
### Code structure
1. **One generic store, one instance per kind of game** (proposed). The store takes a `Variant` (allowed modes, whether tips and draw offers exist, the rules) and a log file of its own. Authorization, invitations, clocks, idempotency, compaction and notices are shared code.
2. **A copy of the store for four in a row.** Isolates chess completely, but duplicates the security-critical authorization; every later fix would have to be made twice.
3. **One store and one log for all games, with a game field per line.** One file fewer, but changes the format of the chess log on existing installations and lets a fault in one game's replay stop the other.

### Guardian control
1. **A separate switch per game, both on by default** (proposed, product owner decision of 2026-11-30). Same opt-out as chess.
2. **One switch for all games.** Simpler, but switching chess off would also switch off a game the guardian may want to allow.

### Rules verification
1. **Bitboard rules checked against an independent, deliberately naive implementation on a grid** (proposed): move-tree counts to depth 8, 3000 random games compared cell by cell, winner and legal moves. The first seven counts follow from first principles (no win before the seventh disc, no full column before the seventh disc): 1, 7, 49, 343, 2401, 16807, 117649, 823536.
2. **Published reference counts only.** Not used: the counts beyond depth 7 were not taken from a source that could be verified here.

## Decision outcome
Chosen options (if approved; product owner decisions of 2026-11-30: partners as in chess, practice against the computer at three levels, a separate switch): one generic store per kind of game; a separate switch per game; rules checked against an independent implementation.

### Rules and moves
- Seven columns, six rows. Yellow (the first side, "White" in the store) drops first. The server decides who starts at random, as in chess.
- A move is a column, `1` to `7`. A full column is illegal; a column that does not exist cannot be read. Four in a row horizontally, vertically or diagonally wins; a full board without four is a draw.
- There are no draw offers and no tips. Abort before both have moved, resignation, invitation expiry after 7 days, abandonment after 30 days and retention of 30 days after the end are those of chess.
- Modes: correspondence ("Fernspiel") and live with 5 minutes per side plus 3 seconds per move. On time-out the other side wins; unlike chess there is no case in which the side with time left can no longer win while a cell is free.

### Store
- `games.OpenVariant(games.Fours, …)` opens a separate log (`YAPUNO_FOURS_FILE`). A log of one kind of game does not open as the other: every move is replayed by the rules of the store that opens it.
- Authorization uses `authz.CanPlayGame` and `authz.CanPlayFamilyGame` unchanged, with the switch of four in a row (`play.GameFours`) instead of that of chess.
- A pair may have one unfinished game of each kind at the same time.
- Ratings are not recorded: four in a row has no rater. The child's chess rating is unaffected.

### Practice against the computer
- One game per child (`YAPUNO_FOURS_PRACTICE_FILE`), allowed for an authenticated child on an approved device while the guardians allow four in a row. Moves are acknowledged after the child's disc and the computer's reply are written and synced together; takeback of the last own disc; at most 30 actions per minute.
- The computer is an alpha-beta search with a simple evaluation (open lines of two and three, the centre column). Easy looks one disc ahead and chooses at random among similar moves, so it takes a win but misses the child's threats; medium looks four discs ahead; hard eight, bounded by 200 000 positions (at most about 55 ms per move on the test machine). The strengths are not calibrated against people.

### Pages
- Each column is a submit button of one form; the page works without a script. Each column has an accessible name ("Spalte 4: von unten Gelb, Rot. Noch 4 frei, hier einwerfen"); the winning four and the last disc are marked by shape as well as colour. Seven columns fill the width of small phones, so each column is at least 44 CSS px wide from a 308 px viewport on.
- The script ticks the clock, updates the page in place when the state signature changes or an action was sent (see [updates without reloading](../planning/chess-preview.md#updates-without-reloading)) and prevents a double tap; it decides nothing. It reuses the tested helpers and the in-place update of the chess page.
- Links: next to each crew member and each guardian on the child's home page, in the chat with the same person (child and guardian side), under "Üben" on the child's home page, and on the guardian's overview. Every link is shown only while the store allows the game; the page and every action authorize again.

### Notifications
- Invitations and turns of both games use the existing content-free push. The device is told a kind ("turn", "invite"), never the game. The invitation sentence becomes game-neutral: "Du wurdest zu einem Spiel eingeladen." Before a notice is delivered, the server checks that the child is still waited for in either game of that scope.

### Deletion
- Ending a contact compacts both game logs; deleting a profile or a family removes the games from both logs and the practice game of four in a row.

### Consequences
- Positive: the second game adds no new authorization path; chess behaviour and log format are unchanged; the rules are tested against an independent implementation; the page needs no script to play.
- Negative / accepted trade-offs:
  - The store's sides are chess colours ("White" for yellow), a naming mismatch inside the code.
  - Four in a row needs the chess files to be configured (`YAPUNO_PLAY_FILE`, `YAPUNO_GAMES_FILE`), because both share the guardian settings and pages. Chess can still be switched off per child.
  - The invitation notice no longer says which game; the home page does.
  - The computer at "hard" is strong for young children; "easy" is deliberately weak and may frustrate older ones. No evidence from children exists.

### Not decided here
- A playtime quota (issue #19), as for chess.
- Tips for four in a row (for example "Du kannst mit einem Stein gewinnen", "Achtung, … droht zu gewinnen").
- A third game: see the [code-breaking game ADR draft](draft-yapuno-play-code.md).

## Links
- [Chess ADR draft](draft-yapuno-play-chess.md), [Web Push ADR draft](draft-web-push.md), [Mobile First Experience ADR draft](draft-mobile-first-experience.md)
- Issue [#19](https://github.com/pblumer/yapuno/issues/19)
