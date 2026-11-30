package codebreaker

import (
	"math/rand/v2"
	"testing"
)

// oracle scores by pairing pegs one by one, the way children do it with
// real pegs: first every exact match, then each remaining guess peg takes
// one unused secret peg of its colour.
func oracle(secret, guess Code) (int, int) {
	usedS := make([]bool, len(secret))
	usedG := make([]bool, len(guess))
	exact, near := 0, 0
	for i := range guess {
		if guess[i] == secret[i] {
			exact++
			usedS[i], usedG[i] = true, true
		}
	}
	for i := range guess {
		if usedG[i] {
			continue
		}
		for j := range secret {
			if !usedS[j] && secret[j] == guess[i] {
				usedS[j] = true
				near++
				break
			}
		}
	}
	return exact, near
}

func TestScoreMatchesThePegOracle(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for _, l := range []Level{Easy, Normal} {
		all := l.All()
		for i := 0; i < 20000; i++ {
			s, g := all[r.IntN(len(all))], all[r.IntN(len(all))]
			e1, n1 := Score(s, g)
			e2, n2 := oracle(s, g)
			if e1 != e2 || n1 != n2 {
				t.Fatalf("%v %v: %d/%d, oracle %d/%d", s, g, e1, n1, e2, n2)
			}
		}
	}
}

func TestScoreExamples(t *testing.T) {
	cases := []struct {
		secret, guess string
		exact, near   int
	}{
		{"1234", "1234", 4, 0},
		{"1234", "4321", 0, 4},
		{"1122", "2211", 0, 4},
		{"1122", "1222", 3, 0},
		{"1123", "3111", 1, 2},
		{"6655", "1234", 0, 0},
		{"1213", "1111", 2, 0},
	}
	for _, c := range cases {
		s, err1 := Normal.Parse(c.secret)
		g, err2 := Normal.Parse(c.guess)
		if err1 != nil || err2 != nil {
			t.Fatalf("parse %q %q: %v %v", c.secret, c.guess, err1, err2)
		}
		if e, n := Score(s, g); e != c.exact || n != c.near {
			t.Fatalf("%s vs %s: %d/%d, want %d/%d", c.secret, c.guess, e, n, c.exact, c.near)
		}
	}
}

func TestLevelsAndParsing(t *testing.T) {
	if n := len(Easy.All()); n != 4*3*2 {
		t.Fatalf("easy codes: %d", n)
	}
	if n := len(Normal.All()); n != 6*6*6*6 {
		t.Fatalf("normal codes: %d", n)
	}
	for _, bad := range []string{"", "12", "1234", "125", "112", "a12", " 12", "０12"} {
		if _, err := Easy.Parse(bad); err == nil {
			t.Fatalf("easy %q must not parse", bad)
		}
	}
	for _, bad := range []string{"123", "12345", "1237", "0123", "12a4"} {
		if _, err := Normal.Parse(bad); err == nil {
			t.Fatalf("normal %q must not parse", bad)
		}
	}
	c, err := Normal.Parse("6611")
	if err != nil || c.String() != "6611" {
		t.Fatalf("round trip: %v %v", c, err)
	}
	if _, ok := LevelByName("easy"); !ok {
		t.Fatal("easy")
	}
	if _, ok := LevelByName("hard"); ok {
		t.Fatal("unknown level")
	}
	if Easy.Attempts != 8 || Normal.Attempts != 10 || Easy.Repeats || !Normal.Repeats {
		t.Fatalf("levels: %+v %+v", Easy, Normal)
	}
}

func TestRandomCodesAreValidAndVaried(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	for _, l := range []Level{Easy, Normal} {
		seen := map[string]bool{}
		for i := 0; i < 500; i++ {
			c := l.Random(r.IntN)
			if _, err := l.Parse(c.String()); err != nil {
				t.Fatalf("%s: random code %v invalid: %v", l.Name, c, err)
			}
			seen[c.String()] = true
		}
		if len(seen) < 20 {
			t.Fatalf("%s: only %d different codes", l.Name, len(seen))
		}
	}
}

func TestGameEndsWhenCrackedOrOutOfAttempts(t *testing.T) {
	secret, _ := Easy.Parse("123")
	g := NewGame(Easy, secret)
	for _, s := range []string{"124", "321"} {
		guess, _ := Easy.Parse(s)
		if _, err := g.Guess(guess); err != nil {
			t.Fatal(err)
		}
	}
	if g.Cracked() || g.Over() || g.Left() != 6 {
		t.Fatalf("running: %+v", g)
	}
	guess, _ := Easy.Parse("123")
	fb, err := g.Guess(guess)
	if err != nil || fb.Exact != 3 || !g.Cracked() || !g.Over() {
		t.Fatalf("cracked: %+v %v", fb, err)
	}
	if _, err := g.Guess(guess); err != ErrOver {
		t.Fatalf("guess after end: %v", err)
	}
	lost := NewGame(Easy, secret)
	wrong, _ := Easy.Parse("432")
	for i := 0; i < Easy.Attempts; i++ {
		if _, err := lost.Guess(wrong); err != nil {
			t.Fatal(err)
		}
	}
	if lost.Cracked() || !lost.Over() || lost.Left() != 0 {
		t.Fatal("out of attempts")
	}
	if _, err := lost.Guess(wrong); err != ErrOver {
		t.Fatalf("after last attempt: %v", err)
	}
	if _, err := NewGame(Normal, secret).Guess(wrong); err != ErrCode {
		t.Fatal("a code of another level must be refused")
	}
}
