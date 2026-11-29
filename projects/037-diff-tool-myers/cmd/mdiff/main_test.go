package main

import (
	"bytes"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runCLI(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(args, strings.NewReader(stdin), &out, &errOut)
	return code, out.String(), errOut.String()
}

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

const (
	oldFile = "../../testdata/config.old.yaml"
	newFile = "../../testdata/config.new.yaml"
)

func TestDiffMatchesGolden(t *testing.T) {
	golden, err := os.ReadFile("../../testdata/config.diff")
	if err != nil {
		t.Fatal(err)
	}
	for _, alg := range []string{"greedy", "linear"} {
		code, out, _ := runCLI(t, "", "-algorithm", alg, oldFile, newFile)
		if code != exitDiffer {
			t.Fatalf("%s: exit %d, want %d", alg, code, exitDiffer)
		}
		// File headers carry the paths as given; compare from the first hunk.
		if want := "--- " + oldFile + "\n+++ " + newFile + "\n"; !strings.HasPrefix(out, want) {
			t.Fatalf("%s: headers %q, want %q", alg, out[:min(len(out), 80)], want)
		}
		if body, want := hunksOnly(out), hunksOnly(string(golden)); body != want {
			t.Fatalf("%s output differs from golden:\n%s", alg, body)
		}
	}
}

func hunksOnly(diff string) string {
	if i := strings.Index(diff, "@@"); i >= 0 {
		return diff[i:]
	}
	return ""
}

func TestIdenticalExitsZero(t *testing.T) {
	code, out, _ := runCLI(t, "", oldFile, oldFile)
	if code != exitSame || out != "" {
		t.Fatalf("exit %d, output %q", code, out)
	}
}

func TestStdinAndStat(t *testing.T) {
	dir := t.TempDir()
	b := writeFile(t, dir, "b", "one\nTWO\nthree\nfour\n")
	code, out, _ := runCLI(t, "one\ntwo\nthree\n", "-stat", "-", b)
	if code != exitDiffer {
		t.Fatalf("exit %d", code)
	}
	if want := "2 insertion(s)(+), 1 deletion(s)(-), 1 hunk(s)"; !strings.Contains(out, want) {
		t.Fatalf("stat output %q missing %q", out, want)
	}
}

func TestUsageErrors(t *testing.T) {
	cases := [][]string{
		{},
		{"only-one"},
		{"-U", "-1", oldFile, newFile},
		{"-algorithm", "patience", oldFile, newFile},
		{"missing-file", newFile},
		{"apply", oldFile},
	}
	for _, args := range cases {
		if code, _, _ := runCLI(t, "", args...); code != exitTrouble {
			t.Errorf("%q: exit %d, want %d", args, code, exitTrouble)
		}
	}
}

func TestApplySubcommand(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "result.yaml")
	code, _, stderr := runCLI(t, "", "apply", "-o", out, oldFile, "../../testdata/config.diff")
	if code != exitSame {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	got, _ := os.ReadFile(out)
	want, _ := os.ReadFile(newFile)
	if !bytes.Equal(got, want) {
		t.Fatalf("applied result differs:\n%s", got)
	}

	// Applying to a file that no longer matches reports a conflict.
	stale := writeFile(t, dir, "stale.yaml", "service: other\n")
	if code, _, _ := runCLI(t, "", "apply", stale, "../../testdata/config.diff"); code != exitDiffer {
		t.Fatalf("conflict exit %d, want %d", code, exitDiffer)
	}
}

// TestInteropWithGNUTools checks that our output is a real unified diff: GNU
// patch must apply it, and (because GNU diff output is a different but
// equally valid patch) our own apply must accept what GNU diff produces.
// Skipped when the tools are not installed.
func TestInteropWithGNUTools(t *testing.T) {
	patchBin, err1 := exec.LookPath("patch")
	diffBin, err2 := exec.LookPath("diff")
	if err1 != nil || err2 != nil {
		t.Skip("GNU diff/patch not installed")
	}
	rng := rand.New(rand.NewSource(99))
	words := []string{"if err != nil {", "return err", "}", "", "x := 1", "log.Print(x)"}
	gen := func() string {
		var sb strings.Builder
		for i := rng.Intn(30); i > 0; i-- {
			sb.WriteString(words[rng.Intn(len(words))] + "\n")
		}
		return sb.String()
	}
	for i := 0; i < 40; i++ {
		dir := t.TempDir()
		oldText, newText := gen(), gen()
		a := writeFile(t, dir, "a.txt", oldText)
		b := writeFile(t, dir, "b.txt", newText)

		_, ours, _ := runCLI(t, "", "-algorithm", []string{"greedy", "linear"}[i%2], a, b)
		if ours != "" {
			p := writeFile(t, dir, "ours.diff", ours)
			cmd := exec.Command(patchBin, "-s", "-o", filepath.Join(dir, "patched.txt"), a, p)
			if msg, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("GNU patch rejected our diff: %v %s\n%s", err, msg, ours)
			}
			if got, _ := os.ReadFile(filepath.Join(dir, "patched.txt")); string(got) != newText {
				t.Fatalf("GNU patch produced %q, want %q", got, newText)
			}
		}

		gnu, _ := exec.Command(diffBin, "-u", a, b).Output() // exit 1 means "differ"
		if len(gnu) == 0 {
			continue
		}
		g := writeFile(t, dir, "gnu.diff", string(gnu))
		code, got, stderr := runCLI(t, "", "apply", a, g)
		if code != exitSame || got != newText {
			t.Fatalf("our apply of GNU diff: exit %d %s\n%s", code, stderr, gnu)
		}
	}
}
