// Command archlint checks module boundaries outside of `go test`, e.g. as a
// pre-commit hook, and can print the dependency graph as Mermaid.
//
//	go run ./cmd/archlint            # exit 1 on violations
//	go run ./cmd/archlint -mermaid   # also print the observed graph
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/internal/app"
	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/internal/archcheck"
)

func main() {
	mermaid := flag.Bool("mermaid", false, "print the module dependency graph as Mermaid")
	dir := flag.String("dir", ".", "any directory inside the Go module")
	flag.Parse()

	if err := run(*dir, *mermaid); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(dir string, mermaid bool) error {
	rules := app.Architecture
	if err := rules.Validate(); err != nil {
		return err
	}
	root, modulePath, err := archcheck.FindRoot(dir)
	if err != nil {
		return err
	}
	imports, err := archcheck.Collect(root, modulePath, rules.ModulesDir)
	if err != nil {
		return err
	}
	rep := archcheck.Analyze(imports, rules)
	if mermaid {
		fmt.Print(rep.Graph.Mermaid())
	}
	for _, v := range rep.Violations {
		fmt.Fprintln(os.Stderr, "violation:", v)
	}
	if n := len(rep.Violations); n > 0 {
		return fmt.Errorf("archlint: %d violation(s)", n)
	}
	fmt.Fprintf(os.Stderr, "archlint: %d imports checked, boundaries OK\n", len(imports))
	return nil
}
