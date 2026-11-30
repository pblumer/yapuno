// Package fours holds the rules of four in a row ("Vier gewinnt") on the
// usual board of seven columns and six rows, and a bounded search for the
// computer opponent. It knows no players, storage or time.
//
// A position is two bitboards. Column c, row r (row 0 at the bottom) is bit
// c*7+r; the seventh bit of each column stays empty, so shifting by 1, 6, 7
// or 8 never wraps a line from one column into the next.
package fours

import (
	"errors"
	"math/bits"
)

const (
	Columns = 7
	Rows    = 6
	stride  = Rows + 1
)

var (
	ErrColumn = errors.New("no such column")
	ErrFull   = errors.New("column is full")
	ErrOver   = errors.New("the game is over")
)

// Side is who owns a disc; First moves first.
type Side uint8

const (
	None Side = iota
	First
	Second
)

// Other is the opponent; None stays None.
func (s Side) Other() Side {
	switch s {
	case First:
		return Second
	case Second:
		return First
	}
	return None
}

// Status of a position.
type Status uint8

const (
	Ongoing Status = iota
	Won
	Drawn
)

// Cell is one place on the board.
type Cell struct{ Column, Row int }

// Position is a board with the side to move derived from the disc count.
// The zero value is not valid; use NewPosition.
type Position struct {
	discs   [3]uint64 // by Side
	heights [Columns]uint8
	plies   uint8
	valid   bool
}

// NewPosition is the empty board.
func NewPosition() Position { return Position{valid: true} }

// Turn is the side to move.
func (p Position) Turn() Side {
	if p.plies%2 == 0 {
		return First
	}
	return Second
}

// Plies is the number of discs on the board.
func (p Position) Plies() int { return int(p.plies) }

// At is the owner of a cell, None when empty or outside the board.
func (p Position) At(col, row int) Side {
	if col < 0 || col >= Columns || row < 0 || row >= Rows {
		return None
	}
	bit := uint64(1) << (col*stride + row)
	switch {
	case p.discs[First]&bit != 0:
		return First
	case p.discs[Second]&bit != 0:
		return Second
	}
	return None
}

// Free is how many discs still fit into a column.
func (p Position) Free(col int) int {
	if col < 0 || col >= Columns {
		return 0
	}
	return Rows - int(p.heights[col])
}

// Full reports a board without a free cell.
func (p Position) Full() bool { return int(p.plies) == Columns*Rows }

// fourOf returns the lowest bit of each run of four in a direction.
func fourOf(b uint64, shift int) uint64 {
	m := b & (b >> shift)
	return m & (m >> (2 * shift))
}

var directions = [4]int{1, stride, stride - 1, stride + 1} // up, right, right-down, right-up

// Winner reports the side with four in a row and one such line, from its
// lowest-indexed cell.
func (p Position) Winner() (Side, [4]Cell, bool) {
	for _, s := range []Side{First, Second} {
		for _, d := range directions {
			if m := fourOf(p.discs[s], d); m != 0 {
				start := bits.TrailingZeros64(m)
				var line [4]Cell
				for k := range line {
					i := start + k*d
					line[k] = Cell{Column: i / stride, Row: i % stride}
				}
				return s, line, true
			}
		}
	}
	return None, [4]Cell{}, false
}

// Status says whether the game goes on, was won or ended in a draw.
func (p Position) Status() Status {
	if _, _, won := p.Winner(); won {
		return Won
	}
	if p.Full() {
		return Drawn
	}
	return Ongoing
}

// Legal reports whether a disc may be dropped into the column now.
func (p Position) Legal(col int) bool {
	return p.valid && col >= 0 && col < Columns && p.heights[col] < Rows && p.Status() == Ongoing
}

// Play drops a disc of the side to move into a column.
func (p Position) Play(col int) (Position, error) {
	switch {
	case !p.valid || col < 0 || col >= Columns:
		return p, ErrColumn
	case p.Status() != Ongoing:
		return p, ErrOver
	case p.heights[col] >= Rows:
		return p, ErrFull
	}
	return p.drop(col), nil
}

// drop plays a column known to be legal.
func (p Position) drop(col int) Position {
	p.discs[p.Turn()] |= uint64(1) << (col*stride + int(p.heights[col]))
	p.heights[col]++
	p.plies++
	return p
}

// Perft counts the move sequences of a given length, ending early where a
// game ends. It is a test of the rules.
func Perft(p Position, depth int) int {
	if depth == 0 {
		return 1
	}
	n := 0
	for col := 0; col < Columns; col++ {
		if p.Legal(col) {
			n += Perft(p.drop(col), depth-1)
		}
	}
	return n
}

// FormatMove writes a column as players count it, "1" to "7".
func FormatMove(col int) string { return string(rune('1' + col)) }

// ParseMove reads "1" to "7" into a column index.
func ParseMove(s string) (int, error) {
	if len(s) != 1 || s[0] < '1' || s[0] >= '1'+Columns {
		return 0, ErrColumn
	}
	return int(s[0] - '1'), nil
}
