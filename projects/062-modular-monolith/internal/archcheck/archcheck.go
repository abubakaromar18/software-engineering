// Package archcheck enforces module boundaries that the Go compiler cannot.
//
// Go's internal/ rule already stops module A importing B's private packages.
// What it cannot express is the *direction* of dependencies between modules'
// public packages, or that a module must not reach into the composition root.
// archcheck parses import declarations (no type-checking, no external tools)
// and compares them against a declared dependency allowlist.
package archcheck

import (
	"bufio"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Rules describe the intended architecture.
type Rules struct {
	// ModulesDir is the directory (relative to the Go module root) whose
	// immediate children are business modules, e.g. "modules".
	ModulesDir string
	// Allowed maps each module to the modules whose public package it may
	// import. Every module directory must appear as a key.
	Allowed map[string][]string
	// Forbidden lists package path prefixes (relative to the Go module root)
	// that no module may import, e.g. the composition root.
	Forbidden []string
}

// Import is one import declaration found inside a module.
type Import struct {
	File   string // path relative to the Go module root
	Module string // module that contains File
	Path   string // imported package path, relative to the Go module root
}

// Violation is a broken rule, with enough context to fix it.
type Violation struct {
	File   string
	Import string
	Reason string
}

func (v Violation) String() string {
	if v.File == "" {
		return v.Reason
	}
	return fmt.Sprintf("%s: imports %q: %s", v.File, v.Import, v.Reason)
}

// Report is the outcome of an analysis.
type Report struct {
	Graph      Graph
	Violations []Violation
}

// Graph is the observed module -> module dependency set.
type Graph map[string]map[string]bool

// Validate checks the rules themselves: no unknown targets, no cycles.
func (r Rules) Validate() error {
	var errs []error
	for from, tos := range r.Allowed {
		for _, to := range tos {
			if _, ok := r.Allowed[to]; !ok {
				errs = append(errs, fmt.Errorf("rule %s -> %s names an undeclared module", from, to))
			}
		}
	}
	g := Graph{}
	for from, tos := range r.Allowed {
		for _, to := range tos {
			g.add(from, to)
		}
	}
	if c := g.Cycle(); c != nil {
		errs = append(errs, fmt.Errorf("allowed dependencies contain a cycle: %s", strings.Join(c, " -> ")))
	}
	return errors.Join(errs...)
}

// Analyze evaluates imports against the rules. It is pure, so it is easy to test.
func Analyze(imports []Import, r Rules) Report {
	rep := Report{Graph: Graph{}}
	for m := range r.Allowed {
		rep.Graph[m] = map[string]bool{} // every declared module is a node, even if isolated
	}
	prefix := r.ModulesDir + "/"
	for _, imp := range imports {
		if _, declared := r.Allowed[imp.Module]; !declared {
			rep.Violations = append(rep.Violations, Violation{imp.File, imp.Path, fmt.Sprintf("module %q is not declared in the architecture rules", imp.Module)})
			continue
		}
		for _, f := range r.Forbidden {
			if imp.Path == f || strings.HasPrefix(imp.Path, f+"/") {
				rep.Violations = append(rep.Violations, Violation{imp.File, imp.Path, fmt.Sprintf("modules may not import %s", f)})
			}
		}
		if !strings.HasPrefix(imp.Path, prefix) {
			continue // platform or standard library code
		}
		rest := strings.TrimPrefix(imp.Path, prefix)
		target, sub, _ := strings.Cut(rest, "/")
		if target == imp.Module {
			continue // a module may use all of its own packages
		}
		rep.Graph.add(imp.Module, target)
		if sub != "" {
			rep.Violations = append(rep.Violations, Violation{imp.File, imp.Path, fmt.Sprintf("reaches past the public API of %q; import %s%s instead", target, prefix, target)})
		}
		if !contains(r.Allowed[imp.Module], target) {
			rep.Violations = append(rep.Violations, Violation{imp.File, imp.Path, fmt.Sprintf("dependency %s -> %s is not allowed", imp.Module, target)})
		}
	}
	if c := rep.Graph.Cycle(); c != nil {
		rep.Violations = append(rep.Violations, Violation{Reason: "module dependency cycle: " + strings.Join(c, " -> ")})
	}
	return rep
}

// Collect parses every .go file under root/modulesDir and returns the imports
// that point inside the Go module identified by modulePath.
func Collect(root, modulePath, modulesDir string) ([]Import, error) {
	base := filepath.Join(root, modulesDir)
	fset := token.NewFileSet()
	var out []Import
	err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		module, _, _ := strings.Cut(strings.TrimPrefix(rel, modulesDir+"/"), "/")

		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("archcheck: parse %s: %w", rel, err)
		}
		for _, spec := range f.Imports {
			p, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return fmt.Errorf("archcheck: %s: bad import %s", rel, spec.Path.Value)
			}
			if p != modulePath && !strings.HasPrefix(p, modulePath+"/") {
				continue
			}
			out = append(out, Import{File: rel, Module: module, Path: strings.TrimPrefix(strings.TrimPrefix(p, modulePath), "/")})
		}
		return nil
	})
	return out, err
}

// FindRoot walks up from dir to the directory containing go.mod and returns
// that directory and the declared module path.
func FindRoot(dir string) (root, modulePath string, err error) {
	dir, err = filepath.Abs(dir)
	if err != nil {
		return "", "", err
	}
	for {
		f, err := os.Open(filepath.Join(dir, "go.mod"))
		if err == nil {
			defer f.Close()
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				if mp, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "module "); ok {
					return dir, strings.Trim(strings.TrimSpace(mp), `"`), nil
				}
			}
			return "", "", fmt.Errorf("archcheck: no module directive in %s/go.mod", dir)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", "", errors.New("archcheck: go.mod not found")
		}
		dir = parent
	}
}

func (g Graph) add(from, to string) {
	if g[from] == nil {
		g[from] = map[string]bool{}
	}
	g[from][to] = true
}

func (g Graph) nodes() []string {
	set := map[string]bool{}
	for from, tos := range g {
		set[from] = true
		for to := range tos {
			set[to] = true
		}
	}
	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func (g Graph) edges(from string) []string {
	out := make([]string, 0, len(g[from]))
	for to := range g[from] {
		out = append(out, to)
	}
	sort.Strings(out)
	return out
}

// Cycle returns one dependency cycle (first node repeated at the end), or nil.
// Iteration is sorted so the result is deterministic.
func (g Graph) Cycle() []string {
	const (
		unvisited = iota
		visiting
		done
	)
	state := map[string]int{}
	var stack []string
	var found []string
	var visit func(n string) bool
	visit = func(n string) bool {
		state[n] = visiting
		stack = append(stack, n)
		for _, m := range g.edges(n) {
			switch state[m] {
			case visiting:
				i := indexOf(stack, m)
				found = append(append([]string(nil), stack[i:]...), m)
				return true
			case unvisited:
				if visit(m) {
					return true
				}
			}
		}
		stack = stack[:len(stack)-1]
		state[n] = done
		return false
	}
	for _, n := range g.nodes() {
		if state[n] == unvisited && visit(n) {
			return found
		}
	}
	return nil
}

// Mermaid renders the graph as a Mermaid flowchart.
func (g Graph) Mermaid() string {
	var b strings.Builder
	b.WriteString("flowchart LR\n")
	targets := map[string]bool{}
	for _, tos := range g {
		for to := range tos {
			targets[to] = true
		}
	}
	for _, from := range g.nodes() {
		if len(g[from]) == 0 && !targets[from] { // isolated node
			fmt.Fprintf(&b, "  %s\n", from)
		}
		for _, to := range g.edges(from) {
			fmt.Fprintf(&b, "  %s --> %s\n", from, to)
		}
	}
	return b.String()
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func indexOf(xs []string, x string) int {
	for i, v := range xs {
		if v == x {
			return i
		}
	}
	return -1
}
