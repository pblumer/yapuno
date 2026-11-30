package fours

import (
	"errors"
	"math/rand/v2"
	"testing"
)

// oracle is a deliberately naive, independent implementation of the rules
// on a plain grid. The bitboard implementation is compared against it.
type oracle struct {
	grid  [Rows][Columns]Side // row 0 is the bottom
	turn  Side
	plies int
}

func newOracle() *oracle { return &oracle{turn: First} }

func (o *oracle) legal(col int) bool {
	return col >= 0 && col < Columns && o.grid[Rows-1][col] == None && o.winner() == None
}

func (o *oracle) play(col int) {
	for row := 0; row < Rows; row++ {
		if o.grid[row][col] == None {
			o.grid[row][col] = o.turn
			break
		}
	}
	o.plies++
	o.turn = o.turn.Other()
}

func (o *oracle) winner() Side {
	dirs := [][2]int{{0, 1}, {1, 0}, {1, 1}, {1, -1}}
	for row := 0; row < Rows; row++ {
		for col := 0; col < Columns; col++ {
			s := o.grid[row][col]
			if s == None {
				continue
			}
			for _, d := range dirs {
				n := 1
				for k := 1; k < 4; k++ {
					r, c := row+d[0]*k, col+d[1]*k
					if r < 0 || r >= Rows || c < 0 || c >= Columns || o.grid[r][c] != s {
						break
					}
					n++
				}
				if n == 4 {
					return s
				}
			}
		}
	}
	return None
}

func (o *oracle) perft(depth int) int {
	if depth == 0 {
		return 1
	}
	n := 0
	for col := 0; col < Columns; col++ {
		if o.legal(col) {
			saved := *o
			o.play(col)
			n += o.perft(depth - 1)
			*o = saved
		}
	}
	return n
}

func TestPerftMatchesFirstPrinciplesAndOracle(t *testing.T) {
	// Up to six discs nobody can have four in a row, and no column is full
	// before the seventh disc: 7^d. At depth 7 the 7 sequences that fill one
	// column lose one option each.
	want := []int{1, 7, 49, 343, 2401, 16807, 117649, 823543 - 7}
	for depth, n := range want {
		if got := Perft(NewPosition(), depth); got != n {
			t.Fatalf("perft(%d) = %d, want %d", depth, got, n)
		}
	}
	// Beyond that, games end; compare with the naive implementation.
	if got, want := Perft(NewPosition(), 8), newOracle().perft(8); got != want {
		t.Fatalf("perft(8) = %d, oracle %d", got, want)
	}
}

func TestRandomGamesMatchOracle(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for game := 0; game < 3000; game++ {
		p, o := NewPosition(), newOracle()
		for {
			for col := 0; col < Columns; col++ {
				if p.Legal(col) != o.legal(col) {
					t.Fatalf("game %d ply %d: legal(%d) = %v, oracle %v", game, p.Plies(), col, p.Legal(col), o.legal(col))
				}
			}
			for row := 0; row < Rows; row++ {
				for col := 0; col < Columns; col++ {
					if p.At(col, row) != o.grid[row][col] {
						t.Fatalf("game %d: cell %d,%d differs", game, col, row)
					}
				}
			}
			w, line, won := p.Winner()
			if w != o.winner() || won != (w != None) {
				t.Fatalf("game %d: winner %v, oracle %v", game, w, o.winner())
			}
			if won {
				for _, c := range line {
					if p.At(c.Column, c.Row) != w {
						t.Fatalf("game %d: winning line %v holds a cell of another side", game, line)
					}
				}
				checkLine(t, line)
			}
			if p.Turn() != o.turn && !won {
				t.Fatalf("game %d: turn differs", game)
			}
			var legal []int
			for col := 0; col < Columns; col++ {
				if p.Legal(col) {
					legal = append(legal, col)
				}
			}
			if len(legal) == 0 {
				if !won && !p.Full() {
					t.Fatalf("game %d: no legal move, no winner, board not full", game)
				}
				break
			}
			col := legal[r.IntN(len(legal))]
			next, err := p.Play(col)
			if err != nil {
				t.Fatalf("game %d: play %d: %v", game, col, err)
			}
			p = next
			o.play(col)
		}
	}
}

// checkLine requires four adjacent cells in one straight line.
func checkLine(t *testing.T, line [4]Cell) {
	t.Helper()
	dc, dr := line[1].Column-line[0].Column, line[1].Row-line[0].Row
	if dc < -1 || dc > 1 || dr < -1 || dr > 1 || dc == 0 && dr == 0 {
		t.Fatalf("line %v is not adjacent", line)
	}
	for i := 2; i < 4; i++ {
		if line[i].Column-line[i-1].Column != dc || line[i].Row-line[i-1].Row != dr {
			t.Fatalf("line %v is not straight", line)
		}
	}
}

func play(t *testing.T, cols ...int) Position {
	t.Helper()
	p := NewPosition()
	for _, c := range cols {
		var err error
		if p, err = p.Play(c); err != nil {
			t.Fatalf("play %v: %v", cols, err)
		}
	}
	return p
}

func TestWinsInEveryDirection(t *testing.T) {
	cases := map[string][]int{
		"vertical":   {0, 1, 0, 1, 0, 1, 0},
		"horizontal": {0, 0, 1, 1, 2, 2, 3},
		"rising":     {0, 1, 1, 2, 2, 3, 2, 3, 3, 6, 3},
		"falling":    {3, 2, 2, 1, 1, 0, 1, 0, 0, 6, 0},
	}
	for name, cols := range cases {
		p := play(t, cols...)
		w, line, won := p.Winner()
		if !won || w != First {
			t.Fatalf("%s: winner %v %v", name, w, won)
		}
		checkLine(t, line)
		if p.Legal(4) {
			t.Fatalf("%s: a move after the end must be illegal", name)
		}
		if _, err := p.Play(4); !errors.Is(err, ErrOver) {
			t.Fatalf("%s: play after end = %v", name, err)
		}
	}
}

func TestFullColumnAndBounds(t *testing.T) {
	p := play(t, 2, 2, 2, 2, 2, 2)
	if p.Legal(2) {
		t.Fatal("full column must be illegal")
	}
	if _, err := p.Play(2); !errors.Is(err, ErrFull) {
		t.Fatalf("full column: %v", err)
	}
	for _, c := range []int{-1, Columns} {
		if p.Legal(c) {
			t.Fatalf("column %d must be illegal", c)
		}
		if _, err := p.Play(c); !errors.Is(err, ErrColumn) {
			t.Fatalf("column %d: %v", c, err)
		}
	}
	if p.Free(2) != 0 || p.Free(3) != Rows {
		t.Fatalf("free: %d %d", p.Free(2), p.Free(3))
	}
}

func TestDrawOnFullBoard(t *testing.T) {
	// Columns filled in pairs in an order that never makes four.
	order := []int{0, 1, 0, 1, 0, 1, 1, 0, 1, 0, 1, 0,
		2, 3, 2, 3, 2, 3, 3, 2, 3, 2, 3, 2,
		4, 5, 4, 5, 4, 5, 5, 4, 5, 4, 5, 4,
		6, 6, 6, 6, 6, 6}
	p := play(t, order...)
	if !p.Full() {
		t.Fatal("board must be full")
	}
	if _, _, won := p.Winner(); won {
		t.Fatal("this board has no winner")
	}
	if p.Status() != Drawn {
		t.Fatalf("status %v", p.Status())
	}
}

func TestParseAndFormatMove(t *testing.T) {
	for col := 0; col < Columns; col++ {
		got, err := ParseMove(FormatMove(col))
		if err != nil || got != col {
			t.Fatalf("round trip %d: %d %v", col, got, err)
		}
	}
	for _, bad := range []string{"", "0", "8", "a", "12", " 1", "-1", "１"} {
		if _, err := ParseMove(bad); err == nil {
			t.Fatalf("%q must not parse", bad)
		}
	}
}

func TestSearchTakesAWin(t *testing.T) {
	// First has three in the bottom row and wins in column 3.
	p := play(t, 0, 0, 1, 1, 2, 2)
	for _, lvl := range []Options{{Depth: 1}, {Depth: 4}, {Depth: 8, NodeLimit: 200000}} {
		if col, ok := Search(p, lvl); !ok || col != 3 {
			t.Fatalf("%+v: %d %v, want 3", lvl, col, ok)
		}
	}
}

func TestSearchBlocksAThreatFromDepthTwo(t *testing.T) {
	// Second to move; First threatens column 3.
	p := play(t, 0, 6, 1, 6, 2)
	if col, ok := Search(p, Options{Depth: 2}); !ok || col != 3 {
		t.Fatalf("depth 2: %d %v, want block in 3", col, ok)
	}
}

func TestSearchSeesADoubleThreat(t *testing.T) {
	// First to move with discs in columns 2 and 3 of the bottom row and
	// both ends free: playing 1 or 4 makes an open three that cannot be
	// stopped. Depth 4 must find one of them... unless already winning.
	p := play(t, 2, 2, 3, 3)
	col, ok := Search(p, Options{Depth: 5})
	if !ok || (col != 1 && col != 4) {
		t.Fatalf("depth 5: %d %v, want 1 or 4", col, ok)
	}
}

func TestSearchRespectsNodeLimitAndRandomMargin(t *testing.T) {
	p := NewPosition()
	if _, ok := Search(p, Options{Depth: 12, NodeLimit: 2000}); !ok {
		t.Fatal("a search under a node limit must still return a move")
	}
	seen := map[int]bool{}
	r := rand.New(rand.NewPCG(3, 4))
	for i := 0; i < 200; i++ {
		col, ok := Search(p, Options{Depth: 1, Margin: 1000, Rand: r.IntN})
		if !ok || !p.Legal(col) {
			t.Fatalf("illegal choice %d", col)
		}
		seen[col] = true
	}
	if len(seen) < 3 {
		t.Fatalf("a wide margin must vary the choice, saw %v", seen)
	}
	// A wide margin never gives away a win that is on the board.
	won := play(t, 0, 0, 1, 1, 2, 2)
	for i := 0; i < 50; i++ {
		if col, _ := Search(won, Options{Depth: 1, Margin: 50, Rand: r.IntN}); col != 3 {
			t.Fatalf("margin search missed the win: %d", col)
		}
	}
}

func TestSearchOnFinishedPosition(t *testing.T) {
	p := play(t, 0, 1, 0, 1, 0, 1, 0)
	if _, ok := Search(p, Options{Depth: 3}); ok {
		t.Fatal("no move after the end")
	}
}

func TestSearchPrefersTheQuickestWin(t *testing.T) {
	// First wins at once in 1 or 5; a slower forced win (any waiting move,
	// then the other end) must not be preferred.
	p := play(t, 2, 2, 3, 3, 4, 4)
	if col, ok := Search(p, Options{Depth: 5}); !ok || (col != 1 && col != 5) {
		t.Fatalf("depth 5: %d %v, want 1 or 5", col, ok)
	}
}

func TestAlphaBetaPrunes(t *testing.T) {
	s := &searcher{}
	if _, ok := s.scores(NewPosition(), 7); !ok {
		t.Fatal("search stopped")
	}
	// Without pruning this would visit more than 7^7 nodes.
	if s.nodes > 200000 {
		t.Fatalf("visited %d nodes", s.nodes)
	}
}

func TestEvaluateCountsOpenLinesAndCentre(t *testing.T) {
	at := func(cells ...Cell) uint64 {
		var b uint64
		for _, c := range cells {
			b |= uint64(1) << (c.Column*stride + c.Row)
		}
		return b
	}
	p := NewPosition()
	p.discs[First] = at(Cell{0, 0}, Cell{1, 0}, Cell{2, 0})
	p.discs[Second] = at(Cell{0, 1}, Cell{1, 1}, Cell{6, 0})
	p.plies = 6
	// First to move: an open three (+5), an open two (+2), the opponent's
	// open two (-2); nobody in the centre column.
	if got := evaluate(p); got != 5 {
		t.Fatalf("evaluate = %d, want 5", got)
	}
	// The same board with the colours swapped, First still to move.
	q := p
	q.discs[First], q.discs[Second] = p.discs[Second], p.discs[First]
	if got := evaluate(q); got != -5 {
		t.Fatalf("swapped evaluate = %d, want -5", got)
	}
	// One disc in the centre column, the other side to move.
	c := NewPosition()
	c.discs[First], c.plies = at(Cell{3, 0}), 1
	if got := evaluate(c); got != -3 {
		t.Fatalf("centre evaluate = %d, want -3", got)
	}
}
