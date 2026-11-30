package childweb

import (
	"errors"
	"net/http"

	"github.com/pblumer/yapuno/internal/appearance"
	"github.com/pblumer/yapuno/internal/chatpage"
	"github.com/pblumer/yapuno/internal/chesspage"
	"github.com/pblumer/yapuno/internal/childsession"
	"github.com/pblumer/yapuno/internal/fourspage"
	"github.com/pblumer/yapuno/internal/games"
	"github.com/pblumer/yapuno/internal/practice"
)

// FoursPractice stores one game of four in a row per child against the
// computer. It must authorize every call from current device and
// guardian-enablement state.
type FoursPractice interface {
	Current(p games.Principal) (practice.FoursView, bool, error)
	Start(p games.Principal, level practice.Level, color string) (practice.FoursView, error)
	Act(p games.Principal, a games.Action) (practice.FoursView, error)
}

func (h *handler) mountFoursPractice(mux *http.ServeMux) {
	mux.HandleFunc("GET /child/fours-practice", h.foursPracticeView)
	mux.HandleFunc("POST /child/fours-practice/start", h.foursPracticeStart)
	mux.HandleFunc("POST /child/fours-practice/act", h.foursPracticeAct)
}

// mayFoursPractice reports whether the home page offers it right now.
func (h *handler) mayFoursPractice(s childsession.Session) bool {
	if h.opt.FoursPractice == nil {
		return false
	}
	_, _, err := h.opt.FoursPractice.Current(gamePrincipal(s))
	return err == nil
}

func (h *handler) renderFoursPractice(w http.ResponseWriter, r *http.Request, s childsession.Session, status int, alert string) {
	v, found, err := h.opt.FoursPractice.Current(gamePrincipal(s))
	if err != nil {
		http.Redirect(w, r, "/child", http.StatusSeeOther)
		return
	}
	clientID, err := chatpage.NewClientID()
	if err != nil {
		http.Error(w, "Unable to display game", http.StatusInternalServerError)
		return
	}
	pref := appearance.Default()
	if h.opt.Looks != nil {
		pref = h.opt.Looks.Get(appearance.Subject{Kind: appearance.KindChild, TenantID: s.TenantID, ID: s.ChildID})
	}
	in := fourspage.Input{Peer: computerName, Skin: pref.Skin, Home: "/child", Path: "/child/fours-practice", Assets: "/child",
		CSRF: s.CSRFToken, ClientID: clientID, Alert: alert, Practice: &fourspage.Practice{}}
	if found {
		in.View = &v.View
		in.Practice.Level, in.Practice.CanTakeback = string(v.Level), v.CanTakeback
	}
	headers(w, true)
	if err := fourspage.Render(w, status, fourspage.Build(in)); err != nil {
		http.Error(w, "Unable to display game", http.StatusInternalServerError)
	}
}

func (h *handler) foursPracticeView(w http.ResponseWriter, r *http.Request) {
	s, err := h.sessions.Authenticate(r)
	if err != nil {
		headers(w, false)
		http.Redirect(w, r, "/child", http.StatusSeeOther)
		return
	}
	h.renderFoursPractice(w, r, s, http.StatusOK, "")
}

func (h *handler) foursPracticeStart(w http.ResponseWriter, r *http.Request) {
	s, form, ok := h.childForm(w, r, "level", "color")
	if !ok {
		return
	}
	_, err := h.opt.FoursPractice.Start(gamePrincipal(s), practice.Level(form.Get("level")), form.Get("color"))
	h.foursPracticeDone(w, r, s, err, "")
}

func (h *handler) foursPracticeAct(w http.ResponseWriter, r *http.Request) {
	s, form, ok := h.childForm(w, r, "kind")
	if !ok {
		return
	}
	// The page's forms carry an empty game field; practice has one game.
	if g := form["game"]; len(g) > 1 || len(g) == 1 && g[0] != "" {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	a, ok := chesspage.ActionFrom(form)
	if !ok {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	_, err := h.opt.FoursPractice.Act(gamePrincipal(s), a)
	h.foursPracticeDone(w, r, s, err, a.Kind)
}

func (h *handler) foursPracticeDone(w http.ResponseWriter, r *http.Request, s childsession.Session, err error, kind games.ActionKind) {
	switch {
	case err == nil:
		http.Redirect(w, r, "/child/fours-practice", http.StatusSeeOther)
	case errors.Is(err, games.ErrForbidden):
		http.Error(w, "Not allowed", http.StatusForbidden)
	default:
		if errors.Is(err, games.ErrRateLimited) {
			kind = "practice"
		}
		status, alert := fourspage.Explain(err, kind)
		h.renderFoursPractice(w, r, s, status, alert)
	}
}
