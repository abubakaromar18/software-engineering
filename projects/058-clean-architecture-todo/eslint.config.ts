import { defineConfig } from "eslint/config";
import tseslint from "typescript-eslint";
import cleanArchitecture, { type DependencyRuleOptions } from "./tools/eslint-plugin-clean-architecture/index.js";

/**
 * The architecture, written down as configuration. Layers are listed from
 * the innermost outwards; see tools/eslint-plugin-clean-architecture.
 */
export const architecture: DependencyRuleOptions = {
  sourceRoot: "src",
  layers: [
    // Enterprise business rules: pure TypeScript, no I/O, no libraries.
    { name: "domain", allowExternal: false },
    // Application business rules (use cases + ports): still pure.
    { name: "application", allowExternal: false },
    // Interface adapters: controllers, presenters, gateways. Framework-free by choice.
    { name: "adapters", allowExternal: false },
    // Frameworks & drivers: node:http, node:fs, process.env, the composition root.
    { name: "frameworks", allowExternal: true },
  ],
};

export default defineConfig(
  { ignores: ["dist/**", "node_modules/**"] },
  tseslint.configs.recommended,
  {
    files: ["src/**/*.ts"],
    plugins: { "clean-architecture": cleanArchitecture },
    rules: {
      "clean-architecture/dependency-rule": ["error", architecture],
    },
  },
);
