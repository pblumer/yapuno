package calls

import (
	"time"

	"github.com/pblumer/yapuno/internal/authz"
	"github.com/pblumer/yapuno/internal/contacts"
	"github.com/pblumer/yapuno/internal/devicepairing"
)

// Contacts resolves a contact of a child to the other child and the stored
// grant.
type Contacts interface {
	Grant(id string, self contacts.Party) (contacts.Party, authz.ContactGrant, bool)
}

// Devices confirms current device approval.
type Devices interface {
	ActiveDevice(tenantID, childID, deviceID string) (devicepairing.Device, bool)
}

// Children confirms that a profile exists.
type Children interface {
	ChildName(tenantID, childID string) (string, bool)
}

// Access is the Gate for calls between two children of a contact: it loads
// the current state at the moment of every call and applies authz.CanCall.
type Access struct {
	contacts Contacts
	devices  Devices
	children Children
	settings *Settings
}

// NewAccess builds the access decision from the authoritative stores.
func NewAccess(c Contacts, d Devices, ch Children, s *Settings) (*Access, error) {
	if c == nil || d == nil || ch == nil || s == nil {
		return nil, ErrInvalid
	}
	return &Access{contacts: c, devices: d, children: ch, settings: s}, nil
}

// Check implements Gate.
func (x *Access) Check(p Principal, scope string, now time.Time) Decision {
	if p.Who.Kind != authz.ParticipantChild {
		return Decision{}
	}
	self := contacts.Party{TenantID: p.Who.TenantID, ChildID: p.Who.ID}
	if scope == "" || self.TenantID == "" || self.ChildID == "" || p.DeviceID == "" {
		return Decision{}
	}
	peer, grant, ok := x.contacts.Grant(scope, self)
	if !ok {
		return Decision{}
	}
	_, device := x.devices.ActiveDevice(self.TenantID, self.ChildID, p.DeviceID)
	_, mine := x.children.ChildName(self.TenantID, self.ChildID)
	_, other := x.children.ChildName(peer.TenantID, peer.ChildID)
	allowed := authz.CanCall(authz.CallAccess{
		Conversation: authz.ConversationAccess{Self: self.Participant(), Peer: peer.Participant(),
			SelfEnabled: mine, PeerEnabled: other, DeviceApproved: device, Contact: grant},
		SelfCallable: x.settings.Callable(self.TenantID, self.ChildID, now),
		PeerCallable: x.settings.Callable(peer.TenantID, peer.ChildID, now),
	})
	if !allowed {
		return Decision{}
	}
	d := Decision{Peer: peer.Participant(), OK: true}
	for _, c := range []contacts.Party{self, peer} {
		if in, ok := x.settings.Child(c.TenantID, c.ChildID).Quiet.Until(now, x.settings.loc); ok && (d.QuietIn == 0 || in < d.QuietIn) {
			d.QuietIn = in
		}
	}
	return d
}
