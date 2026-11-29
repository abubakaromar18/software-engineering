package unified

import (
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	"github.com/abubakaromar18/software-engineering/projects/037-diff-tool-myers/internal/myers"
)

func diffString(old, new string, opt Options) string {
	return String(FileDiff{OldName: "old", NewName: "new", Hunks: Diff(SplitLines(old), SplitLines(new), opt)})
}

func TestSplitLines(t *testing.T) {
	cases := map[string][]string{
		"":         nil,
		"a":        {"a"},
		"a\n":      {"a\n"},
		"a\nb":     {"a\n", "b"},
		"\n\n":     {"\n", "\n"},
		"a\r\nb\n": {"a\r\n", "b\n"},
	}
	for in, want := range cases {
		if got := SplitLines(in); !reflect.DeepEqual(got, want) {
			t.Errorf("SplitLines(%q) = %q, want %q", in, got, want)
		}
	}
}

// Golden outputs below were checked by hand against GNU diff -u conventions.
func TestFormatGolden(t *testing.T) {
	old := "a\nb\nc\nd\n"
	new := "a\nB\nc\nd\ne\n"
	cases := []struct {
		name string
		ctx  int
		want string
	}{
		{"one hunk", 3, "--- old\n+++ new\n@@ -1,4 +1,5 @@\n a\n-b\n+B\n c\n d\n+e\n"},
		{"zero context splits hunks", 0, "--- old\n+++ new\n@@ -2 +2 @@\n-b\n+B\n@@ -4,0 +5 @@\n+e\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			opt := DefaultOptions()
			opt.Context = c.ctx
			if got := diffString(old, new, opt); got != c.want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, c.want)
			}
		})
	}
}

func TestIdenticalProducesNothing(t *testing.T) {
	if got := diffString("same\n", "same\n", DefaultOptions()); got != "" {
		t.Fatalf("expected empty output, got %q", got)
	}
}

func TestEmptyFiles(t *testing.T) {
	if got, want := diffString("", "x\ny\n", DefaultOptions()), "--- old\n+++ new\n@@ -0,0 +1,2 @@\n+x\n+y\n"; got != want {
		t.Fatalf("add to empty:\n%s", got)
	}
	if got, want := diffString("x\n", "", DefaultOptions()), "--- old\n+++ new\n@@ -1 +0,0 @@\n-x\n"; got != want {
		t.Fatalf("delete all:\n%s", got)
	}
}

func TestNoNewlineAtEOF(t *testing.T) {
	got := diffString("a\nb", "a\nb\n", DefaultOptions())
	want := "--- old\n+++ new\n@@ -1,2 +1,2 @@\n a\n-b\n\\ No newline at end of file\n+b\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestHunkMerging(t *testing.T) {
	// Twenty numbered lines; change line 5 and line 5+gap.
	build := func(change ...int) string {
		var sb strings.Builder
		for i := 1; i <= 20; i++ {
			s := fmt.Sprint(i)
			for _, c := range change {
				if c == i {
					s = "X"
				}
			}
			sb.WriteString(s + "\n")
		}
		return sb.String()
	}
	for _, c := range []struct{ gap, hunks int }{{7, 1}, {8, 2}} {
		hunks := Diff(SplitLines(build()), SplitLines(build(5, 5+c.gap)), DefaultOptions())
		// A gap of 7 leaves 6 unchanged lines (= 2·context): still one hunk, as in GNU diff.
		if len(hunks) != c.hunks {
			t.Errorf("gap %d: %d hunks, want %d", c.gap, len(hunks), c.hunks)
		}
	}
}

func TestIgnoreWhitespace(t *testing.T) {
	old := "func f() {\n\treturn 1\n}\n"
	new := "func f() {\n    return  1\n}\n"
	if diffString(old, new, DefaultOptions()) == "" {
		t.Fatal("re-indented line should differ by default")
	}
	opt := DefaultOptions()
	opt.IgnoreWhitespace = true
	if got := diffString(old, new, opt); got != "" {
		t.Fatalf("-w should hide whitespace-only change, got:\n%s", got)
	}
}

func TestStats(t *testing.T) {
	fd := FileDiff{Hunks: Diff(SplitLines("a\nb\nc\n"), SplitLines("a\nx\ny\nc\n"), DefaultOptions())}
	if add, rem := fd.Stats(); add != 2 || rem != 1 {
		t.Fatalf("stats = +%d -%d, want +2 -1", add, rem)
	}
}

func randomFile(rng *rand.Rand) string {
	words := []string{"alpha", "beta", "gamma", "delta", "", "}", "return nil"}
	var sb strings.Builder
	n := rng.Intn(40)
	for i := 0; i < n; i++ {
		sb.WriteString(words[rng.Intn(len(words))])
		if i < n-1 || rng.Intn(4) != 0 { // sometimes no trailing newline
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

// TestRoundTrip is the central property: for random file pairs, formatting
// the diff, parsing it back and applying it to the old file yields the new
// file exactly — for every algorithm and context size.
func TestRoundTrip(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for i := 0; i < 1500; i++ {
		old, new := randomFile(rng), randomFile(rng)
		for _, alg := range []myers.Algorithm{myers.Greedy, myers.LinearSpace} {
			opt := Options{Context: rng.Intn(4), Algorithm: alg}
			text := diffString(old, new, opt)
			fd, err := Parse(text)
			if text == "" {
				if old != new {
					t.Fatalf("empty diff for different files %q %q", old, new)
				}
				continue
			}
			if err != nil {
				t.Fatalf("parse: %v\n%s", err, text)
			}
			got, err := Apply(SplitLines(old), fd.Hunks, 0)
			if err != nil {
				t.Fatalf("apply: %v\n%s", err, text)
			}
			if Join(got) != new {
				t.Fatalf("round trip mismatch\nold %q\nnew %q\ngot %q\n%s", old, new, Join(got), text)
			}
		}
	}
}

func TestParseGitStyleHeader(t *testing.T) {
	patch := "diff --git a/f b/f\nindex 1..2 100644\n--- a/f\t2026-11-29 12:00:00\n+++ b/f\n@@ -1 +1 @@\n-x\n+y\n"
	fd, err := Parse(patch)
	if err != nil {
		t.Fatal(err)
	}
	if fd.OldName != "a/f" || fd.NewName != "b/f" || len(fd.Hunks) != 1 {
		t.Fatalf("unexpected parse: %+v", fd)
	}
}

func TestParseErrors(t *testing.T) {
	cases := map[string]string{
		"no headers":      "@@ -1 +1 @@\n-x\n+y\n",
		"bad hunk header": "--- a\n+++ b\n@@ nonsense @@\n",
		"short body":      "--- a\n+++ b\n@@ -1,2 +1,2 @@\n x\n",
		"bad line prefix": "--- a\n+++ b\n@@ -1 +1 @@\n*x\n",
	}
	for name, patch := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(patch)
			var pe *ParseError
			if !errors.As(err, &pe) {
				t.Fatalf("want *ParseError, got %v", err)
			}
		})
	}
}

func TestApplyWithOffset(t *testing.T) {
	old := "a\nb\nc\nd\ne\n"
	new := "a\nb\nC\nd\ne\n"
	fd, err := Parse(diffString(old, new, Options{Context: 1}))
	if err != nil {
		t.Fatal(err)
	}
	// The target file gained two lines at the top since the diff was made.
	shifted := SplitLines("new1\nnew2\n" + old)
	if _, err := Apply(shifted, fd.Hunks, 0); err == nil {
		t.Fatal("strict apply should fail on shifted file")
	}
	got, err := Apply(shifted, fd.Hunks, 5)
	if err != nil {
		t.Fatal(err)
	}
	if want := "new1\nnew2\n" + new; Join(got) != want {
		t.Fatalf("got %q, want %q", Join(got), want)
	}
}

func TestApplyConflict(t *testing.T) {
	fd, err := Parse(diffString("a\nb\nc\n", "a\nB\nc\n", DefaultOptions()))
	if err != nil {
		t.Fatal(err)
	}
	_, err = Apply(SplitLines("a\nchanged\nc\n"), fd.Hunks, 10)
	var ce *ConflictError
	if !errors.As(err, &ce) || ce.Hunk != 1 {
		t.Fatalf("want conflict on hunk 1, got %v", err)
	}
}
