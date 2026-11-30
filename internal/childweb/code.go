package childweb

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/pblumer/yapuno/internal/appearance"
	"github.com/pblumer/yapuno/internal/chatpage"
	"github.com/pblumer/yapuno/internal/childsession"
	"github.com/pblumer/yapuno/internal/codebreaker"
	"github.com/pblumer/yapuno/internal/codegames"
	"github.com/pblumer/yapuno/internal/codepage"
	"github.com/pblumer/yapuno/internal/games"
	"github.com/pblumer/yapuno/internal/practice"
)

// CodeDuels stores duels of the code-breaking game. It must authorize every
// call from current contact, block, profile, device and guardian-enablement
// state.
type CodeDuels interface {
	Invite(p games.Principal, scope, clientID, level, secret string) (codegames.View, error)
	Act(p games.Principal, id string, a codegames.Action) (codegames.View, bool, error)
	Game(p games.Principal, id string) (codegames.View, error)
	Latest(p games.Principal, scope string) (codegames.View, bool, error)
}

// CodePractice stores one code-breaking game per child against the
// computer. It must authorize every call like CodeDuels, without contact.
type CodePractice interface {
	Current(p games.Principal) (practice.CodeView, bool, error)
	Start(p games.Principal, level string) (practice.CodeView, error)
	Guess(p games.Principal, code string, count int) (practice.CodeView, error)
	GiveUp(p games.Principal) (practice.CodeView, error)
}

func (h *handler) mountCode(mux *http.ServeMux) {
	mux.HandleFunc("GET /child/code/{id}", h.codeView)
	mux.HandleFunc("GET /child/code/{id}/state", h.codeState)
	mux.HandleFunc("POST /child/code/{id}/invite", h.codeInvite)
	mux.HandleFunc("POST /child/code/{id}/act", h.codeAct)
}

func (h *handler) mountCodePractice(mux *http.ServeMux) {
	mux.HandleFunc("GET /child/code-practice", h.codePracticeView)
	mux.HandleFunc("POST /child/code-practice/start", h.codePracticeStart)
	mux.HandleFunc("POST /child/code-practice/guess", h.codePracticeGuess)
	mux.HandleFunc("POST /child/code-practice/giveup", h.codePracticeGiveUp)
}

// codeNote is the hint next to a person on the home page; ok is false when
// the two may not play the code-breaking game right now.
func (h *handler) codeNote(s childsession.Session, scope string) (string, bool) {
	if h.opt.Code == nil {
		return "", false
	}
	v, found, err := h.opt.Code.Latest(gamePrincipal(s), scope)
	switch {
	case err != nil:
		return "", false
	case !found:
		return "", true
	case v.YourTurnToAnswer():
		return "Einladung", true
	case v.YourTurn():
		return "Du bist dran", true
	}
	return "", true
}

func (h *handler) skinOf(s childsession.Session) string {
	if h.opt.Looks == nil {
		return appearance.Default().Skin
	}
	return h.opt.Looks.Get(appearance.Subject{Kind: appearance.KindChild, TenantID: s.TenantID, ID: s.ChildID}).Skin
}

func (h *handler) renderCode(w http.ResponseWriter, r *http.Request, s childsession.Session, scope, level string, status int, alert string) {
	name, figure, ok := h.playPeer(s, scope)
	if !ok {
		http.Redirect(w, r, "/child", http.StatusSeeOther)
		return
	}
	v, found, err := h.opt.Code.Latest(gamePrincipal(s), scope)
	if err != nil {
		http.Redirect(w, r, "/child", http.StatusSeeOther)
		return
	}
	clientID, err := chatpage.NewClientID()
	if err != nil {
		http.Error(w, "Unable to display game", http.StatusInternalServerError)
		return
	}
	in := codepage.Input{Peer: name, PeerFigure: figure, Skin: h.skinOf(s), Home: "/child", Path: "/child/code/" + scope,
		Assets: "/child", CSRF: s.CSRFToken, ClientID: clientID, Alert: alert, Level: level}
	if found {
		in.View = &v
	}
	headers(w, true)
	if err := codepage.Render(w, status, codepage.Build(in)); err != nil {
		http.Error(w, "Unable to display game", http.StatusInternalServerError)
	}
}

// chosenLevel reads the level a page link selects; anything else is "".
func chosenLevel(q url.Values) string {
	if v := q["level"]; len(v) == 1 {
		if l, ok := codebreaker.LevelByName(v[0]); ok {
			return l.Name
		}
	}
	return ""
}

func (h *handler) codeView(w http.ResponseWriter, r *http.Request) {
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
	h.renderCode(w, r, s, id, chosenLevel(r.URL.Query()), http.StatusOK, "")
}

// codeState answers the page's poll; it carries no identifiers.
func (h *handler) codeState(w http.ResponseWriter, r *http.Request) {
	headers(w, false)
	id := r.PathValue("id")
	if !conversationPattern.MatchString(id) {
		chatpage.JSONError(w, http.StatusNotFound, "not_found")
		return
	}
	s, err := h.sessions.Authenticate(r)
	if err != nil {
		chatpage.JSONError(w, http.StatusUnauthorized, "signed_out")
		return
	}
	v, found, err := h.opt.Code.Latest(gamePrincipal(s), id)
	if err != nil {
		chatpage.JSONError(w, http.StatusForbidden, "not_allowed")
		return
	}
	sig := "none"
	if found {
		sig = codepage.Build(codepage.Input{View: &v}).Sig
	}
	chatpage.WriteJSON(w, http.StatusOK, map[string]string{"sig": sig})
}

func (h *handler) codeInvite(w http.ResponseWriter, r *http.Request) {
	s, form, ok := h.playForm(w, r, "level")
	if !ok {
		return
	}
	id := r.PathValue("id")
	level, known := codebreaker.LevelByName(form.Get("level"))
	secret, good := CodeOf(form, level)
	if !known || !good {
		h.codeDone(w, r, s, id, form.Get("level"), games.ErrInvalid)
		return
	}
	_, err := h.opt.Code.Invite(gamePrincipal(s), id, form.Get("client_id"), level.Name, secret)
	h.codeDone(w, r, s, id, level.Name, err)
}

// CodeOf reads a code of the level from the picker fields.
func CodeOf(form url.Values, l codebreaker.Level) (string, bool) { return codepage.CodeFrom(form, l) }

func (h *handler) codeAct(w http.ResponseWriter, r *http.Request) {
	s, form, ok := h.playForm(w, r, "game", "kind")
	if !ok {
		return
	}
	id, gameID := r.PathValue("id"), form.Get("game")
	// The duel must belong to the person in the path; it is checked before
	// anything is done.
	p := gamePrincipal(s)
	current, err := h.opt.Code.Game(p, gameID)
	if err != nil || current.Scope != id {
		http.Error(w, "Not allowed", http.StatusForbidden)
		return
	}
	a, ok := codepage.ActionFrom(form, current.Level)
	if !ok {
		h.codeDone(w, r, s, id, "", games.ErrInvalid)
		return
	}
	_, _, err = h.opt.Code.Act(p, gameID, a)
	h.codeDone(w, r, s, id, "", err)
}

func (h *handler) codeDone(w http.ResponseWriter, r *http.Request, s childsession.Session, id, level string, err error) {
	switch {
	case err == nil:
		http.Redirect(w, r, "/child/code/"+id, http.StatusSeeOther)
	case errors.Is(err, games.ErrForbidden):
		http.Error(w, "Not allowed", http.StatusForbidden)
	default:
		status, alert := codepage.Explain(err)
		h.renderCode(w, r, s, id, level, status, alert)
	}
}

// mayCodePractice reports whether the home page offers it right now.
func (h *handler) mayCodePractice(s childsession.Session) bool {
	if h.opt.CodePractice == nil {
		return false
	}
	_, _, err := h.opt.CodePractice.Current(gamePrincipal(s))
	return err == nil
}

func (h *handler) renderCodePractice(w http.ResponseWriter, r *http.Request, s childsession.Session, status int, alert string) {
	v, found, err := h.opt.CodePractice.Current(gamePrincipal(s))
	if err != nil {
		http.Redirect(w, r, "/child", http.StatusSeeOther)
		return
	}
	clientID, err := chatpage.NewClientID()
	if err != nil {
		http.Error(w, "Unable to display game", http.StatusInternalServerError)
		return
	}
	in := codepage.PracticeInput{Skin: h.skinOf(s), Home: "/child", Path: "/child/code-practice", Assets: "/child",
		CSRF: s.CSRFToken, ClientID: clientID, Alert: alert}
	if found {
		in.View = &v
	}
	headers(w, true)
	if err := codepage.Render(w, status, codepage.BuildPractice(in)); err != nil {
		http.Error(w, "Unable to display game", http.StatusInternalServerError)
	}
}

func (h *handler) codePracticeView(w http.ResponseWriter, r *http.Request) {
	s, err := h.sessions.Authenticate(r)
	if err != nil {
		headers(w, false)
		http.Redirect(w, r, "/child", http.StatusSeeOther)
		return
	}
	h.renderCodePractice(w, r, s, http.StatusOK, "")
}

func (h *handler) codePracticeStart(w http.ResponseWriter, r *http.Request) {
	s, form, ok := h.childForm(w, r, "level")
	if !ok {
		return
	}
	_, err := h.opt.CodePractice.Start(gamePrincipal(s), form.Get("level"))
	h.codePracticeDone(w, r, s, err)
}

func (h *handler) codePracticeGuess(w http.ResponseWriter, r *http.Request) {
	s, form, ok := h.childForm(w, r, "count")
	if !ok {
		return
	}
	v, found, err := h.opt.CodePractice.Current(gamePrincipal(s))
	if err != nil || !found {
		h.codePracticeDone(w, r, s, games.ErrNotNow)
		return
	}
	code, good := CodeOf(form, v.Level)
	n, counted := codepage.CountFrom(form["count"])
	if !good || !counted {
		h.codePracticeDone(w, r, s, games.ErrInvalid)
		return
	}
	_, err = h.opt.CodePractice.Guess(gamePrincipal(s), code, n)
	h.codePracticeDone(w, r, s, err)
}

func (h *handler) codePracticeGiveUp(w http.ResponseWriter, r *http.Request) {
	s, _, ok := h.childForm(w, r)
	if !ok {
		return
	}
	_, err := h.opt.CodePractice.GiveUp(gamePrincipal(s))
	h.codePracticeDone(w, r, s, err)
}

func (h *handler) codePracticeDone(w http.ResponseWriter, r *http.Request, s childsession.Session, err error) {
	switch {
	case err == nil:
		http.Redirect(w, r, "/child/code-practice", http.StatusSeeOther)
	case errors.Is(err, games.ErrForbidden):
		http.Error(w, "Not allowed", http.StatusForbidden)
	case errors.Is(err, games.ErrRateLimited):
		h.renderCodePractice(w, r, s, http.StatusTooManyRequests, "Das war sehr schnell. Warte einen Moment und versuch es nochmals.")
	default:
		status, alert := codepage.Explain(err)
		h.renderCodePractice(w, r, s, status, alert)
	}
}
