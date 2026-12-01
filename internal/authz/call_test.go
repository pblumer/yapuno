package authz

import "testing"

func TestCallAccessFailClosed(t *testing.T) {
	tests := []struct {
		name   string
		change func(*CallAccess)
		want   bool
	}{
		{"both children callable across two families", func(*CallAccess) {}, true},
		{"calls switched off or quiet for self", func(a *CallAccess) { a.SelfCallable = false }, false},
		{"calls switched off or quiet for peer", func(a *CallAccess) { a.PeerCallable = false }, false},
		{"device revoked", func(a *CallAccess) { a.Conversation.DeviceApproved = false }, false},
		{"peer profile removed", func(a *CallAccess) { a.Conversation.PeerEnabled = false }, false},
		{"contact blocked", func(a *CallAccess) { a.Conversation.Contact.Blocked = true }, false},
		{"contact ended", func(a *CallAccess) { a.Conversation.Contact.Active = false }, false},
		{"peer side not approved", func(a *CallAccess) { a.Conversation.Contact.FirstApproved = false }, false},
		{"peer is not in the grant", func(a *CallAccess) { a.Conversation.Peer.ID = "noah" }, false},
		{"adult participant", func(a *CallAccess) { a.Conversation.Self.Kind = ParticipantAdult }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := CallAccess{Conversation: approvedAccess(), SelfCallable: true, PeerCallable: true}
			tt.change(&a)
			if got := CanCall(a); got != tt.want {
				t.Fatalf("CanCall() = %t, want %t", got, tt.want)
			}
		})
	}
	if CanCall(CallAccess{}) {
		t.Fatal("zero-value access must be denied")
	}
}
