package app

import (
	"strings"
	"testing"

	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/internal/archcheck"
)

// TestModuleBoundaries is the fitness function that keeps the monolith
// modular: it fails the build if any import crosses a boundary the
// Architecture table does not allow.
func TestModuleBoundaries(t *testing.T) {
	if err := Architecture.Validate(); err != nil {
		t.Fatalf("architecture rules are inconsistent: %v", err)
	}
	root, modulePath, err := archcheck.FindRoot(".")
	if err != nil {
		t.Fatal(err)
	}
	imports, err := archcheck.Collect(root, modulePath, Architecture.ModulesDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(imports) == 0 {
		t.Fatal("no imports collected; is ModulesDir correct?")
	}
	rep := archcheck.Analyze(imports, Architecture)
	if len(rep.Violations) > 0 {
		var b strings.Builder
		for _, v := range rep.Violations {
			b.WriteString("\n  " + v.String())
		}
		t.Fatalf("module boundary violations:%s", b.String())
	}
}
