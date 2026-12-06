import { GraphQLError } from "graphql";

/**
 * Two kinds of failure, handled differently:
 *
 * - *Request* errors (bad cursor, page too large) mean the client sent an
 *   invalid request. They become top-level GraphQL `errors` with a machine
 *   readable `extensions.code`, as Apollo does for its own errors.
 * - *Domain* errors on mutations (album not found, rating out of range) are
 *   expected outcomes the UI should render. They are returned as data in the
 *   payload's `userErrors` list, typed by the schema (see `validation.ts`).
 */
export function badUserInput(message: string, argument: string): GraphQLError {
  return new GraphQLError(message, {
    extensions: { code: "BAD_USER_INPUT", argument },
  });
}
