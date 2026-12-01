// Package fourspage is the page of four in a row ("Vier gewinnt"): board,
// clocks, status and the forms for every action. It knows no session, store
// or authorization; callers authorize and pass the game as the store
// returned it.
//
// The page works without JavaScript: each column is a submit button of one
// form. The script adds a ticking clock, updates in place instead of loading
// a new page, and protection against a double tap; it decides nothing.
package fourspage

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strings"

	"github.com/pblumer/yapuno/internal/chess"
	"github.com/pblumer/yapuno/internal/chesspage"
	"github.com/pblumer/yapuno/internal/fontassets"
	"github.com/pblumer/yapuno/internal/fours"
	"github.com/pblumer/yapuno/internal/games"
	"github.com/pblumer/yapuno/internal/skin"
)

//go:embed fours.js
var script []byte

// JS is served as "<Assets>/fours.js": the tested pure helpers of the chess
// page (clock text, poll delay, poll and answer outcome), the in-place
// update of game pages and this page's script.
var JS = join(chesspage.UtilsJS, chesspage.LiveJS, script)

func join(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = append(append(out, p...), '\n')
	}
	return out
}

// Cell is one place on the board as shown.
type Cell struct {
	Side string // "y" (yellow, first), "r" (red) or ""
	Last bool   // the disc dropped last
	Win  bool   // part of the winning four
}

// Column is one column, its cells from the top down.
type Column struct {
	Number   string // "1" to "7"
	Cells    []Cell
	Label    string
	Playable bool
}

// Page is everything the page shows. Text is escaped by the template;
// PeerFigure MUST be trusted markup from appearance.FigureSVG.
type Page struct {
	Skin       string
	Peer       string
	PeerFigure template.HTML
	Home, Path string
	Assets     string
	HomeLabel  string
	CSRF       string
	ClientID   string
	Alert      string

	Title, Subtitle string
	Status, Detail  string
	ModeText        string
	ColorText       string
	Columns         []Column
	LastMove        string
	Live            bool
	You, Them       chesspage.Clock
	GameID          string
	Ply             int
	CanMove         bool
	CanAccept       bool
	CanWithdraw     bool
	CanResign       bool
	CanAbort        bool
	CanInvite       bool
	Modes           []chesspage.ModeOption
	ResignText      string
	Sig             string
	PollMS          int
	Practice        bool
	CanStart        bool
	CanTakeback     bool
	Levels, Colors  []chesspage.ModeOption
}

// Practice describes a game against the computer.
type Practice struct {
	Level       string
	CanTakeback bool
}

// Input is what Build needs. View is nil when there is no game yet.
type Input struct {
	View       *games.View
	Peer       string
	PeerFigure template.HTML
	Skin       string
	Home, Path string
	Assets     string
	HomeLabel  string
	CSRF       string
	ClientID   string
	Alert      string
	// Practice is set for a game against the computer; Peer is then the
	// computer's name as it starts a sentence.
	Practice *Practice
}

var colorNames = map[chess.Color]string{chess.White: "Gelb", chess.Black: "Rot"}

var modeTexts = map[games.Mode]string{
	games.Correspondence: "Fernspiel: einwerfen, wann es passt",
	games.Live5:          "Live: 5 Minuten pro Person, plus 3 Sekunden pro Zug",
}

var levelTexts = map[string]string{
	"easy":   "Leicht: Der Computer übersieht deine Drohungen",
	"medium": "Mittel: Der Computer schaut vier Steine voraus",
	"hard":   "Schwer: Der Computer schaut acht Steine voraus",
}

var levelNames = map[string]string{"easy": "leicht", "medium": "mittel", "hard": "schwer"}

func options(values []string, labels map[string]string, selected string) []chesspage.ModeOption {
	out := make([]chesspage.ModeOption, 0, len(values))
	for _, v := range values {
		out = append(out, chesspage.ModeOption{Value: v, Label: labels[v], Checked: v == selected})
	}
	return out
}

func modes(selected games.Mode) []chesspage.ModeOption {
	var out []chesspage.ModeOption
	for _, m := range games.Fours.Modes() {
		out = append(out, chesspage.ModeOption{Value: string(m), Label: modeTexts[m], Checked: m == selected})
	}
	return out
}

// board lays out the columns. Without a view the board is empty.
func board(v *games.View, canMove bool) []Column {
	pos := fours.NewPosition()
	var drops []int
	if v != nil {
		pos, drops = v.Fours, v.Drops
	}
	last := fours.Cell{Column: -1}
	if n := len(drops); n > 0 {
		c := drops[n-1]
		last = fours.Cell{Column: c, Row: fours.Rows - pos.Free(c) - 1}
	}
	win := map[fours.Cell]bool{}
	if w, line, ok := pos.Winner(); ok && w != fours.None {
		for _, c := range line {
			win[c] = true
		}
	}
	out := make([]Column, 0, fours.Columns)
	for col := 0; col < fours.Columns; col++ {
		c := Column{Number: fours.FormatMove(col), Playable: canMove && pos.Legal(col)}
		var stack []string
		inLine := false
		for row := fours.Rows - 1; row >= 0; row-- {
			cell := Cell{Last: last == fours.Cell{Column: col, Row: row}, Win: win[fours.Cell{Column: col, Row: row}]}
			switch pos.At(col, row) {
			case fours.First:
				cell.Side = "y"
			case fours.Second:
				cell.Side = "r"
			}
			inLine = inLine || cell.Win
			c.Cells = append(c.Cells, cell)
		}
		for row := 0; row < fours.Rows; row++ {
			switch pos.At(col, row) {
			case fours.First:
				stack = append(stack, "Gelb")
			case fours.Second:
				stack = append(stack, "Rot")
			}
		}
		c.Label = "Spalte " + c.Number + ": "
		switch free := pos.Free(col); {
		case len(stack) == 0:
			c.Label += "leer"
		case free == 0:
			c.Label += "von unten " + strings.Join(stack, ", ") + ". Voll"
		default:
			c.Label += fmt.Sprintf("von unten %s. Noch %d frei", strings.Join(stack, ", "), free)
		}
		if inLine {
			c.Label += ", Teil der Viererreihe"
		}
		if c.Playable {
			c.Label += ", hier einwerfen"
		}
		out = append(out, c)
	}
	return out
}

// lastMove says who dropped the last disc where.
func lastMove(v *games.View, peer string) string {
	n := len(v.Drops)
	if n == 0 {
		return ""
	}
	// White drops at even plies.
	mover := chess.White
	if (n-1)%2 == 1 {
		mover = chess.Black
	}
	who := peer
	if mover == v.YourColor {
		who = "Du"
	}
	return who + ": Spalte " + fours.FormatMove(v.Drops[n-1])
}

// Build turns a game, as the viewer sees it, into the page.
func Build(in Input) Page {
	p := Page{Skin: in.Skin, Peer: in.Peer, PeerFigure: in.PeerFigure, Home: in.Home, Path: in.Path, Assets: in.Assets,
		HomeLabel: in.HomeLabel, CSRF: in.CSRF, ClientID: in.ClientID, Alert: in.Alert, Sig: chesspage.Signature(in.View),
		PollMS: 4000, Title: "Vier gewinnt mit " + in.Peer, Subtitle: "Nur ihr zwei. Im Spiel gibt es keinen Chat.",
		ResignText: "Wenn du aufgibst, hat " + in.Peer + " gewonnen."}
	if p.HomeLabel == "" {
		p.HomeLabel = "Zurück zu deiner Crew"
	}
	if in.Practice != nil {
		return buildPractice(p, in)
	}
	v := in.View
	if v == nil {
		p.Status, p.Detail = "Ihr habt noch nie Vier gewinnt gespielt.", "Lade "+in.Peer+" zu einer Partie ein."
		p.CanInvite, p.Modes, p.Columns = true, modes(games.Correspondence), board(nil, false)
		return p
	}
	p.GameID, p.Ply, p.ModeText, p.ColorText = v.ID, len(v.Drops), modeTexts[v.Mode], colorNames[v.YourColor]
	p.LastMove = lastMove(v, in.Peer)
	if _, _, live := v.Mode.Clock(); live && v.Phase != games.Invited {
		p.Live = true
		you, them := v.White, v.Black
		if v.YourColor == chess.Black {
			you, them = them, you
		}
		p.You = chesspage.Clock{Name: "Du", Text: chesspage.FormatClock(you), MS: you.Milliseconds(), Running: v.Running == v.YourColor}
		p.Them = chesspage.Clock{Name: in.Peer, Text: chesspage.FormatClock(them), MS: them.Milliseconds(), Running: v.Running == v.YourColor.Other()}
	}
	switch v.Phase {
	case games.Invited:
		if v.YouInvited {
			p.Status = "Du hast " + in.Peer + " eingeladen."
			p.Detail = "Warte, bis " + in.Peer + " annimmt. " + p.ModeText + "."
			p.CanWithdraw = true
		} else {
			p.Status = in.Peer + " möchte mit dir Vier gewinnt spielen."
			p.Detail = p.ModeText + ". Du spielst " + p.ColorText + "."
			p.CanAccept = true
		}
	case games.Running:
		p.CanResign, p.CanAbort = true, len(v.Drops) < 2
		p.Detail = "Du spielst " + p.ColorText + ". " + p.ModeText + "."
		if v.YourTurn() {
			p.Status, p.CanMove = "Du bist am Zug. Tippe auf eine Spalte.", true
		} else {
			p.Status = in.Peer + " ist am Zug."
			if p.Live {
				p.PollMS = 1000
			}
		}
	case games.Finished:
		p.Status, p.Detail = endText(v, in.Peer), "Möchtest du nochmals spielen?"
		p.CanInvite, p.Modes = true, modes(v.Mode)
	}
	p.Columns = board(v, p.CanMove)
	return p
}

func buildPractice(p Page, in Input) Page {
	p.Practice, p.PollMS, p.Sig = true, 0, ""
	p.Title, p.Subtitle = "Vier gewinnt gegen den Computer", "Nur du und der Computer. Hier darfst du alles ausprobieren."
	p.ResignText = "Wenn du aufgibst, gewinnt der Computer."
	level := in.Practice.Level
	if level == "" {
		level = "easy"
	}
	p.Levels = options([]string{"easy", "medium", "hard"}, levelTexts, level)
	p.Colors = options([]string{"white", "black", "random"},
		map[string]string{"white": "Gelb: du beginnst", "black": "Rot: der Computer beginnt", "random": "Zufall"}, "white")
	v := in.View
	if v == nil {
		p.Status, p.Detail = "Vier gewinnt gegen den Computer.", "Wähle, wie stark der Computer spielen soll, und wer beginnt."
		p.CanStart, p.Columns = true, board(nil, false)
		return p
	}
	p.Ply, p.ColorText, p.LastMove = len(v.Drops), colorNames[v.YourColor], lastMove(v, in.Peer)
	p.CanTakeback = in.Practice.CanTakeback
	if v.Phase == games.Finished {
		p.Status, p.Detail, p.CanStart = endText(v, in.Peer), "Nochmals? Du kannst auch deinen letzten Stein zurücknehmen.", true
		if !p.CanTakeback {
			p.Detail = "Möchtest du nochmals spielen?"
		}
		p.Columns = board(v, false)
		return p
	}
	p.CanResign = true
	p.Detail = "Du spielst " + p.ColorText + ". Stufe: " + levelNames[in.Practice.Level] + "."
	if v.YourTurn() {
		p.Status, p.CanMove = "Du bist am Zug. Tippe auf eine Spalte.", true
	}
	p.Columns = board(v, p.CanMove)
	return p
}

func endText(v *games.View, peer string) string {
	won := v.Winner != chess.NoColor && v.Winner == v.YourColor
	lost := v.Winner != chess.NoColor && v.Winner != v.YourColor
	switch v.End {
	case games.EndFour:
		if won {
			return "Vier in einer Reihe! Du hast gewonnen."
		}
		return "Vier in einer Reihe. " + peer + " hat gewonnen."
	case games.EndFull:
		return "Das Brett ist voll. Unentschieden."
	case games.EndResigned:
		if won {
			return peer + " hat aufgegeben. Du hast gewonnen."
		}
		return "Du hast aufgegeben. " + peer + " hat gewonnen."
	case games.EndTimeout:
		switch {
		case won:
			return "Die Zeit von " + peer + " ist abgelaufen. Du hast gewonnen."
		case lost:
			return "Deine Zeit ist abgelaufen. " + peer + " hat gewonnen."
		}
		return "Die Zeit ist abgelaufen. Unentschieden."
	case games.EndDeclined:
		if v.YouInvited {
			return peer + " hat die Einladung abgelehnt."
		}
		return "Du hast die Einladung abgelehnt."
	case games.EndWithdrawn:
		return "Die Einladung wurde zurückgezogen."
	case games.EndExpired:
		return "Die Einladung ist abgelaufen."
	case games.EndAbandoned:
		return "Die Partie ist eingeschlafen: 30 Tage lang hat niemand eingeworfen."
	case games.EndAborted:
		return "Die Partie wurde abgebrochen."
	}
	return "Die Partie ist zu Ende."
}

// Explain maps a store error to a status and a German message.
func Explain(err error, kind games.ActionKind) (int, string) {
	switch {
	case errors.Is(err, games.ErrIllegal):
		return http.StatusUnprocessableEntity, "Diese Spalte ist voll. Wähle eine andere."
	case errors.Is(err, games.ErrInvalid) && kind == games.Move:
		return http.StatusBadRequest, "Diese Spalte gibt es nicht. Tippe auf eine der sieben Spalten."
	}
	return chesspage.Explain(err, kind)
}

// Render writes the page. It writes nothing when it returns an error.
func Render(w http.ResponseWriter, status int, p Page) error {
	catalog := skin.Catalog()
	def := skin.Resolve(p.Skin, catalog, catalog["classic"])
	tokens, err := skin.CSSVariables(def)
	if err != nil {
		return err
	}
	decls := strings.TrimSuffix(strings.TrimPrefix(tokens, ":root{"), "}")
	var out bytes.Buffer
	if err := page.Execute(&out, struct {
		Page
		Skin string
		// Validated first-party skin tokens and fixed component rules only.
		CSS template.CSS
	}{Page: p, Skin: def.ID, CSS: template.CSS(fontassets.FaceCSS(def.Typography.Heading, def.Typography.Body) + ".yp-play{" + decls + "}\n" + pageCSS)}); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(out.Bytes())
	return nil
}

// Seven columns span the full width on small phones, so each stays at
// least 44 CSS px wide from a 308 px viewport on.
const pageCSS = `body{margin:0}
.yp-play{box-sizing:border-box;min-height:100vh;background-color:var(--yp-bg);background-image:var(--yp-wallpaper);background-size:var(--yp-wallpaper-size);color:var(--yp-text);font-family:var(--yp-font-body);font-size:var(--yp-font-size);line-height:1.4;padding-bottom:max(1.5rem,env(safe-area-inset-bottom))}
.yp-play *{box-sizing:border-box}
.yp-sr{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}
.yp-head{display:flex;align-items:center;gap:.5rem;padding:.6rem;padding-top:max(.6rem,env(safe-area-inset-top));background:var(--yp-surface);border-bottom:1px solid var(--yp-line)}
.yp-back{flex:none;display:grid;place-items:center;min-width:44px;min-height:44px;border-radius:var(--yp-radius);color:var(--yp-accent-text);font-weight:800;text-decoration:none}
.yp-head svg{flex:none}
.yp-head h1{font-family:var(--yp-font-heading);font-size:1.15rem;margin:0;overflow-wrap:anywhere}
.yp-head p{margin:0;font-size:.8rem;color:var(--yp-text-muted)}
.yp-wrap{max-width:30rem;margin:0 auto}
.yp-pad{padding:0 1rem}
.yp-status{margin:.9rem 0 .2rem;font-weight:800;font-size:1.1rem}
.yp-detail{margin:0 0 .8rem;color:var(--yp-text-muted)}
.yp-alert{margin:.8rem 1rem;padding:.7rem .9rem;border-radius:var(--yp-radius);background:var(--yp-surface);border:2px solid var(--yp-danger-text);font-weight:700}
.yp-clock{display:flex;justify-content:space-between;align-items:center;margin:.35rem 1rem;padding:.4rem .8rem;border-radius:var(--yp-radius);background:var(--yp-surface);border:2px solid var(--yp-line);font-weight:700}
.yp-clock time{font-variant-numeric:tabular-nums;font-size:1.25rem}
.yp-clock.yp-running{border-color:var(--yp-accent);box-shadow:inset 0 0 0 2px var(--yp-accent)}
.yp-clock.yp-low time{color:var(--yp-danger-text)}
.yp-board{display:grid;grid-template-columns:repeat(7,1fr);gap:0;width:min(100vw,28rem);margin:.4rem auto;padding:4px;border-radius:12px;background:#1b4f9c;touch-action:manipulation}
.yp-board form{display:contents}
.yp-play .yp-col{display:grid;grid-template-rows:repeat(6,1fr);gap:4px;min-width:44px;min-height:0;margin:0;padding:3px;border:0;border-radius:8px;background:transparent;cursor:pointer;-webkit-tap-highlight-color:transparent}
.yp-play .yp-col:disabled{cursor:default}
.yp-play .yp-col:not(:disabled):hover,.yp-play .yp-col:not(:disabled):active{background:rgba(255,255,255,.18)}
.yp-play .yp-col:focus-visible{outline:3px solid #fff;outline-offset:-3px}
.yp-cell{display:block;aspect-ratio:1/1;border-radius:50%;background:var(--yp-bg);box-shadow:inset 0 2px 3px rgba(0,0,0,.35)}
.yp-cell.yp-y{background:#f4c20d;box-shadow:inset 0 -3px 0 rgba(0,0,0,.25)}
.yp-cell.yp-r{background:#d62828;box-shadow:inset 0 -3px 0 rgba(0,0,0,.3)}
.yp-cell.yp-last{outline:3px solid #fff;outline-offset:-6px}
.yp-cell.yp-win{box-shadow:0 0 0 4px #2e7d32,inset 0 0 0 4px #fff}
.yp-numbers{display:grid;grid-template-columns:repeat(7,1fr);width:min(100vw,28rem);margin:0 auto;padding:0 4px;text-align:center;font-weight:700;color:var(--yp-text-muted)}
.yp-legend{display:flex;gap:1rem;flex-wrap:wrap;margin:.4rem 0}
.yp-legend span{display:inline-flex;align-items:center;gap:.4rem}
.yp-dot{display:inline-block;width:1.1rem;height:1.1rem;border-radius:50%}
.yp-dot.yp-y{background:#f4c20d}
.yp-dot.yp-r{background:#d62828}
.yp-last-move{margin:.4rem 0;font-weight:600}
.yp-actions{display:flex;flex-wrap:wrap;gap:.5rem;margin:.8rem 0}
.yp-actions form{margin:0}
.yp-play button.yp-btn{min-height:48px;padding:.6rem 1rem;border:2px solid var(--yp-text-muted);border-radius:var(--yp-radius);background:var(--yp-bg);color:var(--yp-text);font:inherit;font-weight:700;cursor:pointer}
.yp-play button.yp-primary{border-color:var(--yp-accent);background:var(--yp-accent);color:var(--yp-on-accent)}
.yp-play button.yp-danger{border-color:var(--yp-danger-text);color:var(--yp-danger-text)}
.yp-play details{margin:.8rem 0;padding:.6rem .8rem;border-radius:var(--yp-radius);background:var(--yp-surface)}
.yp-play summary{min-height:44px;display:flex;align-items:center;font-weight:700;cursor:pointer}
.yp-modes{border:0;margin:0;padding:0}
.yp-choice{display:flex;align-items:center;gap:.6rem;min-height:48px;margin:.3rem 0;padding:.3rem .6rem;border:2px solid var(--yp-line);border-radius:var(--yp-radius);background:var(--yp-bg);font-weight:600}
.yp-choice input{width:1.3rem;height:1.3rem;flex:none}
.yp-note{color:var(--yp-text-muted);font-size:.9rem}
.yp-play button:focus-visible,.yp-back:focus-visible,.yp-play summary:focus-visible,.yp-play input:focus-visible{outline:3px solid var(--yp-focus);outline-offset:2px}
@media (prefers-reduced-motion:reduce){.yp-play *{transition:none!important}}
`

var page = template.Must(template.New("fours").Funcs(template.FuncMap{"args": func(p Page, kind, label, class string) actArgs {
	return actArgs{Page: p, Kind: kind, Label: label, Class: class}
}}).Parse(`<!doctype html><html lang="de"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover"><meta name="referrer" content="no-referrer"><title>Yapuno – {{.Title}}</title><style>{{.CSS}}</style></head><body>
<main class="yp-play" id="yp-play" data-yp-skin="{{.Skin}}" data-sig="{{.Sig}}" data-state="{{.Path}}/state" data-home="{{.Home}}" data-poll="{{.PollMS}}">
<header class="yp-head"><a class="yp-back" href="{{.Home}}" aria-label="{{.HomeLabel}}">←</a>{{.PeerFigure}}<div><h1>{{.Title}}</h1><p>{{.Subtitle}}</p></div></header>
<div class="yp-wrap">
{{if .Alert}}<p class="yp-alert" role="alert">{{.Alert}}</p>{{end}}
<div class="yp-pad" aria-live="polite"><p class="yp-status" id="yp-status">{{.Status}}</p><p class="yp-detail" id="yp-detail">{{.Detail}}</p></div>
{{if .Live}}<p class="yp-clock{{if .Them.Running}} yp-running{{end}}" id="yp-clock-them" data-ms="{{.Them.MS}}" data-running="{{.Them.Running}}"><span>{{.Them.Name}}</span><time>{{.Them.Text}}</time></p>{{end}}
<div class="yp-board" role="group" aria-label="Spielbrett mit sieben Spalten{{if .ColorText}}, du spielst {{.ColorText}}{{end}}"><form method="post" action="{{.Path}}/act" id="yp-drop"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><input type="hidden" name="client_id" value="{{.ClientID}}"><input type="hidden" name="game" value="{{.GameID}}"><input type="hidden" name="kind" value="move"><input type="hidden" name="ply" value="{{.Ply}}">{{range .Columns}}<button type="submit" class="yp-col" name="move" value="{{.Number}}" aria-label="{{.Label}}"{{if not .Playable}} disabled{{end}}>{{range .Cells}}<span class="yp-cell{{if .Side}} yp-{{.Side}}{{end}}{{if .Last}} yp-last{{end}}{{if .Win}} yp-win{{end}}" aria-hidden="true"></span>{{end}}</button>{{end}}</form></div>
<div class="yp-numbers" aria-hidden="true">{{range .Columns}}<span>{{.Number}}</span>{{end}}</div>
{{if .Live}}<p class="yp-clock{{if .You.Running}} yp-running{{end}}" id="yp-clock-you" data-ms="{{.You.MS}}" data-running="{{.You.Running}}"><span>{{.You.Name}}</span><time>{{.You.Text}}</time></p>{{end}}
<div class="yp-pad">
<p class="yp-legend"><span><i class="yp-dot yp-y" aria-hidden="true"></i>Gelb beginnt</span><span><i class="yp-dot yp-r" aria-hidden="true"></i>Rot</span></p>
{{if .LastMove}}<p class="yp-last-move">{{.LastMove}}</p>{{end}}
{{if or .CanAccept .CanWithdraw .CanAbort .CanTakeback}}<div class="yp-actions">
{{if .CanTakeback}}{{template "ply" (args .Page "takeback" "Zug zurücknehmen" "")}}{{end}}
{{if .CanAccept}}{{template "act" (args .Page "accept" "Annehmen" "yp-primary")}}{{template "act" (args .Page "decline" "Ablehnen" "")}}{{end}}
{{if .CanWithdraw}}{{template "act" (args .Page "withdraw" "Einladung zurückziehen" "")}}{{end}}
{{if .CanAbort}}{{template "act" (args .Page "abort" "Partie abbrechen" "")}}{{end}}
</div>{{end}}
{{if .CanResign}}<details><summary>Aufgeben</summary><p>{{.ResignText}}</p>{{template "act" (args .Page "resign" "Ja, ich gebe auf" "yp-danger")}}</details>{{end}}
{{if .CanInvite}}<form method="post" action="{{.Path}}/invite"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><input type="hidden" name="client_id" value="{{.ClientID}}"><fieldset class="yp-modes"><legend class="yp-status">Wie wollt ihr spielen?</legend>{{range .Modes}}<label class="yp-choice"><input type="radio" name="mode" value="{{.Value}}"{{if .Checked}} checked{{end}} required> <span>{{.Label}}</span></label>{{end}}</fieldset><p class="yp-note">Wer beginnt, entscheidet der Zufall. Wer zuerst vier Steine in einer Reihe hat, waagrecht, senkrecht oder schräg, gewinnt.</p><p><button class="yp-btn yp-primary" type="submit">{{.Peer}} einladen</button></p></form>{{end}}
{{if .CanStart}}<form method="post" action="{{.Path}}/start"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><input type="hidden" name="client_id" value="{{.ClientID}}"><fieldset class="yp-modes"><legend class="yp-status">Wie stark soll der Computer spielen?</legend>{{range .Levels}}<label class="yp-choice"><input type="radio" name="level" value="{{.Value}}"{{if .Checked}} checked{{end}} required> <span>{{.Label}}</span></label>{{end}}</fieldset><fieldset class="yp-modes"><legend class="yp-status">Wer beginnt?</legend>{{range .Colors}}<label class="yp-choice"><input type="radio" name="color" value="{{.Value}}"{{if .Checked}} checked{{end}} required> <span>{{.Label}}</span></label>{{end}}</fieldset><p><button class="yp-btn yp-primary" type="submit">Neues Spiel</button></p></form>{{end}}
<p class="yp-note">Das hier ist eine Vorschau.</p>
</div></div></main>
<script src="{{.Assets}}/fours.js" defer></script>
</body></html>{{define "act"}}<form method="post" action="{{.Page.Path}}/act"><input type="hidden" name="csrf_token" value="{{.Page.CSRF}}"><input type="hidden" name="client_id" value="{{.Page.ClientID}}"><input type="hidden" name="game" value="{{.Page.GameID}}"><input type="hidden" name="kind" value="{{.Kind}}"><button type="submit" class="yp-btn{{if .Class}} {{.Class}}{{end}}">{{.Label}}</button></form>{{end}}{{define "ply"}}<form method="post" action="{{.Page.Path}}/act"><input type="hidden" name="csrf_token" value="{{.Page.CSRF}}"><input type="hidden" name="client_id" value="{{.Page.ClientID}}"><input type="hidden" name="game" value="{{.Page.GameID}}"><input type="hidden" name="kind" value="{{.Kind}}"><input type="hidden" name="ply" value="{{.Page.Ply}}"><button type="submit" class="yp-btn">{{.Label}}</button></form>{{end}}`))

type actArgs struct {
	Page               Page
	Kind, Label, Class string
}
