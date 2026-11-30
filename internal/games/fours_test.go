package games

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/pblumer/yapuno/internal/chess"
	"github.com/pblumer/yapuno/internal/fours"
	"github.com/pblumer/yapuno/internal/play"
)

// foursWorld is a world whose store holds four in a row.
func foursWorld(t *testing.T) *world {
	t.Helper()
	w := newWorld(t)
	w.store.Close()
	s, err := OpenVariant(Fours, w.path, w.contacts, w.pairing, w.families, w.settings, w.clock.now)
	if err != nil {
		t.Fatal(err)
	}
	s.coin = func() (bool, error) { return true, nil }
	w.store = s
	return w
}

func (w *world) reopenFours(t *testing.T) {
	t.Helper()
	w.store.Close()
	s, err := OpenVariant(Fours, w.path, w.contacts, w.pairing, w.families, w.settings, w.clock.now)
	if err != nil {
		t.Fatal(err)
	}
	w.store = s
}

func (w *world) drop(t *testing.T, p Principal, game, col string) (View, error) {
	t.Helper()
	cur, err := w.store.Game(p, game)
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := w.store.Act(p, game, Action{Kind: Move, ClientID: w.id(), Move: col, Ply: len(cur.Drops)})
	return v, err
}

func TestFoursIsPlayedToFourInARow(t *testing.T) {
	w := foursWorld(t)
	v := w.start(t, Correspondence)
	if v.Game != play.GameFours || v.Turn != chess.White || v.YourTurn() || v.Fours.Plies() != 0 {
		t.Fatalf("start: %+v", v)
	}
	// Lea (first) builds the bottom row 1-4, Mia stacks on top.
	for i, col := range []string{"1", "1", "2", "2", "3", "3"} {
		p := w.lea
		if i%2 == 1 {
			p = w.mia
		}
		if _, err := w.drop(t, p, v.ID, col); err != nil {
			t.Fatalf("drop %d: %v", i, err)
		}
	}
	mia, _ := w.store.Game(w.mia, v.ID)
	if mia.YourTurn() || mia.Turn != chess.White || len(mia.Drops) != 6 || mia.Drops[5] != 2 || mia.Fours.At(0, 1) != fours.Second {
		t.Fatalf("mia view: %+v", mia)
	}
	if _, err := w.drop(t, w.mia, v.ID, "7"); !errors.Is(err, ErrNotNow) {
		t.Fatalf("move out of turn: %v", err)
	}
	v, err := w.drop(t, w.lea, v.ID, "4")
	if err != nil || v.Phase != Finished || v.End != EndFour || v.Winner != chess.White {
		t.Fatalf("four in a row: %+v %v", v, err)
	}
	// The log replays to the same end.
	w.reopenFours(t)
	again, err := w.store.Game(w.mia, v.ID)
	if err != nil || again.End != EndFour || again.Winner != chess.White || len(again.Drops) != 7 {
		t.Fatalf("after reopen: %+v %v", again, err)
	}
}

func TestFoursRefusesWhatItDoesNotHave(t *testing.T) {
	w := foursWorld(t)
	for _, m := range []Mode{Live10, Live20, "live-1", ""} {
		if _, err := w.store.Invite(w.lea, w.contact, w.id(), m, false); !errors.Is(err, ErrInvalid) {
			t.Fatalf("mode %q: %v", m, err)
		}
	}
	if _, err := w.store.Invite(w.lea, w.contact, w.id(), Correspondence, true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("tips: %v", err)
	}
	v := w.start(t, Live5)
	for _, a := range []Action{
		{Kind: OfferDraw},
		{Kind: Hint, Level: 1},
	} {
		a.ClientID = w.id()
		if _, _, err := w.store.Act(w.lea, v.ID, a); err == nil {
			t.Fatalf("%s must be refused", a.Kind)
		}
	}
	for _, col := range []string{"0", "8", "e2e4", "", "11"} {
		if _, err := w.drop(t, w.lea, v.ID, col); !errors.Is(err, ErrInvalid) {
			t.Fatalf("column %q: %v", col, err)
		}
	}
	// A full column is illegal, not unreadable.
	for i := 0; i < 6; i++ {
		p := w.lea
		if i%2 == 1 {
			p = w.mia
		}
		if _, err := w.drop(t, p, v.ID, "5"); err != nil {
			t.Fatalf("fill: %v", err)
		}
	}
	if _, err := w.drop(t, w.lea, v.ID, "5"); !errors.Is(err, ErrIllegal) {
		t.Fatalf("full column: %v", err)
	}
	// Abort is possible before both have moved, resign always.
	if _, _, err := w.store.Act(w.lea, v.ID, Action{Kind: Resign, ClientID: w.id()}); err != nil {
		t.Fatalf("resign: %v", err)
	}
}

func TestFoursHasItsOwnSwitch(t *testing.T) {
	w := foursWorld(t)
	v := w.start(t, Correspondence)
	// Switching chess off leaves four in a row alone.
	w.enable(t, miaParty, false)
	if _, err := w.store.Game(w.lea, v.ID); err != nil {
		t.Fatalf("chess off must not stop four in a row: %v", err)
	}
	w.enable(t, miaParty, true)
	// Switching four in a row off for either child stops the game.
	if err := w.settings.SetEnabled(guardianOf(miaParty), miaParty.TenantID, miaParty.ChildID, play.GameFours, false); err != nil {
		t.Fatal(err)
	}
	if _, err := w.store.Game(w.lea, v.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("lea after mia's switch: %v", err)
	}
	if _, _, err := w.store.Act(w.lea, v.ID, Action{Kind: Move, ClientID: w.id(), Move: "1"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("move after switch-off: %v", err)
	}
	if _, _, err := w.store.Latest(w.mia, w.contact); !errors.Is(err, ErrForbidden) {
		t.Fatalf("mia latest: %v", err)
	}
	// The same for the child's own switch.
	if err := w.settings.SetEnabled(guardianOf(miaParty), miaParty.TenantID, miaParty.ChildID, play.GameFours, true); err != nil {
		t.Fatal(err)
	}
	if err := w.settings.SetEnabled(guardianOf(leaParty), leaParty.TenantID, leaParty.ChildID, play.GameFours, false); err != nil {
		t.Fatal(err)
	}
	if _, err := w.store.Game(w.lea, v.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("lea after her own switch: %v", err)
	}
	// And a chess store is not stopped by the switch of four in a row.
	chessStore, err := Open(w.path+".chess", w.contacts, w.pairing, w.families, w.settings, w.clock.now)
	if err != nil {
		t.Fatal(err)
	}
	defer chessStore.Close()
	w.enable(t, miaParty, true)
	if _, err := chessStore.Invite(w.lea, w.contact, w.id(), Correspondence, false); err != nil {
		t.Fatalf("chess with four in a row off: %v", err)
	}
}

func TestFoursLogIsChecked(t *testing.T) {
	w := foursWorld(t)
	v := w.start(t, Correspondence)
	if _, err := w.drop(t, w.lea, v.ID, "4"); err != nil {
		t.Fatal(err)
	}
	w.store.Close()
	data, err := os.ReadFile(w.path)
	if err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]string{
		"chess move":  strings.Replace(string(data), `"move":"4"`, `"move":"e2e4"`, 1),
		"no column":   strings.Replace(string(data), `"move":"4"`, `"move":"9"`, 1),
		"tips":        strings.Replace(string(data), `"mode":"correspondence"`, `"mode":"correspondence","tips":true`, 1),
		"chess mode":  strings.Replace(string(data), `"mode":"correspondence"`, `"mode":"live-20"`, 1),
		"draw offers": strings.TrimSuffix(string(data), "\n") + "\n" + strings.Replace(lastLine(string(data)), `"type":"move"`, `"type":"offer_draw"`, 1),
	} {
		if bad == string(data) {
			t.Fatalf("%s: replacement did not apply", name)
		}
		if err := os.WriteFile(w.path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenVariant(Fours, w.path, w.contacts, w.pairing, w.families, w.settings, w.clock.now); err == nil {
			t.Fatalf("%s: a bad log must not open", name)
		}
	}
	// A log of four in a row is not a chess log, and the other way round.
	if err := os.WriteFile(w.path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(w.path, w.contacts, w.pairing, w.families, w.settings, w.clock.now); err == nil {
		t.Fatal("a chess store must not open a log of four in a row")
	}
}

// lastLine returns the last complete line, with an increased sequence
// number so only its type can make it invalid.
func lastLine(log string) string {
	lines := strings.Split(strings.TrimSuffix(log, "\n"), "\n")
	l := lines[len(lines)-1]
	return strings.Replace(strings.Replace(l, `"seq":3`, `"seq":4`, 1), `"client_id":"`, `"client_id":"x`, 1) + "\n"
}

func TestFoursNoticesAndWaiting(t *testing.T) {
	w := foursWorld(t)
	var got []Notice
	w.store.SetNotifier(func(n Notice) { got = append(got, n) })
	v := w.start(t, Correspondence)
	if !w.store.Waiting(w.lea, w.contact, false) || w.store.Waiting(w.mia, w.contact, false) {
		t.Fatal("lea moves first")
	}
	if _, err := w.drop(t, w.lea, v.ID, "4"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Invite != true || got[2].ChildID != "mia" || got[2].Invite {
		t.Fatalf("notices: %+v", got)
	}
	if !w.store.Waiting(w.mia, w.contact, false) {
		t.Fatal("mia must be waited for")
	}
}

func TestFoursFullBoardIsADraw(t *testing.T) {
	w := foursWorld(t)
	v := w.start(t, Correspondence)
	order := []int{0, 1, 0, 1, 0, 1, 1, 0, 1, 0, 1, 0,
		2, 3, 2, 3, 2, 3, 3, 2, 3, 2, 3, 2,
		4, 5, 4, 5, 4, 5, 5, 4, 5, 4, 5, 4,
		6, 6, 6, 6, 6, 6}
	for i, col := range order {
		p := w.lea
		if i%2 == 1 {
			p = w.mia
		}
		var err error
		if v, err = w.drop(t, p, v.ID, fours.FormatMove(col)); err != nil {
			t.Fatalf("drop %d: %v", i, err)
		}
	}
	if v.Phase != Finished || v.End != EndFull || v.Winner != chess.NoColor {
		t.Fatalf("full board: %+v", v)
	}
}

func TestFoursFamilyGameFollowsItsSwitch(t *testing.T) {
	w := foursWorld(t)
	if err := w.store.EnableFamilies(w.families, guardianDirectory{}); err != nil {
		t.Fatal(err)
	}
	anna := GuardianPrincipal{TenantID: "family-a", GuardianID: "anna"}
	v, err := w.store.GuardianInvite(anna, "lea", w.id(), Correspondence, false)
	if err != nil || !v.Family || v.Game != play.GameFours {
		t.Fatalf("family invite: %+v %v", v, err)
	}
	w.enable(t, leaParty, false) // chess off
	if _, err := w.store.GuardianGame(anna, v.ID); err != nil {
		t.Fatalf("chess off must not stop a family game of four in a row: %v", err)
	}
	if err := w.settings.SetEnabled("anna", "family-a", "lea", play.GameFours, false); err != nil {
		t.Fatal(err)
	}
	if _, err := w.store.GuardianGame(anna, v.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("family game after switch-off: %v", err)
	}
}
