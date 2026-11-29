package authz

// GameAccess is the validated, current state behind one attempt to invite
// to, act in or read a game between two children. Every field must be loaded
// from trusted storage at the moment of the action.
type GameAccess struct {
	// Conversation is the same state a message between the two would need:
	// both profiles, the acting device and the stored contact grant.
	Conversation ConversationAccess
	// SelfGameEnabled and PeerGameEnabled say that the game is currently
	// allowed for each child: not switched off by that child's guardians.
	SelfGameEnabled bool
	PeerGameEnabled bool
}

// CanPlayGame requires everything a message requires, both children being
// children, and the game being allowed (not switched off) for each of them by their own
// guardians. A game never opens a channel the contact would not allow.
func CanPlayGame(a GameAccess) bool {
	c := a.Conversation
	return c.Self.Kind == ParticipantChild && c.Peer.Kind == ParticipantChild &&
		a.SelfGameEnabled && a.PeerGameEnabled && c.allowed()
}

// FamilyGameAccess is the current state behind one attempt to invite to,
// act in or read a game between a guardian and that guardian's own child.
type FamilyGameAccess struct {
	// Chat is the state the family chat of the two would need.
	Chat FamilyChatAccess
	// ChildGameEnabled says the child's guardians currently allow the game.
	ChildGameEnabled bool
}

// CanPlayFamilyGame requires everything the family chat requires and the
// game being allowed for the child. It never reaches a child of another
// family.
func CanPlayFamilyGame(a FamilyGameAccess) bool {
	return a.ChildGameEnabled && CanUseFamilyChat(a.Chat)
}
