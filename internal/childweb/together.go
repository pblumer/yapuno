package childweb

import (
	"html/template"
	"net/http"

	"github.com/pblumer/yapuno/internal/chatpage"
	"github.com/pblumer/yapuno/internal/childsession"
)

// boardGame is one game the child may play with one person right now.
type boardGame struct {
	Name string // "Schach"
	Href string
	Icon template.HTML
	Note string // "Einladung", "Du bist am Zug" or empty
}

// together lists the games the child may play in a scope right now, in a
// fixed order. Every game page and action authorizes again.
func (h *handler) together(s childsession.Session, scope string) []boardGame {
	var out []boardGame
	if note, ok := h.playNote(h.chess, s, scope); ok {
		out = append(out, boardGame{Name: "Schach", Href: h.chess.path + scope, Icon: template.HTML(`<span class="yp-glyph">♞&#xFE0E;</span>`), Note: note})
	}
	if note, ok := h.playNote(h.fours, s, scope); ok {
		out = append(out, boardGame{Name: "Vier gewinnt", Href: h.fours.path + scope, Icon: chatpage.IconFours, Note: note})
	}
	if note, ok := h.codeNote(s, scope); ok {
		out = append(out, boardGame{Name: "Codeknacker", Href: "/child/code/" + scope, Icon: chatpage.IconCode, Note: note})
	}
	return out
}

// summary is the one hint for all games with a person: what waits first.
func summary(list []boardGame) (short, long string) {
	for _, want := range []string{"Du bist am Zug", "Du bist dran", "Einladung"} {
		for _, g := range list {
			if g.Note == want {
				short = "Du bist dran"
				if want == "Einladung" {
					short = "Einladung"
				}
				return short, short + ": " + g.Name
			}
		}
	}
	return "", ""
}

func (h *handler) mountTogether(mux *http.ServeMux) {
	mux.HandleFunc("GET /child/together/{id}", h.togetherView)
}

const togetherCSS = `.yp-games{list-style:none;margin:1rem 0;padding:0;display:flex;flex-direction:column;gap:.6rem}
.yp-games a{display:flex;align-items:center;gap:.9rem;min-height:64px;padding:.7rem .9rem;border-radius:var(--yp-radius);background:var(--yp-surface);border:var(--yp-bubble-border);box-shadow:var(--yp-bubble-shadow);color:var(--yp-text);font-weight:800;text-decoration:none}
.yp-games .yp-icon{flex:none;display:grid;place-items:center;width:44px;height:44px;border-radius:50%;background:var(--yp-bg);color:var(--yp-accent-text);font-size:1.5rem}
.yp-games .yp-icon svg{width:26px;height:26px}
.yp-games small{display:block;font-weight:700;color:var(--yp-accent-text)}
.yp-games .yp-go{margin-left:auto}
`

var togetherPage = template.Must(template.New("child-together").Parse(`<!doctype html><html lang="de"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover"><meta name="referrer" content="no-referrer"><title>Mit {{.Peer}} spielen – Yapuno</title>` + appHead + `<style>{{.CSS}}</style></head><body>
<main class="yp-child" data-yp-skin="{{.Skin}}"><div class="yp-shell">
<header class="yp-top"><a class="yp-link" href="/child" aria-label="Zurück zu deiner Crew">←</a>{{.Figure}}</header>
<h1>Mit {{.Peer}} spielen</h1>
<p class="yp-muted">Wähle ein Spiel. Im Spiel gibt es keinen Chat.</p>
<ul class="yp-games">{{range .Games}}<li><a href="{{.Href}}"><span class="yp-icon" aria-hidden="true">{{.Icon}}</span><span>{{.Name}}{{if .Note}}<small>{{.Note}}</small>{{end}}</span><span class="yp-go" aria-hidden="true">›</span></a></li>{{end}}</ul>
<p class="yp-note">Allein üben kannst du auf deiner Startseite unter «Üben».</p>
</div></main></body></html>`))

func (h *handler) togetherView(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !conversationPattern.MatchString(id) {
		headers(w, false)
		http.NotFound(w, r)
		return
	}
	s, err := h.sessions.Authenticate(r)
	if err != nil {
		headers(w, false)
		http.Redirect(w, r, "/child", http.StatusSeeOther)
		return
	}
	name, figure, ok := h.playPeer(s, id)
	list := h.together(s, id)
	if !ok || len(list) == 0 {
		headers(w, false)
		http.Redirect(w, r, "/child", http.StatusSeeOther)
		return
	}
	skinID, css, err := h.skinCSS(s, togetherCSS)
	if err != nil {
		headers(w, false)
		http.Error(w, "Unable to display page", http.StatusInternalServerError)
		return
	}
	headers(w, false)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = togetherPage.Execute(w, struct {
		Skin, Peer string
		Figure     template.HTML
		CSS        template.CSS
		Games      []boardGame
	}{skinID, name, figure, css, list})
}

// offerTogether links a person on the home page to the games with them.
func (h *handler) offerTogether(m *crewMember, s childsession.Session, scope string) {
	list := h.together(s, scope)
	if len(list) == 0 {
		return
	}
	m.Play = scope
	m.PlayNote, m.PlayLabel = summary(list)
}
