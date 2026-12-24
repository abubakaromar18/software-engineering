package archcheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var rules = Rules{
	ModulesDir: "modules",
	Allowed: map[string][]string{
		"a": {},
		"b": {"a"},
	},
	Forbidden: []string{"internal/app"},
}

func reasons(r Report) string {
	var out []string
	for _, v := range r.Violations {
		out = append(out, v.Reason)
	}
	return strings.Join(out, "\n")
}

func TestAnalyzeAcceptsAllowedPublicImports(t *testing.T) {
	rep := Analyze([]Import{
		{File: "modules/b/b.go", Module: "b", Path: "modules/a"},
		{File: "modules/b/b.go", Module: "b", Path: "modules/b/internal/x"},
		{File: "modules/b/b.go", Module: "b", Path: "internal/platform/eventbus"},
	}, rules)
	if len(rep.Violations) != 0 {
		t.Fatalf("unexpected violations:\n%s", reasons(rep))
	}
	if !rep.Graph["b"]["a"] {
		t.Fatal("graph should record b -> a")
	}
}

func TestAnalyzeFlagsEachKindOfViolation(t *testing.T) {
	cases := []struct {
		name string
		imp  []Import
		want string
	}{
		{"wrong direction", []Import{{"modules/a/a.go", "a", "modules/b"}}, "a -> b is not allowed"},
		{"private package", []Import{{"modules/b/b.go", "b", "modules/a/internal/x"}}, "reaches past the public API"},
		{"forbidden prefix", []Import{{"modules/a/a.go", "a", "internal/app"}}, "may not import internal/app"},
		{"undeclared module", []Import{{"modules/z/z.go", "z", "modules/a"}}, `"z" is not declared`},
		{"cycle", []Import{{"modules/a/a.go", "a", "modules/b"}, {"modules/b/b.go", "b", "modules/a"}}, "cycle: a -> b -> a"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := reasons(Analyze(tc.imp, rules))
			if !strings.Contains(got, tc.want) {
				t.Fatalf("violations:\n%s\nwant one containing %q", got, tc.want)
			}
		})
	}
}

func TestValidateRejectsCyclicOrUnknownRules(t *testing.T) {
	if err := rules.Validate(); err != nil {
		t.Fatalf("valid rules rejected: %v", err)
	}
	bad := Rules{ModulesDir: "modules", Allowed: map[string][]string{"a": {"b"}, "b": {"a", "ghost"}}}
	err := bad.Validate()
	if err == nil || !strings.Contains(err.Error(), "cycle") || !strings.Contains(err.Error(), "ghost") {
		t.Fatalf("err = %v", err)
	}
}

func TestCollectParsesImportsFromDisk(t *testing.T) {
	root := t.TempDir()
	write := func(rel, src string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/shop\n\ngo 1.22\n")
	write("modules/b/b.go", "package b\nimport (\n\t\"fmt\"\n\t\"example.com/shop/modules/a/internal/x\"\n)\n")

	gotRoot, mp, err := FindRoot(filepath.Join(root, "modules", "b"))
	if err != nil || gotRoot != root || mp != "example.com/shop" {
		t.Fatalf("FindRoot = %q, %q, %v", gotRoot, mp, err)
	}
	imps, err := Collect(root, mp, "modules")
	if err != nil {
		t.Fatal(err)
	}
	if len(imps) != 1 || imps[0] != (Import{File: "modules/b/b.go", Module: "b", Path: "modules/a/internal/x"}) {
		t.Fatalf("imports = %+v", imps)
	}
}

func TestMermaid(t *testing.T) {
	g := Graph{"solo": {}}
	g.add("b", "a")
	g.add("c", "b")
	want := "flowchart LR\n  b --> a\n  c --> b\n  solo\n"
	if got := g.Mermaid(); got != want {
		t.Fatalf("Mermaid() =\n%s\nwant\n%s", got, want)
	}
}
