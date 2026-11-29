// Package myers implements Eugene W. Myers' O(ND) difference algorithm
// ("An O(ND) Difference Algorithm and Its Variations", Algorithmica 1986).
//
// Two variants are provided behind one entry point, Diff:
//
//   - Greedy: the forward greedy search with a trace of every round, which is
//     simple and fast but keeps O(D²) memory for backtracking.
//   - LinearSpace: the divide-and-conquer "middle snake" refinement, which
//     needs only O(N+M) memory at the cost of re-scanning sub-problems.
//
// Both return a minimal edit script: no other script turning a into b uses
// fewer insertions plus deletions. The package is generic over any
// comparable element type, so callers diff lines, tokens or runes the same way.
package myers

import "fmt"

// Op is the kind of one edit-script step.
type Op uint8

const (
	// Equal keeps an element that appears in both sequences.
	Equal Op = iota
	// Delete removes an element of the old sequence.
	Delete
	// Insert adds an element of the new sequence.
	Insert
)

func (o Op) String() string {
	switch o {
	case Equal:
		return "Equal"
	case Delete:
		return "Delete"
	case Insert:
		return "Insert"
	default:
		return fmt.Sprintf("Op(%d)", uint8(o))
	}
}

// Edit is one step of an edit script.
//
// Old and New are cursors into the old and new sequences: they always equal
// the number of elements of each sequence consumed before this step. So for
// Equal and Delete, Old indexes the affected old element; for Equal and
// Insert, New indexes the affected new element; and for the other side the
// cursor marks where the change sits.
type Edit struct {
	Op  Op
	Old int
	New int
}

// Distance returns the number of insertions plus deletions in script.
func Distance(script []Edit) int {
	d := 0
	for _, e := range script {
		if e.Op != Equal {
			d++
		}
	}
	return d
}

// Algorithm selects the search strategy used by Diff.
type Algorithm int

const (
	// Greedy is the classic forward search with an O(D²) trace.
	Greedy Algorithm = iota
	// LinearSpace is the divide-and-conquer middle-snake variant.
	LinearSpace
)

func (a Algorithm) String() string {
	switch a {
	case Greedy:
		return "greedy"
	case LinearSpace:
		return "linear"
	default:
		return fmt.Sprintf("Algorithm(%d)", int(a))
	}
}

// ParseAlgorithm maps a user-facing name ("greedy" or "linear") to an Algorithm.
func ParseAlgorithm(name string) (Algorithm, error) {
	switch name {
	case "greedy":
		return Greedy, nil
	case "linear":
		return LinearSpace, nil
	default:
		return 0, fmt.Errorf("unknown algorithm %q (want greedy or linear)", name)
	}
}
