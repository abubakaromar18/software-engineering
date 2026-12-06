import { defaultConfig, type Config } from "./config.js";
import { createContext } from "./context.js";
import { DataStore } from "./data/store.js";
import { createApolloServer } from "./server.js";

/**
 * Runs one nested query with DataLoader batching off and on, against a store
 * with simulated network latency, and prints query counts and timings.
 */
const QUERY = /* GraphQL */ `
  query Catalog {
    artists {
      name
      albums {
        title
        averageRating
        tracks { title }
        reviews { reviewer album { title } }
      }
    }
  }
`;

async function run(batching: boolean): Promise<{ queries: number; ms: number; statements: readonly string[] }> {
  const config: Config = { ...defaultConfig, batching, dbLatencyMs: 5 };
  const store = new DataStore({ latencyMs: config.dbLatencyMs });
  const server = createApolloServer(config);
  const context = createContext(store, config);

  const started = performance.now();
  const response = await server.executeOperation({ query: QUERY }, { contextValue: context });
  const ms = performance.now() - started;

  if (response.body.kind !== "single" || response.body.singleResult.errors) {
    throw new Error("Demo query failed");
  }
  return { queries: context.queryLog.count, ms, statements: context.queryLog.statements };
}

async function main(): Promise<void> {
  const naive = await run(false);
  const batched = await run(true);

  console.log("Query: artists → albums → { tracks, reviews → album }  (5 ms simulated latency per DB call)\n");
  console.log(`  without DataLoader: ${String(naive.queries).padStart(3)} queries  ${naive.ms.toFixed(0).padStart(5)} ms`);
  console.log(`  with DataLoader:    ${String(batched.queries).padStart(3)} queries  ${batched.ms.toFixed(0).padStart(5)} ms\n`);
  console.log("Statements issued with DataLoader:");
  for (const statement of batched.statements) console.log(`  ${statement}`);
}

main().catch((error: unknown) => {
  console.error(error);
  process.exit(1);
});
