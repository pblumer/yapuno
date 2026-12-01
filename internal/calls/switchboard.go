package calls

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"sync"
	"time"

	"github.com/pblumer/yapuno/internal/authz"
)

var (
	ErrNotNow      = errors.New("not possible in this state of the call")
	ErrBusy        = errors.New("one of the two is in another call")
	ErrRateLimited = errors.New("too many call requests")
)

// Limits of a call. Placeholders from the ADR draft.
const (
	// RingFor bounds ringing, and the time from accepting to talking.
	RingFor = 45 * time.Second
	// MaxCall bounds a call from the moment both are connected.
	MaxCall = 60 * time.Minute
	// MaxRequestsPerHour bounds call requests per pair, in either direction.
	MaxRequestsPerHour = 5
	// QuietWarning is how long before a quiet time both are told the call
	// will end.
	QuietWarning = 5 * time.Minute
	// keepEnded is how long an ended call is still shown.
	keepEnded = 60 * time.Second
)

// Principal is who acts: a child on one device, or a guardian in one
// session. It is made from a verified session only. DeviceID binds a call to
// the device or session that requested or accepted it.
type Principal struct {
	Who      authz.Participant
	DeviceID string
}

// Decision is the current access decision for one principal in one scope.
type Decision struct {
	// Peer is the other participant of the scope.
	Peer authz.Participant
	// OK says the two may talk right now.
	OK bool
	// QuietIn is how long until a quiet time of either child begins, if
	// known; zero means none is coming.
	QuietIn time.Duration
}

// Gate decides from current state, at the moment of every call, whether a
// principal may call in a scope: a contact between two children, or a
// conversation of a guardian with their own child or with another guardian.
type Gate interface {
	Check(p Principal, scope string, now time.Time) Decision
}

// States of a call.
const (
	Ringing  = "ringing"
	Accepted = "accepted"
	Active   = "active"
	Ended    = "ended"
)

// Why a call ended, as the participants see it.
const (
	ReasonHangup = "hangup"
	// ReasonUnavailable covers declined and missed: a caller cannot tell
	// them apart.
	ReasonUnavailable = "unavailable"
	ReasonMissed      = ReasonUnavailable
	// ReasonEnded is an end by the rules: block, guardians, quiet time,
	// device or profile, or a call that never connected.
	ReasonEnded = "ended"
	ReasonLimit = "limit"
)

// Action kinds.
const (
	Request = "request"
	Accept  = "accept"
	Decline = "decline"
	Offer   = "offer"
	Answer  = "answer"
	Hangup  = "hangup"
)

// Action is one step of a call.
type Action struct {
	Kind string
	Call string
	SDP  string
}

// CallView is a call as one participant on one device sees it. It carries
// no identifiers of either child or device.
type CallView struct {
	ID    string `json:"id"`
	State string `json:"state"`
	// Mine says the viewer is the caller.
	Mine bool `json:"mine"`
	// Offer is shown to the callee's answering device, Answer to the
	// caller's device, while the call lasts.
	Offer  string `json:"offer,omitempty"`
	Answer string `json:"answer,omitempty"`
	Reason string `json:"reason,omitempty"`
	// Elsewhere says the viewer's call runs on another of its devices.
	Elsewhere bool `json:"elsewhere,omitempty"`
	QuietSoon bool `json:"quiet_soon,omitempty"`
	Seconds   int  `json:"seconds,omitempty"`
}

// View is what the page of a scope shows about calls.
type View struct {
	// CanCall says a request would be accepted now.
	CanCall bool      `json:"can_call"`
	Call    *CallView `json:"call,omitempty"`
}

type call struct {
	id, scope                    string
	caller, callee               authz.Participant
	callerDevice, calleeDevice   string
	state, reason                string
	created, accepted, connected time.Time
	ended                        time.Time
	offer, answer                string
}

func (c *call) live() bool { return c.state != Ended }

func (c *call) has(p authz.Participant) bool { return c.caller == p || c.callee == p }

func (c *call) end(reason string, now time.Time) {
	if !c.live() {
		return
	}
	c.state, c.reason, c.ended = Ended, reason, now
	c.offer, c.answer = "", ""
}

// Switchboard holds the calls in memory. Nothing of a call is written to
// disk; a restart ends every call.
type Switchboard struct {
	gate Gate
	now  func() time.Time

	mu       sync.Mutex
	calls    map[string]*call
	requests map[string][]time.Time
}

// NewSwitchboard needs the access decision and a clock.
func NewSwitchboard(gate Gate, now func() time.Time) (*Switchboard, error) {
	if gate == nil || now == nil {
		return nil, ErrInvalid
	}
	return &Switchboard{gate: gate, now: now, calls: map[string]*call{}, requests: map[string][]time.Time{}}, nil
}

// sweep ends calls that ran out of time and forgets old ones.
func (b *Switchboard) sweep(now time.Time) {
	for scope, c := range b.calls {
		switch {
		case c.state == Ringing && now.Sub(c.created) > RingFor:
			c.end(ReasonMissed, now)
		case c.state == Accepted && now.Sub(c.accepted) > RingFor:
			c.end(ReasonEnded, now)
		case c.state == Active && now.Sub(c.connected) > MaxCall:
			c.end(ReasonLimit, now)
		}
		if !c.live() && now.Sub(c.ended) > keepEnded {
			delete(b.calls, scope)
		}
	}
	for scope, times := range b.requests {
		kept := times[:0]
		for _, t := range times {
			if now.Sub(t) < time.Hour {
				kept = append(kept, t)
			}
		}
		if len(kept) == 0 {
			delete(b.requests, scope)
		} else {
			b.requests[scope] = kept
		}
	}
}

func (b *Switchboard) busy(p authz.Participant) bool {
	for _, c := range b.calls {
		if c.live() && c.has(p) {
			return true
		}
	}
	return false
}

// enter checks access and returns the decision; a call of a scope the
// principal may no longer use is ended.
func (b *Switchboard) enter(p Principal, scope string) (Decision, time.Time, error) {
	now := b.now()
	d := b.gate.Check(p, scope, now)
	b.mu.Lock()
	b.sweep(now)
	if !d.OK {
		if c := b.calls[scope]; c != nil && c.has(p.Who) {
			c.end(ReasonEnded, now)
		}
		b.mu.Unlock()
		return Decision{}, now, ErrForbidden
	}
	return d, now, nil
}

func (b *Switchboard) view(p Principal, scope string, d Decision, now time.Time) View {
	v := View{}
	c := b.calls[scope]
	if c != nil && !c.has(p.Who) {
		c = nil
	}
	v.CanCall = (c == nil || !c.live()) && !b.busy(p.Who) && !b.busy(d.Peer) && len(b.requests[scope]) < MaxRequestsPerHour
	if c == nil {
		return v
	}
	cv := &CallView{ID: c.id, State: c.state, Mine: c.caller == p.Who, Reason: c.reason}
	device := c.callerDevice
	if !cv.Mine {
		device = c.calleeDevice
	}
	here := device == p.DeviceID
	cv.Elsewhere = device != "" && !here && c.live()
	if c.live() && here {
		if cv.Mine {
			cv.Answer = c.answer
		} else {
			cv.Offer = c.offer
		}
	}
	if c.state == Active {
		cv.Seconds = int(now.Sub(c.connected) / time.Second)
	}
	cv.QuietSoon = c.live() && d.QuietIn > 0 && d.QuietIn <= QuietWarning
	v.Call = cv
	return v
}

// State returns what the scope's page shows. It fails with ErrForbidden
// when the principal may not call there now, and ends a running call.
func (b *Switchboard) State(p Principal, scope string) (View, error) {
	d, now, err := b.enter(p, scope)
	if err != nil {
		return View{}, err
	}
	defer b.mu.Unlock()
	return b.view(p, scope, d, now), nil
}

// Act performs one step of a call and returns the new view.
func (b *Switchboard) Act(p Principal, scope string, a Action) (View, error) {
	switch a.Kind {
	case Request, Accept, Decline, Offer, Answer, Hangup:
	default:
		return View{}, ErrInvalid
	}
	d, now, err := b.enter(p, scope)
	if err != nil {
		return View{}, err
	}
	defer b.mu.Unlock()
	c := b.calls[scope]
	if a.Kind == Request {
		if c != nil && c.live() || b.busy(p.Who) || b.busy(d.Peer) {
			return View{}, ErrBusy
		}
		if len(b.requests[scope]) >= MaxRequestsPerHour {
			return View{}, ErrRateLimited
		}
		id, err := newID()
		if err != nil {
			return View{}, err
		}
		b.calls[scope] = &call{id: id, scope: scope, caller: p.Who, callee: d.Peer, callerDevice: p.DeviceID, state: Ringing, created: now}
		b.requests[scope] = append(b.requests[scope], now)
		return b.view(p, scope, d, now), nil
	}
	if c == nil || !c.live() || c.id != a.Call || !c.has(p.Who) {
		return View{}, ErrNotNow
	}
	caller, callee := c.caller == p.Who, c.callee == p.Who
	switch a.Kind {
	case Accept:
		if !callee || c.state != Ringing {
			return View{}, ErrNotNow
		}
		c.state, c.accepted, c.calleeDevice = Accepted, now, p.DeviceID
	case Decline:
		if !callee || c.state != Ringing {
			return View{}, ErrNotNow
		}
		c.end(ReasonUnavailable, now)
	case Offer:
		if !caller || p.DeviceID != c.callerDevice || c.state != Accepted || c.offer != "" {
			return View{}, ErrNotNow
		}
		if err := CheckAudioOnly(a.SDP); err != nil {
			return View{}, err
		}
		c.offer = a.SDP
	case Answer:
		if !callee || p.DeviceID != c.calleeDevice || c.state != Accepted || c.offer == "" || c.answer != "" {
			return View{}, ErrNotNow
		}
		if err := CheckAudioOnly(a.SDP); err != nil {
			return View{}, err
		}
		c.answer, c.state, c.connected = a.SDP, Active, now
	case Hangup:
		c.end(ReasonHangup, now)
	}
	return b.view(p, scope, d, now), nil
}

func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}
