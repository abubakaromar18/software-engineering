// Command mdiff compares two files line by line with Myers' algorithm and
// prints a unified diff, or applies such a diff to a file.
//
//	mdiff [-U n] [-w] [-algorithm greedy|linear] [-stat] OLD NEW
//	mdiff apply [-max-offset n] [-o OUT] ORIGINAL PATCH
//
// Exit status follows diff(1): 0 when the files are identical (or a patch
// applied), 1 when they differ (or a hunk conflicted), 2 on any other error.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/abubakaromar18/software-engineering/projects/037-diff-tool-myers/internal/myers"
	"github.com/abubakaromar18/software-engineering/projects/037-diff-tool-myers/internal/unified"
)

const (
	exitSame    = 0
	exitDiffer  = 1
	exitTrouble = 2
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run is main without process globals, so tests can drive it directly.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "apply" {
		return runApply(args[1:], stdin, stdout, stderr)
	}
	return runDiff(args, stdin, stdout, stderr)
}

func runDiff(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("mdiff", flag.ContinueOnError)
	fs.SetOutput(stderr)
	context := fs.Int("U", 3, "lines of context around each change")
	ignoreWS := fs.Bool("w", false, "ignore all whitespace when comparing lines")
	algName := fs.String("algorithm", "greedy", "greedy (O(D²) memory) or linear (O(N+M) memory)")
	stat := fs.Bool("stat", false, "print only a summary of added/removed lines")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: mdiff [flags] OLD NEW   (use - for stdin)\n       mdiff apply [flags] ORIGINAL PATCH")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return exitTrouble
	}
	if fs.NArg() != 2 {
		fs.Usage()
		return exitTrouble
	}
	if *context < 0 {
		return fail(stderr, errors.New("-U must be >= 0"))
	}
	alg, err := myers.ParseAlgorithm(*algName)
	if err != nil {
		return fail(stderr, err)
	}

	oldName, newName := fs.Arg(0), fs.Arg(1)
	oldText, err := readInput(oldName, stdin)
	if err != nil {
		return fail(stderr, err)
	}
	newText, err := readInput(newName, stdin)
	if err != nil {
		return fail(stderr, err)
	}

	opt := unified.Options{Context: *context, IgnoreWhitespace: *ignoreWS, Algorithm: alg}
	fd := unified.FileDiff{
		OldName: oldName,
		NewName: newName,
		Hunks:   unified.Diff(unified.SplitLines(oldText), unified.SplitLines(newText), opt),
	}
	if *stat {
		added, removed := fd.Stats()
		fmt.Fprintf(stdout, "%s: %d insertion(s)(+), %d deletion(s)(-), %d hunk(s)\n", newName, added, removed, len(fd.Hunks))
	} else if err := unified.Write(stdout, fd); err != nil {
		return fail(stderr, err)
	}
	if len(fd.Hunks) == 0 {
		return exitSame
	}
	return exitDiffer
}

func runApply(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("mdiff apply", flag.ContinueOnError)
	fs.SetOutput(stderr)
	maxOffset := fs.Int("max-offset", 50, "how far a hunk may have moved from its stated line")
	outPath := fs.String("o", "", "write the result here instead of stdout")
	if err := fs.Parse(args); err != nil {
		return exitTrouble
	}
	if fs.NArg() != 2 {
		fmt.Fprintln(stderr, "usage: mdiff apply [-max-offset n] [-o OUT] ORIGINAL PATCH")
		return exitTrouble
	}
	original, err := readInput(fs.Arg(0), stdin)
	if err != nil {
		return fail(stderr, err)
	}
	patchText, err := readInput(fs.Arg(1), stdin)
	if err != nil {
		return fail(stderr, err)
	}
	fd, err := unified.Parse(patchText)
	if err != nil {
		return fail(stderr, err)
	}
	result, err := unified.Apply(unified.SplitLines(original), fd.Hunks, *maxOffset)
	var conflict *unified.ConflictError
	if errors.As(err, &conflict) {
		fmt.Fprintln(stderr, "mdiff:", err)
		return exitDiffer
	}
	if err != nil {
		return fail(stderr, err)
	}
	if *outPath != "" {
		if err := os.WriteFile(*outPath, []byte(unified.Join(result)), 0o644); err != nil {
			return fail(stderr, err)
		}
		return exitSame
	}
	if _, err := io.WriteString(stdout, unified.Join(result)); err != nil {
		return fail(stderr, err)
	}
	return exitSame
}

// readInput reads a file, or stdin when name is "-".
func readInput(name string, stdin io.Reader) (string, error) {
	var data []byte
	var err error
	if name == "-" {
		data, err = io.ReadAll(stdin)
	} else {
		data, err = os.ReadFile(name)
	}
	if err != nil {
		return "", fmt.Errorf("read %s: %w", name, err)
	}
	return string(data), nil
}

func fail(stderr io.Writer, err error) int {
	fmt.Fprintln(stderr, "mdiff:", err)
	return exitTrouble
}
