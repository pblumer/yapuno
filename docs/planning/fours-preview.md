# Four in a row ("Vier gewinnt") — browser preview

**Status:** engineering preview for synthetic child profiles, next to [chess](chess-preview.md). Two children whose families approved their contact, and whose guardians did not switch four in a row off, can play from their paired devices, by correspondence or live with a clock; a child can also play its own guardians and the computer. **It is not safe for real children:** no playtime quota, no real-device or screen-reader evidence. Decision record: [ADR draft: four in a row](../adr/draft-yapuno-play-fours.md). Issue [#19](https://github.com/pblumer/yapuno/issues/19).

## Enable

Four in a row needs the chess files, because both share the guardian settings and pages:

```sh
export YAPUNO_PAIRING_FILE=private/pairing.json
export YAPUNO_CONTACTS_FILE=private/contacts.json
export YAPUNO_PLAY_FILE=private/play.json
export YAPUNO_GAMES_FILE=private/games.log
export YAPUNO_FOURS_FILE=private/fours.log
export YAPUNO_FOURS_PRACTICE_FILE=private/fours-practice.json
go run ./cmd/yapuno-web
```

`YAPUNO_FOURS_PRACTICE_FILE` (play against the computer) requires `YAPUNO_FOURS_FILE`; the server refuses to start otherwise. Games with the own guardians are on where the guardians' chat is on, as for chess. Both files are created with mode `0600`. Without `YAPUNO_FOURS_FILE` no route or link exists and the family overview lists "Vier gewinnt" as inactive.

## Flow

1. Four in a row is allowed by default (opt-out), with its **own switch** under **Spiele von …**, independent of chess.
2. On the child's home page a symbol of four discs appears next to each contact and each guardian the child may play with, marked **Einladung** or **Du bist am Zug** when something is waiting; the chat with the same person shows a **Vier gewinnt** button in its header. The guardian finds **Vier gewinnt mit …** on the family overview and in the chat with the own child.
3. The child chooses correspondence or live (5 minutes per side plus 3 seconds per move) and invites. The server decides who starts.
4. A move is one tap on a column. The page shows whose turn it is, the last move ("Mia: Spalte 3"), the winning four and the last disc.
5. Resigning (behind a confirmation) and aborting before both have dropped a disc are possible. There are no draw offers and no tips.

## Practice against the computer

`/child/fours-practice`, listed under **Üben**: three levels, the choice who starts, taking back the last own disc, resigning. Easy looks one disc ahead and varies its choice, so it takes a win but overlooks the child's threats; medium looks four discs ahead; hard eight, bounded (at most about 55 ms per move in the development container). There is no rating.

## Rules (tested)

- `internal/fours`: bitboards, compared with an independent, deliberately naive grid implementation (move-tree counts to depth 8, 3000 random games cell by cell). Counts 1 to 7 follow from first principles: 1, 7, 49, 343, 2401, 16807, 117649, 823536.
- Four in a row in any direction wins; a full board is a draw; a full column is refused ("Diese Spalte ist voll. Wähle eine andere.").

## Security properties (tested)

- Same authorization as chess (`authz.CanPlayGame`, `authz.CanPlayFamilyGame`), with the switch of four in a row. Switching chess off does not stop four in a row and the other way round.
- A separate log; a chess store does not open it and a store of four in a row does not open a chess log. Tips, draw offers and chess modes are refused, also when they appear in the log.
- Durable before acknowledged, idempotent retries, one unfinished game per pair and game, invitation limits as in chess.
- Ending a contact deletes its games from disk; deleting a profile deletes its games and its practice game.
- Push: the invitation notice is now game-neutral ("Du wurdest zu einem Spiel eingeladen."); a notice is delivered only while the child is still waited for in a game of that scope.

## Browser evidence (headless Chromium, not a physical device)

Rendered at 320 and 390 CSS px: no horizontal overflow; each column button measures 45 × 257 px at 320 px and 55 × 317 px at 390 px (above the 44 px target); no script errors.

**Not verified:** physical iPhone/Android, VoiceOver/TalkBack, large text, landscape, colour-vision deficiencies beyond the shape marks, poor networks.

## Limitations

- No playtime quota; no tips; the computer's strength is not calibrated against children.
- The store's code calls yellow "White" and red "Black".
- Polling, not realtime; single server process; all games in memory.
