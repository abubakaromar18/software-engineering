import type { ESLint } from "eslint";
import dependencyRule from "./dependency-rule.js";

/** A local ESLint plugin; registered in eslint.config.ts as `clean-architecture`. */
const plugin: ESLint.Plugin = {
  meta: { name: "eslint-plugin-clean-architecture", version: "1.0.0" },
  rules: {
    "dependency-rule": dependencyRule,
  },
};

export default plugin;
export type { DependencyRuleOptions, LayerOption } from "./dependency-rule.js";
