import path from "node:path";
import { fileURLToPath } from "node:url";
import { ESLint, RuleTester } from "eslint";
import tseslint from "typescript-eslint";
import { describe, expect, it } from "vitest";
import { architecture } from "../../eslint.config.js";
import dependencyRule from "../../tools/eslint-plugin-clean-architecture/dependency-rule.js";

const projectRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");

// Wire ESLint's RuleTester into vitest.
RuleTester.describe = describe;
RuleTester.it = it;
RuleTester.itOnly = it.only;

const ruleTester = new RuleTester({
  languageOptions: { parser: tseslint.parser, ecmaVersion: 2022, sourceType: "module" },
});

const file = (relative: string) => path.join(projectRoot, "src", relative);
const options = [architecture];
const base = { options, filename: file("domain/x.ts") };

describe("clean-architecture/dependency-rule", () => {
  ruleTester.run("dependency-rule", dependencyRule, {
    valid: [
      // Same layer and inward imports.
      { ...base, code: `import { Title } from "./title.js";` },
      { ...base, filename: file("application/use-cases/x.ts"), code: `import { Todo } from "../../domain/index.js";` },
      { ...base, filename: file("adapters/controllers/x.ts"), code: `import type { TodoDto } from "../../application/index.js";` },
      { ...base, filename: file("frameworks/x.ts"), code: `import { Todo } from "../domain/index.js"; import { createServer } from "node:http";` },
      // Re-exports and literal dynamic imports from inner layers are fine.
      { ...base, filename: file("adapters/index.ts"), code: `export * from "../application/index.js";` },
      { ...base, filename: file("frameworks/x.ts"), code: `const m = await import("../adapters/index.js");` },
      // Computed dynamic imports can't be analysed and are left alone.
      { ...base, code: `const name = "x"; const m = import(name);` },
      // Files outside the source root (tests, tooling) are unconstrained.
      { ...base, filename: path.join(projectRoot, "test/x.test.ts"), code: `import { x } from "../src/frameworks/x.js";` },
      // A package allow-list permits the package and its subpaths only.
      {
        filename: file("domain/x.ts"),
        options: [{ sourceRoot: "src", layers: [{ name: "domain", allowExternal: ["zod"] }] }],
        code: `import { z } from "zod"; import { y } from "zod/v4";`,
      },
    ],
    invalid: [
      {
        ...base,
        code: `import { TodoHttpController } from "../adapters/index.js";`,
        errors: [{ messageId: "inwardOnly" }],
      },
      {
        ...base,
        filename: file("application/use-cases/x.ts"),
        code: `import type { HttpRequest } from "../../adapters/controllers/http.js";`,
        errors: [{ messageId: "inwardOnly" }],
      },
      {
        ...base,
        filename: file("adapters/gateways/x.ts"),
        code: `export { JsonFileRecordStore } from "../../frameworks/persistence/json-file-record-store.js";`,
        errors: [{ messageId: "inwardOnly" }],
      },
      {
        ...base,
        filename: file("application/x.ts"),
        code: `const container = await import("../frameworks/container.js");`,
        errors: [{ messageId: "inwardOnly" }],
      },
      {
        ...base,
        code: `import fs = require("../frameworks/system.js");`,
        errors: [{ messageId: "inwardOnly" }],
      },
      {
        ...base,
        code: `import { readFile } from "node:fs/promises";`,
        errors: [{ messageId: "noExternal", data: { from: "domain", specifier: "node:fs/promises" } }],
      },
      {
        ...base,
        filename: file("adapters/controllers/x.ts"),
        code: `import express from "express";`,
        errors: [{ messageId: "noExternal" }],
      },
      {
        filename: file("domain/x.ts"),
        options: [{ sourceRoot: "src", layers: [{ name: "domain", allowExternal: ["zod"] }] }],
        code: `import x from "zodiac";`,
        errors: [{ messageId: "noExternal" }],
      },
      {
        ...base,
        code: `import { helper } from "../../tools/helper.js";`,
        errors: [{ messageId: "escapesRoot" }],
      },
    ],
  });
});

describe("the real codebase", () => {
  const eslint = new ESLint({ cwd: projectRoot });

  it("has no lint errors, dependency-rule violations included", async () => {
    const results = await eslint.lintFiles(["src"]);
    const problems = results.flatMap((r) =>
      r.messages.map((m) => `${path.relative(projectRoot, r.filePath)}:${m.line} ${m.ruleId}: ${m.message}`),
    );
    expect(results.length).toBeGreaterThan(10);
    expect(problems).toEqual([]);
  });

  it("would reject a domain file that reaches for a framework", async () => {
    const [result] = await eslint.lintText(
      `import { createServer } from "node:http";\nimport { TodoHttpController } from "../adapters/index.js";\nexport const leak = [createServer, TodoHttpController];\n`,
      { filePath: file("domain/leaky.ts") },
    );
    expect(result!.messages.map((m) => m.ruleId)).toEqual([
      "clean-architecture/dependency-rule",
      "clean-architecture/dependency-rule",
    ]);
  });
});
