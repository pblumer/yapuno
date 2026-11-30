# Code-breaking game ("Codeknacker") — browser preview

**Status:** engineering preview for synthetic child profiles, next to [chess](chess-preview.md) and [four in a row](fours-preview.md). **It is not safe for real children:** no playtime quota, no real-device or screen-reader evidence. Decision record: [ADR draft: code-breaking game](../adr/draft-yapuno-play-code.md). Issue [#19](https://github.com/pblumer/yapuno/issues/19).

## Enable

The game needs the chess files, because it shares the guardian settings and pages:

```sh
export YAPUNO_PAIRING_FILE=private/pairing.json
export YAPUNO_CONTACTS_FILE=private/contacts.json
export YAPUNO_PLAY_FILE=private/play.json
export YAPUNO_GAMES_FILE=private/games.log
export YAPUNO_CODE_FILE=private/code.json
export YAPUNO_CODE_PRACTICE_FILE=private/code-practice.json
go run ./cmd/yapuno-web
```

`YAPUNO_CODE_PRACTICE_FILE` requires `YAPUNO_CODE_FILE`. Duels with the own guardians are on where the guardians' chat is on. Without `YAPUNO_CODE_FILE` the family overview lists "Codeknacker" as inactive.

## Flow

1. Allowed by default with its **own switch** under **Spiele von …**.
2. The game is listed on **Mit … spielen** (die next to each person on the child's home page, **Spielen** in the chat header, **Mit … spielen** on the guardian's overview), marked **Einladung** or **Du bist dran**.
3. The inviter chooses **Leicht** (3 places, 4 colours, no colour twice, 8 guesses) or **Normal** (4 places, 6 colours, repeats allowed, 10 guesses), sets a secret code by tapping one colour per place and invites.
4. The invitee sets a secret code for the inviter and accepts. Both now crack the other's code, each at their own pace. After each guess the page shows dots and a sentence: "2 Farben am richtigen Platz, 1 richtige Farbe am falschen Platz".
5. Fewer guesses wins; a draw if equal or nobody cracks it. The other's code is shown at the end.
6. **Üben:** "Codeknacker gegen den Computer" at either level; "Aufgeben und Code zeigen".

## Security and privacy properties (tested)

- Authorization as for chess, with the switch of the code-breaking game; switching another game off does not affect it.
- The other's secret is not in the page, the state answer or any response before the end; an outsider, another contact's path or another guardian is refused.
- Durable before acknowledged (atomic, synced file), idempotent retries, a stale guess count is refused, one unfinished duel per pair, at most 5 invitations per day.
- Fail-closed file: an invalid secret or guess, an unknown field or level, a stored derived end or a forged family duel prevents start.
- Ending a contact removes its duels; deleting a profile removes its duels and its practice game.
- Push: invitation to the invitee; start of the duel to the inviter; nothing per guess.

## Browser evidence (headless Chromium, not a physical device)

At 320 CSS px: colour buttons 44 × 44 px, six in a row fit without horizontal overflow, tapping a colour selects it, no script errors.

**Not verified:** physical devices, VoiceOver/TalkBack, whether children understand the feedback sentence without help.

## Limitations

- No playtime quota; no hints; the computer only sets codes, it does not guess.
- Duels are kept in one snapshot file rewritten on every action; fine for a small installation.
