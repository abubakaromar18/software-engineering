import { ApolloServer } from "@apollo/server";
import type { Config } from "./config.js";
import type { GraphQLContext } from "./context.js";
import { depthLimit } from "./graphql/depthLimit.js";
import { queryStatsPlugin } from "./graphql/queryStatsPlugin.js";
import { typeDefs } from "./graphql/schema.js";
import { resolvers } from "./resolvers/index.js";

/**
 * Composition root for the GraphQL layer: schema + resolvers + validation
 * rules + plugins. Transport (HTTP) is wired separately in `main.ts`, so tests
 * can run operations in-process with `server.executeOperation`.
 */
export function createApolloServer(config: Config): ApolloServer<GraphQLContext> {
  return new ApolloServer<GraphQLContext>({
    typeDefs,
    resolvers,
    validationRules: [depthLimit(config.maxQueryDepth)],
    plugins: [queryStatsPlugin()],
    // Unexpected errors keep their message but never leak a stack trace.
    includeStacktraceInErrorResponses: false,
  });
}
