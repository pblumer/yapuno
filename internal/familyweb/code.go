package familyweb

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/pblumer/yapuno/internal/appearance"
	"github.com/pblumer/yapuno/internal/chatpage"
	"github.com/pblumer/yapuno/internal/codebreaker"
	"github.com/pblumer/yapuno/internal/codegames"
	"github.com/pblumer/yapuno/internal/codepage"
	"github.com/pblumer/yapuno/internal/games"
)

// FamilyCodeDuels stores duels of the code-breaking game of guardians with
// their own children. It must authorize every call from current grant,
// identity, lock and game-enablement state.
type FamilyCodeDuels interface {
	GuardianInvite(g games.GuardianPrincipal, childID, clientID, level, secret string) (codegames.View, error)
	GuardianAct(g games.GuardianPrincipal, id string, a codegames.Action) (codegames.View, bool, error)
	GuardianGame(g games.GuardianPrincipal, id string) (codegames.View, error)
	GuardianLatest(g games.GuardianPrincipal, childID string) (codegames.View, bool, error)
}

// NewCodePages serves the code-breaking game of a guardian with one of
// their own children. Guardian and tenant come from the session; the child
// is named by the path and authorized by the store. looks may be nil.
func NewCodePages(auth Authenticator, store FamilyCodeDuels, families FamilyStore, looks AppearanceStore) (http.Handler, error) {
	if auth == nil || store == nil || families == nil {
		return nil, errors.New("authenticator, game store and family store are required")
	}
	h := &codeHandler{auth: auth, duels: store, families: families, looks: looks}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /family/code.js", chatAsset(codepage.JS))
	mux.HandleFunc("GET /family/code/{child}", h.view)
	mux.HandleFunc("GET /family/code/{child}/state", h.state)
	mux.HandleFunc("POST /family/code/{child}/invite", h.invite)
	mux.HandleFunc("POST /family/code/{child}/act", h.act)
	return mux, nil
}

type codeHandler struct {
	auth     Authenticator
	duels    FamilyCodeDuels
	families FamilyStore
	looks    AppearanceStore
}

func (h *codeHandler) childName(p Session, child string) (string, bool) {
	if !validChildID(child) {
		return "", false
	}
	for _, c := range h.families.Cards(p.GuardianID, p.TenantID) {
		if c.ID == child {
			return c.DisplayName, true
		}
	}
	return "", false
}

func (h *codeHandler) render(w http.ResponseWriter, r *http.Request, p Session, child, level string, status int, alert string) {
	name, ok := h.childName(p, child)
	if !ok {
		http.Redirect(w, r, "/family", http.StatusSeeOther)
		return
	}
	v, found, err := h.duels.GuardianLatest(principalOf(p), child)
	if err != nil {
		http.Redirect(w, r, "/family", http.StatusSeeOther)
		return
	}
	clientID, err := chatpage.NewClientID()
	if err != nil {
		http.Error(w, "Unable to display game", http.StatusInternalServerError)
		return
	}
	skinID := "classic"
	if h.looks != nil {
		skinID = h.looks.Get(appearance.Subject{Kind: appearance.KindGuardian, TenantID: p.TenantID, ID: p.GuardianID}).Skin
	}
	in := codepage.Input{Peer: name, Skin: skinID, Home: "/family", HomeLabel: "Zurück zur Familie",
		Path: "/family/code/" + url.PathEscape(child), Assets: "/family", CSRF: p.CSRFToken, ClientID: clientID, Alert: alert, Level: level}
	if found {
		in.View = &v
	}
	scriptHeaders(w)
	if err := codepage.Render(w, status, codepage.Build(in)); err != nil {
		http.Error(w, "Unable to display game", http.StatusInternalServerError)
	}
}

func (h *codeHandler) view(w http.ResponseWriter, r *http.Request) {
	headers(w)
	p, ok := authenticated(h.auth, w, r)
	if !ok {
		return
	}
	level := ""
	if v := r.URL.Query()["level"]; len(v) == 1 {
		if l, known := codebreaker.LevelByName(v[0]); known {
			level = l.Name
		}
	}
	h.render(w, r, p, r.PathValue("child"), level, http.StatusOK, "")
}

func (h *codeHandler) state(w http.ResponseWriter, r *http.Request) {
	headers(w)
	p, err := h.auth.Authenticate(r)
	if err != nil || p.GuardianID == "" || p.TenantID == "" {
		chatpage.JSONError(w, http.StatusUnauthorized, "signed_out")
		return
	}
	child := r.PathValue("child")
	if !validChildID(child) {
		chatpage.JSONError(w, http.StatusNotFound, "not_found")
		return
	}
	v, found, err := h.duels.GuardianLatest(principalOf(p), child)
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

func (h *codeHandler) invite(w http.ResponseWriter, r *http.Request) {
	headers(w)
	p, ok := authenticated(h.auth, w, r)
	if !ok {
		return
	}
	form, ok := postedFields(w, r, p, "client_id", "level")
	if !ok {
		return
	}
	child := r.PathValue("child")
	if !validChildID(child) {
		http.NotFound(w, r)
		return
	}
	level, known := codebreaker.LevelByName(form.Get("level"))
	secret, good := codepage.CodeFrom(form, level)
	if !known || !good {
		h.done(w, r, p, child, form.Get("level"), games.ErrInvalid)
		return
	}
	_, err := h.duels.GuardianInvite(principalOf(p), child, form.Get("client_id"), level.Name, secret)
	h.done(w, r, p, child, level.Name, err)
}

func (h *codeHandler) act(w http.ResponseWriter, r *http.Request) {
	headers(w)
	p, ok := authenticated(h.auth, w, r)
	if !ok {
		return
	}
	form, ok := postedFields(w, r, p, "client_id", "game", "kind")
	if !ok {
		return
	}
	child := r.PathValue("child")
	if !validChildID(child) {
		http.NotFound(w, r)
		return
	}
	gp := principalOf(p)
	current, err := h.duels.GuardianGame(gp, form.Get("game"))
	if err != nil || current.Scope != games.FamilyScope(p.TenantID, p.GuardianID, child) {
		http.Error(w, "Not authorized", http.StatusForbidden)
		return
	}
	a, ok := codepage.ActionFrom(form, current.Level)
	if !ok {
		h.done(w, r, p, child, "", games.ErrInvalid)
		return
	}
	_, _, err = h.duels.GuardianAct(gp, form.Get("game"), a)
	h.done(w, r, p, child, "", err)
}

func (h *codeHandler) done(w http.ResponseWriter, r *http.Request, p Session, child, level string, err error) {
	switch {
	case err == nil:
		http.Redirect(w, r, "/family/code/"+url.PathEscape(child), http.StatusSeeOther)
	case errors.Is(err, games.ErrForbidden):
		http.Error(w, "Not authorized", http.StatusForbidden)
	default:
		status, alert := codepage.Explain(err)
		h.render(w, r, p, child, level, status, alert)
	}
}
