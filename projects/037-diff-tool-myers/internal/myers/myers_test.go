package myers

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

var algorithms = []Algorithm{Greedy, LinearSpace}

// verify checks that script is a well-formed edit script turning a into b:
// cursors advance exactly as the ops say and Equal steps really match.
func verify[T comparable](t *testing.T, a, b []T, script []Edit) {
	t.Helper()
	oldPos, newPos := 0, 0
	for i, e := range script {
		if e.Old != oldPos || e.New != newPos {
			t.Fatalf("step %d %+v: cursors should be (%d,%d)", i, e, oldPos, newPos)
		}
		switch e.Op {
		case Equal:
			if oldPos >= len(a) || newPos >= len(b) || a[oldPos] != b[newPos] {
				t.Fatalf("step %d %+v: not a match", i, e)
			}
			oldPos++
			newPos++
		case Delete:
			oldPos++
		case Insert:
			newPos++
		}
	}
	if oldPos != len(a) || newPos != len(b) {
		t.Fatalf("script ends at (%d,%d), want (%d,%d)", oldPos, newPos, len(a), len(b))
	}
}

// lcsDistance is the textbook O(NM) dynamic programme: the minimal number of
// insertions plus deletions is N + M - 2·LCS. It is the oracle Myers must match.
func lcsDistance[T comparable](a, b []T) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for i := 1; i <= len(a); i++ {
		for j := 1; j <= len(b); j++ {
			if a[i-1] == b[j-1] {
				cur[j] = prev[j-1] + 1
			} else {
				cur[j] = max(prev[j], cur[j-1])
			}
		}
		prev, cur = cur, prev
	}
	return len(a) + len(b) - 2*prev[len(b)]
}

func chars(s string) []string { return strings.Split(s, "") }

func render(script []Edit, a, b []string) string {
	var sb strings.Builder
	for _, e := range script {
		switch e.Op {
		case Equal:
			sb.WriteString(" " + a[e.Old])
		case Delete:
			sb.WriteString("-" + a[e.Old])
		case Insert:
			sb.WriteString("+" + b[e.New])
		}
	}
	return sb.String()
}

func TestKnownDistances(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"", "", 0},
		{"abc", "abc", 0},
		{"", "abc", 3},
		{"abc", "", 3},
		{"a", "b", 2},
		{"ABCABBA", "CBABAC", 5}, // the worked example in Myers' paper
		{"kitten", "sitting", 5},
		{"abcdef", "azced", 5},
		{"xabcx", "yabcy", 4},
		{"aaaa", "aa", 2},
		{"abab", "baba", 2},
	}
	for _, alg := range algorithms {
		for _, c := range cases {
			t.Run(fmt.Sprintf("%v/%s->%s", alg, c.a, c.b), func(t *testing.T) {
				a, b := chars(c.a), chars(c.b)
				if c.a == "" {
					a = nil
				}
				if c.b == "" {
					b = nil
				}
				s := Diff(a, b, alg)
				verify(t, a, b, s)
				if got := Distance(s); got != c.want {
					t.Fatalf("distance = %d, want %d (%s)", got, c.want, render(s, a, b))
				}
			})
		}
	}
}

func TestPaperExampleScript(t *testing.T) {
	a, b := chars("ABCABBA"), chars("CBABAC")
	got := render(Diff(a, b, Greedy), a, b)
	// Deletions precede insertions inside each change block.
	want := "-A-B C+B A B-B A+C"
	if got != want {
		t.Fatalf("script = %q, want %q", got, want)
	}
}

func TestDeletionsBeforeInsertions(t *testing.T) {
	for _, alg := range algorithms {
		a, b := chars("abcd"), chars("wxyz")
		got := render(Diff(a, b, alg), a, b)
		if want := "-a-b-c-d+w+x+y+z"; got != want {
			t.Fatalf("%v: %q, want %q", alg, got, want)
		}
	}
}

// TestExhaustiveBinaryStrings checks every pair of strings over {a,b} up to
// length 6 against the LCS oracle: 16,129 pairs per algorithm, which covers
// every edge-of-grid situation small enough to reason about by hand.
func TestExhaustiveBinaryStrings(t *testing.T) {
	var all [][]byte
	for n := 0; n <= 6; n++ {
		for mask := 0; mask < 1<<n; mask++ {
			s := make([]byte, n)
			for i := range s {
				s[i] = 'a' + byte(mask>>i&1)
			}
			all = append(all, s)
		}
	}
	for _, alg := range algorithms {
		for _, a := range all {
			for _, b := range all {
				s := Diff(a, b, alg)
				verify(t, a, b, s)
				if got, want := Distance(s), lcsDistance(a, b); got != want {
					t.Fatalf("%v %q->%q: distance %d, want %d", alg, a, b, got, want)
				}
			}
		}
	}
}

func TestRandomAgainstLCS(t *testing.T) {
	rng := rand.New(rand.NewSource(37))
	gen := func() []int {
		s := make([]int, rng.Intn(60))
		alphabet := 2 + rng.Intn(6)
		for i := range s {
			s[i] = rng.Intn(alphabet)
		}
		return s
	}
	for i := 0; i < 2000; i++ {
		a, b := gen(), gen()
		want := lcsDistance(a, b)
		for _, alg := range algorithms {
			s := Diff(a, b, alg)
			verify(t, a, b, s)
			if got := Distance(s); got != want {
				t.Fatalf("%v %v->%v: distance %d, want %d", alg, a, b, got, want)
			}
		}
	}
}

func TestParseAlgorithm(t *testing.T) {
	for _, alg := range algorithms {
		got, err := ParseAlgorithm(alg.String())
		if err != nil || got != alg {
			t.Fatalf("ParseAlgorithm(%q) = %v, %v", alg.String(), got, err)
		}
	}
	if _, err := ParseAlgorithm("patience"); err == nil {
		t.Fatal("expected error for unknown algorithm")
	}
}

func FuzzDiff(f *testing.F) {
	f.Add([]byte("ABCABBA"), []byte("CBABAC"))
	f.Add([]byte(""), []byte("x"))
	f.Add([]byte("the quick brown fox"), []byte("the quack brown box"))
	f.Fuzz(func(t *testing.T, a, b []byte) {
		if len(a) > 200 || len(b) > 200 {
			t.Skip("keep the O(NM) oracle cheap")
		}
		want := lcsDistance(a, b)
		for _, alg := range algorithms {
			s := Diff(a, b, alg)
			verify(t, a, b, s)
			if got := Distance(s); got != want {
				t.Fatalf("%v: distance %d, want %d", alg, got, want)
			}
		}
	})
}

func benchInput(n int, changeEvery int) ([]int, []int) {
	rng := rand.New(rand.NewSource(1))
	a := make([]int, n)
	for i := range a {
		a[i] = rng.Int()
	}
	b := append([]int(nil), a...)
	for i := 0; i < n; i += changeEvery {
		b[i] = rng.Int()
	}
	return a, b
}

func BenchmarkDiff(b *testing.B) {
	for _, size := range []int{1_000, 10_000} {
		x, y := benchInput(size, 50)
		for _, alg := range algorithms {
			b.Run(fmt.Sprintf("%v/n=%d", alg, size), func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					Diff(x, y, alg)
				}
			})
		}
	}
}
