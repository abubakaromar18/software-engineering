package unified

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

const noNewlineMarker = `\ No newline at end of file`

// Write renders fd in unified format. Nothing is written when there are no
// hunks, matching diff's silence for identical files.
func Write(w io.Writer, fd FileDiff) error {
	if len(fd.Hunks) == 0 {
		return nil
	}
	bw := bufio.NewWriter(w)
	fmt.Fprintf(bw, "--- %s\n+++ %s\n", fd.OldName, fd.NewName)
	for _, h := range fd.Hunks {
		fmt.Fprintf(bw, "@@ -%s +%s @@\n", rangeSpec(h.OldStart, h.OldLines), rangeSpec(h.NewStart, h.NewLines))
		for _, l := range h.Lines {
			bw.WriteByte(byte(l.Kind))
			bw.WriteString(l.Text)
			if !strings.HasSuffix(l.Text, "\n") {
				bw.WriteString("\n" + noNewlineMarker + "\n")
			}
		}
	}
	return bw.Flush()
}

// String renders fd to a string.
func String(fd FileDiff) string {
	var sb strings.Builder
	_ = Write(&sb, fd) // strings.Builder never fails
	return sb.String()
}

// rangeSpec formats one side of a hunk header the way GNU diff does: a
// 1-based start line, ",count" unless the count is 1, and for an empty range
// the number of the line *before* the change.
func rangeSpec(start0, count int) string {
	switch count {
	case 0:
		return fmt.Sprintf("%d,0", start0)
	case 1:
		return fmt.Sprintf("%d", start0+1)
	default:
		return fmt.Sprintf("%d,%d", start0+1, count)
	}
}
