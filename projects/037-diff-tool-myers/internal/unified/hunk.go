package unified

import (
	"github.com/abubakaromar18/software-engineering/projects/037-diff-tool-myers/internal/myers"
)

// LineKind is the one-character prefix of a hunk body line.
type LineKind byte

const (
	Context LineKind = ' '
	Removed LineKind = '-'
	Added   LineKind = '+'
)

// Line is one hunk body line. Text keeps its "\n" unless it is the last line
// of a file that does not end in a newline.
type Line struct {
	Kind LineKind
	Text string
}

// Hunk is a contiguous region of change plus surrounding context. OldStart and
// NewStart are 0-based indexes of the first line the hunk covers; for an
// empty side they are the index the change sits before.
type Hunk struct {
	OldStart, OldLines int
	NewStart, NewLines int
	Lines              []Line
}

// FileDiff is the unified diff of one pair of files.
type FileDiff struct {
	OldName, NewName string
	Hunks            []Hunk
}

// Stats counts added and removed lines across all hunks.
func (fd FileDiff) Stats() (added, removed int) {
	for _, h := range fd.Hunks {
		for _, l := range h.Lines {
			switch l.Kind {
			case Added:
				added++
			case Removed:
				removed++
			}
		}
	}
	return added, removed
}

// Options controls how lines are compared and how hunks are built.
type Options struct {
	// Context is the number of unchanged lines kept around each change.
	Context int
	// IgnoreWhitespace treats lines that differ only in whitespace as equal.
	IgnoreWhitespace bool
	// Algorithm selects the Myers variant.
	Algorithm myers.Algorithm
}

// DefaultOptions mirrors `diff -u`: three lines of context, exact comparison.
func DefaultOptions() Options {
	return Options{Context: 3, Algorithm: myers.Greedy}
}

// Diff computes the hunks turning oldLines into newLines.
func Diff(oldLines, newLines []string, opt Options) []Hunk {
	keyOf := func(s string) string { return s }
	if opt.IgnoreWhitespace {
		keyOf = ignoreWhitespace
	}
	a, b := intern(oldLines, newLines, keyOf)
	script := myers.Diff(a, b, opt.Algorithm)
	return buildHunks(script, oldLines, newLines, max(opt.Context, 0))
}

// intern maps every distinct comparison key to a small integer so the diff
// compares ints instead of strings: one hash per line up front, then O(1)
// comparisons in the hot loop.
func intern(oldLines, newLines []string, keyOf func(string) string) ([]int, []int) {
	ids := make(map[string]int, len(oldLines))
	conv := func(lines []string) []int {
		out := make([]int, len(lines))
		for i, l := range lines {
			k := keyOf(l)
			id, ok := ids[k]
			if !ok {
				id = len(ids)
				ids[k] = id
			}
			out[i] = id
		}
		return out
	}
	return conv(oldLines), conv(newLines)
}

// buildHunks groups an edit script into hunks. Changes separated by at most
// 2·ctx unchanged lines share a hunk, since their context would overlap;
// larger gaps start a new one.
func buildHunks(script []myers.Edit, oldLines, newLines []string, ctx int) []Hunk {
	var hunks []Hunk
	n := len(script)
	for i := 0; i < n; {
		for i < n && script[i].Op == myers.Equal {
			i++
		}
		if i == n {
			break
		}
		start := max(i-ctx, 0)
		end := i
		for {
			for end < n && script[end].Op != myers.Equal {
				end++
			}
			run := end
			for run < n && script[run].Op == myers.Equal {
				run++
			}
			if run == n || run-end > 2*ctx {
				break
			}
			end = run
		}
		stop := min(end+ctx, n)
		hunks = append(hunks, makeHunk(script[start:stop], oldLines, newLines))
		i = stop
	}
	return hunks
}

func makeHunk(seg []myers.Edit, oldLines, newLines []string) Hunk {
	h := Hunk{OldStart: seg[0].Old, NewStart: seg[0].New, Lines: make([]Line, 0, len(seg))}
	for _, e := range seg {
		switch e.Op {
		case myers.Equal:
			// Under -w the two sides may differ in whitespace; show the new text.
			h.Lines = append(h.Lines, Line{Kind: Context, Text: newLines[e.New]})
			h.OldLines++
			h.NewLines++
		case myers.Delete:
			h.Lines = append(h.Lines, Line{Kind: Removed, Text: oldLines[e.Old]})
			h.OldLines++
		case myers.Insert:
			h.Lines = append(h.Lines, Line{Kind: Added, Text: newLines[e.New]})
			h.NewLines++
		}
	}
	return h
}
