package games

import (
	"context"
	"sync"

	"github.com/pblumer/yapuno/internal/authz"
	"github.com/pblumer/yapuno/internal/contacts"
)

// Actor is whoever acts: a child on a device, or a guardian. It is made
// from a verified session only.
type Actor struct {
	who    authz.Participant
	device string
}

// ChildActor is a child on one device.
func ChildActor(p Principal) Actor {
	return Actor{who: childParticipant(p.Party.TenantID, p.Party.ChildID), device: p.DeviceID}
}

// GuardianActor is a guardian.
func GuardianActor(g GuardianPrincipal) Actor {
	return Actor{who: guardianParticipant(g.TenantID, g.GuardianID)}
}

// Participant is who acts.
func (a Actor) Participant() authz.Participant { return a.who }

// Access decides from current state whether someone may play one kind of
// game in a scope: with the other child of a contact (authz.CanPlayGame),
// or a guardian with their own child (authz.CanPlayFamilyGame) once
// EnableFamilies was called. Every store of a game asks it on every call.
type Access struct {
	game     string
	contacts Contacts
	devices  Devices
	children Children
	enabled  Enablement

	mu        sync.RWMutex
	families  Families
	guardians Guardians
}

// NewAccess builds the access decision for one game name (package play).
func NewAccess(game string, c Contacts, d Devices, ch Children, en Enablement) (*Access, error) {
	if game == "" || c == nil || d == nil || ch == nil || en == nil {
		return nil, ErrInvalid
	}
	return &Access{game: game, contacts: c, devices: d, children: ch, enabled: en}, nil
}

// EnableFamilies switches on games between guardians and their own
// children.
func (x *Access) EnableFamilies(f Families, g Guardians) error {
	if f == nil || g == nil {
		return ErrInvalid
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.families, x.guardians = f, g
	return nil
}

func (x *Access) familyStores() (Families, Guardians) {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return x.families, x.guardians
}

// Allowed loads the current state behind one attempt for a scope and
// returns the other player, whether it is a family game, and whether the
// actor may play there right now. It runs at the moment of every call.
func (x *Access) Allowed(a Actor, scope string) (authz.Participant, bool, bool) {
	w := a.who
	if scope == "" || w.TenantID == "" || w.ID == "" {
		return authz.Participant{}, false, false
	}
	families, guardians := x.familyStores()
	switch w.Kind {
	case authz.ParticipantChild:
		if a.device == "" {
			return authz.Participant{}, false, false
		}
		self := contacts.Party{TenantID: w.TenantID, ChildID: w.ID}
		if peer, grant, ok := x.contacts.Grant(scope, self); ok {
			_, device := x.devices.ActiveDevice(w.TenantID, w.ID, a.device)
			_, mine := x.children.ChildName(w.TenantID, w.ID)
			_, other := x.children.ChildName(peer.TenantID, peer.ChildID)
			allowed := authz.CanPlayGame(authz.GameAccess{
				Conversation: authz.ConversationAccess{
					Self: w, Peer: peer.Participant(),
					SelfEnabled: mine, PeerEnabled: other, DeviceApproved: device, Contact: grant,
				},
				SelfGameEnabled: x.enabled.Enabled(w.TenantID, w.ID, x.game),
				PeerGameEnabled: x.enabled.Enabled(peer.TenantID, peer.ChildID, x.game),
			})
			return peer.Participant(), false, allowed
		}
		if families == nil {
			return authz.Participant{}, false, false
		}
		for _, g := range families.GuardiansOf(w.TenantID, w.ID) {
			if FamilyScope(w.TenantID, g, w.ID) == scope {
				guardian := guardianParticipant(w.TenantID, g)
				return guardian, true, x.familyAllowed(families, guardians, a, guardian, w)
			}
		}
	case authz.ParticipantAdult:
		if families == nil {
			return authz.Participant{}, false, false
		}
		for _, c := range families.Cards(w.ID, w.TenantID) {
			if FamilyScope(w.TenantID, w.ID, c.ID) == scope {
				child := childParticipant(w.TenantID, c.ID)
				return child, true, x.familyAllowed(families, guardians, a, w, child)
			}
		}
	}
	return authz.Participant{}, false, false
}

// familyAllowed applies authz.CanPlayFamilyGame from current state.
func (x *Access) familyAllowed(families Families, guardians Guardians, a Actor, guardian, child authz.Participant) bool {
	var grant authz.GuardianGrant
	for _, c := range families.Cards(guardian.ID, guardian.TenantID) {
		if c.ID == child.ID {
			grant = authz.GuardianGrant{GuardianID: guardian.ID, ChildID: child.ID, TenantID: child.TenantID, Active: true,
				CanManageDevices: c.Permissions.ManageDevices, CanApproveContacts: c.Permissions.ApproveContacts}
		}
	}
	_, enabled := x.children.ChildName(child.TenantID, child.ID)
	approved := false
	if a.who == child && a.device != "" {
		_, approved = x.devices.ActiveDevice(child.TenantID, child.ID, a.device)
	}
	return authz.CanPlayFamilyGame(authz.FamilyGameAccess{
		Chat: authz.FamilyChatAccess{Self: a.who, Guardian: guardian, Child: child, Grant: grant,
			GuardianActive: guardians.ActiveGuardian(context.Background(), guardian.ID, guardian.TenantID),
			ChildEnabled:   enabled, DeviceApproved: approved},
		ChildGameEnabled: x.enabled.Enabled(child.TenantID, child.ID, x.game),
	})
}

// Exists says whether the relationship behind a game of two players still
// exists, which decides what compaction keeps. Without families switched
// on, family games are kept.
func (x *Access) Exists(scope string, family bool, a, b authz.Participant) bool {
	if !family {
		return x.contacts.Exists(scope)
	}
	families, _ := x.familyStores()
	if families == nil {
		return true
	}
	adult, child := a, b
	if adult.Kind != authz.ParticipantAdult {
		adult, child = child, adult
	}
	for _, id := range families.GuardiansOf(child.TenantID, child.ID) {
		if id == adult.ID {
			return true
		}
	}
	return false
}
