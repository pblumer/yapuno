// Package codebreaker holds the rules of the code-breaking game
// ("Codeknacker"): a hidden code of coloured pegs, guesses, and the two
// numbers of feedback after each guess. It knows no players, storage or
// time.
package codebreaker

import (
	"errors"
	"strings"
)

var (
	ErrCode = errors.New("not a code of this level")
	ErrOver = errors.New("the game is over")
)

// Level is a size of the game.
type Level struct {
	Name     string
	Pegs     int  // places in a code
	Colors   int  // colours 1 to Colors
	Repeats  bool // a colour may appear more than once
	Attempts int  // guesses allowed
}

var (
	// Easy is for younger children: three places, four colours, no colour
	// twice, eight guesses.
	Easy = Level{Name: "easy", Pegs: 3, Colors: 4, Attempts: 8}
	// Normal is the classic size: four places, six colours that may repeat,
	// ten guesses.
	Normal = Level{Name: "normal", Pegs: 4, Colors: 6, Repeats: true, Attempts: 10}
)

// LevelByName returns a level by its name.
func LevelByName(name string) (Level, bool) {
	switch name {
	case Easy.Name:
		return Easy, true
	case Normal.Name:
		return Normal, true
	}
	return Level{}, false
}

// Code is a sequence of colours, each from 1 to the level's Colors.
type Code []uint8

// String writes a code as digits, "1342".
func (c Code) String() string {
	var b strings.Builder
	for _, x := range c {
		b.WriteByte('0' + x)
	}
	return b.String()
}

// Parse reads a code of this level from digits.
func (l Level) Parse(s string) (Code, error) {
	if len(s) != l.Pegs {
		return nil, ErrCode
	}
	c := make(Code, l.Pegs)
	var seen [10]bool
	for i := 0; i < len(s); i++ {
		d := s[i]
		if d < '1' || int(d-'0') > l.Colors {
			return nil, ErrCode
		}
		x := d - '0'
		if !l.Repeats && seen[x] {
			return nil, ErrCode
		}
		seen[x] = true
		c[i] = x
	}
	return c, nil
}

// valid checks a code against the level.
func (l Level) valid(c Code) bool {
	_, err := l.Parse(c.String())
	return len(c) == l.Pegs && err == nil
}

// All lists every code of the level.
func (l Level) All() []Code {
	var out []Code
	cur := make(Code, l.Pegs)
	var walk func(i int)
	walk = func(i int) {
		if i == l.Pegs {
			if l.valid(cur) {
				out = append(out, append(Code(nil), cur...))
			}
			return
		}
		for x := 1; x <= l.Colors; x++ {
			cur[i] = uint8(x)
			walk(i + 1)
		}
	}
	walk(0)
	return out
}

// Random draws a code of the level uniformly with rand(n) in [0, n).
func (l Level) Random(rand func(n int) int) Code {
	all := l.All()
	return all[rand(len(all))]
}

// Score compares a guess with the secret: exact counts places with the
// right colour, near the remaining right colours in the wrong place.
func Score(secret, guess Code) (exact, near int) {
	var s, g [10]int
	for i := range secret {
		if i < len(guess) && guess[i] == secret[i] {
			exact++
			continue
		}
		s[secret[i]]++
		if i < len(guess) {
			g[guess[i]]++
		}
	}
	for x := range s {
		near += min(s[x], g[x])
	}
	return exact, near
}

// Feedback is the answer to one guess.
type Feedback struct {
	Guess       Code
	Exact, Near int
}

// Game is one secret and the guesses made against it.
type Game struct {
	level   Level
	secret  Code
	guesses []Feedback
}

// NewGame starts guessing a secret of the level; the caller checks it.
func NewGame(l Level, secret Code) *Game {
	return &Game{level: l, secret: append(Code(nil), secret...)}
}

// Guess scores one guess.
func (g *Game) Guess(c Code) (Feedback, error) {
	if !g.level.valid(c) {
		return Feedback{}, ErrCode
	}
	if g.Over() {
		return Feedback{}, ErrOver
	}
	e, n := Score(g.secret, c)
	fb := Feedback{Guess: append(Code(nil), c...), Exact: e, Near: n}
	g.guesses = append(g.guesses, fb)
	return fb, nil
}

// Cracked reports whether the last guess was the secret.
func (g *Game) Cracked() bool {
	n := len(g.guesses)
	return n > 0 && g.guesses[n-1].Exact == g.level.Pegs
}

// Over reports a cracked code or no guess left.
func (g *Game) Over() bool { return g.Cracked() || len(g.guesses) >= g.level.Attempts }

// Left is the number of guesses still allowed.
func (g *Game) Left() int { return g.level.Attempts - len(g.guesses) }

// Guesses returns the guesses made so far.
func (g *Game) Guesses() []Feedback { return append([]Feedback(nil), g.guesses...) }
