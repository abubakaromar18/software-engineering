import { defaultConfig, type Config } from "../src/config.js";
import { createContext, type GraphQLContext } from "../src/context.js";
import { DataStore } from "../src/data/store.js";
import { createApolloServer } from "../src/server.js";

export interface ExecResult {
  data: Record<string, unknown> | null | undefined;
  errors: readonly { message: string; extensions?: Record<string, unknown> }[] | undefined;
  extensions: Record<string, unknown> | undefined;
  context: GraphQLContext;
}

/**
 * Builds an in-process server over a fresh store. Each `exec` call gets its
 * own context, exactly like separate HTTP requests would.
 */
export function makeHarness(overrides: Partial<Config> = {}) {
  const config: Config = { ...defaultConfig, ...overrides };
  const store = new DataStore({ now: () => new Date("2026-06-01T09:30:00.000Z") });
  const server = createApolloServer(config);

  async function exec(query: string, variables: Record<string, unknown> = {}): Promise<ExecResult> {
    const context = createContext(store, config);
    const response = await server.executeOperation({ query, variables }, { contextValue: context });
    if (response.body.kind !== "single") throw new Error("Expected a single result");
    const { data, errors, extensions } = response.body.singleResult;
    return { data, errors, extensions, context };
  }

  return { config, store, server, exec };
}
