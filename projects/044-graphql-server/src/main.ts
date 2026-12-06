import { startStandaloneServer } from "@apollo/server/standalone";
import { loadConfig } from "./config.js";
import { createContext } from "./context.js";
import { DataStore } from "./data/store.js";
import { createApolloServer } from "./server.js";

async function main(): Promise<void> {
  const config = loadConfig();
  const store = new DataStore({ latencyMs: config.dbLatencyMs });
  const server = createApolloServer(config);

  const { url } = await startStandaloneServer(server, {
    listen: { port: config.port },
    context: async () => createContext(store, config),
  });

  console.log(`GraphQL server ready at ${url}`);
  console.log(`DataLoader batching: ${config.batching ? "on" : "off (N+1 mode)"}`);

  const shutdown = (): void => {
    server.stop().then(
      () => process.exit(0),
      () => process.exit(1),
    );
  };
  process.once("SIGINT", shutdown);
  process.once("SIGTERM", shutdown);
}

main().catch((error: unknown) => {
  console.error(error instanceof Error ? error.message : error);
  process.exit(1);
});
