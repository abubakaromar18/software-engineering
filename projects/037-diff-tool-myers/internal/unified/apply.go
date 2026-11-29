package unified

import (
	"fmt"
	"strings"
)

// ConflictError reports a hunk whose old-side lines are not in the file.
type ConflictError struct {
	Hunk     int // 1-based
	OldStart int // 1-based line the hunk expected
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("hunk #%d does not apply (expected at line %d)", e.Hunk, e.OldStart)
}

// Apply patches original with hunks and returns the new lines.
//
// Like patch(1), a hunk whose context has moved is searched for up to
// maxOffset lines either side of its expected position (nearest match wins),
// and the offset found carries over to later hunks. Matching is exact; there
// is no "fuzz" that ignores context lines.
func Apply(original []string, hunks []Hunk, maxOffset int) ([]string, error) {
	out := make([]string, 0, len(original))
	cursor, drift := 0, 0
	for i, h := range hunks {
		want := oldSide(h)
		at, ok := locate(original, want, h.OldStart+drift, cursor, maxOffset)
		if !ok {
			return nil, &ConflictError{Hunk: i + 1, OldStart: h.OldStart + 1}
		}
		drift = at - h.OldStart
		out = append(out, original[cursor:at]...)
		for _, l := range h.Lines {
			if l.Kind != Removed {
				out = append(out, l.Text)
			}
		}
		cursor = at + len(want)
	}
	return append(out, original[cursor:]...), nil
}

func oldSide(h Hunk) []string {
	old := make([]string, 0, h.OldLines)
	for _, l := range h.Lines {
		if l.Kind != Added {
			old = append(old, l.Text)
		}
	}
	return old
}

// locate finds want in lines at expected, then expected±1, ±2 … ±maxOffset,
// never before floor (the end of the previous hunk).
func locate(lines, want []string, expected, floor, maxOffset int) (int, bool) {
	for off := 0; off <= maxOffset; off++ {
		for _, pos := range []int{expected - off, expected + off} {
			if pos >= floor && matchesAt(lines, want, pos) {
				return pos, true
			}
			if off == 0 {
				break
			}
		}
	}
	return 0, false
}

func matchesAt(lines, want []string, pos int) bool {
	if pos < 0 || pos+len(want) > len(lines) {
		return false
	}
	for i, w := range want {
		if lines[pos+i] != w {
			return false
		}
	}
	return true
}

// Join concatenates lines back into file contents.
func Join(lines []string) string { return strings.Join(lines, "") }
