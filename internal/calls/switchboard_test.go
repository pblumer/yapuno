package calls

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/pblumer/yapuno/internal/authz"
	"github.com/pblumer/yapuno/internal/contacts"
)

var (
	alex  = contacts.Party{TenantID: "tenant-a", ChildID: "child-a"}
	bea   = contacts.Party{TenantID: "tenant-b", ChildID: "child-b"}
	cleo  = contacts.Party{TenantID: "tenant-c", ChildID: "child-c"}
	alexP = Principal{Who: alex.Participant(), DeviceID: "dev-a"}
	beaP  = Principal{Who: bea.Participant(), DeviceID: "dev-b"}
	cleoP = Principal{Who: cleo.Participant(), DeviceID: "dev-c"}
)

const ab, ac = "scope-ab", "scope-ac"

// fakeGate allows Alex-Bea and Alex-Cleo unless closed; quietIn reports a
// coming quiet time.
type fakeGate struct {
	mu      sync.Mutex
	closed  map[string]bool
	quietIn time.Duration
}

func (g *fakeGate) Check(p Principal, scope string, _ time.Time) Decision {
	g.mu.Lock()
	defer g.mu.Unlock()
	pairs := map[string][2]authz.Participant{ab: {alex.Participant(), bea.Participant()}, ac: {alex.Participant(), cleo.Participant()}}
	pair, ok := pairs[scope]
	if !ok || g.closed[scope] || p.DeviceID == "" {
		return Decision{}
	}
	switch p.Who {
	case pair[0]:
		return Decision{Peer: pair[1], OK: true, QuietIn: g.quietIn}
	case pair[1]:
		return Decision{Peer: pair[0], OK: true, QuietIn: g.quietIn}
	}
	return Decision{}
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time      { return c.t }
func (c *clock) add(d time.Duration) { c.t = c.t.Add(d) }
func board(t *testing.T) (*Switchboard, *fakeGate, *clock) {
	t.Helper()
	g := &fakeGate{closed: map[string]bool{}}
	c := &clock{t: time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)}
	b, err := NewSwitchboard(g, c.now)
	if err != nil {
		t.Fatal(err)
	}
	return b, g, c
}

func must(t *testing.T) func(View, error) View {
	t.Helper()
	return func(v View, err error) View {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func connect(t *testing.T, b *Switchboard) string {
	t.Helper()
	v := must(t)(b.Act(alexP, ab, Action{Kind: Request}))
	id := v.Call.ID
	must(t)(b.Act(beaP, ab, Action{Kind: Accept, Call: id}))
	must(t)(b.Act(alexP, ab, Action{Kind: Offer, Call: id, SDP: audioOffer}))
	must(t)(b.Act(beaP, ab, Action{Kind: Answer, Call: id, SDP: audioOffer}))
	return id
}

func TestACallFromRequestToHangUp(t *testing.T) {
	b, _, c := board(t)
	if v := must(t)(b.State(alexP, ab)); !v.CanCall || v.Call != nil {
		t.Fatalf("idle: %+v", v)
	}
	v := must(t)(b.Act(alexP, ab, Action{Kind: Request}))
	if v.Call == nil || v.Call.State != Ringing || !v.Call.Mine || len(v.Call.ID) < 16 {
		t.Fatalf("request: %+v", v.Call)
	}
	id := v.Call.ID
	in := must(t)(b.State(beaP, ab))
	if in.Call == nil || in.Call.State != Ringing || in.Call.Mine || in.Call.ID != id {
		t.Fatalf("callee sees: %+v", in.Call)
	}
	// Only the callee answers; the caller cannot accept its own call.
	if _, err := b.Act(alexP, ab, Action{Kind: Accept, Call: id}); !errors.Is(err, ErrNotNow) {
		t.Fatalf("caller accepted: %v", err)
	}
	// No offer before the callee accepted.
	if _, err := b.Act(alexP, ab, Action{Kind: Offer, Call: id, SDP: audioOffer}); !errors.Is(err, ErrNotNow) {
		t.Fatalf("offer while ringing: %v", err)
	}
	must(t)(b.Act(beaP, ab, Action{Kind: Accept, Call: id}))
	if v := must(t)(b.State(alexP, ab)); v.Call.State != Accepted {
		t.Fatalf("caller after accept: %+v", v.Call)
	}
	must(t)(b.Act(alexP, ab, Action{Kind: Offer, Call: id, SDP: audioOffer}))
	if v := must(t)(b.State(beaP, ab)); v.Call.Offer != audioOffer || v.Call.Answer != "" {
		t.Fatalf("callee gets the offer: %+v", v.Call)
	}
	if v := must(t)(b.State(alexP, ab)); v.Call.Offer != "" {
		t.Fatal("caller gets its own offer back")
	}
	must(t)(b.Act(beaP, ab, Action{Kind: Answer, Call: id, SDP: audioOffer}))
	v = must(t)(b.State(alexP, ab))
	if v.Call.State != Active || v.Call.Answer != audioOffer {
		t.Fatalf("caller gets the answer: %+v", v.Call)
	}
	c.add(90 * time.Second)
	if v := must(t)(b.State(beaP, ab)); v.Call.Seconds != 90 {
		t.Fatalf("duration: %d", v.Call.Seconds)
	}
	must(t)(b.Act(beaP, ab, Action{Kind: Hangup, Call: id}))
	if v := must(t)(b.State(alexP, ab)); v.Call.State != Ended || v.Call.Reason != ReasonHangup || v.Call.Offer != "" || v.Call.Answer != "" {
		t.Fatalf("after hang-up: %+v", v.Call)
	}
	// The ended call is shown for a moment, then gone; a new call is possible.
	c.add(2 * time.Minute)
	if v := must(t)(b.State(alexP, ab)); v.Call != nil || !v.CanCall {
		t.Fatalf("after a while: %+v", v)
	}
}

func TestOutsidersAndOtherDevicesGetNothing(t *testing.T) {
	b, _, _ := board(t)
	id := must(t)(b.Act(alexP, ab, Action{Kind: Request})).Call.ID
	// Cleo has no contact with Bea: not allowed, sees nothing.
	if _, err := b.State(cleoP, ab); !errors.Is(err, ErrForbidden) {
		t.Fatalf("outsider state: %v", err)
	}
	if _, err := b.Act(cleoP, ab, Action{Kind: Accept, Call: id}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("outsider accept: %v", err)
	}
	// A wrong call id is refused.
	if _, err := b.Act(beaP, ab, Action{Kind: Accept, Call: "other"}); !errors.Is(err, ErrNotNow) {
		t.Fatalf("wrong id: %v", err)
	}
	must(t)(b.Act(beaP, ab, Action{Kind: Accept, Call: id}))
	// Bea's other device sees the call but no session descriptions and cannot act.
	must(t)(b.Act(alexP, ab, Action{Kind: Offer, Call: id, SDP: audioOffer}))
	other := Principal{Who: bea.Participant(), DeviceID: "dev-b2"}
	v := must(t)(b.State(other, ab))
	if v.Call == nil || v.Call.Offer != "" || !v.Call.Elsewhere {
		t.Fatalf("other device: %+v", v.Call)
	}
	if _, err := b.Act(other, ab, Action{Kind: Answer, Call: id, SDP: audioOffer}); !errors.Is(err, ErrNotNow) {
		t.Fatalf("other device answered: %v", err)
	}
	// But it may hang up: the child decides, whichever device.
	must(t)(b.Act(other, ab, Action{Kind: Hangup, Call: id}))
}

func TestCallEndsWhenAccessEnds(t *testing.T) {
	b, g, _ := board(t)
	connect(t, b)
	g.mu.Lock()
	g.closed[ab] = true // block, guardian switch, quiet time, device lock
	g.mu.Unlock()
	if _, err := b.State(alexP, ab); !errors.Is(err, ErrForbidden) {
		t.Fatalf("state after the end of access: %v", err)
	}
	g.mu.Lock()
	g.closed[ab] = false
	g.mu.Unlock()
	if v := must(t)(b.State(beaP, ab)); v.Call == nil || v.Call.State != Ended || v.Call.Reason != ReasonEnded || v.Call.Answer != "" {
		t.Fatalf("call not ended: %+v", v.Call)
	}
	if _, err := b.Act(alexP, ab, Action{Kind: Request}); err != nil {
		t.Fatalf("new call after access returned: %v", err)
	}
}

func TestRingingAndCallsAreBounded(t *testing.T) {
	b, _, c := board(t)
	id := must(t)(b.Act(alexP, ab, Action{Kind: Request})).Call.ID
	c.add(RingFor + time.Second)
	if v := must(t)(b.State(alexP, ab)); v.Call.State != Ended || v.Call.Reason != ReasonMissed {
		t.Fatalf("missed: %+v", v.Call)
	}
	if _, err := b.Act(beaP, ab, Action{Kind: Accept, Call: id}); !errors.Is(err, ErrNotNow) {
		t.Fatalf("late accept: %v", err)
	}
	c.add(2 * time.Minute)
	connect(t, b)
	c.add(MaxCall + time.Second)
	if v := must(t)(b.State(beaP, ab)); v.Call.State != Ended || v.Call.Reason != ReasonLimit {
		t.Fatalf("limit: %+v", v.Call)
	}
}

func TestAcceptedButNeverConnectedEnds(t *testing.T) {
	b, _, c := board(t)
	id := must(t)(b.Act(alexP, ab, Action{Kind: Request})).Call.ID
	must(t)(b.Act(beaP, ab, Action{Kind: Accept, Call: id}))
	c.add(RingFor + time.Second)
	if v := must(t)(b.State(alexP, ab)); v.Call.State != Ended {
		t.Fatalf("stuck call: %+v", v.Call)
	}
}

func TestOneCallPerPersonAndDecline(t *testing.T) {
	b, _, _ := board(t)
	id := must(t)(b.Act(alexP, ab, Action{Kind: Request})).Call.ID
	if _, err := b.Act(alexP, ab, Action{Kind: Request}); !errors.Is(err, ErrBusy) {
		t.Fatalf("second request same pair: %v", err)
	}
	// Alex is busy: Cleo cannot call Alex, and Alex cannot call Cleo.
	if _, err := b.Act(cleoP, ac, Action{Kind: Request}); !errors.Is(err, ErrBusy) {
		t.Fatalf("call to a busy child: %v", err)
	}
	if v := must(t)(b.State(cleoP, ac)); v.CanCall {
		t.Fatal("busy child offered as callable")
	}
	must(t)(b.Act(beaP, ab, Action{Kind: Decline, Call: id}))
	v := must(t)(b.State(alexP, ab))
	if v.Call.State != Ended || v.Call.Reason != ReasonUnavailable {
		t.Fatalf("declined: %+v", v.Call)
	}
	// The decline is not told as such: missed and declined look the same.
	if ReasonUnavailable != ReasonMissed {
		t.Fatal("decline distinguishable from missed")
	}
	if _, err := b.Act(cleoP, ac, Action{Kind: Request}); err != nil {
		t.Fatalf("after the end Alex is free: %v", err)
	}
}

func TestRequestsPerPairAreLimited(t *testing.T) {
	b, _, c := board(t)
	for i := 0; i < MaxRequestsPerHour; i++ {
		id := must(t)(b.Act(alexP, ab, Action{Kind: Request})).Call.ID
		must(t)(b.Act(alexP, ab, Action{Kind: Hangup, Call: id}))
		c.add(time.Minute)
	}
	if _, err := b.Act(beaP, ab, Action{Kind: Request}); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("limit for the pair: %v", err)
	}
	if v := must(t)(b.State(alexP, ab)); v.CanCall {
		t.Fatal("limited pair offered as callable")
	}
	c.add(time.Hour)
	if _, err := b.Act(beaP, ab, Action{Kind: Request}); err != nil {
		t.Fatalf("after an hour: %v", err)
	}
}

func TestSessionDescriptionsAreCheckedAndOnlyOnce(t *testing.T) {
	b, _, _ := board(t)
	id := must(t)(b.Act(alexP, ab, Action{Kind: Request})).Call.ID
	must(t)(b.Act(beaP, ab, Action{Kind: Accept, Call: id}))
	video := audioOffer + "m=video 9 UDP/TLS/RTP/SAVPF 96\r\n"
	if _, err := b.Act(alexP, ab, Action{Kind: Offer, Call: id, SDP: video}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("video offer: %v", err)
	}
	if _, err := b.Act(beaP, ab, Action{Kind: Offer, Call: id, SDP: audioOffer}); !errors.Is(err, ErrNotNow) {
		t.Fatalf("callee offered: %v", err)
	}
	must(t)(b.Act(alexP, ab, Action{Kind: Offer, Call: id, SDP: audioOffer}))
	if _, err := b.Act(alexP, ab, Action{Kind: Offer, Call: id, SDP: audioOffer}); !errors.Is(err, ErrNotNow) {
		t.Fatalf("second offer: %v", err)
	}
	if _, err := b.Act(alexP, ab, Action{Kind: Answer, Call: id, SDP: audioOffer}); !errors.Is(err, ErrNotNow) {
		t.Fatalf("caller answered: %v", err)
	}
	if _, err := b.Act(beaP, ab, Action{Kind: Answer, Call: id, SDP: video}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("video answer: %v", err)
	}
	if _, err := b.Act(beaP, ab, Action{Kind: "dance", Call: id}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown action: %v", err)
	}
}

func TestQuietTimeWarning(t *testing.T) {
	b, g, _ := board(t)
	connect(t, b)
	g.mu.Lock()
	g.quietIn = 4 * time.Minute
	g.mu.Unlock()
	if v := must(t)(b.State(alexP, ab)); !v.Call.QuietSoon {
		t.Fatal("no warning four minutes before quiet time")
	}
	g.mu.Lock()
	g.quietIn = 6 * time.Minute
	g.mu.Unlock()
	if v := must(t)(b.State(alexP, ab)); v.Call.QuietSoon {
		t.Fatal("warning six minutes before")
	}
}

func TestNewSwitchboardNeedsAGate(t *testing.T) {
	if _, err := NewSwitchboard(nil, time.Now); err == nil {
		t.Fatal("no gate accepted")
	}
	if _, err := NewSwitchboard(&fakeGate{}, nil); err == nil {
		t.Fatal("no clock accepted")
	}
}
