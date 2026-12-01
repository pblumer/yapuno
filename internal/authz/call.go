package authz

// CallAccess is the current state behind one attempt to request, accept,
// signal or continue a voice call between two children. Every field must be
// loaded from trusted storage at the moment of the action.
type CallAccess struct {
	// Conversation is the state a message between the two would need.
	Conversation ConversationAccess
	// SelfCallable and PeerCallable say that each child's guardians have not
	// switched calls off and that the child is outside its quiet time now.
	SelfCallable bool
	PeerCallable bool
}

// CanCall requires everything a message between two children requires and
// both children being callable now. A call never opens a channel the chat
// would not allow. Calls with a child's own guardian and between guardians
// use CanUseFamilyChat and CanUseParentsChat.
func CanCall(a CallAccess) bool {
	c := a.Conversation
	return c.Self.Kind == ParticipantChild && c.Peer.Kind == ParticipantChild &&
		a.SelfCallable && a.PeerCallable && c.allowed()
}
