import type { ApolloServerPlugin } from "@apollo/server";
import type { GraphQLContext } from "../context.js";

/**
 * Reports how many data-store round trips each operation caused, in the
 * response's `extensions.dbQueries`. This makes the N+1 problem observable
 * from any client (and assertable in tests) instead of just "it feels slow".
 */
export function queryStatsPlugin(): ApolloServerPlugin<GraphQLContext> {
  return {
    async requestDidStart() {
      return {
        async willSendResponse({ response, contextValue }) {
          if (!contextValue.config.exposeQueryStats || response.body.kind !== "single") return;
          const result = response.body.singleResult;
          result.extensions = {
            ...result.extensions,
            dbQueries: {
              count: contextValue.queryLog.count,
              statements: contextValue.queryLog.statements,
            },
          };
        },
      };
    },
  };
}
