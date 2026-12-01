package calls

import (
	"time"

	"github.com/pblumer/yapuno/internal/authz"
)

// ThreadGate admits calls in the guardians' conversations: a guardian with
// their own child (authz.CanUseFamilyChat) and two guardians of connected
// families (authz.CanUseParentsChat). Lookup must authorize from current
// state at the moment of the call and return the other participant of the
// conversation scope, as the chat itself would. Neither the children's call
// switch nor quiet times apply here (ADR: calls with the own guardian and
// between guardians).
type ThreadGate struct {
	Lookup func(p Principal, scope string) (authz.Participant, bool)
}

// Check implements Gate.
func (g ThreadGate) Check(p Principal, scope string, _ time.Time) Decision {
	if g.Lookup == nil || scope == "" || p.DeviceID == "" || p.Who.TenantID == "" || p.Who.ID == "" {
		return Decision{}
	}
	peer, ok := g.Lookup(p, scope)
	if !ok || peer == p.Who || peer.TenantID == "" || peer.ID == "" {
		return Decision{}
	}
	return Decision{Peer: peer, OK: true}
}

// Gates combines the gates of different conversations. Each scope belongs
// to exactly one of them; the first gate that allows decides.
type Gates []Gate

// Check implements Gate.
func (gs Gates) Check(p Principal, scope string, now time.Time) Decision {
	for _, g := range gs {
		if d := g.Check(p, scope, now); d.OK {
			return d
		}
	}
	return Decision{}
}
