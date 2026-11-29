// Package unified turns line-level edit scripts into unified diffs and back:
// it groups changes into hunks with context, formats them in the format used
// by GNU diff and git, parses that format, and applies parsed hunks.
package unified

import "strings"

// SplitLines splits s into lines that keep their trailing "\n". Keeping the
// terminator inside each line means "x" and "x\n" compare as different, which
// is exactly how a missing newline at end of file must be detected.
func SplitLines(s string) []string {
	if s == "" {
		return nil
	}
	lines := make([]string, 0, strings.Count(s, "\n")+1)
	for len(s) > 0 {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			lines = append(lines, s)
			break
		}
		lines = append(lines, s[:i+1])
		s = s[i+1:]
	}
	return lines
}

// ignoreWhitespace is the comparison key for -w: all spaces, tabs and line
// terminators removed, so re-indented or re-wrapped lines compare equal.
func ignoreWhitespace(line string) string {
	return strings.Join(strings.Fields(line), "")
}
