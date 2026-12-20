import path from "node:path";
import type { Rule } from "eslint";

/**
 * ESLint rule: the Clean Architecture dependency rule.
 *
 * "Source code dependencies can only point inwards." Layers are listed from
 * the innermost (index 0) outwards, and each one is the top-level directory
 * of that name under `sourceRoot`. A file may import from its own layer or
 * any layer inside it, never from one further out.
 *
 * Each layer also declares which third-party/built-in modules it may use, so
 * "the domain imports node:fs" is caught as well as "the domain imports a
 * controller". Type-only imports count: a type is still a compile-time
 * dependency, and an inner layer that names an outer type cannot be reused
 * without it.
 */

export interface LayerOption {
  readonly name: string;
  /** true: any package; false: none; list: only these packages (and their subpaths). */
  readonly allowExternal: boolean | readonly string[];
}

export interface DependencyRuleOptions {
  readonly sourceRoot: string;
  readonly layers: readonly LayerOption[];
}

type MessageId = "inwardOnly" | "noExternal" | "escapesRoot";

const rule: Rule.RuleModule = {
  meta: {
    type: "problem",
    docs: {
      description: "Enforce that source code dependencies only point inward across architecture layers",
    },
    schema: [
      {
        type: "object",
        properties: {
          sourceRoot: { type: "string" },
          layers: {
            type: "array",
            minItems: 1,
            items: {
              type: "object",
              properties: {
                name: { type: "string" },
                allowExternal: {
                  oneOf: [{ type: "boolean" }, { type: "array", items: { type: "string" } }],
                },
              },
              required: ["name", "allowExternal"],
              additionalProperties: false,
            },
          },
        },
        required: ["sourceRoot", "layers"],
        additionalProperties: false,
      },
    ],
    messages: {
      inwardOnly:
        "Layer '{{from}}' must not depend on outer layer '{{to}}' (import of '{{specifier}}'). Dependencies point inward: {{order}}.",
      noExternal: "Layer '{{from}}' must not import external module '{{specifier}}'.",
      escapesRoot: "Import '{{specifier}}' reaches outside the source root '{{root}}'.",
    } satisfies Record<MessageId, string>,
  },

  create(context) {
    const options = context.options[0] as DependencyRuleOptions;
    const root = path.resolve(context.cwd, options.sourceRoot);
    const rank = new Map(options.layers.map((layer, index) => [layer.name, index]));

    const fromLayer = layerOf(root, context.filename);
    if (fromLayer === null || !rank.has(fromLayer)) {
      // Files outside any layer (tests, tooling) are not constrained.
      return {};
    }
    const fromRank = rank.get(fromLayer)!;
    const allowExternal = options.layers[fromRank]!.allowExternal;
    const order = options.layers.map((l) => l.name).join(" <- ");

    function check(node: Rule.Node, specifier: unknown): void {
      if (typeof specifier !== "string") {
        return; // Dynamic import with a computed path: nothing to analyse statically.
      }

      if (!isPathSpecifier(specifier)) {
        if (!externalAllowed(allowExternal, specifier)) {
          context.report({ node, messageId: "noExternal", data: { from: fromLayer!, specifier } });
        }
        return;
      }

      const target = path.resolve(path.dirname(context.filename), specifier);
      const relative = path.relative(root, target);
      if (relative.startsWith("..") || path.isAbsolute(relative)) {
        context.report({ node, messageId: "escapesRoot", data: { specifier, root: options.sourceRoot } });
        return;
      }

      const toLayer = relative.split(path.sep)[0]!;
      const toRank = rank.get(toLayer);
      if (toRank !== undefined && toRank > fromRank) {
        context.report({ node, messageId: "inwardOnly", data: { from: fromLayer!, to: toLayer, specifier, order } });
      }
    }

    return {
      ImportDeclaration: (node) => check(node, node.source.value),
      ExportNamedDeclaration: (node) => node.source && check(node, node.source.value),
      ExportAllDeclaration: (node) => check(node, node.source.value),
      ImportExpression: (node) => node.source.type === "Literal" && check(node, node.source.value),
      // TypeScript's `import x = require("...")`; not part of the ESTree core types.
      TSExternalModuleReference: (node: Rule.Node) => {
        const expression = (node as unknown as { expression: { type: string; value?: unknown } }).expression;
        if (expression.type === "Literal") {
          check(node, expression.value);
        }
      },
    } as Rule.RuleListener;
  },
};

export default rule;

/** The layer a file belongs to: the first directory below the source root. */
function layerOf(root: string, filename: string): string | null {
  const relative = path.relative(root, filename);
  if (relative.startsWith("..") || path.isAbsolute(relative)) {
    return null;
  }
  const parts = relative.split(path.sep);
  return parts.length > 1 ? parts[0]! : null;
}

function isPathSpecifier(specifier: string): boolean {
  return specifier.startsWith(".") || specifier.startsWith("/");
}

function externalAllowed(allow: boolean | readonly string[], specifier: string): boolean {
  if (typeof allow === "boolean") {
    return allow;
  }
  return allow.some((pkg) => specifier === pkg || specifier.startsWith(`${pkg}/`));
}
