package familyweb

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"time"

	"github.com/pblumer/yapuno/internal/calls"
)

// CallSettings stores whether other children may call a child and the
// child's quiet time. Every change must re-check the guardian's current
// contact authority for the named child.
type CallSettings interface {
	Child(tenantID, childID string) calls.Setting
	SetEnabled(guardianID, tenantID, childID string, on bool) error
	SetQuiet(guardianID, tenantID, childID string, q calls.QuietTime) error
	Location() *time.Location
}

// NewCallPages serves "Telefonieren": a guardian switches calls from other
// children off, or on again, and sets the child's quiet time. Guardian and
// tenant come from the session; the child is named by the request and
// authorized by the store. looks may be nil.
func NewCallPages(auth Authenticator, settings CallSettings, families FamilyStore, looks AppearanceStore) (http.Handler, error) {
	if auth == nil || settings == nil || families == nil {
		return nil, errors.New("authenticator, call settings and family store are required")
	}
	h := &callHandler{games: gameHandler{auth: auth, families: families, looks: looks}, settings: settings}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /family/calls", h.view)
	mux.HandleFunc("POST /family/calls", h.save)
	return mux, nil
}

type callHandler struct {
	// games provides the session, child and skin helpers of the games page.
	games    gameHandler
	settings CallSettings
}

// callNotices are the only texts a redirect can select.
var callNotices = map[string]string{
	"on":    "Anrufe von anderen Kindern sind jetzt erlaubt.",
	"off":   "Anrufe von anderen Kindern sind jetzt nicht mehr erlaubt. Laufende Anrufe enden sofort.",
	"quiet": "Die Ruhezeit ist gespeichert.",
}

var callPage = template.Must(template.New("calls").Parse(`<!doctype html><html lang="de"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="referrer" content="no-referrer"><title>Yapuno – Telefonieren</title><style>{{.CSS}}
.yp-times{display:flex;flex-wrap:wrap;gap:.8rem;margin:.6rem 0}
.yp-times label{display:flex;flex-direction:column;font-weight:700;gap:.2rem}
.yp-times input{min-height:48px;min-width:8rem;font:inherit;font-size:1.05rem;padding:.4rem .6rem}
.yp-mode{display:flex;align-items:center;gap:.6rem;min-height:48px;font-weight:600}
.yp-mode input{width:1.3rem;height:1.3rem}
fieldset{border:0;margin:0;padding:0}
.yp-sr{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}</style></head><body><main class="yp-page" data-yp-skin="{{.Skin}}"><div class="yp-shell">
<a class="yp-back" href="/family">← Zurück zur Familie</a>
<h1>Telefonieren von {{.Name}}</h1>
{{if .Notice}}<p class="yp-status" role="status">{{.Notice}}</p>{{end}}
<section aria-labelledby="yp-calls"><h2 id="yp-calls">Anrufe mit anderen Kindern</h2>
<p class="yp-status">{{if .Enabled}}Erlaubt{{else}}Nicht erlaubt{{end}}</p>
<form method="post" action="/family/calls"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><input type="hidden" name="child_id" value="{{.Child}}"><input type="hidden" name="action" value="switch">{{if .Enabled}}<input type="hidden" name="enabled" value="no"><button class="yp-secondary" type="submit">Anrufe nicht mehr erlauben</button>{{else}}<input type="hidden" name="enabled" value="yes"><button type="submit">Anrufe erlauben</button>{{end}}</form>
</section>
<section aria-labelledby="yp-quiet"><h2 id="yp-quiet">Ruhezeit</h2>
<p class="yp-status">{{if .QuietOff}}Keine Ruhezeit{{else}}Jeden Tag von {{.Start}} bis {{.End}} keine Anrufe von anderen Kindern{{end}}</p>
<form method="post" action="/family/calls"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><input type="hidden" name="child_id" value="{{.Child}}"><input type="hidden" name="action" value="quiet">
<fieldset><legend class="yp-sr">Ruhezeit</legend>
<label class="yp-mode"><input type="radio" name="mode" value="window"{{if not .QuietOff}} checked{{end}}> Ruhezeit jeden Tag</label>
<div class="yp-times"><label for="yp-start">Von<input type="time" id="yp-start" name="start" value="{{.Start}}" step="900" required></label><label for="yp-end">Bis<input type="time" id="yp-end" name="end" value="{{.End}}" step="900" required></label></div>
<label class="yp-mode"><input type="radio" name="mode" value="off"{{if .QuietOff}} checked{{end}}> Keine Ruhezeit</label>
</fieldset>
<p class="yp-muted">In Viertelstunden, zum Beispiel 20:00 bis 07:00. Es gilt die Zeitzone {{.Zone}}.</p>
<button type="submit">Ruhezeit speichern</button></form>
</section>
<section aria-labelledby="yp-what"><h2 id="yp-what">Was das bedeutet</h2><ul class="yp-facts">
<li>{{.Name}} kann nur mit Kindern telefonieren, denen beide Familien zugestimmt haben. Fremde können nicht anrufen.</li>
<li>Jeder Anruf muss angenommen werden. {{.Name}} kann jederzeit auflegen und ein Kind blockieren.</li>
<li>Es wird nichts aufgezeichnet. Ihr Eltern könnt nicht mithören, und niemand kann später nachhören, was gesagt wurde.</li>
<li>Während der Ruhezeit kann {{.Name}} von anderen Kindern nicht angerufen werden und selbst keine anrufen. Ein laufender Anruf endet, wenn die Ruhezeit beginnt.</li>
<li>Ein Anruf ist nur möglich, wenn auch die Eltern des anderen Kindes Anrufe erlauben und dort keine Ruhezeit ist.</li>
<li>Anrufe mit euch, den eigenen Eltern, sind davon nicht betroffen.</li>
<li>Anrufe sind erlaubt, bis du sie ausschaltest. Die Ruhezeit von 20:00 bis 07:00 gilt, bis du sie änderst.</li>
</ul></section>
<p class="yp-muted">Vorschau mit synthetischen Profilen.</p>
</div></main></body></html>`))

func (h *callHandler) view(w http.ResponseWriter, r *http.Request) {
	headers(w)
	p, ok := authenticated(h.games.auth, w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	if len(query["child_id"]) != 1 || !validChildID(query.Get("child_id")) {
		http.Error(w, "Invalid child", http.StatusBadRequest)
		return
	}
	child := query.Get("child_id")
	name, ok := h.games.childName(p, child)
	if !ok {
		http.Error(w, "Not authorized", http.StatusForbidden)
		return
	}
	skinID, css, err := h.games.css(p)
	if err != nil {
		http.Error(w, "Unable to display calls", http.StatusInternalServerError)
		return
	}
	set := h.settings.Child(p.TenantID, child)
	shown := set.Quiet
	if shown.Off {
		shown = calls.DefaultQuiet
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = callPage.Execute(w, struct {
		Skin, Name, Child, CSRF, Notice, Start, End, Zone string
		CSS                                               template.CSS
		Enabled, QuietOff                                 bool
	}{Skin: skinID, Name: name, Child: child, CSRF: p.CSRFToken, Notice: callNotices[query.Get("done")], CSS: css,
		Start: calls.FormatClock(shown.Start), End: calls.FormatClock(shown.End), Zone: h.settings.Location().String(),
		Enabled: set.Enabled, QuietOff: set.Quiet.Off})
}

func (h *callHandler) save(w http.ResponseWriter, r *http.Request) {
	headers(w)
	p, ok := authenticated(h.games.auth, w, r)
	if !ok {
		return
	}
	form, ok := postedForm(w, r, p, "child_id", "action")
	if !ok {
		return
	}
	child := form.Get("child_id")
	one := func(f string) (string, bool) {
		if len(form[f]) != 1 {
			return "", false
		}
		return form.Get(f), true
	}
	var err error
	var done string
	switch form.Get("action") {
	case "switch":
		v, ok := one("enabled")
		if !ok || v != "yes" && v != "no" {
			http.Error(w, "Invalid choice", http.StatusBadRequest)
			return
		}
		err, done = h.settings.SetEnabled(p.GuardianID, p.TenantID, child, v == "yes"), map[bool]string{true: "on", false: "off"}[v == "yes"]
	case "quiet":
		mode, ok1 := one("mode")
		start, ok2 := one("start")
		end, ok3 := one("end")
		if !ok1 || !ok2 || !ok3 {
			http.Error(w, "Invalid form", http.StatusBadRequest)
			return
		}
		var q calls.QuietTime
		switch mode {
		case "off":
			q = calls.QuietTime{Off: true}
		case "window":
			s, okS := calls.ParseClock(start)
			e, okE := calls.ParseClock(end)
			q = calls.QuietTime{Start: s, End: e}
			if !okS || !okE || !q.Valid() {
				http.Error(w, "Invalid quiet time", http.StatusBadRequest)
				return
			}
		default:
			http.Error(w, "Invalid choice", http.StatusBadRequest)
			return
		}
		err, done = h.settings.SetQuiet(p.GuardianID, p.TenantID, child, q), "quiet"
	default:
		http.Error(w, "Invalid choice", http.StatusBadRequest)
		return
	}
	switch {
	case errors.Is(err, calls.ErrForbidden):
		http.Error(w, "Not authorized", http.StatusForbidden)
		return
	case errors.Is(err, calls.ErrInvalid):
		http.Error(w, "Invalid quiet time", http.StatusBadRequest)
		return
	case err != nil:
		http.Error(w, "Unable to save", http.StatusServiceUnavailable)
		return
	}
	http.Redirect(w, r, "/family/calls?child_id="+url.QueryEscape(child)+"&done="+done, http.StatusSeeOther)
}
