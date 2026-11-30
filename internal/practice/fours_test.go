package practice

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pblumer/yapuno/internal/chess"
	"github.com/pblumer/yapuno/internal/games"
	"github.com/pblumer/yapuno/internal/play"
)

func foursStore(t *testing.T, w *world) *FoursStore {
	t.Helper()
	s, err := OpenFours(filepath.Join(filepath.Dir(w.path), "fours-practice.json"), w.pairing, w.families, w.settings, w.clock)
	if err != nil {
		t.Fatal(err)
	}
	s.rand = func(int) int { return 0 }
	return s
}

func TestFoursPracticeAgainstTheComputer(t *testing.T) {
	w := newWorld(t)
	s := foursStore(t, w)
	if _, ok, err := s.Current(w.lea); ok || err != nil {
		t.Fatalf("no game yet: %v %v", ok, err)
	}
	v, err := s.Start(w.lea, Hard, "white")
	if err != nil || v.Game != play.GameFours || v.YourColor != chess.White || !v.YourTurn() || len(v.Drops) != 0 || v.CanTakeback {
		t.Fatalf("start: %+v %v", v, err)
	}
	v, err = s.Act(w.lea, games.Action{Kind: games.Move, Move: "4", Ply: 0})
	if err != nil || len(v.Drops) != 2 || v.Drops[0] != 3 || !v.YourTurn() || !v.CanTakeback {
		t.Fatalf("move and reply: %+v %v", v, err)
	}
	// A retry of the same move changes nothing.
	again, err := s.Act(w.lea, games.Action{Kind: games.Move, Move: "4", Ply: 0})
	if err != nil || len(again.Drops) != 2 {
		t.Fatalf("retry: %+v %v", again, err)
	}
	if _, err := s.Act(w.lea, games.Action{Kind: games.Move, Move: "1", Ply: 0}); !errors.Is(err, games.ErrStale) {
		t.Fatalf("stale: %v", err)
	}
	for _, bad := range []string{"0", "8", "e2e4", ""} {
		if _, err := s.Act(w.lea, games.Action{Kind: games.Move, Move: bad, Ply: 2}); !errors.Is(err, games.ErrInvalid) {
			t.Fatalf("column %q: %v", bad, err)
		}
	}
	for _, a := range []games.Action{{Kind: games.Hint, Level: 1, Ply: 2}, {Kind: games.OfferDraw}, {Kind: "takeback", Move: "1", Ply: 2}} {
		if _, err := s.Act(w.lea, a); !errors.Is(err, games.ErrInvalid) {
			t.Fatalf("%+v: %v", a, err)
		}
	}
	// Takeback returns to the position before the child's last move.
	v, err = s.Act(w.lea, games.Action{Kind: Takeback, Ply: 2})
	if err != nil || len(v.Drops) != 0 || v.CanTakeback {
		t.Fatalf("takeback: %+v %v", v, err)
	}
	// Durable: reopening shows the same game.
	s2 := foursStore(t, w)
	if v, ok, err := s2.Current(w.lea); err != nil || !ok || v.Level != Hard || len(v.Drops) != 0 {
		t.Fatalf("reopen: %+v %v %v", v, ok, err)
	}
	if _, err := s.Act(w.lea, games.Action{Kind: games.Move, Move: "4", Ply: 0}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Act(w.lea, games.Action{Kind: games.Resign}); err != nil {
		t.Fatal(err)
	}
	v, _, _ = s.Current(w.lea)
	if v.Phase != games.Finished || v.End != games.EndResigned || v.Winner != chess.Black || v.CanTakeback {
		t.Fatalf("resigned: %+v", v)
	}
	if _, err := s.Act(w.lea, games.Action{Kind: games.Move, Move: "1", Ply: 2}); !errors.Is(err, games.ErrNotNow) {
		t.Fatalf("move after resign: %v", err)
	}
}

func TestFoursComputerWinsAndMovesFirst(t *testing.T) {
	w := newWorld(t)
	s := foursStore(t, w)
	v, err := s.Start(w.lea, Medium, "black")
	if err != nil || len(v.Drops) != 1 || !v.YourTurn() || v.YourColor != chess.Black || v.CanTakeback {
		t.Fatalf("computer first: %+v %v", v, err)
	}
	// The child keeps dropping into column 1; the computer must win.
	for i := 0; i < 21 && v.Phase == games.Running; i++ {
		col := "1"
		if v.Fours.Free(0) == 0 {
			col = "7"
		}
		if v, err = s.Act(w.lea, games.Action{Kind: games.Move, Move: col, Ply: len(v.Drops)}); err != nil {
			t.Fatalf("move %d: %v", i, err)
		}
	}
	if v.Phase != games.Finished || v.End != games.EndFour || v.Winner != chess.White {
		t.Fatalf("computer should win: %+v", v)
	}
	if !v.CanTakeback {
		t.Fatal("a lost game can be taken back")
	}
	// A new game replaces the old one; the colour may be random.
	if v, err = s.Start(w.lea, Easy, "random"); err != nil || v.YourColor != chess.White {
		t.Fatalf("restart: %+v %v", v, err)
	}
	if _, err := s.Start(w.lea, "super", "white"); !errors.Is(err, games.ErrInvalid) {
		t.Fatalf("unknown level: %v", err)
	}
	if _, err := s.Start(w.lea, Easy, "red"); !errors.Is(err, games.ErrInvalid) {
		t.Fatalf("unknown colour: %v", err)
	}
}

func TestFoursPracticeIsAuthorizedByItsOwnSwitch(t *testing.T) {
	w := newWorld(t)
	s := foursStore(t, w)
	if _, err := s.Start(w.lea, Easy, "white"); err != nil {
		t.Fatal(err)
	}
	// Chess off does not matter.
	if err := w.settings.SetEnabled("anna", "family-a", "lea", play.GameChess, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Current(w.lea); err != nil {
		t.Fatalf("chess off: %v", err)
	}
	if err := w.settings.SetEnabled("anna", "family-a", "lea", play.GameFours, false); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"current": func() error { _, _, err := s.Current(w.lea); return err }(),
		"start":   func() error { _, err := s.Start(w.lea, Easy, "white"); return err }(),
		"act":     func() error { _, err := s.Act(w.lea, games.Action{Kind: games.Resign}); return err }(),
	} {
		if !errors.Is(err, games.ErrForbidden) {
			t.Fatalf("%s after switch-off: %v", name, err)
		}
	}
	for name, p := range map[string]Principal{
		"empty":                {},
		"other child's device": {Party: leaParty, DeviceID: w.mia.DeviceID},
	} {
		if _, err := s.Start(p, Easy, "white"); !errors.Is(err, games.ErrForbidden) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestFoursPracticeLimitsDurabilityAndPurge(t *testing.T) {
	w := newWorld(t)
	s := foursStore(t, w)
	if _, err := s.Start(w.lea, Easy, "white"); err != nil {
		t.Fatal(err)
	}
	for i := 1; i < MaxActionsPerMinute; i++ {
		s.Act(w.lea, games.Action{Kind: games.Move, Move: "9", Ply: 0})
	}
	if _, err := s.Act(w.lea, games.Action{Kind: games.Move, Move: "4", Ply: 0}); !errors.Is(err, games.ErrRateLimited) {
		t.Fatalf("over the limit: %v", err)
	}
	w.now = w.now.Add(time.Minute)
	s.write = func(string, []byte) error { return errors.New("disk full") }
	if _, err := s.Act(w.lea, games.Action{Kind: games.Move, Move: "4", Ply: 0}); !errors.Is(err, games.ErrUnavailable) {
		t.Fatalf("failed write: %v", err)
	}
	if v, _, _ := s.Current(w.lea); len(v.Drops) != 0 {
		t.Fatal("unsaved move became visible")
	}
	s.write = writeFile
	if _, err := s.Act(w.lea, games.Action{Kind: games.Move, Move: "4", Ply: 0}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Start(w.mia, Easy, "white"); err != nil {
		t.Fatal(err)
	}
	path := s.path
	good, _ := os.ReadFile(path)
	if info, _ := os.Stat(path); info.Mode().Perm() != 0600 {
		t.Fatalf("mode %v", info.Mode())
	}
	for name, content := range map[string]string{
		"bad column":    strings.Replace(string(good), `"moves":["4"`, `"moves":["9"`, 1),
		"unknown field": strings.Replace(string(good), `"level":"easy"`, `"level":"easy","x":1`, 1),
		"unknown level": strings.Replace(string(good), `"level":"easy"`, `"level":"super"`, 1),
		"corrupt":       string(good[:len(good)/2]),
	} {
		if content == string(good) {
			t.Fatalf("%s: no change", name)
		}
		os.WriteFile(path, []byte(content), 0600)
		if _, err := OpenFours(path, w.pairing, w.families, w.settings, w.clock); err == nil {
			t.Errorf("%s: opened", name)
		}
	}
	os.WriteFile(path, good, 0600)
	s = foursStore(t, w)
	if err := s.PurgeChild("family-a", "lea"); err != nil {
		t.Fatal(err)
	}
	if err := s.PurgeTenant("family-b"); err != nil {
		t.Fatal(err)
	}
	s = foursStore(t, w)
	if _, ok, _ := s.Current(w.lea); ok {
		t.Fatal("purge child")
	}
	if _, ok, _ := s.Current(w.mia); ok {
		t.Fatal("purge tenant")
	}
}

func TestFoursPracticeFullColumnIsIllegal(t *testing.T) {
	w := newWorld(t)
	s := foursStore(t, w)
	rec := `{"games":[{"tenant_id":"family-a","child_id":"lea","level":"easy","color":"white","moves":["7","7","7","7","7","7"],"started":"2026-11-28T16:00:00Z"}]}`
	if err := os.WriteFile(s.path, []byte(rec), 0600); err != nil {
		t.Fatal(err)
	}
	s = foursStore(t, w)
	if _, err := s.Act(w.lea, games.Action{Kind: games.Move, Move: "7", Ply: 6}); !errors.Is(err, games.ErrIllegal) {
		t.Fatalf("full column: %v", err)
	}
	if v, err := s.Act(w.lea, games.Action{Kind: games.Move, Move: "1", Ply: 6}); err != nil || len(v.Drops) != 8 {
		t.Fatalf("free column: %+v %v", v, err)
	}
}

func TestFoursLevels(t *testing.T) {
	// Easy sees only its own next disc, so a child can win by a threat.
	if o, _ := Easy.foursOptions(nil); o.Depth != 1 {
		t.Fatalf("easy: %+v", o)
	}
	if o, _ := Medium.foursOptions(nil); o.Depth != 4 {
		t.Fatalf("medium: %+v", o)
	}
	if o, _ := Hard.foursOptions(nil); o.Depth != 8 || o.NodeLimit == 0 || o.Margin != 0 {
		t.Fatalf("hard: %+v", o)
	}
}
