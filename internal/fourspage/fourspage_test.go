package fourspage

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pblumer/yapuno/internal/chess"
	"github.com/pblumer/yapuno/internal/fours"
	"github.com/pblumer/yapuno/internal/games"
	"github.com/pblumer/yapuno/internal/play"
)

func view(t *testing.T, color chess.Color, cols ...int) *games.View {
	t.Helper()
	p := fours.NewPosition()
	for _, c := range cols {
		var err error
		if p, err = p.Play(c); err != nil {
			t.Fatalf("play %v: %v", cols, err)
		}
	}
	turn := chess.White
	if p.Turn() == fours.Second {
		turn = chess.Black
	}
	return &games.View{ID: strings.Repeat("a", 32), Game: play.GameFours, Scope: strings.Repeat("c", 32), Mode: games.Correspondence,
		Phase: games.Running, YourColor: color, Turn: turn, Fours: p, Drops: cols, Version: uint64(2 + len(cols))}
}

func input(v *games.View) Input {
	return Input{View: v, Peer: "Mia", Home: "/child", Path: "/child/fours/" + strings.Repeat("c", 32), Assets: "/child",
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

func TestBoardColumnsAndLabels(t *testing.T) {
	p := Build(input(view(t, chess.White, 3, 3, 0)))
	if len(p.Columns) != fours.Columns || p.Columns[0].Number != "1" || p.Columns[6].Number != "7" {
		t.Fatalf("columns: %+v", p.Columns)
	}
	// Cells run from the top down: the bottom cell is last.
	c := p.Columns[3]
	if len(c.Cells) != fours.Rows || c.Cells[5].Side != "y" || c.Cells[4].Side != "r" || c.Cells[3].Side != "" {
		t.Fatalf("column 4: %+v", c.Cells)
	}
	if c.Label != "Spalte 4: von unten Gelb, Rot. Noch 4 frei" {
		t.Fatalf("label: %q", c.Label)
	}
	if !p.Columns[0].Cells[5].Last || p.Columns[3].Cells[4].Last {
		t.Fatal("only the last disc is marked")
	}
	if p.Columns[1].Label != "Spalte 2: leer" {
		t.Fatalf("empty column label: %q", p.Columns[1].Label)
	}
	if p.CanMove || p.Status != "Mia ist am Zug." || p.Columns[1].Playable {
		t.Fatalf("not your turn: %+v", p)
	}
	if p.LastMove != "Du: Spalte 1" {
		t.Fatalf("last move: %q", p.LastMove)
	}
	mine := Build(input(view(t, chess.Black, 3, 3, 0)))
	if !mine.CanMove || mine.Status != "Du bist am Zug. Tippe auf eine Spalte." || !mine.Columns[1].Playable || mine.LastMove != "Mia: Spalte 1" {
		t.Fatalf("your turn: %+v", mine)
	}
	if mine.Columns[3].Label != "Spalte 4: von unten Gelb, Rot. Noch 4 frei, hier einwerfen" {
		t.Fatalf("playable label: %q", mine.Columns[3].Label)
	}
	if mine.Ply != 3 || mine.ColorText != "Rot" || !strings.Contains(mine.Detail, "Du spielst Rot") {
		t.Fatalf("ply and colour: %d %q %q", mine.Ply, mine.ColorText, mine.Detail)
	}
}

func TestFullColumnIsNotPlayable(t *testing.T) {
	p := Build(input(view(t, chess.White, 2, 2, 2, 2, 2, 2)))
	if p.Columns[2].Playable || p.Columns[2].Label != "Spalte 3: von unten Gelb, Rot, Gelb, Rot, Gelb, Rot. Voll" {
		t.Fatalf("full column: %+v", p.Columns[2])
	}
	if !p.Columns[3].Playable {
		t.Fatal("other columns stay playable")
	}
}

func TestWinIsShownWithItsLine(t *testing.T) {
	v := view(t, chess.Black, 0, 0, 1, 1, 2, 2, 3)
	v.Phase, v.End, v.Winner = games.Finished, games.EndFour, chess.White
	p := Build(input(v))
	if p.Status != "Vier in einer Reihe. Mia hat gewonnen." || p.CanMove || !p.CanInvite {
		t.Fatalf("lost: %+v", p)
	}
	for col := 0; col < 4; col++ {
		if !p.Columns[col].Cells[5].Win {
			t.Fatalf("column %d bottom must be marked", col+1)
		}
	}
	if p.Columns[0].Cells[4].Win || !strings.Contains(p.Columns[0].Label, "Teil der Viererreihe") {
		t.Fatalf("label: %q", p.Columns[0].Label)
	}
	v.YourColor = chess.White
	if got := Build(input(v)).Status; got != "Vier in einer Reihe! Du hast gewonnen." {
		t.Fatalf("won: %q", got)
	}
	v.End, v.Winner = games.EndFull, chess.NoColor
	if got := Build(input(v)).Status; got != "Das Brett ist voll. Unentschieden." {
		t.Fatalf("draw: %q", got)
	}
}

func TestInvitationsAndActions(t *testing.T) {
	p := Build(input(nil))
	if !p.CanInvite || len(p.Modes) != 2 || p.Modes[0].Value != string(games.Correspondence) || !p.Modes[0].Checked {
		t.Fatalf("no game: %+v", p)
	}
	html := render(t, p)
	for _, want := range []string{`action="/child/fours/` + strings.Repeat("c", 32) + `/invite"`, `value="live-5"`, "Mia einladen", "Vier gewinnt mit Mia"} {
		if !strings.Contains(html, want) {
			t.Fatalf("missing %q", want)
		}
	}
	if strings.Contains(html, `name="tips"`) {
		t.Fatal("four in a row has no tips")
	}
	v := view(t, chess.Black)
	v.Phase = games.Invited
	if p := Build(input(v)); !p.CanAccept || p.Status != "Mia möchte mit dir Vier gewinnt spielen." {
		t.Fatalf("invited: %+v", p)
	}
	v.YouInvited = true
	if p := Build(input(v)); !p.CanWithdraw || p.CanAccept {
		t.Fatalf("inviter: %+v", p)
	}
	running := Build(input(view(t, chess.White, 3)))
	if !running.CanResign || !running.CanAbort {
		t.Fatalf("running: %+v", running)
	}
	if Build(input(view(t, chess.White, 3, 3))).CanAbort {
		t.Fatal("no abort after both moved")
	}
}

func TestRenderedBoardPostsColumns(t *testing.T) {
	html := render(t, Build(input(view(t, chess.White))))
	for _, want := range []string{
		`<form method="post" action="/child/fours/` + strings.Repeat("c", 32) + `/act" id="yp-drop">`,
		`name="kind" value="move"`, `name="ply" value="0"`, `name="game" value="` + strings.Repeat("a", 32) + `"`,
		`<button type="submit" class="yp-col" name="move" value="4" aria-label="Spalte 4: leer, hier einwerfen">`,
		`src="/child/fours.js"`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("missing %q in %s", want, html)
		}
	}
	waiting := render(t, Build(input(view(t, chess.White, 3))))
	if !strings.Contains(waiting, `value="4" aria-label="Spalte 4: von unten Gelb. Noch 5 frei" disabled>`) {
		t.Fatal("columns are disabled while the other player moves")
	}
}

func TestPractice(t *testing.T) {
	in := input(nil)
	in.Peer, in.Path, in.Practice = "Der Computer", "/child/fours-practice", &Practice{}
	p := Build(in)
	if !p.CanStart || p.CanInvite || p.PollMS != 0 || len(p.Levels) != 3 || len(p.Colors) != 3 {
		t.Fatalf("practice start: %+v", p)
	}
	in.View, in.Practice = view(t, chess.White, 3, 2), &Practice{Level: "hard", CanTakeback: true}
	p = Build(in)
	if !p.CanMove || !p.CanTakeback || !p.CanResign || p.CanAbort || !strings.Contains(p.Detail, "schwer") {
		t.Fatalf("practice running: %+v", p)
	}
	html := render(t, p)
	if !strings.Contains(html, `action="/child/fours-practice/act"`) || !strings.Contains(html, "Zug zurücknehmen") {
		t.Fatal("practice forms")
	}
}

func TestLiveClocks(t *testing.T) {
	v := view(t, chess.White, 3, 2)
	v.Mode, v.White, v.Black, v.Running = games.Live5, 90e9, 30e9, chess.White
	p := Build(input(v))
	if !p.Live || p.You.Text != "1:30" || !p.You.Running || p.Them.Text != "0:30" || p.PollMS != 4000 {
		t.Fatalf("clocks: %+v", p)
	}
}

func TestExplain(t *testing.T) {
	if s, msg := Explain(games.ErrIllegal, games.Move); s != http.StatusUnprocessableEntity || !strings.Contains(msg, "voll") {
		t.Fatalf("illegal: %d %q", s, msg)
	}
	if s, msg := Explain(games.ErrInvalid, games.Move); s != http.StatusBadRequest || !strings.Contains(msg, "Spalte") {
		t.Fatalf("invalid: %d %q", s, msg)
	}
	if s, _ := Explain(games.ErrBusy, ""); s != http.StatusConflict {
		t.Fatalf("busy: %d", s)
	}
	if s, _ := Explain(errors.New("disk"), ""); s != http.StatusServiceUnavailable {
		t.Fatalf("other: %d", s)
	}
}

// Four in a row (and the code-breaking game, which serves the same script)
// updates in place like chess and never reloads by itself.
func TestScriptUpdatesInPlace(t *testing.T) {
	script := string(JS)
	if strings.Contains(script, "location.reload") || strings.Contains(script, "innerHTML") || strings.Contains(script, "eval(") {
		t.Error("script reloads or injects markup")
	}
	for _, want := range []string{"YapunoChess", "globalThis.YapunoLive", "live.start(", "afterFetch("} {
		if !strings.Contains(script, want) {
			t.Errorf("script lacks %s", want)
		}
	}
}
