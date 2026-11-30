package childweb

import (
	"crypto/subtle"
	"errors"
	"html/template"
	"mime"
	"net/http"
	"net/url"

	"github.com/pblumer/yapuno/internal/appearance"
	"github.com/pblumer/yapuno/internal/chatpage"
	"github.com/pblumer/yapuno/internal/chesspage"
	"github.com/pblumer/yapuno/internal/childsession"
	"github.com/pblumer/yapuno/internal/contacts"
	"github.com/pblumer/yapuno/internal/fourspage"
	"github.com/pblumer/yapuno/internal/games"
	"github.com/pblumer/yapuno/internal/review"
)

// Games stores games of one kind (chess, four in a row). It must authorize every call from current
// contact, block, profile, device and guardian-enablement state.
type Games interface {
	Invite(p games.Principal, contactID, clientID string, mode games.Mode, tips bool) (games.View, error)
	Act(p games.Principal, gameID string, a games.Action) (games.View, bool, error)
	Game(p games.Principal, gameID string) (games.View, error)
	Latest(p games.Principal, contactID string) (games.View, bool, error)
}

func gamePrincipal(s childsession.Session) games.Principal {
	return games.Principal{Party: contacts.Party{TenantID: s.TenantID, ChildID: s.ChildID}, DeviceID: s.DeviceID}
}

// board is one kind of game between two people: its store, its path and
// its page.
type board struct {
	store Games
	// path is "/child/play/" or "/child/fours/".
	path string
	// render writes the page of the game; v is nil without a game.
	render  func(w http.ResponseWriter, status int, base boardPage, v *games.View) error
	explain func(error, games.ActionKind) (int, string)
}

// boardPage is what every game page shows besides the game.
type boardPage struct {
	Peer                     string
	Figure                   template.HTML
	Skin, Path, CSRF, Client string
	Alert, Moved             string
}

func chessBoard(store Games) *board {
	return &board{store: store, path: "/child/play/", explain: chesspage.Explain,
		render: func(w http.ResponseWriter, status int, b boardPage, v *games.View) error {
			in := chesspage.Input{Peer: b.Peer, PeerFigure: b.Figure, Skin: b.Skin, Home: "/child", Path: b.Path, Assets: "/child",
				CSRF: b.CSRF, ClientID: b.Client, Alert: b.Alert, Moved: b.Moved, View: v}
			if v != nil && v.Phase == games.Finished && len(v.Moves) > 0 {
				in.Reviewed, in.Review = true, review.Cached(v.Moves, v.YourColor)
			}
			return chesspage.Render(w, status, chesspage.Build(in))
		}}
}

func foursBoard(store Games) *board {
	return &board{store: store, path: "/child/fours/", explain: fourspage.Explain,
		render: func(w http.ResponseWriter, status int, b boardPage, v *games.View) error {
			return fourspage.Render(w, status, fourspage.Build(fourspage.Input{Peer: b.Peer, PeerFigure: b.Figure, Skin: b.Skin,
				Home: "/child", Path: b.Path, Assets: "/child", CSRF: b.CSRF, ClientID: b.Client, Alert: b.Alert, View: v}))
		}}
}

func (h *handler) mountPlay(mux *http.ServeMux, b *board) {
	mux.HandleFunc("GET "+b.path+"{id}", func(w http.ResponseWriter, r *http.Request) { h.playView(b, w, r) })
	mux.HandleFunc("GET "+b.path+"{id}/state", func(w http.ResponseWriter, r *http.Request) { h.playState(b, w, r) })
	mux.HandleFunc("POST "+b.path+"{id}/invite", func(w http.ResponseWriter, r *http.Request) { h.playInvite(b, w, r) })
	mux.HandleFunc("POST "+b.path+"{id}/act", func(w http.ResponseWriter, r *http.Request) { h.playAct(b, w, r) })
}

// playNote is the short hint next to a contact on the home page. ok is
// false when the two may not play this game right now.
func (h *handler) playNote(b *board, s childsession.Session, contactID string) (string, bool) {
	if b == nil {
		return "", false
	}
	v, found, err := b.store.Latest(gamePrincipal(s), contactID)
	if err != nil {
		return "", false
	}
	switch {
	case !found:
		return "", true
	case v.YourTurnToAnswer():
		return "Einladung", true
	case v.YourTurn():
		return "Du bist am Zug", true
	}
	return "", true
}

// playPeer names the other player of a scope: a child of one of the
// child's own contacts, or one of the child's own guardians.
func (h *handler) playPeer(s childsession.Session, scope string) (string, template.HTML, bool) {
	self := contacts.Party{TenantID: s.TenantID, ChildID: s.ChildID}
	if name, ok := h.peerName(s, scope); ok {
		return name, h.peerFigure(self, scope), true
	}
	if t, ok := h.familyGame(s, scope); ok {
		return t.Name, h.guardianFigure(t.Guardian), true
	}
	return "", "", false
}

// familyGame returns the child's guardian whose game scope this is.
func (h *handler) familyGame(s childsession.Session, scope string) (FamilyThread, bool) {
	if h.opt.Family == nil {
		return FamilyThread{}, false
	}
	for _, t := range h.opt.Family.FamilyThreads(s) {
		if t.Guardian.Kind == appearance.KindGuardian && t.Guardian.TenantID == s.TenantID &&
			games.FamilyScope(s.TenantID, t.Guardian.ID, s.ChildID) == scope {
			return t, true
		}
	}
	return FamilyThread{}, false
}

// renderPlay writes the game page for a contact or a guardian of the child.
// A child that may not play there is sent back home.
func (h *handler) renderPlay(b *board, w http.ResponseWriter, r *http.Request, s childsession.Session, contactID string, status int, alert, moved string) {
	name, figure, ok := h.playPeer(s, contactID)
	if !ok {
		http.Redirect(w, r, "/child", http.StatusSeeOther)
		return
	}
	v, found, err := b.store.Latest(gamePrincipal(s), contactID)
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
	var view *games.View
	if found {
		view = &v
	}
	headers(w, true)
	base := boardPage{Peer: name, Figure: figure, Skin: pref.Skin, Path: b.path + contactID, CSRF: s.CSRFToken,
		Client: clientID, Alert: alert, Moved: moved}
	if err := b.render(w, status, base, view); err != nil {
		http.Error(w, "Unable to display game", http.StatusInternalServerError)
	}
}

func (h *handler) playView(b *board, w http.ResponseWriter, r *http.Request) {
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
	h.renderPlay(b, w, r, s, id, http.StatusOK, "", "")
}

// playState answers the page's poll with a signature of what it shows. It
// carries no identifiers of either child.
func (h *handler) playState(b *board, w http.ResponseWriter, r *http.Request) {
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
	v, found, err := b.store.Latest(gamePrincipal(s), id)
	if err != nil {
		chatpage.JSONError(w, http.StatusForbidden, "not_allowed")
		return
	}
	var view *games.View
	if found {
		view = &v
	}
	chatpage.WriteJSON(w, http.StatusOK, map[string]string{"sig": chesspage.Signature(view)})
}

// playForm checks a no-script post: session, form encoding, a small body,
// exactly one value per expected field and the session's CSRF token.
func (h *handler) playForm(w http.ResponseWriter, r *http.Request, fields ...string) (childsession.Session, url.Values, bool) {
	headers(w, false)
	if !conversationPattern.MatchString(r.PathValue("id")) {
		http.NotFound(w, r)
		return childsession.Session{}, nil, false
	}
	return h.childForm(w, r, fields...)
}

// childForm is playForm without a contact in the path.
func (h *handler) childForm(w http.ResponseWriter, r *http.Request, fields ...string) (childsession.Session, url.Values, bool) {
	headers(w, false)
	s, err := h.sessions.Authenticate(r)
	if err != nil {
		http.Error(w, "Authentication required", http.StatusUnauthorized)
		return childsession.Session{}, nil, false
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/x-www-form-urlencoded" {
		http.Error(w, "Expected form data", http.StatusUnsupportedMediaType)
		return childsession.Session{}, nil, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return childsession.Session{}, nil, false
	}
	for _, field := range append([]string{"csrf_token", "client_id"}, fields...) {
		if len(r.PostForm[field]) != 1 {
			http.Error(w, "Invalid form", http.StatusBadRequest)
			return childsession.Session{}, nil, false
		}
	}
	token := r.PostForm.Get("csrf_token")
	if len(token) != len(s.CSRFToken) || subtle.ConstantTimeCompare([]byte(token), []byte(s.CSRFToken)) != 1 {
		http.Error(w, "Invalid CSRF token", http.StatusForbidden)
		return childsession.Session{}, nil, false
	}
	return s, r.PostForm, true
}

func (h *handler) playInvite(b *board, w http.ResponseWriter, r *http.Request) {
	s, form, ok := h.playForm(w, r, "mode")
	if !ok {
		return
	}
	id := r.PathValue("id")
	// Tips are a checkbox: absent means no tips.
	var tips bool
	switch values := form["tips"]; {
	case len(values) == 0:
	case len(values) == 1 && values[0] == "yes":
		tips = true
	default:
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	_, err := b.store.Invite(gamePrincipal(s), id, form.Get("client_id"), games.Mode(form.Get("mode")), tips)
	switch {
	case err == nil:
		http.Redirect(w, r, b.path+id, http.StatusSeeOther)
	case errors.Is(err, games.ErrForbidden):
		http.Error(w, "Not allowed", http.StatusForbidden)
	default:
		status, alert := b.explain(err, "")
		h.renderPlay(b, w, r, s, id, status, alert, "")
	}
}

func (h *handler) playAct(b *board, w http.ResponseWriter, r *http.Request) {
	s, form, ok := h.playForm(w, r, "game", "kind")
	if !ok {
		return
	}
	id, gameID := r.PathValue("id"), form.Get("game")
	a, ok := chesspage.ActionFrom(form)
	if !ok {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	// The game must belong to the contact in the path; it is checked before
	// anything is done, since the store authorizes by game only.
	p := gamePrincipal(s)
	current, err := b.store.Game(p, gameID)
	if err != nil || current.Scope != id {
		http.Error(w, "Not allowed", http.StatusForbidden)
		return
	}
	_, _, err = b.store.Act(p, gameID, a)
	switch {
	case err == nil:
		http.Redirect(w, r, b.path+id, http.StatusSeeOther)
	case errors.Is(err, games.ErrForbidden):
		http.Error(w, "Not allowed", http.StatusForbidden)
	default:
		status, alert := b.explain(err, a.Kind)
		h.renderPlay(b, w, r, s, id, status, alert, a.Move)
	}
}
