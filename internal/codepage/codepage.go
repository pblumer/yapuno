// Package codepage is the page of the code-breaking game ("Codeknacker"):
// a duel of two people or a game against a code the computer chose. It
// knows no session, store or authorization; callers authorize and pass
// what the store returned.
//
// The page works without JavaScript: a code is chosen with one group of
// radio buttons per place and posted with a form. The script only posts the
// forms in the background and updates the page in place when the duel
// changes, keeping an unsent choice; it decides nothing.
package codepage

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/pblumer/yapuno/internal/chesspage"
	"github.com/pblumer/yapuno/internal/codebreaker"
	"github.com/pblumer/yapuno/internal/codegames"
	"github.com/pblumer/yapuno/internal/fontassets"
	"github.com/pblumer/yapuno/internal/fourspage"
	"github.com/pblumer/yapuno/internal/games"
	"github.com/pblumer/yapuno/internal/practice"
	"github.com/pblumer/yapuno/internal/skin"
)

// JS is served as "<Assets>/code.js". The page script of four in a row only
// polls, updates the page in place, ticks clocks (there are none here) and
// guards against a double tap, so it is shared.
var JS = fourspage.JS

// ColorNames are the colours by their digit.
var ColorNames = []string{"", "Rot", "Gelb", "Grün", "Blau", "Orange", "Lila"}

// Peg is one coloured place as shown.
type Peg struct {
	Digit string
	Name  string
}

// Row is one guess with its feedback.
type Row struct {
	N           int
	Pegs        []Peg
	Exact, Near int
	Text        string
}

// Choice is one colour of one place in a picker.
type Choice struct {
	Digit, Name string
	Checked     bool
}

// Place is one place of a picker.
type Place struct {
	N       int
	Field   string
	Choices []Choice
}

// Picker is a form part to choose a code.
type Picker struct {
	Legend string
	Places []Place
	Note   string
}

// Option is a radio choice of a form.
type Option struct {
	Value, Label string
	Checked      bool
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
	LevelText       string
	GameID          string
	Count           int

	YourSecret  []Peg
	TheirSecret []Peg
	YourRows    []Row
	TheirRows   []Row
	TheirText   string

	// Forms: invite (choose a level, then a secret), accept, guess.
	CanInvite   bool
	Levels      []Option
	LevelValue  string
	InviteCode  *Picker
	CanAccept   bool
	AcceptCode  *Picker
	CanGuess    bool
	GuessCode   *Picker
	CanWithdraw bool
	CanResign   bool
	ResignText  string

	// Practice against the computer.
	Practice  bool
	CanStart  bool
	CanGiveUp bool

	Sig    string
	PollMS int
}

func pegs(c codebreaker.Code) []Peg {
	if len(c) == 0 {
		return nil
	}
	out := make([]Peg, 0, len(c))
	for _, x := range c {
		out = append(out, Peg{Digit: strconv.Itoa(int(x)), Name: ColorNames[x]})
	}
	return out
}

// FeedbackText says what a guess achieved, in words.
func FeedbackText(exact, near int) string {
	part := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", n, many)
	}
	return part(exact, "Farbe am richtigen Platz", "Farben am richtigen Platz") + ", " +
		part(near, "richtige Farbe am falschen Platz", "richtige Farben am falschen Platz")
}

func rows(fb []codebreaker.Feedback) []Row {
	out := make([]Row, 0, len(fb))
	for i, f := range fb {
		out = append(out, Row{N: i + 1, Pegs: pegs(f.Guess), Exact: f.Exact, Near: f.Near, Text: FeedbackText(f.Exact, f.Near)})
	}
	return out
}

// picker builds a code chooser; preset (may be nil) is checked.
func picker(l codebreaker.Level, legend string, preset codebreaker.Code) *Picker {
	p := &Picker{Legend: legend}
	if !l.Repeats {
		p.Note = "Jede Farbe darf nur einmal vorkommen."
	}
	for i := 0; i < l.Pegs; i++ {
		place := Place{N: i + 1, Field: fmt.Sprintf("p%d", i+1)}
		for x := 1; x <= l.Colors; x++ {
			place.Choices = append(place.Choices, Choice{Digit: strconv.Itoa(x), Name: ColorNames[x],
				Checked: len(preset) == l.Pegs && int(preset[i]) == x})
		}
		p.Places = append(p.Places, place)
	}
	return p
}

// LevelText describes a level.
func LevelText(l codebreaker.Level) string {
	repeat := "jede Farbe höchstens einmal"
	if l.Repeats {
		repeat = "Farben dürfen doppelt vorkommen"
	}
	name := "Leicht"
	if l.Name == codebreaker.Normal.Name {
		name = "Normal"
	}
	return fmt.Sprintf("%s: %d Stellen aus %d Farben, %s, %d Versuche", name, l.Pegs, l.Colors, repeat, l.Attempts)
}

func levels(selected string) []Option {
	out := make([]Option, 0, 2)
	for _, l := range []codebreaker.Level{codebreaker.Easy, codebreaker.Normal} {
		out = append(out, Option{Value: l.Name, Label: LevelText(l), Checked: l.Name == selected})
	}
	return out
}

// Input is what Build needs. View is nil when there is no duel yet.
type Input struct {
	View       *codegames.View
	Peer       string
	PeerFigure template.HTML
	Skin       string
	Home, Path string
	Assets     string
	HomeLabel  string
	CSRF       string
	ClientID   string
	Alert      string
	// Level is the level chosen for a new invitation; "" means easy.
	Level string
}

func signature(v *codegames.View) string {
	if v == nil {
		return "none"
	}
	return fmt.Sprintf("%s.%d.%d.%s", v.ID, v.Version, v.Phase, v.End)
}

// Build turns a duel, as the viewer sees it, into the page.
func Build(in Input) Page {
	p := Page{Skin: in.Skin, Peer: in.Peer, PeerFigure: in.PeerFigure, Home: in.Home, Path: in.Path, Assets: in.Assets,
		HomeLabel: in.HomeLabel, CSRF: in.CSRF, ClientID: in.ClientID, Alert: in.Alert, Sig: signature(in.View), PollMS: 4000,
		Title: "Codeknacker mit " + in.Peer, Subtitle: "Ihr knackt gegenseitig eure Geheimcodes. Im Spiel gibt es keinen Chat.",
		ResignText: "Wenn du aufgibst, hat " + in.Peer + " gewonnen."}
	if p.HomeLabel == "" {
		p.HomeLabel = "Zurück zu deiner Crew"
	}
	v := in.View
	newInvite := func(detail string) {
		level, ok := codebreaker.LevelByName(in.Level)
		if !ok {
			level = codebreaker.Easy
		}
		p.CanInvite, p.Levels, p.LevelValue = true, levels(level.Name), level.Name
		p.InviteCode = picker(level, "Dein Geheimcode für "+in.Peer, nil)
		p.Detail = detail
	}
	if v == nil {
		p.Status = "Ihr habt noch nie Codeknacker gespielt."
		newInvite("Lege einen Geheimcode fest und lade " + in.Peer + " ein. " + in.Peer + " legt dann einen Code für dich fest.")
		return p
	}
	p.GameID, p.LevelText, p.Count = v.ID, LevelText(v.Level), len(v.YourGuesses)
	p.YourSecret, p.TheirSecret = pegs(v.YourSecret), pegs(v.TheirSecret)
	p.YourRows, p.TheirRows = rows(v.YourGuesses), rows(v.TheirGuesses)
	switch v.Phase {
	case games.Invited:
		if v.YouInvited {
			p.Status = "Du hast " + in.Peer + " eingeladen."
			p.Detail = "Warte, bis " + in.Peer + " annimmt. " + p.LevelText + "."
			p.CanWithdraw = true
		} else {
			p.Status = in.Peer + " möchte mit dir Codeknacker spielen."
			p.Detail = p.LevelText + ". " + in.Peer + " hat schon einen Code für dich. Lege jetzt deinen Code fest."
			p.CanAccept, p.AcceptCode = true, picker(v.Level, "Dein Geheimcode für "+in.Peer, nil)
		}
	case games.Running:
		p.CanResign = true
		p.TheirText = progress(in.Peer, len(v.TheirGuesses), v.TheyCracked, v.TheyDone)
		switch {
		case !v.YouDone:
			p.Status = fmt.Sprintf("Knacke den Code von %s. Noch %d Versuche.", in.Peer, v.YourLeft)
			p.Detail = p.LevelText + "."
			var last codebreaker.Code
			if n := len(v.YourGuesses); n > 0 {
				last = v.YourGuesses[n-1].Guess
			}
			p.CanGuess, p.GuessCode = true, picker(v.Level, "Dein Versuch", last)
		case v.YouCracked:
			p.Status = cracked(len(v.YourGuesses)) + " Warte auf " + in.Peer + "."
		default:
			p.Status = "Deine Versuche sind aufgebraucht. Warte auf " + in.Peer + "."
		}
	case games.Finished:
		p.Status = endText(v, in.Peer)
		p.TheirText = progress(in.Peer, len(v.TheirGuesses), v.TheyCracked, true)
		newInvite("Möchtest du nochmals spielen?")
		p.InviteCode.Legend = "Dein neuer Geheimcode für " + in.Peer
	}
	return p
}

// cracked praises a cracked code.
func cracked(n int) string {
	if n == 1 {
		return "Geknackt, mit dem ersten Versuch!"
	}
	return fmt.Sprintf("Geknackt, mit %d Versuchen!", n)
}

func progress(peer string, n int, cracked, done bool) string {
	switch {
	case cracked && n == 1:
		return peer + " hat deinen Code mit 1 Versuch geknackt."
	case cracked:
		return fmt.Sprintf("%s hat deinen Code mit %d Versuchen geknackt.", peer, n)
	case done:
		return peer + " hat deinen Code nicht geknackt."
	case n == 0:
		return peer + " hat noch nicht geraten."
	case n == 1:
		return peer + " hat 1 Versuch gemacht."
	}
	return fmt.Sprintf("%s hat %d Versuche gemacht.", peer, n)
}

func endText(v *codegames.View, peer string) string {
	switch v.End {
	case codegames.EndCompared:
		switch v.Result {
		case codegames.Won:
			return "Du hast gewonnen! Du hast weniger Versuche gebraucht."
		case codegames.Lost:
			return peer + " hat gewonnen."
		}
		return "Unentschieden."
	case codegames.EndResigned:
		if v.Result == codegames.Won {
			return peer + " hat aufgegeben. Du hast gewonnen."
		}
		return "Du hast aufgegeben. " + peer + " hat gewonnen."
	case codegames.EndDeclined:
		if v.YouInvited {
			return peer + " hat die Einladung abgelehnt."
		}
		return "Du hast die Einladung abgelehnt."
	case codegames.EndWithdrawn:
		return "Die Einladung wurde zurückgezogen."
	case codegames.EndExpired:
		return "Die Einladung ist abgelaufen."
	case codegames.EndAbandoned:
		return "Die Partie ist eingeschlafen: 30 Tage lang hat niemand geraten."
	}
	return "Die Partie ist zu Ende."
}

// PracticeInput is what BuildPractice needs. View is nil without a game.
type PracticeInput struct {
	View      *practice.CodeView
	Skin      string
	Home      string
	Path      string
	Assets    string
	HomeLabel string
	CSRF      string
	ClientID  string
	Alert     string
	Level     string
}

// BuildPractice builds the page of a game against the computer's code.
func BuildPractice(in PracticeInput) Page {
	p := Page{Skin: in.Skin, Peer: "Der Computer", Home: in.Home, Path: in.Path, Assets: in.Assets, HomeLabel: in.HomeLabel,
		CSRF: in.CSRF, ClientID: in.ClientID, Alert: in.Alert, Practice: true,
		Title: "Codeknacker gegen den Computer", Subtitle: "Der Computer hat sich einen Geheimcode ausgedacht. Knackst du ihn?"}
	if p.HomeLabel == "" {
		p.HomeLabel = "Zurück zu deiner Crew"
	}
	level := in.Level
	v := in.View
	if v != nil && level == "" {
		level = v.Level.Name
	}
	if _, ok := codebreaker.LevelByName(level); !ok {
		level = codebreaker.Easy.Name
	}
	p.Levels = levels(level)
	if v == nil {
		p.Status, p.Detail, p.CanStart = "Codeknacker gegen den Computer.", "Wähle, wie schwer der Code sein soll.", true
		return p
	}
	p.LevelText, p.Count, p.YourRows = LevelText(v.Level), len(v.Guesses), rows(v.Guesses)
	p.Detail = p.LevelText + "."
	switch {
	case v.Cracked:
		p.Status = cracked(len(v.Guesses))
	case v.GaveUp:
		p.Status = "Du hast aufgegeben. So hätte der Code gelautet:"
	case v.Over:
		p.Status = "Deine Versuche sind aufgebraucht. So hätte der Code gelautet:"
	default:
		p.Status = fmt.Sprintf("Knacke den Code. Noch %d Versuche.", v.Left)
		var last codebreaker.Code
		if n := len(v.Guesses); n > 0 {
			last = v.Guesses[n-1].Guess
		}
		p.CanGuess, p.GuessCode, p.CanGiveUp = true, picker(v.Level, "Dein Versuch", last), true
	}
	if v.Over {
		p.TheirSecret, p.CanStart = pegs(v.Secret), true
		p.Detail = "Möchtest du nochmals spielen?"
	}
	return p
}

// CodeFrom reads a code of the level from the picker fields p1, p2, ...:
// each exactly once, and no other picker field.
func CodeFrom(form url.Values, l codebreaker.Level) (string, bool) {
	if l.Pegs == 0 {
		return "", false
	}
	var b strings.Builder
	for i := 1; i <= l.Pegs; i++ {
		v := form[fmt.Sprintf("p%d", i)]
		if len(v) != 1 || len(v[0]) != 1 {
			return "", false
		}
		b.WriteString(v[0])
	}
	for i := l.Pegs + 1; i <= 9; i++ {
		if _, extra := form[fmt.Sprintf("p%d", i)]; extra {
			return "", false
		}
	}
	if _, err := l.Parse(b.String()); err != nil {
		return "", false
	}
	return b.String(), true
}

// ActionFrom reads one duel action of a level: a code exactly where the
// kind needs one, a count only with a guess.
func ActionFrom(form url.Values, l codebreaker.Level) (codegames.Action, bool) {
	a := codegames.Action{Kind: form.Get("kind"), ClientID: form.Get("client_id")}
	switch a.Kind {
	case codegames.Accept, codegames.Guess:
		code, ok := CodeFrom(form, l)
		if !ok {
			return a, false
		}
		a.Code = code
	case codegames.Decline, codegames.Withdraw, codegames.Resign:
		for i := 1; i <= 9; i++ {
			if _, has := form[fmt.Sprintf("p%d", i)]; has {
				return a, false
			}
		}
	default:
		return a, false
	}
	count := form["count"]
	if a.Kind == codegames.Guess {
		n, ok := CountFrom(count)
		if !ok {
			return a, false
		}
		a.Count = n
	} else if len(count) != 0 {
		return a, false
	}
	return a, true
}

// CountFrom reads the number of guesses a page saw: one value, one or two
// digits.
func CountFrom(v []string) (int, bool) {
	if len(v) != 1 || len(v[0]) == 0 || len(v[0]) > 2 {
		return 0, false
	}
	n := 0
	for _, c := range v[0] {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

// Explain maps a store error to a status and a German message.
func Explain(err error) (int, string) {
	switch {
	case errors.Is(err, games.ErrInvalid):
		return http.StatusBadRequest, "Dieser Code passt nicht. Wähle für jede Stelle eine Farbe; im leichten Spiel jede Farbe nur einmal."
	case errors.Is(err, games.ErrStale):
		return http.StatusConflict, "Inzwischen hat sich etwas verändert. Schau dir das Spiel nochmals an."
	}
	return chesspage.Explain(err, "")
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

// Six choices of 44 CSS px with small gaps fit a 320 px phone.
const pageCSS = `body{margin:0}
.yp-play{box-sizing:border-box;min-height:100vh;background-color:var(--yp-bg);background-image:var(--yp-wallpaper);background-size:var(--yp-wallpaper-size);color:var(--yp-text);font-family:var(--yp-font-body);font-size:var(--yp-font-size);line-height:1.4;padding-bottom:max(1.5rem,env(safe-area-inset-bottom))}
.yp-play *{box-sizing:border-box}
.yp-sr{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}
.yp-head{display:flex;align-items:center;gap:.5rem;padding:.6rem;padding-top:max(.6rem,env(safe-area-inset-top));background:var(--yp-surface);border-bottom:1px solid var(--yp-line)}
.yp-back{flex:none;display:grid;place-items:center;min-width:44px;min-height:44px;border-radius:var(--yp-radius);color:var(--yp-accent-text);font-weight:800;text-decoration:none}
.yp-head svg{flex:none}
.yp-head h1{font-family:var(--yp-font-heading);font-size:1.15rem;margin:0;overflow-wrap:anywhere}
.yp-head p{margin:0;font-size:.8rem;color:var(--yp-text-muted)}
.yp-wrap{max-width:30rem;margin:0 auto;padding:0 1rem}
.yp-status{margin:.9rem 0 .2rem;font-weight:800;font-size:1.1rem}
.yp-detail{margin:0 0 .8rem;color:var(--yp-text-muted)}
.yp-alert{margin:.8rem 0;padding:.7rem .9rem;border-radius:var(--yp-radius);background:var(--yp-surface);border:2px solid var(--yp-danger-text);font-weight:700}
.yp-pegs{display:inline-flex;gap:4px;vertical-align:middle}
.yp-peg{display:inline-grid;place-items:center;width:1.9rem;height:1.9rem;border-radius:50%;font-weight:800;font-size:.9rem;color:#fff;text-shadow:0 0 2px #000;box-shadow:inset 0 -2px 0 rgba(0,0,0,.25)}
.yp-c1{background:#d62828}.yp-c2{background:#f4c20d;color:#111;text-shadow:none}.yp-c3{background:#2e9e44}.yp-c4{background:#1e5aa8}.yp-c5{background:#f07f13;color:#111;text-shadow:none}.yp-c6{background:#8e44ad}
.yp-secret{display:flex;align-items:center;gap:.6rem;flex-wrap:wrap;margin:.4rem 0}
.yp-rows{list-style:none;margin:.4rem 0;padding:0}
.yp-rows li{display:flex;flex-wrap:wrap;align-items:center;gap:.5rem;padding:.5rem 0;border-bottom:1px solid var(--yp-line)}
.yp-rows .yp-n{min-width:1.6rem;font-weight:700;color:var(--yp-text-muted)}
.yp-marks{display:inline-flex;gap:3px;align-items:center}
.yp-mark{display:inline-block;width:.8rem;height:.8rem;border-radius:50%;border:2px solid var(--yp-text)}
.yp-mark.yp-exact{background:var(--yp-text)}
.yp-rows small{flex-basis:100%;color:var(--yp-text-muted)}
.yp-play fieldset{border:0;margin:.6rem 0;padding:0}
.yp-play legend{font-weight:800;margin-bottom:.3rem}
.yp-place{margin:.3rem 0}
.yp-place-name{font-size:.85rem;font-weight:700;color:var(--yp-text-muted)}
.yp-choices{display:flex;gap:4px;flex-wrap:wrap}
.yp-choices label{position:relative;display:block;cursor:pointer}
.yp-choices input{position:absolute;opacity:0;width:44px;height:44px;margin:0}
.yp-choices .yp-peg{width:44px;height:44px;font-size:1.05rem}
.yp-choices input:checked+.yp-peg{box-shadow:0 0 0 3px var(--yp-bg),0 0 0 6px var(--yp-text)}
.yp-choices input:focus-visible+.yp-peg{outline:3px solid var(--yp-focus);outline-offset:4px}
.yp-actions{display:flex;flex-wrap:wrap;gap:.5rem;margin:.8rem 0}
.yp-actions form{margin:0}
.yp-play button,.yp-play .yp-button{display:inline-flex;align-items:center;min-height:48px;padding:.6rem 1rem;border:2px solid var(--yp-text-muted);border-radius:var(--yp-radius);background:var(--yp-bg);color:var(--yp-text);font:inherit;font-weight:700;cursor:pointer;text-decoration:none}
.yp-play button.yp-primary{border-color:var(--yp-accent);background:var(--yp-accent);color:var(--yp-on-accent)}
.yp-play button.yp-danger{border-color:var(--yp-danger-text);color:var(--yp-danger-text)}
.yp-play details{margin:.8rem 0;padding:.6rem .8rem;border-radius:var(--yp-radius);background:var(--yp-surface)}
.yp-play summary{min-height:44px;display:flex;align-items:center;font-weight:700;cursor:pointer}
.yp-choice{display:flex;align-items:center;gap:.6rem;min-height:48px;margin:.3rem 0;padding:.3rem .6rem;border:2px solid var(--yp-line);border-radius:var(--yp-radius);background:var(--yp-bg);font-weight:600}
.yp-choice input{width:1.3rem;height:1.3rem;flex:none}
.yp-levels a{display:flex;align-items:center;min-height:48px;margin:.3rem 0;padding:.3rem .6rem;border:2px solid var(--yp-line);border-radius:var(--yp-radius);color:var(--yp-text);font-weight:600;text-decoration:none}
.yp-levels a[aria-current]{border-color:var(--yp-accent);box-shadow:inset 0 0 0 2px var(--yp-accent)}
.yp-note{color:var(--yp-text-muted);font-size:.9rem}
.yp-box{margin:.8rem 0;padding:.6rem .8rem;border-radius:var(--yp-radius);background:var(--yp-surface)}
.yp-box h2{font-size:1rem;margin:.2rem 0}
.yp-play button:focus-visible,.yp-back:focus-visible,.yp-play summary:focus-visible,.yp-levels a:focus-visible{outline:3px solid var(--yp-focus);outline-offset:2px}
`

var page = template.Must(template.New("code").Funcs(template.FuncMap{
	"args": func(p Page, kind, label, class string) actArgs {
		return actArgs{Page: p, Kind: kind, Label: label, Class: class}
	},
	"seq": func(n int) []int { return make([]int, n) },
}).Parse(`<!doctype html><html lang="de"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover"><meta name="referrer" content="no-referrer"><title>Yapuno – {{.Title}}</title><style>{{.CSS}}</style></head><body>
<main class="yp-play" id="yp-play" data-yp-skin="{{.Skin}}" data-sig="{{.Sig}}" data-state="{{.Path}}/state" data-home="{{.Home}}" data-poll="{{.PollMS}}">
<header class="yp-head"><a class="yp-back" href="{{.Home}}" aria-label="{{.HomeLabel}}">←</a>{{.PeerFigure}}<div><h1>{{.Title}}</h1><p>{{.Subtitle}}</p></div></header>
<div class="yp-wrap">
{{if .Alert}}<p class="yp-alert" role="alert">{{.Alert}}</p>{{end}}
<div aria-live="polite"><p class="yp-status" id="yp-status">{{.Status}}</p>{{if .TheirSecret}}<p class="yp-secret">{{template "pegs" .TheirSecret}}</p>{{end}}<p class="yp-detail">{{.Detail}}</p></div>
{{if .YourRows}}<section aria-labelledby="yp-yours"><h2 class="yp-status" id="yp-yours">Deine Versuche</h2><ol class="yp-rows">{{range .YourRows}}{{template "row" .}}{{end}}</ol></section>{{end}}
{{if .CanGuess}}<form method="post" action="{{.Path}}/{{if .Practice}}guess{{else}}act{{end}}">{{template "hidden" .}}{{if not .Practice}}<input type="hidden" name="kind" value="guess">{{end}}<input type="hidden" name="count" value="{{.Count}}">{{template "picker" .GuessCode}}<p><button class="yp-primary" type="submit">Prüfen</button></p></form>{{end}}
<p class="yp-note">● Farbe am richtigen Platz. ○ Richtige Farbe, aber am falschen Platz.</p>
{{if .TheirText}}<div class="yp-box"><p>{{.TheirText}}</p>{{if .TheirRows}}<details><summary>Versuche von {{.Peer}}</summary><ol class="yp-rows">{{range .TheirRows}}{{template "row" .}}{{end}}</ol></details>{{end}}</div>{{end}}
{{if .YourSecret}}<p class="yp-secret"><span>Dein Code für {{.Peer}}:</span>{{template "pegs" .YourSecret}}</p>{{end}}
{{if .CanAccept}}<form method="post" action="{{.Path}}/act">{{template "hidden" .}}<input type="hidden" name="kind" value="accept">{{template "picker" .AcceptCode}}<p><button class="yp-primary" type="submit">Annehmen</button></p></form>{{template "act" (args .Page "decline" "Ablehnen" "")}}{{end}}
{{if .CanWithdraw}}<div class="yp-actions">{{template "act" (args .Page "withdraw" "Einladung zurückziehen" "")}}</div>{{end}}
{{if .CanResign}}<details><summary>Aufgeben</summary><p>{{.ResignText}}</p>{{template "act" (args .Page "resign" "Ja, ich gebe auf" "yp-danger")}}</details>{{end}}
{{if .CanGiveUp}}<details><summary>Aufgeben und Code zeigen</summary><form method="post" action="{{.Path}}/giveup">{{template "hidden" .}}<button class="yp-danger" type="submit">Ja, Code zeigen</button></form></details>{{end}}
{{if .CanInvite}}<section aria-labelledby="yp-new"><h2 class="yp-status" id="yp-new">Neues Spiel</h2><p class="yp-note">Wie schwer?</p><div class="yp-levels">{{range .Levels}}<a href="{{$.Path}}?level={{.Value}}"{{if .Checked}} aria-current="true"{{end}}>{{.Label}}</a>{{end}}</div><form method="post" action="{{.Path}}/invite">{{template "hidden" .}}<input type="hidden" name="level" value="{{.LevelValue}}">{{template "picker" .InviteCode}}<p class="yp-note">{{.Peer}} sieht deinen Code erst am Ende.</p><p><button class="yp-primary" type="submit">{{.Peer}} einladen</button></p></form></section>{{end}}
{{if .CanStart}}<form method="post" action="{{.Path}}/start">{{template "hidden" .}}<fieldset><legend>Wie schwer soll der Code sein?</legend>{{range .Levels}}<label class="yp-choice"><input type="radio" name="level" value="{{.Value}}"{{if .Checked}} checked{{end}} required> <span>{{.Label}}</span></label>{{end}}</fieldset><p><button class="yp-primary" type="submit">Neues Spiel</button></p></form>{{end}}
<p class="yp-note">Das hier ist eine Vorschau.</p>
</div></main>
<script src="{{.Assets}}/code.js" defer></script>
</body></html>
{{- define "hidden"}}<input type="hidden" name="csrf_token" value="{{.CSRF}}"><input type="hidden" name="client_id" value="{{.ClientID}}">{{if not .Practice}}<input type="hidden" name="game" value="{{.GameID}}">{{end}}{{end}}
{{- define "act"}}<form method="post" action="{{.Page.Path}}/act">{{template "hidden" .Page}}<input type="hidden" name="kind" value="{{.Kind}}"><button type="submit"{{if .Class}} class="{{.Class}}"{{end}}>{{.Label}}</button></form>{{end}}
{{- define "pegs"}}<span class="yp-pegs" role="img" aria-label="{{range $i, $p := .}}{{if $i}}, {{end}}{{$p.Name}}{{end}}">{{range .}}<span class="yp-peg yp-c{{.Digit}}" aria-hidden="true">{{.Digit}}</span>{{end}}</span>{{end}}
{{- define "row"}}<li><span class="yp-n">{{.N}}.</span>{{template "pegs" .Pegs}}<span class="yp-marks" aria-hidden="true">{{range $i := seq .Exact}}<span class="yp-mark yp-exact"></span>{{end}}{{range $i := seq .Near}}<span class="yp-mark"></span>{{end}}</span><small>{{.Text}}</small></li>{{end}}
{{- define "picker"}}<fieldset><legend>{{.Legend}}</legend>{{if .Note}}<p class="yp-note">{{.Note}}</p>{{end}}{{range .Places}}{{$f := .Field}}{{$n := .N}}<div class="yp-place" role="radiogroup" aria-label="Stelle {{.N}}"><span class="yp-place-name" aria-hidden="true">Stelle {{.N}}</span><div class="yp-choices">{{range .Choices}}<label><input type="radio" name="{{$f}}" value="{{.Digit}}"{{if .Checked}} checked{{end}} required aria-label="Stelle {{$n}}: {{.Name}}"><span class="yp-peg yp-c{{.Digit}}" aria-hidden="true">{{.Digit}}</span></label>{{end}}</div></div>{{end}}</fieldset>{{end}}`))

type actArgs struct {
	Page               Page
	Kind, Label, Class string
}
