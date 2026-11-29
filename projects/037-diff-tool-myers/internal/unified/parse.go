package unified

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// ParseError reports malformed unified-diff input with its 1-based line number.
type ParseError struct {
	Line int
	Msg  string
}

func (e *ParseError) Error() string { return fmt.Sprintf("patch line %d: %s", e.Line, e.Msg) }

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// Parse reads a single-file unified diff. Leading lines before "---" (such as
// a "diff --git" line or commit message) are ignored, and each hunk's body is
// checked against the line counts in its header.
func Parse(patch string) (FileDiff, error) {
	lines := SplitLines(patch)
	var fd FileDiff
	i := 0
	for i < len(lines) && !strings.HasPrefix(lines[i], "--- ") {
		i++
	}
	if i+1 >= len(lines) || !strings.HasPrefix(lines[i+1], "+++ ") {
		return fd, &ParseError{Line: i + 1, Msg: `expected "---" and "+++" file headers`}
	}
	fd.OldName = headerName(lines[i], "--- ")
	fd.NewName = headerName(lines[i+1], "+++ ")
	i += 2

	for i < len(lines) {
		h, next, err := parseHunk(lines, i)
		if err != nil {
			return fd, err
		}
		fd.Hunks = append(fd.Hunks, h)
		i = next
	}
	return fd, nil
}

// headerName strips the prefix, newline and any tab-separated timestamp.
func headerName(line, prefix string) string {
	name := strings.TrimSuffix(strings.TrimPrefix(line, prefix), "\n")
	if tab := strings.IndexByte(name, '\t'); tab >= 0 {
		name = name[:tab]
	}
	return name
}

func parseHunk(lines []string, i int) (Hunk, int, error) {
	m := hunkHeader.FindStringSubmatch(lines[i])
	if m == nil {
		return Hunk{}, 0, &ParseError{Line: i + 1, Msg: fmt.Sprintf("expected hunk header, got %q", strings.TrimSuffix(lines[i], "\n"))}
	}
	var h Hunk
	h.OldStart, h.OldLines = parseRange(m[1], m[2])
	h.NewStart, h.NewLines = parseRange(m[3], m[4])
	i++

	oldSeen, newSeen := 0, 0
	for i < len(lines) && (oldSeen < h.OldLines || newSeen < h.NewLines) {
		raw := lines[i]
		kind := LineKind(raw[0])
		text := raw[1:]
		if raw == "\n" { // some editors strip the space from blank context lines
			kind, text = Context, "\n"
		}
		switch kind {
		case Context:
			oldSeen++
			newSeen++
		case Removed:
			oldSeen++
		case Added:
			newSeen++
		default:
			return h, 0, &ParseError{Line: i + 1, Msg: fmt.Sprintf("unexpected line in hunk: %q", strings.TrimSuffix(raw, "\n"))}
		}
		h.Lines = append(h.Lines, Line{Kind: kind, Text: text})
		i++
		if i < len(lines) && strings.HasPrefix(lines[i], `\`) {
			last := &h.Lines[len(h.Lines)-1]
			last.Text = strings.TrimSuffix(last.Text, "\n")
			i++
		}
	}
	if oldSeen != h.OldLines || newSeen != h.NewLines {
		return h, 0, &ParseError{Line: i, Msg: fmt.Sprintf("hunk body has -%d/+%d lines, header says -%d/+%d", oldSeen, newSeen, h.OldLines, h.NewLines)}
	}
	return h, i, nil
}

// parseRange inverts rangeSpec. The regexp guarantees digits, so Atoi cannot
// fail on well-formed matches.
func parseRange(startStr, countStr string) (start0, count int) {
	start, _ := strconv.Atoi(startStr)
	count = 1
	if countStr != "" {
		count, _ = strconv.Atoi(countStr)
	}
	if count == 0 {
		return start, 0
	}
	return start - 1, count
}
