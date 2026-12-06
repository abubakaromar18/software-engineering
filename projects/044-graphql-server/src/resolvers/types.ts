import type { GraphQLResolveInfo } from "graphql";
import type { GraphQLContext } from "../context.js";

/**
 * Minimal resolver typing. A codegen tool (graphql-codegen) would generate
 * these from the SDL; for a schema this size, hand-written types keep the
 * dependency list short while still type-checking every resolver.
 */
export type Resolver<Parent, Args, Result> = (
  parent: Parent,
  args: Args,
  context: GraphQLContext,
  info: GraphQLResolveInfo,
) => Result | Promise<Result>;

export type NoArgs = Record<string, never>;
