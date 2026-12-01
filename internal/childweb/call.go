package childweb

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/pblumer/yapuno/internal/calls"
	"github.com/pblumer/yapuno/internal/chatpage"
	"github.com/pblumer/yapuno/internal/childsession"
	"github.com/pblumer/yapuno/internal/contacts"
	"github.com/pblumer/yapuno/internal/sameorigin"
)

// CallBoard runs voice calls between two children of a contact. It must
// authorize every call from current state (calls.Gate).
type CallBoard interface {
	State(p calls.Principal, scope string) (calls.View, error)
	Act(p calls.Principal, scope string, a calls.Action) (calls.View, error)
}

// CallRelay hands out time-limited relay credentials.
type CallRelay interface {
	Credentials(now time.Time) calls.Credentials
}

// Calls enables voice calls from a chat between two children. Both are
// needed.
type Calls struct {
	Board CallBoard
	Relay CallRelay
	Now   func() time.Time
}

// callBodyLimit bounds a request with one session description.
const callBodyLimit = calls.MaxSDP + 1024

func callPrincipal(s childsession.Session) calls.Principal {
	return calls.Principal{Party: contacts.Party{TenantID: s.TenantID, ChildID: s.ChildID}, DeviceID: s.DeviceID}
}

type callResponse struct {
	calls.View
	// Relay is given only to a participant whose call goes on on this
	// device, and only once a connection is needed.
	Relay *calls.Credentials `json:"relay,omitempty"`
}

func (h *handler) callAnswer(w http.ResponseWriter, v calls.View) {
	out := callResponse{View: v}
	if c := v.Call; c != nil && !c.Elsewhere && (c.State == calls.Accepted || c.State == calls.Active || c.State == calls.Ringing && c.Mine) {
		cred := h.opt.Calls.Relay.Credentials(h.opt.Calls.Now())
		out.Relay = &cred
	}
	chatpage.WriteJSON(w, http.StatusOK, out)
}

func callError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, calls.ErrForbidden):
		chatpage.JSONError(w, http.StatusForbidden, "not_allowed")
	case errors.Is(err, calls.ErrBusy):
		chatpage.JSONError(w, http.StatusConflict, "busy")
	case errors.Is(err, calls.ErrNotNow):
		chatpage.JSONError(w, http.StatusConflict, "not_now")
	case errors.Is(err, calls.ErrRateLimited):
		w.Header().Set("Retry-After", "600")
		chatpage.JSONError(w, http.StatusTooManyRequests, "slow_down")
	case errors.Is(err, calls.ErrInvalid):
		chatpage.JSONError(w, http.StatusBadRequest, "invalid")
	default:
		chatpage.JSONError(w, http.StatusServiceUnavailable, "unavailable")
	}
}

// callState answers the chat page's poll. It carries no identifiers of
// either child or device.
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
	v, err := h.opt.Calls.Board.State(callPrincipal(s), id)
	if err != nil {
		callError(w, err)
		return
	}
	h.callAnswer(w, v)
}

type callRequest struct {
	Action string `json:"action"`
	Call   string `json:"call"`
	SDP    string `json:"sdp,omitempty"`
}

// callAct performs one step of a call: same origin, JSON, the session's
// CSRF token in a header and a bounded body.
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
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		chatpage.JSONError(w, http.StatusUnsupportedMediaType, "content_type")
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
	r.Body = http.MaxBytesReader(w, r.Body, callBodyLimit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var in callRequest
	if err := dec.Decode(&in); err != nil {
		chatpage.JSONError(w, http.StatusBadRequest, "invalid")
		return
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		chatpage.JSONError(w, http.StatusBadRequest, "invalid")
		return
	}
	v, err := h.opt.Calls.Board.Act(callPrincipal(s), id, calls.Action{Kind: in.Action, Call: in.Call, SDP: in.SDP})
	if err != nil {
		callError(w, err)
		return
	}
	h.callAnswer(w, v)
}
