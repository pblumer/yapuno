package childweb

import (
	"crypto/subtle"
	"net/http"

	"github.com/pblumer/yapuno/internal/authz"
	"github.com/pblumer/yapuno/internal/calls"
	"github.com/pblumer/yapuno/internal/chatpage"
	"github.com/pblumer/yapuno/internal/childsession"
	"github.com/pblumer/yapuno/internal/sameorigin"
)

// Calls enables voice calls from the child's chats: with another child of a
// contact, and with its own guardians. Board, Relay and Now.
type Calls = chatpage.CallAPI

func callPrincipal(s childsession.Session) calls.Principal {
	return calls.Principal{Who: authz.Participant{TenantID: s.TenantID, ID: s.ChildID, Kind: authz.ParticipantChild}, DeviceID: s.DeviceID}
}

// callState answers the chat page's poll.
func (h *handler) callState(w http.ResponseWriter, r *http.Request) {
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
	h.opt.Calls.State(w, callPrincipal(s), id)
}

// callAct performs one step of a call: same origin and the session's CSRF
// token in a header.
func (h *handler) callAct(w http.ResponseWriter, r *http.Request) {
	headers(w, false)
	id := r.PathValue("id")
	if !conversationPattern.MatchString(id) {
		chatpage.JSONError(w, http.StatusNotFound, "not_found")
		return
	}
	if !sameorigin.Request(r) {
		chatpage.JSONError(w, http.StatusForbidden, "origin")
		return
	}
	s, err := h.sessions.Authenticate(r)
	if err != nil {
		chatpage.JSONError(w, http.StatusUnauthorized, "signed_out")
		return
	}
	token := r.Header.Get("X-CSRF-Token")
	if len(token) != len(s.CSRFToken) || subtle.ConstantTimeCompare([]byte(token), []byte(s.CSRFToken)) != 1 {
		chatpage.JSONError(w, http.StatusForbidden, "csrf")
		return
	}
	h.opt.Calls.Act(w, r, callPrincipal(s), id)
}
