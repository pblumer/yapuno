package codepage

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/pblumer/yapuno/internal/codebreaker"
	"github.com/pblumer/yapuno/internal/codegames"
	"github.com/pblumer/yapuno/internal/games"
	"github.com/pblumer/yapuno/internal/practice"
)

func code(t *testing.T, l codebreaker.Level, s string) codebreaker.Code {
	t.Helper()
	c, err := l.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func input(v *codegames.View) Input {
	return Input{View: v, Peer: "Mia", Home: "/child", Path: "/child/code/" + strings.Repeat("c", 32), Assets: "/child",
		CSRF: "csrf-token", ClientID: "client-id-0000000001"}
}

func render(t *testing.T, p Page) string {
	t.Helper()
	w := httptest.NewRecorder()
	if err := Render(w, 200, p); err != nil {
		t.Fatal(err)
	}
	return w.Body.String()
}

func TestNoDuelOffersAnInvitationWithAPicker(t *testing.T) {
	p := Build(input(nil))
	if !p.CanInvite || p.LevelValue != "easy" || len(p.InviteCode.Places) != 3 || len(p.InviteCode.Places[0].Choices) != 4 {
		t.Fatalf("easy invite: %+v", p)
	}
	in := input(nil)
	in.Level = "normal"
	p = Build(in)
	if p.LevelValue != "normal" || len(p.InviteCode.Places) != 4 || len(p.InviteCode.Places[0].Choices) != 6 || p.InviteCode.Note != "" {
		t.Fatalf("normal invite: %+v", p)
	}
	in.Level = "<script>"
	if Build(in).LevelValue != "easy" {
		t.Fatal("an unknown level falls back to easy")
	}
	html := render(t, Build(input(nil)))
	for _, want := range []string{
		`action="/child/code/` + strings.Repeat("c", 32) + `/invite"`, `name="level" value="easy"`,
		`<input type="radio" name="p1" value="1" required aria-label="Stelle 1: Rot">`, `name="p3"`,
		`href="/child/code/` + strings.Repeat("c", 32) + `?level=normal"`, "Mia einladen", `src="/child/code.js"`,
		"Jede Farbe darf nur einmal vorkommen.",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("missing %q", want)
		}
	}
	if strings.Contains(html, `name="p4"`) {
		t.Fatal("easy has three places")
	}
}

func TestRunningDuelHidesTheirSecretAndPrefillsTheLastGuess(t *testing.T) {
	l := codebreaker.Normal
	v := &codegames.View{ID: strings.Repeat("a", 32), Level: l, Phase: games.Running, YourSecret: code(t, l, "5566"),
		YourGuesses: []codebreaker.Feedback{{Guess: code(t, l, "1243"), Exact: 2, Near: 2}}, YourLeft: 9,
		TheirGuesses: []codebreaker.Feedback{{Guess: code(t, l, "1111")}, {Guess: code(t, l, "5555"), Exact: 2}}}
	p := Build(input(v))
	if !p.CanGuess || p.Status != "Knacke den Code von Mia. Noch 9 Versuche." || p.Count != 1 || p.TheirSecret != nil {
		t.Fatalf("running: %+v", p)
	}
	if !p.GuessCode.Places[0].Choices[0].Checked || !p.GuessCode.Places[3].Choices[2].Checked || p.GuessCode.Places[3].Choices[3].Checked {
		t.Fatal("the last guess is preset")
	}
	if p.TheirText != "Mia hat 2 Versuche gemacht." || len(p.TheirRows) != 2 {
		t.Fatalf("their progress: %q", p.TheirText)
	}
	html := render(t, p)
	for _, want := range []string{"2 Farben am richtigen Platz, 2 richtige Farben am falschen Platz", `aria-label="Rot, Gelb, Blau, Grün"`,
		`name="kind" value="guess"`, `name="count" value="1"`, "Dein Code für Mia:", `aria-label="Orange, Orange, Lila, Lila"`} {
		if !strings.Contains(html, want) {
			t.Fatalf("missing %q", want)
		}
	}
	v.YouDone, v.YouCracked, v.YourGuesses = true, true, append(v.YourGuesses, codebreaker.Feedback{Guess: code(t, l, "1234"), Exact: 4})
	if p := Build(input(v)); p.CanGuess || p.Status != "Geknackt, mit 2 Versuchen! Warte auf Mia." {
		t.Fatalf("waiting: %+v", p)
	}
}

func TestInvitationAndEnd(t *testing.T) {
	l := codebreaker.Easy
	v := &codegames.View{ID: strings.Repeat("a", 32), Level: l, Phase: games.Invited}
	p := Build(input(v))
	if !p.CanAccept || len(p.AcceptCode.Places) != 3 || p.Status != "Mia möchte mit dir Codeknacker spielen." {
		t.Fatalf("invited: %+v", p)
	}
	v.YouInvited, v.YourSecret = true, code(t, l, "123")
	if p := Build(input(v)); !p.CanWithdraw || p.CanAccept || len(p.YourSecret) != 3 {
		t.Fatalf("inviter: %+v", p)
	}
	v.Phase, v.End, v.Result, v.TheirSecret = games.Finished, codegames.EndCompared, codegames.Won, code(t, l, "321")
	p = Build(input(v))
	if p.Status != "Du hast gewonnen! Du hast weniger Versuche gebraucht." || len(p.TheirSecret) != 3 || !p.CanInvite || p.CanResign {
		t.Fatalf("won: %+v", p)
	}
	v.Result = codegames.Draw
	if Build(input(v)).Status != "Unentschieden." {
		t.Fatal("draw")
	}
	v.End, v.Result = codegames.EndResigned, codegames.Lost
	if Build(input(v)).Status != "Du hast aufgegeben. Mia hat gewonnen." {
		t.Fatal("resigned")
	}
}

func TestPracticePage(t *testing.T) {
	in := PracticeInput{Home: "/child", Path: "/child/code-practice", Assets: "/child", CSRF: "x", ClientID: "client-id-0000000001"}
	if p := BuildPractice(in); !p.CanStart || p.CanGuess || len(p.Levels) != 2 || !p.Levels[0].Checked {
		t.Fatalf("start: %+v", p)
	}
	l := codebreaker.Easy
	in.View = &practice.CodeView{Level: l, Left: 7, Guesses: []codebreaker.Feedback{{Guess: code(t, l, "321"), Exact: 1, Near: 2}}}
	p := BuildPractice(in)
	if !p.CanGuess || !p.CanGiveUp || p.CanStart || p.TheirSecret != nil || p.PollMS != 0 {
		t.Fatalf("running: %+v", p)
	}
	html := render(t, p)
	if !strings.Contains(html, `action="/child/code-practice/guess"`) || strings.Contains(html, `name="game"`) || !strings.Contains(html, `action="/child/code-practice/giveup"`) {
		t.Fatal("practice forms")
	}
	in.View.Over, in.View.GaveUp, in.View.Secret = true, true, code(t, l, "123")
	if p := BuildPractice(in); !p.CanStart || len(p.TheirSecret) != 3 || p.CanGuess {
		t.Fatalf("gave up: %+v", p)
	}
}

func TestCodeFromForm(t *testing.T) {
	ok := url.Values{"p1": {"1"}, "p2": {"2"}, "p3": {"3"}}
	if c, good := CodeFrom(ok, codebreaker.Easy); !good || c != "123" {
		t.Fatalf("easy: %q %v", c, good)
	}
	for name, bad := range map[string]url.Values{
		"missing":  {"p1": {"1"}, "p2": {"2"}},
		"twice":    {"p1": {"1", "2"}, "p2": {"2"}, "p3": {"3"}},
		"extra":    {"p1": {"1"}, "p2": {"2"}, "p3": {"3"}, "p4": {"4"}},
		"repeat":   {"p1": {"1"}, "p2": {"1"}, "p3": {"3"}},
		"colour 5": {"p1": {"5"}, "p2": {"2"}, "p3": {"3"}},
		"long":     {"p1": {"12"}, "p2": {"2"}, "p3": {"3"}},
	} {
		if _, good := CodeFrom(bad, codebreaker.Easy); good {
			t.Fatalf("%s accepted", name)
		}
	}
	if c, good := CodeFrom(url.Values{"p1": {"6"}, "p2": {"6"}, "p3": {"1"}, "p4": {"1"}}, codebreaker.Normal); !good || c != "6611" {
		t.Fatalf("normal: %q", c)
	}
}

func TestFeedbackTextAndExplain(t *testing.T) {
	if got := FeedbackText(1, 0); got != "1 Farbe am richtigen Platz, 0 richtige Farben am falschen Platz" {
		t.Fatalf("%q", got)
	}
	if s, _ := Explain(games.ErrInvalid); s != http.StatusBadRequest {
		t.Fatal("invalid")
	}
	if s, _ := Explain(games.ErrBusy); s != http.StatusConflict {
		t.Fatal("busy")
	}
	if s, _ := Explain(errors.New("disk")); s != http.StatusServiceUnavailable {
		t.Fatal("other")
	}
}
