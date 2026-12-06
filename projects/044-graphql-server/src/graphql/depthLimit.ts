import {
  GraphQLError,
  Kind,
  type ASTVisitor,
  type FragmentDefinitionNode,
  type SelectionSetNode,
  type ValidationContext,
  type ValidationRule,
} from "graphql";

/**
 * Validation rule that rejects operations nested deeper than `maxDepth`.
 *
 * The schema is cyclic (artist → albums → artist → ...), so without a limit
 * one small query can ask for exponential amounts of work. Rejecting it during
 * validation means no resolver runs at all. Fragments are followed (with
 * cycle protection) so they can't be used to hide depth.
 *
 * Depth counts object-field levels: `{ artists { name } }` has depth 2.
 * Introspection fields (`__schema`, `__type`) are exempt so tooling works.
 */
export function depthLimit(maxDepth: number): ValidationRule {
  return (context: ValidationContext): ASTVisitor => {
    const fragments = new Map<string, FragmentDefinitionNode>();
    for (const definition of context.getDocument().definitions) {
      if (definition.kind === Kind.FRAGMENT_DEFINITION) {
        fragments.set(definition.name.value, definition);
      }
    }

    return {
      OperationDefinition(operation) {
        const depth = measureDepth(operation.selectionSet, fragments, new Set());
        if (depth > maxDepth) {
          const name = operation.name ? `'${operation.name.value}'` : "Anonymous operation";
          context.reportError(
            new GraphQLError(`${name} has depth ${depth}, which exceeds the maximum of ${maxDepth}`, {
              nodes: operation,
              // Apollo sets `code: GRAPHQL_VALIDATION_FAILED` on validation errors;
              // the numbers tell the client how far over the limit it was.
              extensions: { depth, maxDepth },
            }),
          );
        }
      },
    };
  };
}

export function measureDepth(
  selectionSet: SelectionSetNode,
  fragments: ReadonlyMap<string, FragmentDefinitionNode>,
  visiting: ReadonlySet<string>,
): number {
  let deepest = 0;
  for (const selection of selectionSet.selections) {
    switch (selection.kind) {
      case Kind.FIELD: {
        if (selection.name.value.startsWith("__")) break;
        const childDepth = selection.selectionSet
          ? measureDepth(selection.selectionSet, fragments, visiting)
          : 0;
        deepest = Math.max(deepest, 1 + childDepth);
        break;
      }
      case Kind.INLINE_FRAGMENT:
        deepest = Math.max(deepest, measureDepth(selection.selectionSet, fragments, visiting));
        break;
      case Kind.FRAGMENT_SPREAD: {
        const name = selection.name.value;
        const fragment = fragments.get(name);
        // Unknown or cyclic fragments are reported by graphql-js's own rules.
        if (!fragment || visiting.has(name)) break;
        const depth = measureDepth(fragment.selectionSet, fragments, new Set([...visiting, name]));
        deepest = Math.max(deepest, depth);
        break;
      }
    }
  }
  return deepest;
}
