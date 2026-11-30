package fours

// Options bound a search. Depth is in discs (half-moves). NodeLimit, if
// positive, stops the search; the result of the deepest finished iteration
// is used. With Rand and a positive Margin, a move is chosen at random among
// those scoring within Margin of the best, which makes the computer weaker.
type Options struct {
	Depth     int
	NodeLimit int
	Margin    int
	Rand      func(n int) int
}

const winScore = 100000

// order tries the centre first: it is worth most and cuts the search best.
var order = [Columns]int{3, 2, 4, 1, 5, 0, 6}

// windows lists every line of four cells as bitmasks.
var windows = func() []uint64 {
	var out []uint64
	for col := 0; col < Columns; col++ {
		for row := 0; row < Rows; row++ {
			for _, d := range [][2]int{{0, 1}, {1, 0}, {1, 1}, {1, -1}} {
				var m uint64
				ok := true
				for k := 0; k < 4; k++ {
					c, r := col+d[0]*k, row+d[1]*k
					if c < 0 || c >= Columns || r < 0 || r >= Rows {
						ok = false
						break
					}
					m |= uint64(1) << (c*stride + r)
				}
				if ok {
					out = append(out, m)
				}
			}
		}
	}
	return out
}()

var centre = func() uint64 {
	var m uint64
	for r := 0; r < Rows; r++ {
		m |= uint64(1) << (3*stride + r)
	}
	return m
}()

// evaluate scores a position without a winner for the side to move: open
// lines of three and two, and discs in the centre column.
func evaluate(p Position) int {
	me, them := p.Turn(), p.Turn().Other()
	score := 0
	for _, w := range windows {
		a, b := bitsIn(p.discs[me]&w), bitsIn(p.discs[them]&w)
		switch {
		case b == 0 && a == 3:
			score += 5
		case b == 0 && a == 2:
			score += 2
		case a == 0 && b == 3:
			score -= 5
		case a == 0 && b == 2:
			score -= 2
		}
	}
	return score + 3*(bitsIn(p.discs[me]&centre)-bitsIn(p.discs[them]&centre))
}

func bitsIn(x uint64) int {
	n := 0
	for ; x != 0; x &= x - 1 {
		n++
	}
	return n
}

type searcher struct {
	nodes, limit int
	stopped      bool
}

// negamax scores p for the side to move. A win found sooner scores higher.
func (s *searcher) negamax(p Position, depth, alpha, beta int) int {
	s.nodes++
	if s.limit > 0 && s.nodes > s.limit {
		s.stopped = true
		return 0
	}
	if _, _, won := p.Winner(); won {
		// The side that just moved won.
		return -(winScore - p.Plies())
	}
	if p.Full() {
		return 0
	}
	if depth == 0 {
		return evaluate(p)
	}
	best := -winScore * 2
	for _, col := range order {
		if p.heights[col] >= Rows {
			continue
		}
		v := -s.negamax(p.drop(col), depth-1, -beta, -alpha)
		if s.stopped {
			return 0
		}
		if v > best {
			best = v
		}
		if v > alpha {
			alpha = v
		}
		if alpha >= beta {
			break
		}
	}
	return best
}

// scores rates every legal move at one depth with a full window, so moves
// can be compared. ok is false if the node limit stopped it.
func (s *searcher) scores(p Position, depth int) (map[int]int, bool) {
	out := map[int]int{}
	for _, col := range order {
		if !p.Legal(col) {
			continue
		}
		out[col] = -s.negamax(p.drop(col), depth-1, -winScore*2, winScore*2)
		if s.stopped {
			return nil, false
		}
	}
	return out, true
}

// Search picks a column for the side to move. ok is false when the game is
// over. It deepens step by step and keeps the deepest finished result.
func Search(p Position, opt Options) (int, bool) {
	if p.Status() != Ongoing || !p.valid {
		return 0, false
	}
	depth := opt.Depth
	if depth < 1 {
		depth = 1
	}
	s := &searcher{limit: opt.NodeLimit}
	var final map[int]int
	for d := 1; d <= depth; d++ {
		scored, ok := s.scores(p, d)
		if !ok {
			break
		}
		final = scored
	}
	if final == nil {
		// Not even depth one finished: any legal move, centre first.
		for _, col := range order {
			if p.Legal(col) {
				return col, true
			}
		}
	}
	best := -winScore * 3
	for _, col := range order {
		if v, ok := final[col]; ok && v > best {
			best = v
		}
	}
	var choice []int
	for _, col := range order {
		v, ok := final[col]
		if !ok {
			continue
		}
		// Margins are small next to winScore, so a sure win is never blurred.
		if v == best || opt.Margin > 0 && opt.Rand != nil && best-v <= opt.Margin {
			choice = append(choice, col)
		}
	}
	if opt.Margin > 0 && opt.Rand != nil && len(choice) > 1 {
		return choice[opt.Rand(len(choice))], true
	}
	return choice[0], true
}
