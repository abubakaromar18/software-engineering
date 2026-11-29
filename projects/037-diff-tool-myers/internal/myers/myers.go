package myers

// Diff returns a minimal edit script turning a into b using the chosen
// algorithm.
//
// Before searching, the common prefix and suffix are stripped: they are
// matched trivially, and in real files (most lines unchanged) this shrinks
// the expensive part to the region that actually changed. Afterwards the
// script is canonicalised so that, inside every block of changes, all
// deletions come before all insertions. That keeps the output stable and
// readable no matter which algorithm found the path.
func Diff[T comparable](a, b []T, alg Algorithm) []Edit {
	pre := commonPrefix(a, b)
	suf := commonSuffix(a[pre:], b[pre:])
	midA, midB := a[pre:len(a)-suf], b[pre:len(b)-suf]

	var mid []Edit
	if alg == LinearSpace {
		mid = linear(midA, midB)
	} else {
		mid = greedy(midA, midB)
	}

	script := make([]Edit, 0, pre+len(mid)+suf)
	for i := 0; i < pre; i++ {
		script = append(script, Edit{Op: Equal, Old: i, New: i})
	}
	for _, e := range mid {
		e.Old += pre
		e.New += pre
		script = append(script, e)
	}
	for i := 0; i < suf; i++ {
		script = append(script, Edit{Op: Equal, Old: len(a) - suf + i, New: len(b) - suf + i})
	}
	canonicalize(script)
	return script
}

func commonPrefix[T comparable](a, b []T) int {
	n := min(len(a), len(b))
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	return i
}

func commonSuffix[T comparable](a, b []T) int {
	n := min(len(a), len(b))
	i := 0
	for i < n && a[len(a)-1-i] == b[len(b)-1-i] {
		i++
	}
	return i
}

// canonicalize rewrites, in place, each maximal run of non-Equal edits as
// all its deletions followed by all its insertions. The run consumes the same
// old and new elements either way, so the script stays valid and minimal.
func canonicalize(script []Edit) {
	for i := 0; i < len(script); {
		if script[i].Op == Equal {
			i++
			continue
		}
		j := i
		dels := 0
		for j < len(script) && script[j].Op != Equal {
			if script[j].Op == Delete {
				dels++
			}
			j++
		}
		oldStart, newStart := script[i].Old, script[i].New
		for p := i; p < j; p++ {
			if n := p - i; n < dels {
				script[p] = Edit{Op: Delete, Old: oldStart + n, New: newStart}
			} else {
				script[p] = Edit{Op: Insert, Old: oldStart + dels, New: newStart + n - dels}
			}
		}
		i = j
	}
}
