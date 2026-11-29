package myers

// linearDiff holds the inputs and output buffer for the linear-space variant.
type linearDiff[T comparable] struct {
	a, b   []T
	script []Edit
}

// linear runs the divide-and-conquer refinement: find the "middle snake" of
// an optimal path by searching forwards from (0,0) and backwards from (n,m)
// at the same time, split the problem there, and recurse on both halves.
// Each search needs only two frontiers, so memory is O(N+M); time stays
// O((N+M)·D) because the halves' distances sum to D.
func linear[T comparable](a, b []T) []Edit {
	l := &linearDiff[T]{a: a, b: b, script: make([]Edit, 0, len(a)+len(b))}
	l.compare(0, len(a), 0, len(b))
	return l.script
}

func (l *linearDiff[T]) emit(op Op, oldPos, newPos int) {
	l.script = append(l.script, Edit{Op: op, Old: oldPos, New: newPos})
}

// compare appends an optimal script for a[aLo:aHi] → b[bLo:bHi].
func (l *linearDiff[T]) compare(aLo, aHi, bLo, bHi int) {
	for aLo < aHi && bLo < bHi && l.a[aLo] == l.b[bLo] {
		l.emit(Equal, aLo, bLo)
		aLo++
		bLo++
	}
	suffix := 0
	for aLo < aHi && bLo < bHi && l.a[aHi-1] == l.b[bHi-1] {
		aHi--
		bHi--
		suffix++
	}

	switch {
	case aLo == aHi:
		for j := bLo; j < bHi; j++ {
			l.emit(Insert, aLo, j)
		}
	case bLo == bHi:
		for i := aLo; i < aHi; i++ {
			l.emit(Delete, i, bLo)
		}
	default:
		// Both sides are non-empty and differ at both ends, so D >= 2 and the
		// split point lies strictly inside the box: each half is smaller.
		x, y := l.split(aLo, aHi, bLo, bHi)
		l.compare(aLo, x, bLo, y)
		l.compare(x, aHi, y, bHi)
	}

	for i := 0; i < suffix; i++ {
		l.emit(Equal, aHi+i, bHi+i)
	}
}

// split returns a point on an optimal path through the box, found where the
// forward and backward searches first overlap on a diagonal.
//
// The backward search runs on the reversed sequences, so its diagonal k'
// corresponds to forward diagonal delta-k, and a backward x of xr means a
// forward x of n-xr. The paths overlap once forward x + backward x >= n.
// When delta = n-m is odd the overlap can only be seen after a forward step
// (total distance 2d-1); when it is even, after a backward step (2d).
func (l *linearDiff[T]) split(aLo, aHi, bLo, bHi int) (int, int) {
	n, m := aHi-aLo, bHi-bLo
	delta := n - m
	odd := delta&1 != 0
	maxD := (n + m + 1) / 2
	fwd, bwd := newFrontier(maxD), newFrontier(maxD)

	for d := 0; d <= maxD; d++ {
		for k := -d; k <= d; k += 2 {
			x, _, ok := step(fwd, k, d, n, m)
			if !ok {
				fwd.set(k, unreachable)
				continue
			}
			y := x - k
			for x < n && y < m && l.a[aLo+x] == l.b[bLo+y] {
				x++
				y++
			}
			fwd.set(k, x)
			if kb := delta - k; odd && kb >= -(d-1) && kb <= d-1 {
				if xb := bwd.at(kb); xb >= 0 && x+xb >= n {
					return aLo + x, bLo + y
				}
			}
		}
		for k := -d; k <= d; k += 2 {
			xr, _, ok := step(bwd, k, d, n, m)
			if !ok {
				bwd.set(k, unreachable)
				continue
			}
			yr := xr - k
			for xr < n && yr < m && l.a[aHi-1-xr] == l.b[bHi-1-yr] {
				xr++
				yr++
			}
			bwd.set(k, xr)
			if kf := delta - k; !odd && kf >= -d && kf <= d {
				if xf := fwd.at(kf); xf >= 0 && xf+xr >= n {
					return aLo + xf, bLo + xf - kf
				}
			}
		}
	}
	panic("myers: middle snake not found; forward and backward searches always meet")
}
