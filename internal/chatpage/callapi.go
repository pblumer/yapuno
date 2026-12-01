package chatpage

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/pblumer/yapuno/internal/calls"
)

// CallBoard runs voice calls. It must authorize every call from current
// state (calls.Gate).
type CallBoard interface {
	State(p calls.Principal, scope string) (calls.View, error)
	Act(p calls.Principal, scope string, a calls.Action) (calls.View, error)
}

// CallRelay hands out time-limited relay credentials.
type CallRelay interface {
	Credentials(now time.Time) calls.Credentials
}

// CallAPI answers the call requests of a chat page, for children and
// guardians alike. Callers authenticate, check the origin and the CSRF token
// and build the principal from the verified session; CallAPI only decodes,
// asks the board and answers. Its answers carry no identifiers of people or
// devices.
type CallAPI struct {
	Board CallBoard
	Relay CallRelay
	Now   func() time.Time
}

// Enabled reports whether calls are configured.
func (a CallAPI) Enabled() bool { return a.Board != nil && a.Relay != nil }

// callBodyLimit bounds a request with one session description.
const callBodyLimit = calls.MaxSDP + 1024

type callAnswer struct {
	calls.View
	// Relay is given only to a participant whose call goes on on this
	// device or session, and only once a connection is needed.
	Relay *calls.Credentials `json:"relay,omitempty"`
}

func (a CallAPI) answer(w http.ResponseWriter, v calls.View) {
	out := callAnswer{View: v}
	if c := v.Call; c != nil && !c.Elsewhere && (c.State == calls.Accepted || c.State == calls.Active || c.State == calls.Ringing && c.Mine) {
		now := time.Now
		if a.Now != nil {
			now = a.Now
		}
		cred := a.Relay.Credentials(now())
		out.Relay = &cred
	}
	WriteJSON(w, http.StatusOK, out)
}

func callError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, calls.ErrForbidden):
		JSONError(w, http.StatusForbidden, "not_allowed")
	case errors.Is(err, calls.ErrBusy):
		JSONError(w, http.StatusConflict, "busy")
	case errors.Is(err, calls.ErrNotNow):
		JSONError(w, http.StatusConflict, "not_now")
	case errors.Is(err, calls.ErrRateLimited):
		w.Header().Set("Retry-After", "600")
		JSONError(w, http.StatusTooManyRequests, "slow_down")
	case errors.Is(err, calls.ErrInvalid):
		JSONError(w, http.StatusBadRequest, "invalid")
	default:
		JSONError(w, http.StatusServiceUnavailable, "unavailable")
	}
}

// State answers the page's poll.
func (a CallAPI) State(w http.ResponseWriter, p calls.Principal, scope string) {
	v, err := a.Board.State(p, scope)
	if err != nil {
		callError(w, err)
		return
	}
	a.answer(w, v)
}

type callRequest struct {
	Action string `json:"action"`
	Call   string `json:"call"`
	SDP    string `json:"sdp,omitempty"`
}

// Act performs one step of a call: JSON only, unknown fields refused,
// bounded body.
func (a CallAPI) Act(w http.ResponseWriter, r *http.Request, p calls.Principal, scope string) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		JSONError(w, http.StatusUnsupportedMediaType, "content_type")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, callBodyLimit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var in callRequest
	if err := dec.Decode(&in); err != nil {
		JSONError(w, http.StatusBadRequest, "invalid")
		return
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		JSONError(w, http.StatusBadRequest, "invalid")
		return
	}
	v, err := a.Board.Act(p, scope, calls.Action{Kind: in.Action, Call: in.Call, SDP: in.SDP})
	if err != nil {
		callError(w, err)
		return
	}
	a.answer(w, v)
}
