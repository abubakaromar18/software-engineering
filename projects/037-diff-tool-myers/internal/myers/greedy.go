package myers

// greedy runs Myers' forward search. Round d computes, for every diagonal,
// the furthest point reachable with exactly d insertions/deletions followed
// by a "snake" of free matching steps. The first round to reach (n, m) gives
// the minimal distance D. A copy of each round's frontier is kept so the path
// can be recovered by walking the rounds backwards: O((N+M)·D) time and
// O(D²) memory.
func greedy[T comparable](a, b []T) []Edit {
	n, m := len(a), len(b)
	maxD := n + m
	if maxD == 0 {
		return nil
	}
	f := newFrontier(maxD)
	trace := make([]frontier, 0, 8)
	for d := 0; d <= maxD; d++ {
		trace = append(trace, f.window(d))
		for k := -d; k <= d; k += 2 {
			x, _, ok := step(f, k, d, n, m)
			if !ok {
				f.set(k, unreachable)
				continue
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			f.set(k, x)
			if x == n && y == m {
				return backtrack(trace, n, m)
			}
		}
	}
	panic("myers: no path found; the edit grid is always connected")
}

// backtrack replays the recorded rounds from (n, m) back to (0, 0), emitting
// the edit script in reverse and then flipping it.
func backtrack(trace []frontier, n, m int) []Edit {
	script := make([]Edit, 0, n+m)
	x, y := n, m
	for d := len(trace) - 1; d >= 0; d-- {
		k := x - y
		// Where did round d enter diagonal k? Re-run the same choice against
		// the frontier as it stood before round d.
		startX, from, _ := step(trace[d], k, d, n, m)
		for x > startX {
			x--
			y--
			script = append(script, Edit{Op: Equal, Old: x, New: y})
		}
		if d == 0 {
			break
		}
		prevX := trace[d].at(from)
		prevY := prevX - from
		if from == k+1 {
			script = append(script, Edit{Op: Insert, Old: prevX, New: prevY})
		} else {
			script = append(script, Edit{Op: Delete, Old: prevX, New: prevY})
		}
		x, y = prevX, prevY
	}
	reverse(script)
	return script
}

func reverse(s []Edit) {
	for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
		s[i], s[j] = s[j], s[i]
	}
}
