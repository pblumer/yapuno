package calls

import (
	"testing"
	"time"

	"github.com/pblumer/yapuno/internal/authz"
)

var (
	anna  = authz.Participant{TenantID: "tenant-a", ID: "guardian-a", Kind: authz.ParticipantAdult}
	bruno = authz.Participant{TenantID: "tenant-b", ID: "guardian-b", Kind: authz.ParticipantAdult}
	annaP = Principal{Who: anna, DeviceID: "session-a"}
)

const family, parents = "thread-family", "thread-parents"

// threads is what the guardians' chat store allows right now.
func threads(p Principal, scope string) (authz.Participant, bool) {
	switch {
	case scope == family && p.Who == alex.Participant():
		return anna, true
	case scope == family && p.Who == anna:
		return alex.Participant(), true
	case scope == parents && p.Who == anna:
		return bruno, true
	}
	return authz.Participant{}, false
}

func TestThreadGateFollowsTheChatAndKnowsNoQuietTime(t *testing.T) {
	g := ThreadGate{Lookup: threads}
	night := time.Date(2026, 12, 1, 23, 0, 0, 0, time.UTC)
	if d := g.Check(alexP, family, night); !d.OK || d.Peer != anna || d.QuietIn != 0 {
		t.Fatalf("child with own guardian: %+v", d)
	}
	if d := g.Check(annaP, parents, night); !d.OK || d.Peer != bruno {
		t.Fatalf("guardians: %+v", d)
	}
	for name, c := range map[string]struct {
		p     Principal
		scope string
	}{
		"other child":        {beaP, family},
		"unknown thread":     {annaP, "nope"},
		"no device":          {Principal{Who: anna}, parents},
		"empty scope":        {annaP, ""},
		"children's contact": {alexP, ab},
	} {
		if d := g.Check(c.p, c.scope, night); d.OK {
			t.Errorf("%s allowed", name)
		}
	}
	// A lookup that names the principal itself is refused.
	self := ThreadGate{Lookup: func(p Principal, _ string) (authz.Participant, bool) { return p.Who, true }}
	if self.Check(annaP, parents, night).OK {
		t.Error("call with oneself allowed")
	}
	if (ThreadGate{}).Check(annaP, parents, night).OK {
		t.Error("gate without lookup allowed")
	}
}

func TestGatesTakeTheFirstThatAllows(t *testing.T) {
	children := &fakeGate{closed: map[string]bool{}}
	gs := Gates{children, ThreadGate{Lookup: threads}}
	now := time.Now()
	if d := gs.Check(alexP, ab, now); !d.OK || d.Peer != bea.Participant() {
		t.Fatalf("children's gate: %+v", d)
	}
	if d := gs.Check(alexP, family, now); !d.OK || d.Peer != anna {
		t.Fatalf("thread gate: %+v", d)
	}
	children.closed[ab] = true
	if gs.Check(alexP, ab, now).OK {
		t.Fatal("a scope one gate refuses is allowed by another")
	}
	if (Gates{}).Check(alexP, ab, now).OK {
		t.Fatal("no gate allowed")
	}
}
