package practice

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pblumer/yapuno/internal/games"
	"github.com/pblumer/yapuno/internal/play"
)

func codeStore(t *testing.T, w *world) *CodeStore {
	t.Helper()
	s, err := OpenCode(filepath.Join(filepath.Dir(w.path), "code-practice.json"), w.pairing, w.families, w.settings, w.clock)
	if err != nil {
		t.Fatal(err)
	}
	s.rand = func(int) int { return 0 } // the first code of the level
	return s
}

func TestCodePracticeAgainstTheComputer(t *testing.T) {
	w := newWorld(t)
	s := codeStore(t, w)
	if _, ok, err := s.Current(w.lea); ok || err != nil {
		t.Fatalf("no game yet: %v %v", ok, err)
	}
	v, err := s.Start(w.lea, "easy")
	if err != nil || v.Left != 8 || v.Over || v.Secret != nil {
		t.Fatalf("start: %+v %v", v, err)
	}
	// The first easy code is 123.
	if v, err = s.Guess(w.lea, "321", 0); err != nil || v.Guesses[0].Exact != 1 || v.Guesses[0].Near != 2 || v.Secret != nil {
		t.Fatalf("guess: %+v %v", v, err)
	}
	if again, err := s.Guess(w.lea, "321", 0); err != nil || len(again.Guesses) != 1 {
		t.Fatalf("retry: %+v %v", again, err)
	}
	if _, err := s.Guess(w.lea, "132", 0); !errors.Is(err, games.ErrStale) {
		t.Fatalf("stale: %v", err)
	}
	for _, bad := range []string{"112", "1234", "", "125"} {
		if _, err := s.Guess(w.lea, bad, 1); !errors.Is(err, games.ErrInvalid) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if v, err = s.Guess(w.lea, "123", 1); err != nil || !v.Cracked || !v.Over || v.Secret.String() != "123" {
		t.Fatalf("cracked: %+v %v", v, err)
	}
	if _, err := s.Guess(w.lea, "132", 2); !errors.Is(err, games.ErrNotNow) {
		t.Fatalf("after the end: %v", err)
	}
	// Durable, and a new game replaces it.
	if v, ok, _ := codeStore(t, w).Current(w.lea); !ok || !v.Cracked {
		t.Fatalf("reopen: %+v", v)
	}
	if v, err = s.Start(w.lea, "normal"); err != nil || v.Left != 10 || len(v.Guesses) != 0 {
		t.Fatalf("new game: %+v %v", v, err)
	}
	if v, err = s.GiveUp(w.lea); err != nil || !v.GaveUp || !v.Over || v.Secret.String() != "1111" {
		t.Fatalf("give up: %+v %v", v, err)
	}
	if _, err := s.Guess(w.lea, "1111", 0); !errors.Is(err, games.ErrNotNow) {
		t.Fatalf("guess after giving up: %v", err)
	}
	// Giving up twice changes nothing and writes nothing.
	s.write = func(string, []byte) error { return errors.New("must not write") }
	if v, err = s.GiveUp(w.lea); err != nil || !v.GaveUp {
		t.Fatalf("second give up: %+v %v", v, err)
	}
	s.write = writeFile
	if _, err := s.Start(w.lea, "hard"); !errors.Is(err, games.ErrInvalid) {
		t.Fatalf("unknown level: %v", err)
	}
}

func TestCodePracticeEndsAfterTheLastGuess(t *testing.T) {
	w := newWorld(t)
	s := codeStore(t, w)
	s.Start(w.lea, "easy")
	var v CodeView
	for i := 0; i < 8; i++ {
		var err error
		if v, err = s.Guess(w.lea, "432", i); err != nil {
			t.Fatal(err)
		}
	}
	if !v.Over || v.Cracked || v.Left != 0 || v.Secret.String() != "123" {
		t.Fatalf("out of guesses: %+v", v)
	}
}

func TestCodePracticeIsAuthorizedByItsOwnSwitch(t *testing.T) {
	w := newWorld(t)
	s := codeStore(t, w)
	if _, err := s.Start(w.lea, "easy"); err != nil {
		t.Fatal(err)
	}
	if err := w.settings.SetEnabled("anna", "family-a", "lea", play.GameChess, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Current(w.lea); err != nil {
		t.Fatalf("chess off: %v", err)
	}
	if err := w.settings.SetEnabled("anna", "family-a", "lea", play.GameCode, false); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"current": func() error { _, _, err := s.Current(w.lea); return err }(),
		"start":   func() error { _, err := s.Start(w.lea, "easy"); return err }(),
		"guess":   func() error { _, err := s.Guess(w.lea, "123", 0); return err }(),
		"give up": func() error { _, err := s.GiveUp(w.lea); return err }(),
	} {
		if !errors.Is(err, games.ErrForbidden) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := s.Start(Principal{Party: leaParty, DeviceID: w.mia.DeviceID}, "easy"); !errors.Is(err, games.ErrForbidden) {
		t.Fatalf("other child's device: %v", err)
	}
}

func TestCodePracticeLimitsFileAndPurge(t *testing.T) {
	w := newWorld(t)
	s := codeStore(t, w)
	s.Start(w.lea, "easy")
	for i := 1; i < MaxActionsPerMinute; i++ {
		s.Guess(w.lea, "999", 0)
	}
	if _, err := s.Guess(w.lea, "123", 0); !errors.Is(err, games.ErrRateLimited) {
		t.Fatalf("over the limit: %v", err)
	}
	w.now = w.now.Add(time.Minute)
	s.write = func(string, []byte) error { return errors.New("disk full") }
	if _, err := s.Guess(w.lea, "321", 0); !errors.Is(err, games.ErrUnavailable) {
		t.Fatalf("failed write: %v", err)
	}
	if v, _, _ := s.Current(w.lea); len(v.Guesses) != 0 {
		t.Fatal("unsaved guess visible")
	}
	s.write = writeFile
	s.Guess(w.lea, "321", 0)
	s.Start(w.mia, "normal")
	good, _ := os.ReadFile(s.path)
	for name, bad := range map[string]string{
		"bad secret":    strings.Replace(string(good), `"secret":"123"`, `"secret":"113"`, 1),
		"bad guess":     strings.Replace(string(good), `"guesses":["321"]`, `"guesses":["329"]`, 1),
		"unknown field": strings.Replace(string(good), `"level":"easy"`, `"level":"easy","x":1`, 1),
		"unknown level": strings.Replace(string(good), `"level":"easy"`, `"level":"hard"`, 1),
	} {
		if bad == string(good) {
			t.Fatalf("%s: no change", name)
		}
		os.WriteFile(s.path, []byte(bad), 0600)
		if _, err := OpenCode(s.path, w.pairing, w.families, w.settings, w.clock); err == nil {
			t.Fatalf("%s: opened", name)
		}
	}
	os.WriteFile(s.path, good, 0600)
	s = codeStore(t, w)
	if err := s.PurgeChild("family-a", "lea"); err != nil {
		t.Fatal(err)
	}
	if err := s.PurgeTenant("family-b"); err != nil {
		t.Fatal(err)
	}
	s = codeStore(t, w)
	if _, ok, _ := s.Current(w.lea); ok {
		t.Fatal("purge child")
	}
	if _, ok, _ := s.Current(w.mia); ok {
		t.Fatal("purge tenant")
	}
}
