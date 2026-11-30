package familyweb

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"github.com/pblumer/yapuno/internal/appearance"
	"github.com/pblumer/yapuno/internal/fontassets"
	"github.com/pblumer/yapuno/internal/skin"
)

// GameStores are the game stores of guardians with their own children;
// any may be nil.
type GameStores struct {
	Chess, Fours FamilyGames
	Code         FamilyCodeDuels
}

func (g GameStores) any() bool { return g.Chess != nil || g.Fours != nil || g.Code != nil }

// familyGame is one game a guardian may play with a child right now.
type familyGame struct {
	Name, Href, Note string
}

// list returns the games the guardian may play with the child right now,
// in a fixed order. Every page and action authorizes again.
func (g GameStores) list(p Session, child string) []familyGame {
	var out []familyGame
	path := url.PathEscape(child)
	gp := principalOf(p)
	add := func(name, href string, answer, turn bool) {
		note := ""
		switch {
		case answer:
			note = "Einladung"
		case turn:
			note = "Du bist dran"
		}
		out = append(out, familyGame{Name: name, Href: href, Note: note})
	}
	if g.Chess != nil {
		if v, found, err := g.Chess.GuardianLatest(gp, child); err == nil {
			add("Schach", "/family/play/"+path, found && v.YourTurnToAnswer(), found && v.YourTurn())
		}
	}
	if g.Fours != nil {
		if v, found, err := g.Fours.GuardianLatest(gp, child); err == nil {
			add("Vier gewinnt", "/family/fours/"+path, found && v.YourTurnToAnswer(), found && v.YourTurn())
		}
	}
	if g.Code != nil {
		if v, found, err := g.Code.GuardianLatest(gp, child); err == nil {
			add("Codeknacker", "/family/code/"+path, found && v.YourTurnToAnswer(), found && v.YourTurn())
		}
	}
	return out
}

// togetherNote is the one hint on the overview: what waits first, or which
// games there are.
func togetherNote(list []familyGame) string {
	for _, want := range []string{"Du bist dran", "Einladung"} {
		for _, g := range list {
			if g.Note == want {
				return want + ": " + g.Name
			}
		}
	}
	names := make([]string, 0, len(list))
	for _, g := range list {
		names = append(names, g.Name)
	}
	return strings.Join(names, ", ")
}

// NewTogetherPages serves "Mit … spielen": the games a guardian may play
// with one of their own children right now. looks may be nil.
func NewTogetherPages(auth Authenticator, stores GameStores, families FamilyStore, looks AppearanceStore) (http.Handler, error) {
	if auth == nil || !stores.any() || families == nil {
		return nil, errors.New("authenticator, a game store and the family store are required")
	}
	h := &togetherHandler{auth: auth, stores: stores, families: families, looks: looks}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /family/together/{child}", h.view)
	return mux, nil
}

type togetherHandler struct {
	auth     Authenticator
	stores   GameStores
	families FamilyStore
	looks    AppearanceStore
}

var togetherPage = template.Must(template.New("together").Parse(`<!doctype html><html lang="de"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="referrer" content="no-referrer"><title>Yapuno – Mit {{.Name}} spielen</title><style>{{.CSS}}</style></head><body><main class="yp-page" data-yp-skin="{{.Skin}}"><div class="yp-shell">
<a class="yp-back" href="/family">← Zurück zur Familie</a>
<h1>Mit {{.Name}} spielen</h1>
<p class="yp-muted">Wähle ein Spiel. Im Spiel gibt es keinen Chat.</p>
<ul class="yp-rows">{{range .Games}}<li><a href="{{.Href}}"><span>{{.Name}}<small>{{if .Note}}{{.Note}}{{else}}Gegeneinander spielen{{end}}</small></span><span class="yp-go" aria-hidden="true">›</span></a></li>{{end}}</ul>
<p class="yp-muted">Welche Spiele erlaubt sind, stellst du unter «Spiele von {{.Name}}» ein.</p>
</div></main></body></html>`))

func (h *togetherHandler) view(w http.ResponseWriter, r *http.Request) {
	headers(w)
	p, ok := authenticated(h.auth, w, r)
	if !ok {
		return
	}
	child := r.PathValue("child")
	name := ""
	if validChildID(child) {
		for _, c := range h.families.Cards(p.GuardianID, p.TenantID) {
			if c.ID == child {
				name = c.DisplayName
			}
		}
	}
	list := h.stores.list(p, child)
	if name == "" || len(list) == 0 {
		http.Redirect(w, r, "/family", http.StatusSeeOther)
		return
	}
	catalog := skin.Catalog()
	id := "classic"
	if h.looks != nil {
		id = h.looks.Get(appearance.Subject{Kind: appearance.KindGuardian, TenantID: p.TenantID, ID: p.GuardianID}).Skin
	}
	def := skin.Resolve(id, catalog, catalog["classic"])
	decls, err := skin.Declarations(def)
	if err != nil {
		http.Error(w, "Unable to display page", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = togetherPage.Execute(w, struct {
		Skin, Name string
		CSS        template.CSS
		Games      []familyGame
	}{def.ID, name,
		// Only validated first-party skin tokens and fixed component rules.
		template.CSS(fontassets.FaceCSS(def.Typography.Heading, def.Typography.Body) + ".yp-page{" + decls + "}\n" + contactCSS + lostCSS + homeCSS), list})
}
