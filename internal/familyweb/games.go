package familyweb

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"

	"github.com/pblumer/yapuno/internal/appearance"
	"github.com/pblumer/yapuno/internal/fontassets"
	"github.com/pblumer/yapuno/internal/play"
	"github.com/pblumer/yapuno/internal/skin"
)

// GameSettings stores which games a child may play. SetEnabled must
// re-check the guardian's current contact authority for the named child.
type GameSettings interface {
	Enabled(tenantID, childID, game string) bool
	SetEnabled(guardianID, tenantID, childID, game string, on bool) error
}

// NewGamePages serves "Spiele": a guardian switches chess or four in a row
// off, or on again, for one of their children. Each game is allowed until a
// guardian switches it off. Guardian and tenant come from the session; the child is
// named by the request and authorized by the store. looks may be nil.
func NewGamePages(auth Authenticator, settings GameSettings, families FamilyStore, looks AppearanceStore) (http.Handler, error) {
	if auth == nil || settings == nil || families == nil {
		return nil, errors.New("authenticator, game settings and family store are required")
	}
	h := &gameHandler{auth: auth, settings: settings, families: families, looks: looks}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /family/games", h.view)
	mux.HandleFunc("POST /family/games", h.save)
	return mux, nil
}

type gameHandler struct {
	auth     Authenticator
	settings GameSettings
	families FamilyStore
	looks    AppearanceStore
}

// gameNotices are the only texts a redirect can select.
var gameNotices = map[string]string{
	"on":        "Schach ist jetzt erlaubt.",
	"off":       "Schach ist jetzt nicht mehr erlaubt. Laufende Partien sind ab sofort gesperrt.",
	"fours-on":  "Vier gewinnt ist jetzt erlaubt.",
	"fours-off": "Vier gewinnt ist jetzt nicht mehr erlaubt. Laufende Partien sind ab sofort gesperrt.",
	"code-on":   "Codeknacker ist jetzt erlaubt.",
	"code-off":  "Codeknacker ist jetzt nicht mehr erlaubt. Laufende Partien sind ab sofort gesperrt.",
}

var gamePage = template.Must(template.New("games").Parse(`<!doctype html><html lang="de"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="referrer" content="no-referrer"><title>Yapuno – Spiele</title><style>{{.CSS}}</style></head><body><main class="yp-page" data-yp-skin="{{.Skin}}"><div class="yp-shell">
<a class="yp-back" href="/family">← Zurück zur Familie</a>
<h1>Spiele von {{.Name}}</h1>
{{if .Notice}}<p class="yp-status" role="status">{{.Notice}}</p>{{end}}
<section aria-labelledby="yp-chess"><h2 id="yp-chess">Schach</h2>
<p class="yp-status">{{if .Chess}}Erlaubt{{else}}Nicht erlaubt{{end}}</p>
<form method="post" action="/family/games"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><input type="hidden" name="child_id" value="{{.Child}}"><input type="hidden" name="game" value="chess">{{if .Chess}}<input type="hidden" name="enabled" value="no"><button class="yp-secondary" type="submit">Schach nicht mehr erlauben</button>{{else}}<input type="hidden" name="enabled" value="yes"><button type="submit">Schach erlauben</button>{{end}}</form>
</section>
<section aria-labelledby="yp-fours"><h2 id="yp-fours">Vier gewinnt</h2>
<p class="yp-status">{{if .Fours}}Erlaubt{{else}}Nicht erlaubt{{end}}</p>
<form method="post" action="/family/games"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><input type="hidden" name="child_id" value="{{.Child}}"><input type="hidden" name="game" value="fours">{{if .Fours}}<input type="hidden" name="enabled" value="no"><button class="yp-secondary" type="submit">Vier gewinnt nicht mehr erlauben</button>{{else}}<input type="hidden" name="enabled" value="yes"><button type="submit">Vier gewinnt erlauben</button>{{end}}</form>
</section>
<section aria-labelledby="yp-code"><h2 id="yp-code">Codeknacker</h2>
<p class="yp-status">{{if .Code}}Erlaubt{{else}}Nicht erlaubt{{end}}</p>
<form method="post" action="/family/games"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><input type="hidden" name="child_id" value="{{.Child}}"><input type="hidden" name="game" value="code">{{if .Code}}<input type="hidden" name="enabled" value="no"><button class="yp-secondary" type="submit">Codeknacker nicht mehr erlauben</button>{{else}}<input type="hidden" name="enabled" value="yes"><button type="submit">Codeknacker erlauben</button>{{end}}</form>
</section>
<section aria-labelledby="yp-what"><h2 id="yp-what">Was das bedeutet</h2><ul class="yp-facts">
<li>Jedes Spiel ist für jedes Kind erlaubt, bis du es ausschaltest. Du kannst es jederzeit wieder einschalten. Jedes Spiel schaltest du getrennt.</li>
<li>{{.Name}} kann nur mit Kindern aus der eigenen Crew spielen, also mit Kindern, denen beide Familien zugestimmt haben, und mit euch Eltern. Fremde gibt es im Spiel nicht.</li>
<li>Eine Partie ist nur möglich, solange auch die Eltern des anderen Kindes dieses Spiel nicht ausgeschaltet haben.</li>
<li>Vier gewinnt wird als Fernspiel oder live mit 5 Minuten pro Person gespielt, ohne Tipps und ohne Remis-Angebote. Gegen den Computer gibt es drei Stufen und keine Wertung.</li>
<li>Beim Codeknacker legt jede Seite einen geheimen Farbcode für die andere fest; dann knackt jede Seite den Code der anderen. Gewonnen hat, wer weniger Versuche braucht. Ein Code besteht nur aus Farben, nicht aus Text. Allein kann {{.Name}} den Code des Computers knacken.</li>
<li>Gespielt wird als Fernschach (jeder zieht, wann es passt) oder live mit Schachuhr.</li>
<li>Im Spiel gibt es keinen Chat und keine Texte, nur Züge, Remis-Angebote und Aufgeben.</li>
<li>Wer einlädt, kann «Mit Tipps» wählen: Dann darf jedes Kind drei Tipps pro Partie nehmen, und beide sehen, wer wie viele genutzt hat.</li>
<li>Ist Schach erlaubt, kann {{.Name}} auch allein gegen den Computer üben, mit Tipps und Zug zurücknehmen, wo die Installation das anbietet.</li>
<li>Schaltest du ein Spiel aus, kann {{.Name}} es ab sofort weder neu beginnen noch laufende Partien ansehen oder weiterspielen. Schreiben bleibt davon unberührt.</li>
<li>Ein Zeitlimit für das Spielen gibt es noch nicht.</li>
</ul></section>
<p class="yp-muted">Vorschau mit synthetischen Profilen.</p>
</div></main></body></html>`))

func (h *gameHandler) css(p Session) (string, template.CSS, error) {
	catalog := skin.Catalog()
	id := "classic"
	if h.looks != nil {
		id = h.looks.Get(appearance.Subject{Kind: appearance.KindGuardian, TenantID: p.TenantID, ID: p.GuardianID}).Skin
	}
	def := skin.Resolve(id, catalog, catalog["classic"])
	decls, err := skin.Declarations(def)
	if err != nil {
		return "", "", err
	}
	// Only validated first-party skin tokens and fixed component rules.
	fonts := fontassets.FaceCSS(def.Typography.Heading, def.Typography.Body)
	return def.ID, template.CSS(fonts + ".yp-page{" + decls + "}\n" + contactCSS + lostCSS), nil
}

// childName returns the child's name if the guardian may approve contacts
// for it right now; enabling a game requires the same authority.
func (h *gameHandler) childName(p Session, child string) (string, bool) {
	for _, c := range h.families.Cards(p.GuardianID, p.TenantID) {
		if c.ID == child && c.Permissions.ApproveContacts {
			return c.DisplayName, true
		}
	}
	return "", false
}

func (h *gameHandler) view(w http.ResponseWriter, r *http.Request) {
	headers(w)
	p, ok := authenticated(h.auth, w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	if len(query["child_id"]) != 1 || !validChildID(query.Get("child_id")) {
		http.Error(w, "Invalid child", http.StatusBadRequest)
		return
	}
	child := query.Get("child_id")
	name, ok := h.childName(p, child)
	if !ok {
		http.Error(w, "Not authorized", http.StatusForbidden)
		return
	}
	skinID, css, err := h.css(p)
	if err != nil {
		http.Error(w, "Unable to display games", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// Only fixed, known notices are shown; the query text is never rendered.
	_ = gamePage.Execute(w, struct {
		Skin, Name, Child, CSRF, Notice string
		CSS                             template.CSS
		Chess, Fours, Code              bool
	}{Skin: skinID, Name: name, Child: child, CSRF: p.CSRFToken, Notice: gameNotices[query.Get("done")], CSS: css,
		Chess: h.settings.Enabled(p.TenantID, child, play.GameChess), Fours: h.settings.Enabled(p.TenantID, child, play.GameFours),
		Code: h.settings.Enabled(p.TenantID, child, play.GameCode)})
}

func (h *gameHandler) save(w http.ResponseWriter, r *http.Request) {
	headers(w)
	p, ok := authenticated(h.auth, w, r)
	if !ok {
		return
	}
	form, ok := postedForm(w, r, p, "child_id", "game", "enabled")
	if !ok {
		return
	}
	var on bool
	switch form.Get("enabled") {
	case "yes":
		on = true
	case "no":
	default:
		http.Error(w, "Invalid choice", http.StatusBadRequest)
		return
	}
	child := form.Get("child_id")
	err := h.settings.SetEnabled(p.GuardianID, p.TenantID, child, form.Get("game"), on)
	switch {
	case errors.Is(err, play.ErrForbidden):
		http.Error(w, "Not authorized", http.StatusForbidden)
		return
	case errors.Is(err, play.ErrUnknownGame):
		http.Error(w, "Unknown game", http.StatusBadRequest)
		return
	case err != nil:
		http.Error(w, "Unable to save", http.StatusServiceUnavailable)
		return
	}
	done := "off"
	if on {
		done = "on"
	}
	if g := form.Get("game"); g == play.GameFours || g == play.GameCode {
		done = g + "-" + done
	}
	http.Redirect(w, r, "/family/games?child_id="+url.QueryEscape(child)+"&done="+done, http.StatusSeeOther)
}
