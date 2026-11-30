package codegames

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pblumer/yapuno/internal/authz"
	"github.com/pblumer/yapuno/internal/contacts"
	"github.com/pblumer/yapuno/internal/devicepairing"
	"github.com/pblumer/yapuno/internal/devicepairing/pairingtest"
	"github.com/pblumer/yapuno/internal/familydashboard"
	"github.com/pblumer/yapuno/internal/familystore"
	"github.com/pblumer/yapuno/internal/games"
	"github.com/pblumer/yapuno/internal/play"
)

var (
	leaParty = contacts.Party{TenantID: "family-a", ChildID: "lea"}
	miaParty = contacts.Party{TenantID: "family-b", ChildID: "mia"}
	timParty = contacts.Party{TenantID: "family-c", ChildID: "tim"}
)

func guardianOf(p contacts.Party) string {
	return map[string]string{"family-a": "anna", "family-b": "bruno", "family-c": "carla"}[p.TenantID]
}

type allActive struct{}

func (allActive) ActiveGuardian(context.Context, string, string) bool { return true }

type world struct {
	dir      string
	path     string
	now      time.Time
	families *familystore.Store
	contacts *contacts.Store
	pairing  *devicepairing.Store
	settings *play.Settings
	access   *games.Access
	store    *Store
	lea, mia games.Principal
	tim      games.Principal
	contact  string
	ids      int
}

func (w *world) clock() time.Time { return w.now }

func (w *world) id() string {
	w.ids++
	return fmt.Sprintf("client-id-%08d", w.ids)
}

func (w *world) reopen(t *testing.T) {
	t.Helper()
	s, err := Open(w.path, w.access, w.clock)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	s.newID = func() (string, error) { n++; return fmt.Sprintf("%032x", n+len(w.store0())), nil }
	w.store = s
}

func (w *world) store0() map[string]*duel {
	if w.store == nil {
		return nil
	}
	return w.store.duels
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{dir: t.TempDir(), now: time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC)}
	w.path = filepath.Join(w.dir, "code.json")
	var err error
	if w.families, err = familystore.Open(filepath.Join(w.dir, "families.json")); err != nil {
		t.Fatal(err)
	}
	for p, name := range map[contacts.Party]string{leaParty: "Lea", miaParty: "Mia", timParty: "Tim"} {
		grant := authz.GuardianGrant{GuardianID: guardianOf(p), ChildID: p.ChildID, TenantID: p.TenantID, Active: true, CanManageDevices: true, CanApproveContacts: true}
		if err := w.families.Bootstrap(familydashboard.Child{ID: p.ChildID, TenantID: p.TenantID, DisplayName: name}, grant); err != nil {
			t.Fatal(err)
		}
	}
	if w.contacts, err = contacts.Open(filepath.Join(w.dir, "contacts.json"), w.families, w.clock); err != nil {
		t.Fatal(err)
	}
	if w.pairing, err = devicepairing.Open(filepath.Join(w.dir, "pairing.json"), w.families, w.clock); err != nil {
		t.Fatal(err)
	}
	if w.settings, err = play.OpenSettings(filepath.Join(w.dir, "play.json"), w.families); err != nil {
		t.Fatal(err)
	}
	if w.access, err = games.NewAccess(play.GameCode, w.contacts, w.pairing, w.families, w.settings); err != nil {
		t.Fatal(err)
	}
	if err := w.access.EnableFamilies(w.families, allActive{}); err != nil {
		t.Fatal(err)
	}
	w.reopen(t)
	device := func(p contacts.Party) games.Principal {
		id, _ := pairingtest.Pair(t, w.pairing, guardianOf(p), p.TenantID, p.ChildID)
		return games.Principal{Party: p, DeviceID: id}
	}
	w.lea, w.mia, w.tim = device(leaParty), device(miaParty), device(timParty)
	code, err := w.contacts.Invite("anna", "family-a", "lea")
	if err != nil {
		t.Fatal(err)
	}
	if w.contact, err = w.contacts.Redeem("bruno", "family-b", "mia", code); err != nil {
		t.Fatal(err)
	}
	if err := w.contacts.Confirm("anna", "family-a", "lea", w.contact); err != nil {
		t.Fatal(err)
	}
	return w
}

// start: Lea sets 1234 for Mia, Mia sets 5566 for Lea.
func (w *world) start(t *testing.T) View {
	t.Helper()
	v, err := w.store.Invite(w.lea, w.contact, w.id(), "normal", "1234")
	if err != nil {
		t.Fatal(err)
	}
	if v, _, err = w.store.Act(w.mia, v.ID, Action{Kind: Accept, ClientID: w.id(), Code: "5566"}); err != nil {
		t.Fatal(err)
	}
	return v
}

func (w *world) guess(t *testing.T, p games.Principal, id, code string) View {
	t.Helper()
	cur, err := w.store.Game(p, id)
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := w.store.Act(p, id, Action{Kind: Guess, ClientID: w.id(), Code: code, Count: len(cur.YourGuesses)})
	if err != nil {
		t.Fatalf("guess %s: %v", code, err)
	}
	return v
}

func TestDuelKeepsSecretsUntilTheEnd(t *testing.T) {
	w := newWorld(t)
	v, err := w.store.Invite(w.lea, w.contact, w.id(), "normal", "1234")
	if err != nil || v.Phase != games.Invited || !v.YouInvited || v.YourSecret.String() != "1234" {
		t.Fatalf("invite: %+v %v", v, err)
	}
	seen, err := w.store.Game(w.mia, v.ID)
	if err != nil || seen.YourSecret != nil || seen.TheirSecret != nil || !seen.YourTurnToAnswer() {
		t.Fatalf("invitee sees: %+v %v", seen, err)
	}
	if _, _, err := w.store.Act(w.lea, v.ID, Action{Kind: Accept, ClientID: w.id(), Code: "1111"}); !errors.Is(err, games.ErrNotNow) {
		t.Fatalf("inviter accepts own invitation: %v", err)
	}
	if _, _, err := w.store.Act(w.mia, v.ID, Action{Kind: Accept, ClientID: w.id(), Code: "1237"}); !errors.Is(err, games.ErrInvalid) {
		t.Fatalf("invalid secret: %v", err)
	}
	mia, _, err := w.store.Act(w.mia, v.ID, Action{Kind: Accept, ClientID: w.id(), Code: "5566"})
	if err != nil || mia.Phase != games.Running || !mia.YourTurn() || mia.TheirSecret != nil || mia.YourSecret.String() != "5566" {
		t.Fatalf("accept: %+v %v", mia, err)
	}
	mia = w.guess(t, w.mia, v.ID, "1243")
	if g := mia.YourGuesses[0]; g.Exact != 2 || g.Near != 2 || mia.YourLeft != 9 || mia.TheirSecret != nil {
		t.Fatalf("feedback: %+v", mia)
	}
	lea, _ := w.store.Game(w.lea, v.ID)
	if len(lea.TheirGuesses) != 1 || len(lea.YourGuesses) != 0 || lea.TheirSecret != nil || lea.YourSecret.String() != "1234" {
		t.Fatalf("lea sees: %+v", lea)
	}
	// Nothing on disk is visible to a store reader that is not a player.
	if _, err := w.store.Game(w.tim, v.ID); !errors.Is(err, games.ErrForbidden) {
		t.Fatalf("outsider: %v", err)
	}
	// Mia cracks it in two; Lea has used one guess and is not done yet.
	mia = w.guess(t, w.mia, v.ID, "1234")
	if !mia.YouCracked || !mia.YouDone || mia.Phase != games.Running {
		t.Fatalf("mia cracked: %+v", mia)
	}
	if _, _, err := w.store.Act(w.mia, v.ID, Action{Kind: Guess, ClientID: w.id(), Code: "1234", Count: 2}); !errors.Is(err, games.ErrNotNow) {
		t.Fatalf("guess after cracking: %v", err)
	}
	w.guess(t, w.lea, v.ID, "1111")
	// Lea has used two guesses without cracking: Mia has won.
	lea = w.guess(t, w.lea, v.ID, "2222")
	if lea.Phase != games.Finished || lea.End != EndCompared || lea.Result != Lost || lea.TheirSecret.String() != "5566" {
		t.Fatalf("decided: %+v", lea)
	}
	mia, _ = w.store.Game(w.mia, v.ID)
	if mia.Result != Won || mia.TheirSecret.String() != "1234" {
		t.Fatalf("winner: %+v", mia)
	}
	// Durable: the same after reopening.
	w.reopen(t)
	if again, err := w.store.Game(w.lea, v.ID); err != nil || again.Result != Lost || len(again.YourGuesses) != 2 {
		t.Fatalf("reopen: %+v %v", again, err)
	}
}

func TestDuelResults(t *testing.T) {
	cases := map[string]struct {
		lea, mia []string
		want     Result // for Lea
	}{
		"same count is a draw":    {[]string{"1111", "5566"}, []string{"1111", "1234"}, Draw},
		"fewer guesses wins":      {[]string{"5566"}, []string{"1111", "1234"}, Won},
		"nobody cracks is a draw": {repeat("1111", 10), repeat("2222", 10), Draw},
		"only one cracks":         {repeat("1111", 10), append(repeat("2222", 9), "1234"), Lost},
	}
	for name, c := range cases {
		w := newWorld(t)
		v := w.start(t)
		for i := 0; i < len(c.lea) || i < len(c.mia); i++ {
			for _, turn := range []struct {
				p  games.Principal
				gs []string
			}{{w.lea, c.lea}, {w.mia, c.mia}} {
				cur, _ := w.store.Game(turn.p, v.ID)
				if i < len(turn.gs) && cur.Phase == games.Running && !cur.YouDone {
					w.guess(t, turn.p, v.ID, turn.gs[i])
				}
			}
		}
		lea, _ := w.store.Game(w.lea, v.ID)
		if lea.Phase != games.Finished || lea.Result != c.want {
			t.Fatalf("%s: %+v", name, lea)
		}
	}
}

func repeat(s string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = s
	}
	return out
}

func TestDuelIdempotencyAndLimits(t *testing.T) {
	w := newWorld(t)
	id := w.id()
	v, err := w.store.Invite(w.lea, w.contact, id, "easy", "123")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := w.store.Invite(w.lea, w.contact, id, "easy", "123"); err != nil || again.ID != v.ID {
		t.Fatalf("retry: %+v %v", again, err)
	}
	if _, err := w.store.Invite(w.lea, w.contact, id, "easy", "321"); !errors.Is(err, games.ErrConflict) {
		t.Fatalf("same id, other code: %v", err)
	}
	if _, err := w.store.Invite(w.mia, w.contact, w.id(), "easy", "123"); !errors.Is(err, games.ErrBusy) {
		t.Fatalf("second open duel: %v", err)
	}
	for _, bad := range [][2]string{{"hard", "123"}, {"easy", "112"}, {"easy", "1234"}, {"normal", "123"}} {
		w.store.Act(w.lea, v.ID, Action{Kind: Withdraw, ClientID: w.id()})
		if _, err := w.store.Invite(w.lea, w.contact, w.id(), bad[0], bad[1]); !errors.Is(err, games.ErrInvalid) {
			t.Fatalf("%v: %v", bad, err)
		}
	}
	accept := Action{Kind: Accept, ClientID: w.id(), Code: "321"}
	v, err = w.store.Invite(w.lea, w.contact, w.id(), "easy", "123")
	if err != nil {
		t.Fatal(err)
	}
	// Only the invitee declines, only the inviter withdraws.
	if _, _, err := w.store.Act(w.lea, v.ID, Action{Kind: Decline, ClientID: w.id()}); !errors.Is(err, games.ErrNotNow) {
		t.Fatalf("inviter declines: %v", err)
	}
	if _, _, err := w.store.Act(w.mia, v.ID, Action{Kind: Withdraw, ClientID: w.id()}); !errors.Is(err, games.ErrNotNow) {
		t.Fatalf("invitee withdraws: %v", err)
	}
	if _, _, err := w.store.Act(w.mia, v.ID, Action{Kind: Accept, ClientID: w.id(), Code: "321", Count: 1}); !errors.Is(err, games.ErrInvalid) {
		t.Fatalf("accept with a count: %v", err)
	}
	if _, dup, err := w.store.Act(w.mia, v.ID, accept); err != nil || dup {
		t.Fatalf("accept: %v %v", dup, err)
	}
	if _, dup, err := w.store.Act(w.mia, v.ID, accept); err != nil || !dup {
		t.Fatalf("retry of accept: %v %v", dup, err)
	}
	accept.Code = "312"
	if _, _, err := w.store.Act(w.mia, v.ID, accept); !errors.Is(err, games.ErrConflict) {
		t.Fatalf("same id, other code: %v", err)
	}
	if _, _, err := w.store.Act(w.mia, v.ID, Action{Kind: Guess, ClientID: w.id(), Code: "123", Count: 1}); !errors.Is(err, games.ErrStale) {
		t.Fatalf("stale count: %v", err)
	}
	for _, a := range []Action{{Kind: "move", ClientID: w.id()}, {Kind: Resign, ClientID: w.id(), Code: "1"}, {Kind: Guess, ClientID: "short"}} {
		if _, _, err := w.store.Act(w.mia, v.ID, a); !errors.Is(err, games.ErrInvalid) {
			t.Fatalf("%+v: %v", a, err)
		}
	}
	if _, _, err := w.store.Act(w.lea, v.ID, Action{Kind: Resign, ClientID: w.id()}); err != nil {
		t.Fatal(err)
	}
	if mia, _ := w.store.Game(w.mia, v.ID); mia.Result != Won || mia.End != EndResigned || mia.TheirSecret.String() != "123" {
		t.Fatalf("after resign: %+v", mia)
	}
	// Invitations per day: two used already (one withdrawn, one resigned)
	// plus the four refused above that never stored anything.
	for i := 0; i < MaxInvitesPerDay-2; i++ {
		d, err := w.store.Invite(w.lea, w.contact, w.id(), "easy", "123")
		if err != nil {
			t.Fatalf("invite %d: %v", i, err)
		}
		w.store.Act(w.lea, d.ID, Action{Kind: Withdraw, ClientID: w.id()})
	}
	if _, err := w.store.Invite(w.lea, w.contact, w.id(), "easy", "123"); !errors.Is(err, games.ErrRateLimited) {
		t.Fatalf("over the limit: %v", err)
	}
}

func TestDuelAuthorizationFollowsTheSwitchAndTheContact(t *testing.T) {
	w := newWorld(t)
	v := w.start(t)
	if err := w.settings.SetEnabled("bruno", "family-b", "mia", play.GameFours, false); err != nil {
		t.Fatal(err)
	}
	if _, err := w.store.Game(w.lea, v.ID); err != nil {
		t.Fatalf("another game's switch: %v", err)
	}
	if err := w.settings.SetEnabled("bruno", "family-b", "mia", play.GameCode, false); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"game":   func() error { _, err := w.store.Game(w.lea, v.ID); return err }(),
		"latest": func() error { _, _, err := w.store.Latest(w.mia, w.contact); return err }(),
		"act": func() error {
			_, _, err := w.store.Act(w.lea, v.ID, Action{Kind: Resign, ClientID: w.id()})
			return err
		}(),
		"invite": func() error { _, err := w.store.Invite(w.lea, w.contact, w.id(), "easy", "123"); return err }(),
	} {
		if !errors.Is(err, games.ErrForbidden) {
			t.Fatalf("%s after switch-off: %v", name, err)
		}
	}
	if w.store.Waiting(w.lea, w.contact, false) {
		t.Fatal("waiting although switched off")
	}
	if err := w.settings.SetEnabled("bruno", "family-b", "mia", play.GameCode, true); err != nil {
		t.Fatal(err)
	}
	if !w.store.Waiting(w.lea, w.contact, false) {
		t.Fatal("lea may guess")
	}
	// Ending the contact removes the duel at the next compaction.
	if err := w.contacts.Remove("bruno", "family-b", "mia", w.contact); err != nil {
		t.Fatal(err)
	}
	if err := w.store.Compact(); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(w.path)
	if strings.Contains(string(raw), "1234") || strings.Contains(string(raw), w.contact) {
		t.Fatalf("duel of an ended contact on disk: %s", raw)
	}
}

func TestFamilyDuel(t *testing.T) {
	w := newWorld(t)
	anna := games.GuardianPrincipal{TenantID: "family-a", GuardianID: "anna"}
	var notices []Notice
	w.store.SetNotifier(func(n Notice) { notices = append(notices, n) })
	v, err := w.store.GuardianInvite(anna, "lea", w.id(), "easy", "142")
	if err != nil || !v.Family {
		t.Fatalf("family invite: %+v %v", v, err)
	}
	if len(notices) != 1 || notices[0].ChildID != "lea" || !notices[0].Invite {
		t.Fatalf("invite notice: %+v", notices)
	}
	lea, _, err := w.store.Latest(w.lea, games.FamilyScope("family-a", "anna", "lea"))
	if err != nil || !lea.YourTurnToAnswer() {
		t.Fatalf("lea sees: %+v %v", lea, err)
	}
	if _, _, err := w.store.Act(w.lea, v.ID, Action{Kind: Accept, ClientID: w.id(), Code: "321"}); err != nil {
		t.Fatal(err)
	}
	// The guardian is told nothing: guardians have no device binding.
	if len(notices) != 1 {
		t.Fatalf("notices: %+v", notices)
	}
	bruno := games.GuardianPrincipal{TenantID: "family-b", GuardianID: "bruno"}
	if _, err := w.store.GuardianGame(bruno, v.ID); !errors.Is(err, games.ErrForbidden) {
		t.Fatalf("other guardian: %v", err)
	}
	if _, _, err := w.store.GuardianLatest(anna, "lea"); err != nil {
		t.Fatal(err)
	}
}

func TestStartNoticeGoesToTheInviter(t *testing.T) {
	w := newWorld(t)
	var notices []Notice
	w.store.SetNotifier(func(n Notice) { notices = append(notices, n) })
	w.start(t)
	if len(notices) != 2 || notices[0].ChildID != "mia" || !notices[0].Invite || notices[1].ChildID != "lea" || notices[1].Invite {
		t.Fatalf("notices: %+v", notices)
	}
}

func TestDuelFileFailsClosedAndWritesFirst(t *testing.T) {
	w := newWorld(t)
	v := w.start(t)
	w.guess(t, w.mia, v.ID, "1243")
	good, _ := os.ReadFile(w.path)
	if info, _ := os.Stat(w.path); info.Mode().Perm() != 0600 {
		t.Fatalf("mode %v", info.Mode())
	}
	w.store.write = func(string, []byte) error { return errors.New("disk full") }
	if _, _, err := w.store.Act(w.mia, v.ID, Action{Kind: Guess, ClientID: w.id(), Code: "1234", Count: 1}); !errors.Is(err, games.ErrUnavailable) {
		t.Fatalf("failed write: %v", err)
	}
	if mia, _ := w.store.Game(w.mia, v.ID); len(mia.YourGuesses) != 1 {
		t.Fatal("an unsaved guess became visible")
	}
	for name, bad := range map[string]string{
		"invalid secret": strings.Replace(string(good), `"1234"`, `"1237"`, 1),
		"invalid guess":  strings.Replace(string(good), `"1243"`, `"0243"`, 1),
		"unknown field":  strings.Replace(string(good), `"level":"normal"`, `"level":"normal","x":1`, 1),
		"unknown level":  strings.Replace(string(good), `"level":"normal"`, `"level":"huge"`, 1),
		"stored expiry":  strings.Replace(string(good), `"seq":`, `"end":"expired","ended_at":"2026-12-01T00:00:00Z","seq":`, 1),
		"not a family":   strings.Replace(string(good), `"scope":`, `"family":true,"scope":`, 1),
		"no secret":      strings.Replace(string(good), `"secrets":["1234",`, `"secrets":["",`, 1),
		"corrupt":        string(good[:len(good)/2]),
	} {
		if bad == string(good) {
			t.Fatalf("%s: no change", name)
		}
		os.WriteFile(w.path, []byte(bad), 0600)
		if _, err := Open(w.path, w.access, w.clock); err == nil {
			t.Fatalf("%s: opened", name)
		}
	}
	os.WriteFile(w.path, good, 0644)
	os.Chmod(w.path, 0644)
	if _, err := Open(w.path, w.access, w.clock); err == nil {
		t.Fatal("world-readable file opened")
	}
}

func TestDeadlinesAndRetention(t *testing.T) {
	w := newWorld(t)
	v, err := w.store.Invite(w.lea, w.contact, w.id(), "easy", "123")
	if err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(games.InviteTTL)
	if mia, _ := w.store.Game(w.mia, v.ID); mia.End != EndExpired || mia.Phase != games.Finished {
		t.Fatalf("expired: %+v", mia)
	}
	if _, _, err := w.store.Act(w.mia, v.ID, Action{Kind: Accept, ClientID: w.id(), Code: "321"}); !errors.Is(err, games.ErrNotNow) {
		t.Fatalf("accept after expiry: %v", err)
	}
	v = w.start(t)
	w.now = w.now.Add(games.AbandonAfter)
	if lea, _ := w.store.Game(w.lea, v.ID); lea.End != EndAbandoned || lea.Result != NoResult || lea.TheirSecret.String() != "5566" {
		t.Fatalf("abandoned: %+v", lea)
	}
	w.now = w.now.Add(games.Retention)
	if err := w.store.Compact(); err != nil {
		t.Fatal(err)
	}
	if len(w.store.duels) != 0 {
		t.Fatalf("kept: %d", len(w.store.duels))
	}
}
