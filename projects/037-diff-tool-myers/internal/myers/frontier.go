package myers

import "math"

// unreachable marks a diagonal no path has reached yet. It is negative enough
// that adding small offsets to it never produces a valid coordinate.
const unreachable = math.MinInt / 2

// frontier stores, for each diagonal k = x - y, the furthest x reached so far.
// Diagonals run from -base to +base; values are kept on the edit grid
// (0 <= x <= n, 0 <= y <= m) so no step ever wanders off it.
type frontier struct {
	v    []int
	base int
}

func newFrontier(maxD int) frontier {
	v := make([]int, 2*maxD+3)
	for i := range v {
		v[i] = unreachable
	}
	return frontier{v: v, base: maxD + 1}
}

func (f frontier) at(k int) int { return f.v[f.base+k] }
func (f frontier) set(k, x int) { f.v[f.base+k] = x }
func (f frontier) window(d int) frontier {
	// Copy diagonals -d..d: everything round d (and backtracking through it)
	// reads from the previous round.
	w := make([]int, 2*d+1)
	copy(w, f.v[f.base-d:f.base+d+1])
	return frontier{v: w, base: d}
}

// step picks where round d starts on diagonal k: either one step down from
// diagonal k+1 (an insertion) or one step right from diagonal k-1 (a
// deletion), whichever reaches further while staying on an n×m grid. Ties
// prefer the insertion, which after backtracking puts deletions before
// insertions — the order people expect in a diff.
//
// It returns the start point's x and the diagonal it came from; ok is false
// when neither neighbour offers a valid move.
func step(f frontier, k, d, n, m int) (x, from int, ok bool) {
	if d == 0 {
		return 0, 0, true
	}
	down, downOK := 0, false
	if k < d {
		if x := f.at(k + 1); x >= 0 && x-k <= m {
			down, downOK = x, true
		}
	}
	right, rightOK := 0, false
	if k > -d {
		if x := f.at(k - 1); x >= 0 && x+1 <= n {
			right, rightOK = x+1, true
		}
	}
	switch {
	case downOK && (!rightOK || down >= right):
		return down, k + 1, true
	case rightOK:
		return right, k - 1, true
	default:
		return 0, 0, false
	}
}
