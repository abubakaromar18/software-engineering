package app

import "github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/internal/archcheck"

// Architecture is the single source of truth for which module may depend on
// which. Changing a boundary means changing this table in a reviewed diff;
// the architecture test fails for any import that disagrees with it.
var Architecture = archcheck.Rules{
	ModulesDir: "modules",
	Allowed: map[string][]string{
		"catalog":       {},
		"inventory":     {},
		"ordering":      {"catalog", "inventory"},
		"notifications": {"ordering"},
	},
	// Modules are wired by the composition root, never the other way round,
	// and must not depend on the architecture tooling itself.
	Forbidden: []string{"internal/app", "internal/config", "internal/archcheck", "cmd"},
}
